package storage

import (
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"os"
	"path/filepath"
)

func validateDatabaseFile(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()

	stat, err := file.Stat()
	if err != nil {
		return err
	}

	if stat.IsDir() || stat.Size() < fileHeaderSize {
		return ErrInvalidDatabase
	}

	var fileHeader [fileHeaderSize]byte

	n, err := file.ReadAt(fileHeader[:], 0)
	if err != nil || n != fileHeaderSize {
		return errors.Join(ErrInvalidDatabase, err)
	}

	if string(fileHeader[:8]) != fileMagic ||
		binary.LittleEndian.Uint32(fileHeader[8:12]) != fileVersion {
		return ErrInvalidDatabase
	}

	var header [recordHeaderSize]byte
	var payload []byte
	var lastSequence uint64

	fileSize := stat.Size()
	offset := int64(fileHeaderSize)

	for offset < fileSize {
		remaining := fileSize - offset

		if remaining < recordHeaderSize {
			return ErrCorruptRecord
		}

		n, err := file.ReadAt(header[:], offset)
		if err != nil || n != recordHeaderSize {
			return errors.Join(ErrCorruptRecord, err)
		}

		keyLen := binary.LittleEndian.Uint32(header[9:13])
		valueLen := binary.LittleEndian.Uint32(header[13:17])

		if keyLen == 0 || keyLen > MaxKeySize ||
			valueLen > MaxValueSize {
			return ErrCorruptRecord
		}

		payloadSize := int64(keyLen) + int64(valueLen)
		recordSize := int64(recordHeaderSize) + payloadSize

		if recordSize > remaining {
			return ErrCorruptRecord
		}

		if int64(cap(payload)) < payloadSize {
			payload = make([]byte, int(payloadSize))
		} else {
			payload = payload[:int(payloadSize)]
		}

		n, err = file.ReadAt(payload, offset+recordHeaderSize)
		if err != nil || n != len(payload) {
			return errors.Join(ErrCorruptRecord, err)
		}

		checksum := crc32.Update(0, crc32.IEEETable, header[:17])
		checksum = crc32.Update(checksum, crc32.IEEETable, payload)

		if checksum != binary.LittleEndian.Uint32(header[17:21]) {
			return ErrCorruptRecord
		}

		keySize := int(keyLen)

		record := Record{
			Sequence:  binary.LittleEndian.Uint64(header[1:9]),
			Operation: Operation(header[0]),
			Key:       payload[:keySize],
			Value:     payload[keySize:],
		}

		if err := record.Validate(); err != nil {
			return errors.Join(ErrCorruptRecord, err)
		}

		if record.Sequence <= lastSequence {
			return ErrInvalidSequence
		}

		lastSequence = record.Sequence
		offset += recordSize
	}

	return nil
}

func recoverReplacement(path string) error {
	backupPath := path + ".atom-backup"

	_, backupErr := os.Stat(backupPath)

	if errors.Is(backupErr, os.ErrNotExist) {
		return nil
	}

	if backupErr != nil {
		return fmt.Errorf("check replacement backup: %w", backupErr)
	}

	_, mainErr := os.Stat(path)

	if errors.Is(mainErr, os.ErrNotExist) {
		if err := validateDatabaseFile(backupPath); err != nil {
			return fmt.Errorf("validate replacement backup: %w", err)
		}

		if err := os.Rename(backupPath, path); err != nil {
			return fmt.Errorf("restore database backup: %w", err)
		}

		return nil
	}

	if mainErr != nil {
		return fmt.Errorf("check database file: %w", mainErr)
	}

	mainValidationErr := validateDatabaseFile(path)

	if mainValidationErr == nil {
		if err := os.Remove(backupPath); err != nil {
			return fmt.Errorf("remove stale database backup: %w", err)
		}

		return nil
	}

	backupValidationErr := validateDatabaseFile(backupPath)

	if backupValidationErr != nil {
		return errors.Join(
			fmt.Errorf("main database is invalid: %w", mainValidationErr),
			fmt.Errorf("backup database is invalid: %w", backupValidationErr),
		)
	}

	if err := os.Remove(path); err != nil {
		return fmt.Errorf("remove invalid database: %w", err)
	}

	if err := os.Rename(backupPath, path); err != nil {
		return fmt.Errorf("restore valid database backup: %w", err)
	}

	return nil
}

func (f *File) reopenLocked() error {
	file, err := f.ops.openFile(f.path, os.O_RDWR, 0o600)
	if err != nil {
		f.file = nil
		return err
	}

	f.file = file
	return nil
}

func (f *File) ReplaceWith(tempPath string) error {
	absoluteTempPath, err := filepath.Abs(tempPath)
	if err != nil {
		return fmt.Errorf("resolve temporary path: %w", err)
	}

	absoluteTempPath = filepath.Clean(absoluteTempPath)

	if absoluteTempPath == filepath.Clean(f.path) {
		return errors.New("temporary file cannot be the database file")
	}

	if filepath.Clean(filepath.Dir(absoluteTempPath)) != filepath.Clean(filepath.Dir(f.path)) {
		return errors.New("temporary file must be in the database directory")
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if f.file == nil {
		return ErrFileClosed
	}

	if err := validateDatabaseFile(absoluteTempPath); err != nil {
		return fmt.Errorf("verify temporary database: %w", err)
	}

	backupPath := f.path + ".atom-backup"

	_, err = os.Lstat(backupPath)
	if err == nil {
		return errors.New("replacement backup already exists; reopen database to recover")
	}

	if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("check replacement backup: %w", err)
	}

	if err := f.file.Sync(); err != nil {
		return fmt.Errorf("sync current database: %w", err)
	}

	oldFile := f.file
	f.file = nil

	if err := oldFile.Close(); err != nil {
		reopenErr := f.reopenLocked()

		return errors.Join(
			fmt.Errorf("close current database: %w", err),
			wrapError("reopen database", reopenErr),
		)
	}

	if err := f.ops.rename(f.path, backupPath); err != nil {
		reopenErr := f.reopenLocked()

		return errors.Join(
			fmt.Errorf("move current database to backup: %w", err),
			wrapError("reopen database", reopenErr),
		)
	}

	if err := f.ops.rename(absoluteTempPath, f.path); err != nil {
		restoreErr := f.ops.rename(backupPath, f.path)

		var reopenErr error

		if restoreErr == nil {
			reopenErr = f.reopenLocked()
		}

		return errors.Join(
			fmt.Errorf("install compacted database: %w", err),
			wrapError("restore database backup", restoreErr),
			wrapError("reopen restored database", reopenErr),
		)
	}

	newFile, err := f.ops.openFile(f.path, os.O_RDWR, 0o600)
	if err != nil {
		removeErr := f.ops.remove(f.path)

		var restoreErr error
		var reopenErr error

		if removeErr == nil {
			restoreErr = f.ops.rename(backupPath, f.path)

			if restoreErr == nil {
				reopenErr = f.reopenLocked()
			}
		} else {
			reopenErr = f.reopenLocked()
		}

		return errors.Join(
			fmt.Errorf("reopen replaced database: %w", err),
			wrapError("remove failed replacement", removeErr),
			wrapError("restore database backup", restoreErr),
			wrapError("reopen database", reopenErr),
		)
	}

	f.file = newFile

	if err := f.ops.remove(backupPath); err != nil {
		return fmt.Errorf("database replaced but backup cleanup failed: %w", err)
	}

	return nil
}

func wrapError(message string, err error) error {
	if err == nil {
		return nil
	}

	return fmt.Errorf("%s: %w", message, err)
}
