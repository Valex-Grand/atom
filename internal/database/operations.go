package database

import (
	"errors"

	"github.com/Valex-Grand/atom/internal/storage"
)

func (db *Database) Put(key string, value []byte) error {
	if key == "" {
		return ErrEmptyKey
	}

	if len(value) > storage.MaxValueSize {
		return storage.ErrValueTooLarge
	}

	db.mu.Lock()
	defer db.mu.Unlock()

	if db.closed {
		return ErrClosed
	}

	nextSequence := db.sequence + 1

	record := storage.Record{
		Sequence:  nextSequence,
		Operation: storage.OpPut,
		Key:       []byte(key),
		Value:     value,
	}

	if err := db.storage.Append(record); err != nil {
		return err
	}

	db.index[key] = append([]byte(nil), value...)
	db.sequence = nextSequence

	return nil
}

func (db *Database) Get(key string) ([]byte, error) {
	if key == "" {
		return nil, ErrEmptyKey
	}

	db.mu.RLock()
	defer db.mu.RUnlock()

	if db.closed {
		return nil, ErrClosed
	}

	value, exists := db.index[key]
	if !exists {
		return nil, ErrNotFound
	}

	return append([]byte(nil), value...), nil
}

func (db *Database) Delete(key string) error {
	if key == "" {
		return ErrEmptyKey
	}

	db.mu.Lock()
	defer db.mu.Unlock()

	if db.closed {
		return ErrClosed
	}

	if _, exists := db.index[key]; !exists {
		return ErrNotFound
	}

	nextSequence := db.sequence + 1

	record := storage.Record{
		Sequence:  nextSequence,
		Operation: storage.OpDelete,
		Key:       []byte(key),
	}

	if err := db.storage.Append(record); err != nil {
		return err
	}

	delete(db.index, key)
	db.sequence = nextSequence

	return nil
}

func (db *Database) Close() error {
	db.mu.Lock()
	defer db.mu.Unlock()

	if db.closed {
		return nil
	}

	if err := db.storage.Sync(); err != nil {
		return err
	}

	if err := db.storage.Close(); err != nil {
		return err
	}

	db.closed = true

	return nil
}

var _ = errors.Is
