package storage

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompactRecords(t *testing.T) {
	records := []Record{
		{Sequence: 1, Operation: OpPut, Key: []byte("name"), Value: []byte("Valex")},
		{Sequence: 2, Operation: OpPut, Key: []byte("name"), Value: []byte("Grand")},
		{Sequence: 3, Operation: OpPut, Key: []byte("role"), Value: []byte("developer")},
		{Sequence: 4, Operation: OpDelete, Key: []byte("name")},
	}

	result, err := CompactRecords(records)
	if err != nil {
		t.Fatal(err)
	}

	if len(result) != 2 {
		t.Fatalf("expected 2 records, got %d", len(result))
	}

	if result[0].Sequence != 3 || result[0].Operation != OpPut {
		t.Fatal("unexpected first compacted record")
	}

	if result[1].Sequence != 4 || result[1].Operation != OpDelete {
		t.Fatal("unexpected tombstone record")
	}
}

func TestCompactRecordsRejectsInvalidSequence(t *testing.T) {
	records := []Record{
		{Sequence: 2, Operation: OpPut, Key: []byte("a"), Value: []byte("1")},
		{Sequence: 1, Operation: OpPut, Key: []byte("b"), Value: []byte("2")},
	}

	_, err := CompactRecords(records)

	if !errors.Is(err, ErrInvalidSequence) {
		t.Fatalf("expected ErrInvalidSequence, got %v", err)
	}
}

func TestWriteCompactedFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "database.atom")

	records := []Record{
		{Sequence: 1, Operation: OpPut, Key: []byte("name"), Value: []byte("Valex")},
		{Sequence: 2, Operation: OpPut, Key: []byte("name"), Value: []byte("Grand")},
		{Sequence: 3, Operation: OpPut, Key: []byte("role"), Value: []byte("developer")},
	}

	tempPath, err := WriteCompactedFile(path, records)
	if err != nil {
		t.Fatal(err)
	}

	if filepath.Dir(tempPath) != dir {
		t.Fatal("temporary file must be in the database directory")
	}

	if !strings.HasPrefix(filepath.Base(tempPath), ".atom-compact-") {
		t.Fatalf("unexpected temporary filename: %s", tempPath)
	}

	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("original database path should not be modified")
	}

	file, err := Open(tempPath)
	if err != nil {
		t.Fatal(err)
	}

	result, scanErr := file.Scan()
	closeErr := file.Close()

	if scanErr != nil {
		t.Fatal(scanErr)
	}

	if closeErr != nil {
		t.Fatal(closeErr)
	}

	expected, err := CompactRecords(records)
	if err != nil {
		t.Fatal(err)
	}

	if !recordsEqual(expected, result) {
		t.Fatal("compacted file records do not match expected records")
	}
}

func TestWriteCompactedFileRejectsInvalidSequence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "database.atom")

	records := []Record{
		{Sequence: 2, Operation: OpPut, Key: []byte("a"), Value: []byte("1")},
		{Sequence: 1, Operation: OpPut, Key: []byte("b"), Value: []byte("2")},
	}

	tempPath, err := WriteCompactedFile(path, records)

	if tempPath != "" {
		t.Fatal("expected empty temporary path")
	}

	if !errors.Is(err, ErrInvalidSequence) {
		t.Fatalf("expected ErrInvalidSequence, got %v", err)
	}
}

func TestCompactRecordsIndependentCopies(t *testing.T) {
	records := []Record{
		{
			Sequence:  1,
			Operation: OpPut,
			Key:       []byte("name"),
			Value:     []byte("Valex"),
		},
		{
			Sequence:  2,
			Operation: OpPut,
			Key:       []byte("name"),
			Value:     []byte("Grand"),
		},
	}

	result, err := CompactRecords(records)
	if err != nil {
		t.Fatal(err)
	}

	records[1].Key[0] = 'X'
	records[1].Value[0] = 'X'

	if string(result[0].Key) != "name" {
		t.Fatal("result key changed after modifying input")
	}

	if string(result[0].Value) != "Grand" {
		t.Fatal("result value changed after modifying input")
	}

	result[0].Key[0] = 'Y'
	result[0].Value[0] = 'Y'

	if string(records[1].Key) != "Xame" {
		t.Fatal("input key changed after modifying result")
	}

	if string(records[1].Value) != "Xrand" {
		t.Fatal("input value changed after modifying result")
	}
}
