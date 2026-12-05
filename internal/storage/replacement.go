package storage

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

func recoverReplacement(path string) error {
	backupPath := path + ".atom-backup"

	_, err := os.Stat(backupPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("check replacement backup: %w", err)
	}

	_, err = os.Stat(path)

	if errors.Is(err, os.ErrNotExist) {
		if err := os.Rename(backupPath, path); err != nil {
			return fmt.Errorf("restore database backup: %w", err)
		}
		return nil
	}

	if err != nil {
		return fmt.Errorf("check database file: %w", err)
	}

	if err := os.Remove(backupPath); err != nil {
		return fmt.Errorf("remove stale database backup: %w", err)
	}

	return nil
}

func (f *File) ReplaceWith(tempPath string) error {
	absoluteTempPath, err := filepath.Abs(tempPath)
	if err != nil {
		return fmt.Errorf("resolve temporary path: %w", err)
	}

	if filepath.Clean(absoluteTempPath) == filepath.Clean(f.path) {
		return errors.New("temporary file cannot be the database file")
	}

	if filepath.Clean(filepath.Dir(absoluteTempPath)) != filepath.Clean(filepath.Dir(f.path)) {
		return errors.New("temporary file must be in the database directory")
	}

	tempFile, err := Open(absoluteTempPath)
	if err != nil {
		return fmt.Errorf("open temporary database: %w", err)
	}

	var lastSequence uint64

	scanErr := tempFile.ScanEach(func(record Record) error {
		if err := record.Validate(); err != nil {
			return err
		}

		if record.Sequence <= lastSequence {
			return ErrInvalidSequence
		}

		lastSequence = record.Sequence

		return nil
	})

	closeTempErr := tempFile.Close()

	if scanErr != nil {
		return fmt.Errorf("verify temporary database: %w", scanErr)
	}
	if closeTempErr != nil {
		return fmt.Errorf("close temporary database: %w", closeTempErr)
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if err := recoverReplacement(f.path); err != nil {
		return err
	}

	if err := f.file.Sync(); err != nil {
		return fmt.Errorf("sync current database: %w", err)
	}

	if err := f.file.Close(); err != nil {
		return fmt.Errorf("close current database: %w", err)
	}

	f.file = nil

	backupPath := f.path + ".atom-backup"

	if err := os.Rename(f.path, backupPath); err != nil {
		f.file, _ = os.OpenFile(f.path, os.O_RDWR, 0o600)
		return fmt.Errorf("move current database to backup: %w", err)
	}

	if err := os.Rename(absoluteTempPath, f.path); err != nil {
		restoreErr := os.Rename(backupPath, f.path)
		reopenErr := error(nil)

		if restoreErr == nil {
			f.file, reopenErr = os.OpenFile(f.path, os.O_RDWR, 0o600)
		}

		return errors.Join(
			fmt.Errorf("install compacted database: %w", err),
			restoreErr,
			reopenErr,
		)
	}

	newFile, err := os.OpenFile(f.path, os.O_RDWR, 0o600)
	if err != nil {
		removeErr := os.Remove(f.path)
		restoreErr := os.Rename(backupPath, f.path)

		if removeErr == nil && restoreErr == nil {
			f.file, _ = os.OpenFile(f.path, os.O_RDWR, 0o600)
		}

		return errors.Join(
			fmt.Errorf("reopen replaced database: %w", err),
			removeErr,
			restoreErr,
		)
	}

	f.file = newFile

	if err := os.Remove(backupPath); err != nil {
		return fmt.Errorf("database replaced but backup cleanup failed: %w", err)
	}

	return nil
}
