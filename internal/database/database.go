package database

import (
	"errors"
	"sync"

	"github.com/Valex-Grand/atom/internal/storage"
)

var (
	ErrClosed          = errors.New("database is closed")
	ErrNotFound        = errors.New("key not found")
	ErrEmptyKey        = errors.New("key cannot be empty")
	ErrInvalidSequence = errors.New("invalid record sequence")
)

type Database struct {
	mu       sync.RWMutex
	storage  *storage.File
	index    map[string][]byte
	sequence uint64
	closed   bool
}
