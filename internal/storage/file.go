package storage

import (
	"bytes"
	"encoding/binary"
	"errors"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"sync"
)

const (
	fileMagic        = "VATOM001"
	fileVersion      = uint32(1)
	fileHeaderSize   = 12
	recordHeaderSize = 21
)

var (
	ErrInvalidDatabase = errors.New("invalid database file")
	ErrCorruptRecord   = errors.New("corrupt database record")
	ErrNilCallback     = errors.New("scan callback cannot be nil")
	ErrFileClosed      = errors.New("database file is closed")
)

type fileOperations struct {
	rename   func(string, string) error
	remove   func(string) error
	openFile func(string, int, os.FileMode) (*os.File, error)
}

func defaultFileOperations() fileOperations {
	return fileOperations{
		rename:   os.Rename,
		remove:   os.Remove,
		openFile: os.OpenFile,
	}
}

type File struct {
	mu   sync.Mutex
	file *os.File
	path string
	ops  fileOperations
}

func Open(path string) (*File, error) {
	absolutePath, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}

	if err := recoverReplacement(absolutePath); err != nil {
		return nil, err
	}

	f, err := os.OpenFile(absolutePath, os.O_RDWR|os.O_CREATE, 0600)
	if err != nil {
		return nil, err
	}

	fail := func(err error) (*File, error) {
		f.Close()
		return nil, err
	}

	stat, err := f.Stat()
	if err != nil {
		return fail(err)
	}

	if stat.Size() == 0 {
		var header [fileHeaderSize]byte
		copy(header[:8], fileMagic)
		binary.LittleEndian.PutUint32(header[8:12], fileVersion)

		if err := writeFull(f, header[:]); err != nil {
			return fail(err)
		}

		if err := f.Sync(); err != nil {
			return fail(err)
		}
	} else {
		var header [fileHeaderSize]byte

		if _, err := io.ReadFull(io.NewSectionReader(f, 0, fileHeaderSize), header[:]); err != nil {
			return fail(ErrInvalidDatabase)
		}

		if string(header[:8]) != fileMagic ||
			binary.LittleEndian.Uint32(header[8:12]) != fileVersion {
			return fail(ErrInvalidDatabase)
		}
	}

	return &File{
		file: f,
		path: absolutePath,
		ops:  defaultFileOperations(),
	}, nil
}

func (f *File) Append(record Record) error {
	if err := record.Validate(); err != nil {
		return err
	}

	var header [recordHeaderSize]byte

	header[0] = byte(record.Operation)

	binary.LittleEndian.PutUint64(header[1:9], record.Sequence)
	binary.LittleEndian.PutUint32(header[9:13], uint32(len(record.Key)))
	binary.LittleEndian.PutUint32(header[13:17], uint32(len(record.Value)))

	checksum := crc32.Update(0, crc32.IEEETable, header[:17])
	checksum = crc32.Update(checksum, crc32.IEEETable, record.Key)
	checksum = crc32.Update(checksum, crc32.IEEETable, record.Value)

	binary.LittleEndian.PutUint32(header[17:21], checksum)

	f.mu.Lock()
	defer f.mu.Unlock()

	if f.file == nil {
		return ErrFileClosed
	}

	start, err := f.file.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}

	if err := writeFull(f.file, header[:]); err != nil {
		return f.rollback(start, err)
	}

	if err := writeFull(f.file, record.Key); err != nil {
		return f.rollback(start, err)
	}

	if err := writeFull(f.file, record.Value); err != nil {
		return f.rollback(start, err)
	}

	return nil
}

func (f *File) rollback(start int64, writeErr error) error {
	if f.file == nil {
		return errors.Join(writeErr, ErrFileClosed)
	}

	if err := f.file.Truncate(start); err != nil {
		return errors.Join(writeErr, err)
	}

	if _, err := f.file.Seek(0, io.SeekEnd); err != nil {
		return errors.Join(writeErr, err)
	}

	if err := f.file.Sync(); err != nil {
		return errors.Join(writeErr, err)
	}

	return writeErr
}

func (f *File) Scan() ([]Record, error) {
	var records []Record

	err := f.ScanEach(func(record Record) error {
		records = append(records, Record{
			Sequence:  record.Sequence,
			Operation: record.Operation,
			Key:       bytes.Clone(record.Key),
			Value:     bytes.Clone(record.Value),
		})
		return nil
	})

	if err != nil {
		return nil, err
	}

	return records, nil
}

