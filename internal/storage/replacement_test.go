package storage

import (
	"bytes"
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

func TestRecoverReplacementRestoresBackupWhenMainIsCorrupt(t *testing.T) {
	dir := t.TempDir()
	databasePath := filepath.Join(dir, "atom.db")
	backupPath := databasePath + ".atom-backup"

	if err := os.WriteFile(databasePath, []byte("corrupt database"), 0o600); err != nil {
		t.Fatal(err)
	}

	createReplacementTestFile(t, backupPath, Record{
		Sequence:  1,
		Operation: OpPut,
		Key:       []byte("recovery"),
		Value:     []byte("safe"),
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
		t.Fatal(err)
	}

	if len(records) != 1 || string(records[0].Value) != "safe" {
		t.Fatal("valid backup was not restored")
	}
}

func TestRecoverReplacementPreservesBothWhenBothAreCorrupt(t *testing.T) {
	dir := t.TempDir()
	databasePath := filepath.Join(dir, "atom.db")
	backupPath := databasePath + ".atom-backup"

	mainData := []byte("corrupt main")
	backupData := []byte("corrupt backup")

	if err := os.WriteFile(databasePath, mainData, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(backupPath, backupData, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := recoverReplacement(databasePath); err == nil {
		t.Fatal("expected recovery error")
	}

	actualMain, err := os.ReadFile(databasePath)
	if err != nil {
		t.Fatalf("main database was removed: %v", err)
	}

	actualBackup, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatalf("backup was removed: %v", err)
	}

	if !bytes.Equal(actualMain, mainData) {
		t.Fatal("main database was modified")
	}

	if !bytes.Equal(actualBackup, backupData) {
		t.Fatal("backup was modified")
	}
}

func TestRecoverReplacementPreservesMainWhenBackupIsCorrupt(t *testing.T) {
	dir := t.TempDir()
	databasePath := filepath.Join(dir, "atom.db")
	backupPath := databasePath + ".atom-backup"

	createReplacementTestFile(t, databasePath, Record{
		Sequence:  1,
		Operation: OpPut,
		Key:       []byte("current"),
		Value:     []byte("valid"),
	})

	if err := os.WriteFile(backupPath, []byte("corrupt backup"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := recoverReplacement(databasePath); err != nil {
		t.Fatalf("recover replacement: %v", err)
	}

	file, err := Open(databasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	records, err := file.Scan()
	if err != nil {
		t.Fatal(err)
	}

	if len(records) != 1 || string(records[0].Value) != "valid" {
		t.Fatal("valid main database was not preserved")
	}

	if _, err := os.Stat(backupPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("corrupt backup was not removed")
	}
}

func TestReplaceWithRejectsCorruptTemporaryDatabase(t *testing.T) {
	dir := t.TempDir()
	databasePath := filepath.Join(dir, "atom.db")
	tempPath := filepath.Join(dir, "compact.db")

	createReplacementTestFile(t, databasePath, Record{
		Sequence:  1,
		Operation: OpPut,
		Key:       []byte("key"),
		Value:     []byte("original"),
	})

	if err := os.WriteFile(tempPath, []byte("corrupt database"), 0o600); err != nil {
		t.Fatal(err)
	}

	file, err := Open(databasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()

	if err := file.ReplaceWith(tempPath); err == nil {
		t.Fatal("expected corrupt temporary database to be rejected")
	}

	records, err := file.Scan()
	if err != nil {
		t.Fatal(err)
	}

	if len(records) != 1 || string(records[0].Value) != "original" {
		t.Fatal("original database changed after rejected replacement")
	}
}

func TestValidateDatabaseFileRejectsIncompleteTail(t *testing.T) {
	path := filepath.Join(t.TempDir(), "atom.db")

	createReplacementTestFile(t, path, Record{
		Sequence:  1,
		Operation: OpPut,
		Key:       []byte("key"),
		Value:     []byte("value"),
	})

	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := file.Write([]byte{0x01}); err != nil {
		file.Close()
		t.Fatal(err)
	}

	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	err = validateDatabaseFile(path)
	if !errors.Is(err, ErrCorruptRecord) {
		t.Fatalf("expected ErrCorruptRecord, got %v", err)
	}

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(before, after) {
		t.Fatal("validation modified the database file")
	}
}

func TestValidateDatabaseFileRejectsInvalidSequence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "atom.db")

	file, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := file.Append(Record{
		Sequence:  2,
		Operation: OpPut,
		Key:       []byte("first"),
		Value:     []byte("value"),
	}); err != nil {
		file.Close()
		t.Fatal(err)
	}

	if err := file.Append(Record{
		Sequence:  1,
		Operation: OpPut,
		Key:       []byte("second"),
		Value:     []byte("value"),
	}); err != nil {
		file.Close()
		t.Fatal(err)
	}

	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	err = validateDatabaseFile(path)
	if !errors.Is(err, ErrInvalidSequence) {
		t.Fatalf("expected ErrInvalidSequence, got %v", err)
	}
}

func TestReplaceWithAllowsOperationsAfterReplacement(t *testing.T) {
	dir := t.TempDir()
	databasePath := filepath.Join(dir, "atom.db")
	tempPath := filepath.Join(dir, "compact.db")

	createReplacementTestFile(t, databasePath, Record{
		Sequence:  1,
		Operation: OpPut,
		Key:       []byte("old"),
		Value:     []byte("original"),
	})

	createReplacementTestFile(t, tempPath, Record{
		Sequence:  2,
		Operation: OpPut,
		Key:       []byte("new"),
		Value:     []byte("compacted"),
	})

	db, err := Open(databasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := db.ReplaceWith(tempPath); err != nil {
		t.Fatal(err)
	}

	if err := db.Append(Record{
		Sequence:  3,
		Operation: OpPut,
		Key:       []byte("after"),
		Value:     []byte("replacement"),
	}); err != nil {
		t.Fatalf("append after replacement failed: %v", err)
	}

	records, err := db.Scan()
	if err != nil {
		t.Fatal(err)
	}

	if len(records) != 2 {
		t.Fatalf("expected 2 records, got %d", len(records))
	}

	if string(records[0].Key) != "new" ||
		string(records[0].Value) != "compacted" {
		t.Fatal("replacement data mismatch")
	}

	if string(records[1].Key) != "after" ||
		string(records[1].Value) != "replacement" {
		t.Fatal("append after replacement data mismatch")
	}
}

func TestReplaceWithRejectsClosedFile(t *testing.T) {
	dir := t.TempDir()
	databasePath := filepath.Join(dir, "atom.db")
	tempPath := filepath.Join(dir, "compact.db")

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
		Value:     []byte("compacted"),
	})

	db, err := Open(databasePath)
	if err != nil {
		t.Fatal(err)
	}

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	err = db.ReplaceWith(tempPath)
	if !errors.Is(err, ErrFileClosed) {
		t.Fatalf("expected ErrFileClosed, got %v", err)
	}
}

func TestReplaceWithRejectsExistingBackup(t *testing.T) {
	dir := t.TempDir()
	databasePath := filepath.Join(dir, "atom.db")
	tempPath := filepath.Join(dir, "compact.db")
	backupPath := databasePath + ".atom-backup"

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
		Value:     []byte("compacted"),
	})

	db, err := Open(databasePath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	backupContent := []byte("existing backup")

	if err := os.WriteFile(backupPath, backupContent, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := db.ReplaceWith(tempPath); err == nil {
		t.Fatal("expected replacement to reject existing backup")
	}

	records, err := db.Scan()
	if err != nil {
		t.Fatal(err)
	}

	if len(records) != 1 || string(records[0].Value) != "original" {
		t.Fatal("original database changed after rejected replacement")
	}

	actualBackup, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatal("existing backup should be preserved")
	}

	if !bytes.Equal(actualBackup, backupContent) {
		t.Fatal("existing backup content was modified")
	}
}

func createFaultInjectionPair(t *testing.T) (*File, string, string) {
	t.Helper()

	dir := t.TempDir()
	databasePath := filepath.Join(dir, "atom.db")
	tempPath := filepath.Join(dir, "compact.db")
	backupPath := databasePath + ".atom-backup"

	createReplacementTestFile(t, databasePath, Record{
		Sequence:  1,
		Operation: OpPut,
		Key:       []byte("version"),
		Value:     []byte("original"),
	})

	createReplacementTestFile(t, tempPath, Record{
		Sequence:  2,
		Operation: OpPut,
		Key:       []byte("version"),
		Value:     []byte("compacted"),
	})

	db, err := Open(databasePath)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}

	return db, tempPath, backupPath
}

func TestReplaceWithInitialRenameFailure(t *testing.T) {
	db, tempPath, backupPath := createFaultInjectionPair(t)
	defer db.Close()

	injectedErr := errors.New("injected initial rename failure")
	originalRename := db.ops.rename

	db.ops.rename = func(oldPath, newPath string) error {
		if oldPath == db.path && newPath == backupPath {
			return injectedErr
		}

		return originalRename(oldPath, newPath)
	}

	err := db.ReplaceWith(tempPath)
	if !errors.Is(err, injectedErr) {
		t.Fatalf("expected injected error, got %v", err)
	}

	records, err := db.Scan()
	if err != nil {
		t.Fatalf("scan database after failed rename: %v", err)
	}

	if len(records) != 1 || string(records[0].Value) != "original" {
		t.Fatal("original database was not preserved")
	}

	if _, err := os.Stat(backupPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("backup should not exist, got: %v", err)
	}
}

func TestReplaceWithInstallRenameFailureRestoresBackup(t *testing.T) {
	db, tempPath, backupPath := createFaultInjectionPair(t)
	defer db.Close()

	injectedErr := errors.New("injected install rename failure")
	originalRename := db.ops.rename

	db.ops.rename = func(oldPath, newPath string) error {
		if oldPath == tempPath && newPath == db.path {
			return injectedErr
		}

		return originalRename(oldPath, newPath)
	}

	err := db.ReplaceWith(tempPath)
	if !errors.Is(err, injectedErr) {
		t.Fatalf("expected injected error, got %v", err)
	}

	records, err := db.Scan()
	if err != nil {
		t.Fatalf("scan restored database: %v", err)
	}

	if len(records) != 1 || string(records[0].Value) != "original" {
		t.Fatal("original database was not restored")
	}

	if _, err := os.Stat(backupPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("backup should have been restored, got: %v", err)
	}

	if _, err := os.Stat(tempPath); err != nil {
		t.Fatalf("temporary database should remain: %v", err)
	}
}

func TestReplaceWithRestoreFailureRecoversOnNextOpen(t *testing.T) {
	db, tempPath, backupPath := createFaultInjectionPair(t)

	installErr := errors.New("injected install failure")
	restoreErr := errors.New("injected restore failure")
	originalRename := db.ops.rename

	db.ops.rename = func(oldPath, newPath string) error {
		if oldPath == tempPath && newPath == db.path {
			return installErr
		}

		if oldPath == backupPath && newPath == db.path {
			return restoreErr
		}

		return originalRename(oldPath, newPath)
	}

	err := db.ReplaceWith(tempPath)

	if !errors.Is(err, installErr) {
		t.Fatalf("expected install error, got %v", err)
	}

	if !errors.Is(err, restoreErr) {
		t.Fatalf("expected restore error, got %v", err)
	}

	if db.file != nil {
		t.Fatal("database handle should be nil after failed restoration")
	}

	if _, err := os.Stat(db.path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("main database should not exist, got: %v", err)
	}

	if _, err := os.Stat(backupPath); err != nil {
		t.Fatalf("backup should remain available: %v", err)
	}

	if err := db.Close(); err != nil {
		t.Fatalf("close database: %v", err)
	}

	recovered, err := Open(db.path)
	if err != nil {
		t.Fatalf("recover database on next open: %v", err)
	}
	defer recovered.Close()

	records, err := recovered.Scan()
	if err != nil {
		t.Fatalf("scan recovered database: %v", err)
	}

	if len(records) != 1 || string(records[0].Value) != "original" {
		t.Fatal("original database was not recovered from backup")
	}
}

func TestReplaceWithNewFileOpenFailureRestoresBackup(t *testing.T) {
	db, tempPath, _ := createFaultInjectionPair(t)
	defer db.Close()

	injectedErr := errors.New("injected new file open failure")
	originalOpen := db.ops.openFile
	openAttempts := 0

	db.ops.openFile = func(path string, flag int, perm os.FileMode) (*os.File, error) {
		if path == db.path && openAttempts == 0 {
			openAttempts++
			return nil, injectedErr
		}

		if path == db.path {
			openAttempts++
		}

		return originalOpen(path, flag, perm)
	}

	err := db.ReplaceWith(tempPath)
	if !errors.Is(err, injectedErr) {
		t.Fatalf("expected injected error, got %v", err)
	}

	if openAttempts != 2 {
		t.Fatalf("expected 2 open attempts, got %d", openAttempts)
	}

	records, err := db.Scan()
	if err != nil {
		t.Fatalf("scan restored database: %v", err)
	}

	if len(records) != 1 || string(records[0].Value) != "original" {
		t.Fatal("original database was not restored after open failure")
	}
}

func TestReplaceWithBackupCleanupFailureKeepsNewDatabase(t *testing.T) {
	db, tempPath, backupPath := createFaultInjectionPair(t)

	injectedErr := errors.New("injected backup cleanup failure")
	originalRemove := db.ops.remove

	db.ops.remove = func(path string) error {
		if path == backupPath {
			return injectedErr
		}

		return originalRemove(path)
	}

	err := db.ReplaceWith(tempPath)
	if !errors.Is(err, injectedErr) {
		db.Close()
		t.Fatalf("expected injected error, got %v", err)
	}

	records, err := db.Scan()
	if err != nil {
		db.Close()
		t.Fatalf("scan new database: %v", err)
	}

	if len(records) != 1 || string(records[0].Value) != "compacted" {
		db.Close()
		t.Fatal("new database was not kept after backup cleanup failure")
	}

	if _, err := os.Stat(backupPath); err != nil {
		db.Close()
		t.Fatalf("backup should remain after cleanup failure: %v", err)
	}

	if err := db.Close(); err != nil {
		t.Fatalf("close database: %v", err)
	}

	recovered, err := Open(db.path)
	if err != nil {
		t.Fatalf("open database with stale backup: %v", err)
	}
	defer recovered.Close()

	records, err = recovered.Scan()
	if err != nil {
		t.Fatalf("scan database after recovery: %v", err)
	}

	if len(records) != 1 || string(records[0].Value) != "compacted" {
		t.Fatal("new database was not preserved after stale backup recovery")
	}

	if _, err := os.Stat(backupPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("stale backup should be removed, got: %v", err)
	}
}
