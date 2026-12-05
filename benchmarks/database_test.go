package benchmarks

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/Valex-Grand/atom/internal/database"
)

func BenchmarkPut(b *testing.B) {
	path := filepath.Join(b.TempDir(), "put.atom")

	db, err := database.Open(path)
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()

	value := []byte("VALEX ATOM benchmark value")

	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		key := fmt.Sprintf("key-%d", i)

		if err := db.Put(key, value); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkGet(b *testing.B) {
	path := filepath.Join(b.TempDir(), "get.atom")

	db, err := database.Open(path)
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()

	value := []byte("VALEX ATOM benchmark value")

	if err := db.Put("benchmark-key", value); err != nil {
		b.Fatal(err)
	}

	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		if _, err := db.Get("benchmark-key"); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkParallelGet(b *testing.B) {
	path := filepath.Join(b.TempDir(), "parallel.atom")

	db, err := database.Open(path)
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()

	if err := db.Put("benchmark-key", []byte("VALEX ATOM parallel benchmark")); err != nil {
		b.Fatal(err)
	}

	b.ResetTimer()

	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			if _, err := db.Get("benchmark-key"); err != nil {
				b.Error(err)
				return
			}
		}
	})
}

func BenchmarkCompaction(b *testing.B) {
	var totalBefore int64
	var totalAfter int64

	b.ResetTimer()

	for i := 0; i < b.N; i++ {
		b.StopTimer()

		path := filepath.Join(b.TempDir(), fmt.Sprintf("compact-%d.atom", i))

		db, err := database.Open(path)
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


func benchmarkLargeDataset(b *testing.B, totalRecords, uniqueKeys int) {
	var totalBefore int64
	var totalAfter int64

	b.ResetTimer()

	for iteration := 0; iteration < b.N; iteration++ {
		b.StopTimer()

		path := filepath.Join(
			b.TempDir(),
			fmt.Sprintf("large-%d.atom", iteration),
		)

		db, err := database.Open(path)
		if err != nil {
			b.Fatal(err)
		}

		versions := totalRecords / uniqueKeys

		for key := 0; key < uniqueKeys; key++ {
			for version := 0; version < versions; version++ {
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

func BenchmarkLargeDataset100K(b *testing.B) {
	benchmarkLargeDataset(b, 100_000, 10_000)
}

func BenchmarkLargeDataset1M(b *testing.B) {
	benchmarkLargeDataset(b, 1_000_000, 100_000)
}
