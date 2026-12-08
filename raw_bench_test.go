package avif

import (
	"os"
	"path/filepath"
	"testing"
)

// BenchmarkDecodeRaw measures the decode without the YUV to RGB conversion, so
// the cost of the conversion is visible as the difference to BenchmarkDecode.
func BenchmarkDecodeRaw(b *testing.B) {
	pattern := os.Getenv("AVIF_BENCH_FILES")
	if pattern == "" {
		b.Skip("set AVIF_BENCH_FILES to colon separated .avif files")
	}
	for _, path := range filepath.SplitList(pattern) {
		if path == "" {
			continue
		}
		data, err := os.ReadFile(path)
		if err != nil {
			b.Fatal(err)
		}
		b.Run(filepath.Base(path), func(b *testing.B) {
			b.SetBytes(int64(len(data)))
			for i := 0; i < b.N; i++ {
				if _, err := DecodeRawBytes(data); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
