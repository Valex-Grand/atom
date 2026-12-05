package database

import (
	"github.com/Valex-Grand/atom/internal/storage"
)

func Open(path string) (*Database, error) {
	file, err := storage.Open(path)
	if err != nil {
		return nil, err
	}

	records, err := file.Scan()
	if err != nil {
		file.Close()
		return nil, err
	}

	db := &Database{
		storage: file,
		index:   make(map[string][]byte),
	}

	for _, record := range records {
		if record.Sequence <= db.sequence {
			file.Close()
			return nil, ErrInvalidSequence
		}

		db.sequence = record.Sequence

		switch record.Operation {
		case storage.OpPut:
			db.index[string(record.Key)] = append([]byte(nil), record.Value...)

		case storage.OpDelete:
			delete(db.index, string(record.Key))
		}
	}

	return db, nil
}
