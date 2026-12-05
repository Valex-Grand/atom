package storage

import "errors"

type Operation uint8

const (
	OpPut    Operation = 1
	OpDelete Operation = 2
)

const (
	MaxKeySize   = 1 << 20
	MaxValueSize = 16 << 20
)

var (
	ErrInvalidOperation = errors.New("invalid storage operation")
	ErrInvalidKey       = errors.New("invalid or oversized key")
	ErrValueTooLarge    = errors.New("value exceeds maximum size")
	ErrInvalidDelete    = errors.New("delete record cannot contain a value")
	ErrInvalidSequence  = errors.New("invalid record sequence")
)

type Record struct {
	Sequence  uint64
	Operation Operation
	Key       []byte
	Value     []byte
}

func (r Record) Validate() error {
	if r.Operation != OpPut && r.Operation != OpDelete {
		return ErrInvalidOperation
	}

	if len(r.Key) == 0 || len(r.Key) > MaxKeySize {
		return ErrInvalidKey
	}

	if len(r.Value) > MaxValueSize {
		return ErrValueTooLarge
	}

	if r.Operation == OpDelete && len(r.Value) != 0 {
		return ErrInvalidDelete
	}

	return nil
}
