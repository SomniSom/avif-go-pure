package avif

import (
	"os"
	"path/filepath"
	"testing"
)

// BenchmarkDecode measures a full decode of every file named in
// AVIF_BENCH_FILES (colon separated), so a caller can point it at the images
// that matter to them without committing large fixtures to the repository.
func BenchmarkDecode(b *testing.B) {
	pattern := os.Getenv("AVIF_BENCH_FILES")
	if pattern == "" {
		b.Skip("set AVIF_BENCH_FILES to colon separated .avif files")
	}
	var files []string
	for _, p := range filepath.SplitList(pattern) {
		if p != "" {
			files = append(files, p)
		}
	}
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(filepath.Base(path), func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			for i := 0; i < b.N; i++ {
				if _, err := DecodeBytes(data); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
