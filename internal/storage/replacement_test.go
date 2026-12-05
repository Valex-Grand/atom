package storage

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func createReplacementTestFile(t *testing.T, path string, record Record) {
	t.Helper()

	file, err := Open(path)
	if err != nil {
		t.Fatalf("open test database: %v", err)
	}

	if err := file.Append(record); err != nil {
		file.Close()
		t.Fatalf("append test record: %v", err)
	}

	if err := file.Close(); err != nil {
		t.Fatalf("close test database: %v", err)
	}
}

func TestReplaceWith(t *testing.T) {
	dir := t.TempDir()
	databasePath := filepath.Join(dir, "atom.db")
	tempPath := filepath.Join(dir, "compacted.db")

	createReplacementTestFile(t, databasePath, Record{
		Sequence:  1,
		Operation: OpPut,
		Key:       []byte("version"),
		Value:     []byte("old"),
	})

	createReplacementTestFile(t, tempPath, Record{
		Sequence:  2,
		Operation: OpPut,
		Key:       []byte("version"),
		Value:     []byte("new"),
	})

	file, err := Open(databasePath)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}

	if err := file.ReplaceWith(tempPath); err != nil {
		file.Close()
		t.Fatalf("replace database: %v", err)
	}

	records, err := file.Scan()
	if err != nil {
		file.Close()
		t.Fatalf("scan replaced database: %v", err)
	}

	if len(records) != 1 {
		file.Close()
		t.Fatalf("expected 1 record, got %d", len(records))
	}

	if string(records[0].Value) != "new" {
		file.Close()
		t.Fatalf("expected value 'new', got %q", records[0].Value)
	}

	if err := file.Close(); err != nil {
		t.Fatalf("close replaced database: %v", err)
	}

	if _, err := os.Stat(tempPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected temporary file to be moved, stat error: %v", err)
	}

	if _, err := os.Stat(databasePath + ".atom-backup"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected backup to be removed, stat error: %v", err)
	}
}

func TestRecoverReplacementRestoresBackup(t *testing.T) {
	dir := t.TempDir()
	databasePath := filepath.Join(dir, "atom.db")
	backupPath := databasePath + ".atom-backup"

	createReplacementTestFile(t, backupPath, Record{
		Sequence:  1,
		Operation: OpPut,
		Key:       []byte("recovery"),
		Value:     []byte("restored"),
	})

	if err := recoverReplacement(databasePath); err != nil {
		t.Fatalf("recover replacement: %v", err)
	}

	file, err := Open(databasePath)
	if err != nil {
		t.Fatalf("open recovered database: %v", err)
	}
	defer file.Close()

	records, err := file.Scan()
	if err != nil {
		t.Fatalf("scan recovered database: %v", err)
	}

	if len(records) != 1 {
		t.Fatalf("expected 1 recovered record, got %d", len(records))
	}

	if string(records[0].Value) != "restored" {
		t.Fatalf("expected restored value, got %q", records[0].Value)
	}

	if _, err := os.Stat(backupPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected backup to be moved, stat error: %v", err)
	}
}

func TestRecoverReplacementRemovesStaleBackup(t *testing.T) {
	dir := t.TempDir()
	databasePath := filepath.Join(dir, "atom.db")
	backupPath := databasePath + ".atom-backup"

	createReplacementTestFile(t, databasePath, Record{
		Sequence:  1,
		Operation: OpPut,
		Key:       []byte("current"),
		Value:     []byte("new"),
	})

	createReplacementTestFile(t, backupPath, Record{
		Sequence:  1,
		Operation: OpPut,
		Key:       []byte("old"),
		Value:     []byte("backup"),
	})

	if err := recoverReplacement(databasePath); err != nil {
		t.Fatalf("recover stale backup: %v", err)
	}

	if _, err := os.Stat(backupPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected stale backup to be removed, stat error: %v", err)
	}

	file, err := Open(databasePath)
	if err != nil {
		t.Fatalf("open current database: %v", err)
	}
	defer file.Close()

	records, err := file.Scan()
	if err != nil {
		t.Fatalf("scan current database: %v", err)
	}

	if len(records) != 1 || string(records[0].Value) != "new" {
		t.Fatal("current database was not preserved")
	}
}

func TestReplaceWithRejectsDifferentDirectory(t *testing.T) {
	dir := t.TempDir()
	databaseDir := filepath.Join(dir, "database")
	tempDir := filepath.Join(dir, "temporary")

	if err := os.MkdirAll(databaseDir, 0o700); err != nil {
		t.Fatal(err)
	}

	if err := os.MkdirAll(tempDir, 0o700); err != nil {
		t.Fatal(err)
	}

	databasePath := filepath.Join(databaseDir, "atom.db")
	tempPath := filepath.Join(tempDir, "compact.db")

	createReplacementTestFile(t, databasePath, Record{
		Sequence:  1,
		Operation: OpPut,
		Key:       []byte("key"),
		Value:     []byte("original"),
	})

	createReplacementTestFile(t, tempPath, Record{
		Sequence:  2,
		Operation: OpPut,
		Key:       []byte("key"),
		Value:     []byte("replacement"),
	})

	file, err := Open(databasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	if err := file.ReplaceWith(tempPath); err == nil {
		t.Fatal("expected error for temporary file in another directory")
	}

	records, err := file.Scan()
	if err != nil {
		t.Fatal(err)
	}

	if len(records) != 1 || string(records[0].Value) != "original" {
		t.Fatal("original database changed after rejected replacement")
	}
}
