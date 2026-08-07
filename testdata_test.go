package avif

import (
	"bufio"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// fixture is one line of testdata/refs.txt: an AVIF file paired with the
// dimensions and pixel hash that libavif's own decoder produces for it.
type fixture struct {
	name   string
	width  int
	height int
	hash   string
}

func (f fixture) path() string { return filepath.Join("testdata", "avif", f.name) }

// encoder reports which encoder wrote the fixture. The three disagree about box
// ordering and which optional properties they write, so a failure confined to
// one of them points at the container parser rather than the bitstream.
func (f fixture) encoder() string {
	switch {
	case strings.Contains(f.name, "-libheif-"):
		return "libheif"
	case strings.Contains(f.name, "-svtav1-"):
		return "svtav1"
	default:
		return "avifenc"
	}
}

func loadFixtures(t *testing.T) []fixture {
	t.Helper()

	file, err := os.Open(filepath.Join("testdata", "refs.txt"))
	if errors.Is(err, os.ErrNotExist) {
		// The fixtures are gitignored, since they and their reference decodes
		// run to tens of megabytes.
		t.Skip("no fixtures; run scripts/gen-testdata.sh")
	}
	if err != nil {
		t.Fatalf("open reference manifest: %v", err)
	}
	defer file.Close()

	var fixtures []fixture
	scanner := bufio.NewScanner(file)
	for line := 1; scanner.Scan(); line++ {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 0 {
			continue
		}
		if len(fields) != 3 {
			t.Fatalf("refs.txt:%d: want 3 fields, got %d", line, len(fields))
		}
		width, height, err := parseSize(fields[1])
		if err != nil {
			t.Fatalf("refs.txt:%d: %v", line, err)
		}
		fixtures = append(fixtures, fixture{fields[0], width, height, fields[2]})
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read reference manifest: %v", err)
	}
	if len(fixtures) == 0 {
		t.Fatal("reference manifest is empty; run scripts/gen-testdata.sh")
	}
	return fixtures
}

func parseSize(s string) (width, height int, err error) {
	w, h, ok := strings.Cut(s, "x")
	if !ok {
		return 0, 0, fmt.Errorf("malformed size %q", s)
	}
	if width, err = strconv.Atoi(w); err != nil {
		return 0, 0, fmt.Errorf("malformed size %q", s)
	}
	if height, err = strconv.Atoi(h); err != nil {
		return 0, 0, fmt.Errorf("malformed size %q", s)
	}
	return width, height, nil
}

// hashPixels reduces img to the same bytes gen-testdata.sh hashed: 8 bit RGBA
// in row order, starting at the image's own origin.
func hashPixels(img image.Image) string {
	bounds := img.Bounds()
	rgba := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(rgba, rgba.Bounds(), img, bounds.Min, draw.Src)

	sum := sha256.New()
	// Stride can exceed the row width, so the padding has to be skipped.
	rowLen := rgba.Rect.Dx() * 4
	for y := 0; y < rgba.Rect.Dy(); y++ {
		sum.Write(rgba.Pix[y*rgba.Stride : y*rgba.Stride+rowLen])
	}
	return hex.EncodeToString(sum.Sum(nil))
}
