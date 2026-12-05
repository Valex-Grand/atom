package database

import (
	"errors"
	"fmt"
	"path/filepath"
	"sync"
	"testing"
)

func TestCompact(t *testing.T) {
	path := filepath.Join(t.TempDir(), "atom.db")

	db, err := Open(path)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}

	if err := db.Put("name", []byte("Valex")); err != nil {
		t.Fatal(err)
	}

	if err := db.Put("name", []byte("Valex Grand")); err != nil {
		t.Fatal(err)
	}

	if err := db.Put("role", []byte("developer")); err != nil {
		t.Fatal(err)
	}

	if err := db.Put("language", []byte("Go")); err != nil {
		t.Fatal(err)
	}

	if err := db.Delete("language"); err != nil {
		t.Fatal(err)
	}

	if err := db.Compact(); err != nil {
		t.Fatalf("compact database: %v", err)
	}

	value, err := db.Get("name")
	if err != nil {
		t.Fatalf("get name after compaction: %v", err)
	}

	if string(value) != "Valex Grand" {
		t.Fatalf("expected Valex Grand, got %q", value)
	}

	value, err = db.Get("role")
	if err != nil {
		t.Fatalf("get role after compaction: %v", err)
	}

	if string(value) != "developer" {
		t.Fatalf("expected developer, got %q", value)
	}

	if _, err := db.Get("language"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}

	if err := db.Close(); err != nil {
		t.Fatalf("close database: %v", err)
	}

	db, err = Open(path)
	if err != nil {
		t.Fatalf("reopen database: %v", err)
	}
	defer db.Close()

	value, err = db.Get("name")
	if err != nil {
		t.Fatalf("get name after reopening: %v", err)
	}

	if string(value) != "Valex Grand" {
		t.Fatalf("expected persisted value Valex Grand, got %q", value)
	}

	value, err = db.Get("role")
	if err != nil {
		t.Fatalf("get role after reopening: %v", err)
	}

	if string(value) != "developer" {
		t.Fatalf("expected persisted value developer, got %q", value)
	}

	if _, err := db.Get("language"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected deleted key to remain deleted, got %v", err)
	}
}

func TestCompactClosedDatabase(t *testing.T) {
	path := filepath.Join(t.TempDir(), "atom.db")

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	if err := db.Compact(); !errors.Is(err, ErrClosed) {
		t.Fatalf("expected ErrClosed, got %v", err)
	}
}

func TestWriteAfterCompaction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "atom.db")

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := db.Put("name", []byte("Valex")); err != nil {
		t.Fatal(err)
	}

	if err := db.Put("name", []byte("Valex Grand")); err != nil {
		t.Fatal(err)
	}

	if err := db.Delete("name"); err != nil {
		t.Fatal(err)
	}

	if err := db.Compact(); err != nil {
		t.Fatalf("compact: %v", err)
	}

	if err := db.Put("project", []byte("VALEX ATOM")); err != nil {
		t.Fatalf("write after compaction: %v", err)
	}

	if db.sequence != 4 {
		t.Fatalf("expected sequence 4, got %d", db.sequence)
	}

	if err := db.Close(); err != nil {
		t.Fatal(err)
	}

	db, err = Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer db.Close()

	value, err := db.Get("project")
	if err != nil {
		t.Fatal(err)
	}

	if string(value) != "VALEX ATOM" {
		t.Fatalf("unexpected value: %s", value)
	}

	if db.sequence != 4 {
		t.Fatalf("expected recovered sequence 4, got %d", db.sequence)
	}
}

func TestConcurrentOperationsAndCompaction(t *testing.T) {
	path := filepath.Join(t.TempDir(), "stress.atom")

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	for i := 0; i < 100; i++ {
		key := fmt.Sprintf("stable-%d", i)

		if err := db.Put(key, []byte("initial")); err != nil {
			t.Fatal(err)
		}
	}

	const (
		writers         = 4
		readers         = 4
		writesPerWorker = 100
	)

	start := make(chan struct{})
	errCh := make(chan error, writers+readers+1)

	var wg sync.WaitGroup

	for worker := 0; worker < writers; worker++ {
		wg.Add(1)

		go func(id int) {
			defer wg.Done()
			<-start

			for i := 0; i < writesPerWorker; i++ {
				key := fmt.Sprintf("worker-%d-key-%d", id, i)
				value := []byte(fmt.Sprintf("value-%d-%d", id, i))

				if err := db.Put(key, value); err != nil {
					errCh <- err
					return
				}
			}
		}(worker)
	}

	for worker := 0; worker < readers; worker++ {
		wg.Add(1)

		go func(id int) {
			defer wg.Done()
			<-start

			for i := 0; i < 200; i++ {
				key := fmt.Sprintf("stable-%d", (i+id)%100)

				if _, err := db.Get(key); err != nil {
					errCh <- err
					return
				}
			}
		}(worker)
	}

	wg.Add(1)

	go func() {
		defer wg.Done()
		<-start

		for i := 0; i < 10; i++ {
			if err := db.Compact(); err != nil {
				errCh <- err
				return
			}
		}
	}()

	close(start)
	wg.Wait()
	close(errCh)

	for err := range errCh {
		t.Errorf("concurrent operation failed: %v", err)
	}

	for worker := 0; worker < writers; worker++ {
		for i := 0; i < writesPerWorker; i++ {
			key := fmt.Sprintf("worker-%d-key-%d", worker, i)
			expected := fmt.Sprintf("value-%d-%d", worker, i)

			value, err := db.Get(key)
			if err != nil {
				t.Fatalf("missing key %s: %v", key, err)
			}

			if string(value) != expected {
				t.Fatalf("key %s: expected %s, got %s", key, expected, value)
			}
		}
	}
}
