
package database

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Valex-Grand/atom/internal/storage"
)

func TestPutAndGet(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.atom")

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := db.Put("username", []byte("Valex")); err != nil {
		t.Fatal(err)
	}

	value, err := db.Get("username")
	if err != nil {
		t.Fatal(err)
	}

	if string(value) != "Valex" {
		t.Fatalf("expected Valex, got %s", value)
	}
}

func TestDelete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.atom")

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	if err := db.Put("username", []byte("Valex")); err != nil {
		t.Fatal(err)
	}

	if err := db.Delete("username"); err != nil {
		t.Fatal(err)
	}

	_, err = db.Get("username")
	if !errors.Is(err, ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestPersistence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "test.atom")

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}

	if err := db.Put("project", []byte("VALEX ATOM")); err != nil {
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

	value, err := db.Get("project")
	if err != nil {
		t.Fatal(err)
	}

	if string(value) != "VALEX ATOM" {
		t.Fatalf("expected VALEX ATOM, got %s", value)
	}
}

func TestConcurrentWrites(t *testing.T) {
	path := filepath.Join(t.TempDir(), "concurrent.atom")

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()

	const workers = 20

	done := make(chan error, workers)

	for i := 0; i < workers; i++ {
		go func(id int) {
			key := fmt.Sprintf("key-%d", id)
			value := []byte(fmt.Sprintf("value-%d", id))
			done <- db.Put(key, value)
		}(i)
	}

	for i := 0; i < workers; i++ {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}

	for i := 0; i < workers; i++ {
		key := fmt.Sprintf("key-%d", i)

		value, err := db.Get(key)
		if err != nil {
			t.Fatalf("key %s: %v", key, err)
		}

		expected := fmt.Sprintf("value-%d", i)
		if string(value) != expected {
			t.Fatalf("expected %s, got %s", expected, value)
		}
	}
}

func TestRecoveryAndContinueWriting(t *testing.T) {
	path := filepath.Join(t.TempDir(), "recovery.atom")

	file, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}

	err = file.Append(storage.Record{
		Sequence:  1,
		Operation: storage.OpPut,
		Key:       []byte("username"),
		Value:     []byte("Valex"),
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	raw, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0600)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := raw.Write([]byte{1, 2, 3, 4, 5}); err != nil {
		raw.Close()
		t.Fatal(err)
	}

	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}

	value, err := db.Get("username")
	if err != nil {
		t.Fatal(err)
	}

	if string(value) != "Valex" {
		t.Fatalf("expected Valex, got %s", value)
	}

	if err := db.Put("engine", []byte("ATOM")); err != nil {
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

	value, err = db.Get("engine")
	if err != nil {
		t.Fatal(err)
	}

	if string(value) != "ATOM" {
		t.Fatalf("expected ATOM, got %s", value)
	}
}

func TestInvalidSequence(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sequence.atom")

	file, err := storage.Open(path)
	if err != nil {
		t.Fatal(err)
	}

	records := []storage.Record{
		{
			Sequence:  2,
			Operation: storage.OpPut,
			Key:       []byte("first"),
			Value:     []byte("one"),
		},
		{
			Sequence:  1,
			Operation: storage.OpPut,
			Key:       []byte("second"),
			Value:     []byte("two"),
		},
	}

	for _, record := range records {
		if err := file.Append(record); err != nil {
			t.Fatal(err)
		}
	}

	if err := file.Close(); err != nil {
		t.Fatal(err)
	}

	db, err := Open(path)
	if db != nil {
		db.Close()
		t.Fatal("expected database to reject invalid sequence")
	}

	if !errors.Is(err, ErrInvalidSequence) {
		t.Fatalf("expected ErrInvalidSequence, got %v", err)
	}
}

func BenchmarkCompaction(b *testing.B) {
	var totalBefore int64
	var totalAfter int64

	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		b.StopTimer()

		path := filepath.Join(b.TempDir(), fmt.Sprintf("atom-%d.db", i))

		db, err := Open(path)
		if err != nil {
			b.Fatal(err)
		}

		for key := 0; key < 100; key++ {
			for version := 0; version < 10; version++ {
				value := []byte(fmt.Sprintf("value-version-%d", version))

				if err := db.Put(fmt.Sprintf("key-%d", key), value); err != nil {
					db.Close()
					b.Fatal(err)
				}
			}
		}

		info, err := os.Stat(path)
		if err != nil {
			db.Close()
			b.Fatal(err)
		}

		before := info.Size()

		b.StartTimer()

		if err := db.Compact(); err != nil {
			b.StopTimer()
			db.Close()
			b.Fatal(err)
		}

		b.StopTimer()

		info, err = os.Stat(path)
		if err != nil {
			db.Close()
			b.Fatal(err)
		}

		totalBefore += before
		totalAfter += info.Size()

		if err := db.Close(); err != nil {
			b.Fatal(err)
		}
	}

	if b.N > 0 {
		b.ReportMetric(float64(totalBefore)/float64(b.N), "bytes-before/op")
		b.ReportMetric(float64(totalAfter)/float64(b.N), "bytes-after/op")
	}
}
