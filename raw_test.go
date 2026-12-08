package avif

import "testing"

// ToImage must produce exactly what Decode produces for the same bytes: the
// raw path is only a way to skip the conversion, never a different picture.
func TestRawToImageMatchesDecode(t *testing.T) {
	for _, path := range []string{"/tmp/gigatool/avifprobe/work/lena420.avif"} {
		raw, err := DecodeRawBytes(mustRead(t, path))
		if err != nil {
			t.Fatal(err)
		}
		if len(raw.Planes) < 1 || raw.Width == 0 {
			t.Fatalf("%s: empty raw image", path)
		}
		again := raw.ToImage()
		direct, err := DecodeBytes(mustRead(t, path))
		if err != nil {
			t.Fatal(err)
		}
		if !again.Bounds().Eq(direct.Bounds()) {
			t.Fatalf("bounds %v != %v", again.Bounds(), direct.Bounds())
		}
		b := direct.Bounds()
		for y := b.Min.Y; y < b.Max.Y; y += 7 {
			for x := b.Min.X; x < b.Max.X; x += 5 {
				if again.At(x, y) != direct.At(x, y) {
					t.Fatalf("%s: pixel %d,%d differs", path, x, y)
				}
			}
		}
	}
}
