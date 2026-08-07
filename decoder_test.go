package avif

import (
	"bytes"
	"errors"
	"image"
	"os"
	"path/filepath"
	"testing"
)

// TestDecodeConfigRejectsBadContainer checks that a file that never reaches an
// item reports a container error.
func TestDecodeConfigRejectsBadContainer(t *testing.T) {
	file := []byte("\x00\x00\x00\x10ftypavif\x00\x00\x00\x00")

	if _, err := DecodeConfig(bytes.NewReader(file)); !errors.Is(err, ErrBitstream) {
		t.Fatalf("DecodeConfig returned %v, expected ErrBitstream", err)
	}
}

// TestRegisteredWithImageDecode checks the magic string registered in init:
// image.Decode has to recognise an AVIF file without the caller naming the
// format.
func TestRegisteredWithImageDecode(t *testing.T) {
	fixtures := loadFixtures(t)
	var f fixture
	for _, candidate := range fixtures {
		if !candidate.grid() {
			f = candidate
			break
		}
	}
	data := readFixture(t, f)

	img, format, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("image.Decode: %v", err)
	}
	if format != "avif" {
		t.Errorf("format = %q, want avif", format)
	}
	if img.Bounds().Dx() != f.width || img.Bounds().Dy() != f.height {
		t.Errorf("size = %v, want %dx%d", img.Bounds(), f.width, f.height)
	}

	config, format, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("image.DecodeConfig: %v", err)
	}
	if format != "avif" || config.Width != f.width {
		t.Errorf("DecodeConfig = %q %dx%d, want avif %dx%d",
			format, config.Width, config.Height, f.width, f.height)
	}
}

// TestDecodeRejectsGrid pins the promise that an unsupported but well formed
// file reports ErrUnsupported rather than panicking or returning a wrong image.
func TestDecodeRejectsGrid(t *testing.T) {
	found := false
	for _, f := range loadFixtures(t) {
		if !f.grid() {
			continue
		}
		found = true
		if _, err := DecodeBytes(readFixture(t, f)); !errors.Is(err, ErrUnsupported) {
			t.Errorf("%s: Decode returned %v, want ErrUnsupported", f.name, err)
		}
	}
	if !found {
		t.Skip("no grid fixture")
	}
}

// fixtureSeeds returns the small fixtures as fuzz seeds, or nothing on a clean
// checkout. Large ones are left out: the corpus is copied on every run.
func fixtureSeeds() [][]byte {
	names, err := filepath.Glob(filepath.Join("testdata", "avif", "size-*.avif"))
	if err != nil {
		return nil
	}
	var out [][]byte
	for _, name := range names {
		data, err := os.ReadFile(name)
		if err == nil && len(data) < 64<<10 {
			out = append(out, data)
		}
	}
	return out
}

// FuzzDecodeBytes drives arbitrary bytes through the whole decoder. Malformed
// input has to come back as an error, never as a panic.
func FuzzDecodeBytes(f *testing.F) {
	f.Add([]byte("\x00\x00\x00\x10ftypavif\x00\x00\x00\x00"))
	f.Add([]byte{})
	for _, fix := range fixtureSeeds() {
		f.Add(fix)
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) > 1<<20 {
			t.Skip()
		}
		img, err := DecodeBytes(data)
		if err != nil {
			return
		}
		if img == nil {
			t.Fatal("nil image with nil error")
		}
		b := img.Bounds()
		if b.Dx() < 0 || b.Dy() < 0 {
			t.Fatalf("negative bounds %v", b)
		}
		_, _ = DecodeConfigBytes(data)
	})
}