func (f *File) ScanEach(fn func(Record) error) error {
	if fn == nil {
		return ErrNilCallback
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if f.file == nil {
		return ErrFileClosed
	}

	return f.scanEachLocked(fn, true)
}

func (f *File) scanEachLocked(fn func(Record) error, recoverIncomplete bool) error {
	if f.file == nil {
		return ErrFileClosed
	}

	stat, err := f.file.Stat()
	if err != nil {
		return err
	}

	fileSize := stat.Size()
	offset := int64(fileHeaderSize)

	var header [recordHeaderSize]byte
	var payload []byte

	for offset < fileSize {
		recordStart := offset
		remaining := fileSize - offset

		if remaining < recordHeaderSize {
			if !recoverIncomplete {
				return ErrCorruptRecord
			}

			return f.recoverTail(recordStart)
		}

		n, err := f.file.ReadAt(header[:], offset)
		if err != nil || n != recordHeaderSize {
			return errors.Join(ErrCorruptRecord, err)
		}

		keyLen := binary.LittleEndian.Uint32(header[9:13])
		valueLen := binary.LittleEndian.Uint32(header[13:17])

		if keyLen == 0 || keyLen > MaxKeySize ||
			valueLen > MaxValueSize {
			return ErrCorruptRecord
		}

		operation := Operation(header[0])

		if operation != OpPut && operation != OpDelete {
			return ErrCorruptRecord
		}

		if operation == OpDelete && valueLen != 0 {
			return ErrCorruptRecord
		}

		payloadSize := int64(keyLen) + int64(valueLen)
		recordSize := int64(recordHeaderSize) + payloadSize

		if recordSize > remaining {
			if !recoverIncomplete {
				return ErrCorruptRecord
			}

			return f.recoverTail(recordStart)
		}

		if int64(cap(payload)) < payloadSize {
			payload = make([]byte, int(payloadSize))
		} else {
			payload = payload[:int(payloadSize)]
		}

		n, err = f.file.ReadAt(payload, offset+recordHeaderSize)
		if err != nil || n != len(payload) {
			return errors.Join(ErrCorruptRecord, err)
		}

		checksum := crc32.Update(0, crc32.IEEETable, header[:17])
		checksum = crc32.Update(checksum, crc32.IEEETable, payload)

		expected := binary.LittleEndian.Uint32(header[17:21])
		if checksum != expected {
			return ErrCorruptRecord
		}

		keySize := int(keyLen)

		record := Record{
			Sequence:  binary.LittleEndian.Uint64(header[1:9]),
			Operation: operation,
			Key:       payload[:keySize],
			Value:     payload[keySize:],
		}

		if err := fn(record); err != nil {
			return err
		}

		offset += recordSize
	}

	return nil
}

func (f *File) Verify(expected []Record) error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.file == nil {
		return ErrFileClosed
	}

	recordIndex := 0

	err := f.scanEachLocked(func(record Record) error {
		if recordIndex >= len(expected) {
			return ErrCorruptRecord
		}

		expectedRecord := expected[recordIndex]

		if expectedRecord.Sequence != record.Sequence ||
			expectedRecord.Operation != record.Operation ||
			!bytes.Equal(expectedRecord.Key, record.Key) ||
			!bytes.Equal(expectedRecord.Value, record.Value) {
			return ErrCorruptRecord
		}

		recordIndex++
		return nil
	}, false)

	if err != nil {
		return err
	}

	if recordIndex != len(expected) {
		return ErrCorruptRecord
	}

	return nil
}

func (f *File) recoverTail(offset int64) error {
	if f.file == nil {
		return ErrFileClosed
	}

	if err := f.file.Truncate(offset); err != nil {
		return err
	}

	return f.file.Sync()
}

func (f *File) Sync() error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.file == nil {
		return ErrFileClosed
	}

	return f.file.Sync()
}

func (f *File) Close() error {
	f.mu.Lock()
	defer f.mu.Unlock()

	if f.file == nil {
		return nil
	}

	file := f.file
	f.file = nil

	return file.Close()
}

func (f *File) Path() string {
	f.mu.Lock()
	defer f.mu.Unlock()

	return f.path
}

func writeFull(w io.Writer, data []byte) error {
	for len(data) > 0 {
		n, err := w.Write(data)

		if err != nil {
			return err
		}

		if n == 0 {
			return io.ErrShortWrite
		}

		data = data[n:]
	}

	return nil
}
