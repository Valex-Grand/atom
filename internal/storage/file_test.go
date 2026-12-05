package storage

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestOpenAndAppendAndScan(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.atom")

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	record := Record{
		Sequence:  1,
		Operation: OpPut,
		Key:       []byte("username"),
		Value:     []byte("Valex"),
	}

	if err := db.Append(record); err != nil {
		t.Fatal(err)
	}

	records, err := db.Scan()
	if err != nil {
		t.Fatal(err)
	}

	if len(records) != 1 {
		t.Fatalf("expected 1 record, got %d", len(records))
	}

	if string(records[0].Key) != "username" {
		t.Fatalf("unexpected key: %s", records[0].Key)
	}

	if string(records[0].Value) != "Valex" {
		t.Fatalf("unexpected value: %s", records[0].Value)
	}
}

func TestInvalidDatabaseHeader(t *testing.T) {
	path := filepath.Join(t.TempDir(), "invalid.atom")

	if err := os.WriteFile(path, []byte("INVALID HEADER"), 0600); err != nil {
		t.Fatal(err)
	}

	_, err := Open(path)
	if err != ErrInvalidDatabase {
		t.Fatalf("expected ErrInvalidDatabase, got %v", err)
	}
}

func TestInvalidRecord(t *testing.T) {
	record := Record{
		Sequence:  1,
		Operation: OpPut,
		Key:       []byte{},
		Value:     []byte("Valex"),
	}

	if err := record.Validate(); err != ErrInvalidKey {
		t.Fatalf("expected ErrInvalidKey, got %v", err)
	}
}

func TestRecoverIncompleteHeader(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery.atom")

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := db.Append(Record{
		Sequence:  1,
		Operation: OpPut,
		Key:       []byte("name"),
		Value:     []byte("Valex"),
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := db.file.Write([]byte{1, 2, 3, 4, 5}); err != nil {
		t.Fatal(err)
	}

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	records, err := db.Scan()
	if err != nil {
		t.Fatal(err)
	}

	if len(records) != 1 {
		t.Fatalf("expected 1 record, got %d", len(records))
	}
}

func TestRecoverIncompletePayload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery.atom")

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := db.Append(Record{
		Sequence:  1,
		Operation: OpPut,
		Key:       []byte("name"),
		Value:     []byte("Valex"),
	}); err != nil {
		t.Fatal(err)
	}

	if _, err := db.file.Write([]byte{
		byte(OpPut),
		2, 0, 0, 0, 0, 0, 0, 0,
		4, 0, 0, 0,
		10, 0, 0, 0,
		0, 0, 0, 0,
		'n', 'a', 'm',
	}); err != nil {
		t.Fatal(err)
	}

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	records, err := db.Scan()
	if err != nil {
		t.Fatal(err)
	}

	if len(records) != 1 {
		t.Fatalf("expected 1 record, got %d", len(records))
	}
}

func TestDetectChecksumCorruption(t *testing.T) {
	path := filepath.Join(t.TempDir(), "corrupt.atom")

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}

	err = db.Append(Record{
		Sequence:  1,
		Operation: OpPut,
		Key:       []byte("name"),
		Value:     []byte("Valex"),
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	raw, err := os.OpenFile(path, os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := raw.WriteAt([]byte{0xFF}, fileHeaderSize+recordHeaderSize); err != nil {
		raw.Close()
		t.Fatal(err)
	}

	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	db, err = Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	_, err = db.Scan()
	if !errors.Is(err, ErrCorruptRecord) {
		t.Fatalf("expected ErrCorruptRecord, got %v", err)
	}
}
