package storage

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sort"
)

var (
	ErrCompactionFailed = errors.New("compaction failed")
	ErrInvalidRecords   = errors.New("invalid records for compaction")
)

func CompactRecords(records []Record) ([]Record, error) {
	latest := make(map[string]int)

	var lastSequence uint64

	for i := range records {
		record := records[i]

		if err := record.Validate(); err != nil {
			return nil, errors.Join(ErrInvalidRecords, err)
		}

		if record.Sequence <= lastSequence {
			return nil, ErrInvalidSequence
		}

		lastSequence = record.Sequence
		latest[string(record.Key)] = i
	}

	result := make([]Record, 0, len(latest))

	for _, index := range latest {
		record := records[index]

		result = append(result, Record{
			Sequence:  record.Sequence,
			Operation: record.Operation,
			Key:       bytes.Clone(record.Key),
			Value:     bytes.Clone(record.Value),
		})
	}

	sort.Slice(result, func(i, j int) bool {
		return result[i].Sequence < result[j].Sequence
	})

	return result, nil
}

func WriteCompactedFile(path string, records []Record) (string, error) {
	compacted, err := CompactRecords(records)
	if err != nil {
		return "", err
	}

	return writeCompactedRecords(path, compacted)
}

func WriteCompactedFileFrom(source *File) (string, error) {
	if source == nil {
		return "", ErrCompactionFailed
	}

	path := source.Path()
	latest := make(map[string]*Record)

	var lastSequence uint64

	err := source.ScanEach(func(record Record) error {
		if err := record.Validate(); err != nil {
			return errors.Join(ErrInvalidRecords, err)
		}

		if record.Sequence <= lastSequence {
			return ErrInvalidSequence
		}

		lastSequence = record.Sequence

		key := string(record.Key)
		existing := latest[key]

		if existing == nil {
			latest[key] = &Record{
				Sequence:  record.Sequence,
				Operation: record.Operation,
				Key:       bytes.Clone(record.Key),
				Value:     bytes.Clone(record.Value),
			}
			return nil
		}

		existing.Sequence = record.Sequence
		existing.Operation = record.Operation
		existing.Value = append(existing.Value[:0], record.Value...)

		return nil
	})

	if err != nil {
		return "", err
	}

	compacted := make([]Record, 0, len(latest))

	for _, record := range latest {
		compacted = append(compacted, *record)
	}

	sort.Slice(compacted, func(i, j int) bool {
		return compacted[i].Sequence < compacted[j].Sequence
	})

	return writeCompactedRecords(path, compacted)
}

func writeCompactedRecords(path string, compacted []Record) (string, error) {
	dir := filepath.Dir(path)

	temp, err := os.CreateTemp(dir, ".atom-compact-*.tmp")
	if err != nil {
		return "", errors.Join(ErrCompactionFailed, err)
	}

	tempPath := temp.Name()

	if err := temp.Close(); err != nil {
		os.Remove(tempPath)
		return "", errors.Join(ErrCompactionFailed, err)
	}

	success := false

	defer func() {
		if !success {
			os.Remove(tempPath)
		}
	}()

	file, err := Open(tempPath)
	if err != nil {
		return "", errors.Join(ErrCompactionFailed, err)
	}

	for _, record := range compacted {
		if err := file.Append(record); err != nil {
			closeErr := file.Close()
			return "", errors.Join(ErrCompactionFailed, err, closeErr)
		}
	}

	if err := file.Sync(); err != nil {
		closeErr := file.Close()
		return "", errors.Join(ErrCompactionFailed, err, closeErr)
	}

	if err := file.Close(); err != nil {
		return "", errors.Join(ErrCompactionFailed, err)
	}

	verify, err := Open(tempPath)
	if err != nil {
		return "", errors.Join(ErrCompactionFailed, err)
	}

	verifyErr := verify.Verify(compacted)
	closeErr := verify.Close()

	if verifyErr != nil || closeErr != nil {
		return "", errors.Join(ErrCompactionFailed, verifyErr, closeErr)
	}

	success = true

	return tempPath, nil
}

func recordsEqual(a, b []Record) bool {
	if len(a) != len(b) {
		return false
	}

	for i := range a {
		if a[i].Sequence != b[i].Sequence ||
			a[i].Operation != b[i].Operation ||
			!bytes.Equal(a[i].Key, b[i].Key) ||
			!bytes.Equal(a[i].Value, b[i].Value) {
			return false
		}
	}

	return true
}
