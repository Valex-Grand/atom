package database

import (
	"os"

	"github.com/Valex-Grand/atom/internal/storage"
)

func (db *Database) Compact() error {
	db.mu.Lock()
	defer db.mu.Unlock()

	if db.closed {
		return ErrClosed
	}

	tempPath, err := storage.WriteCompactedFileFrom(db.storage)
	if err != nil {
		return err
	}

	defer os.Remove(tempPath)

	if err := db.storage.ReplaceWith(tempPath); err != nil {
		return err
	}

	return nil
}
