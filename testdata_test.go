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
// properties and pixel hash that libavif's own decoder reports for it. The
// line format is
//
//	name WxH depth yuv alpha hash
//
// where depth is 8, 10 or 12, yuv is 400, 420, 422 or 444, and alpha is one of
// opaque, straight or premul.
type fixture struct {
	name   string
	width  int
	height int
	depth  int
	yuv    string
	alpha  string
	hash   string
}

const fixtureFields = 6

func (f fixture) path() string { return filepath.Join("testdata", "avif", f.name) }

func (f fixture) mono() bool { return f.yuv == "400" }

func (f fixture) hasAlpha() bool { return f.alpha != "opaque" }

// grid reports whether the fixture is a grid image, whose pixels live in
// several coded items stitched by a dimg reference rather than in one AV1
// frame. Refusing to decode one is allowed, so the tests treat ErrUnsupported
// on a grid as a skip.
func (f fixture) grid() bool { return strings.HasPrefix(f.name, "grid-") }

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
		if len(fields) != fixtureFields {
			t.Fatalf("refs.txt:%d: want %d fields, got %d", line, fixtureFields, len(fields))
		}
		f, err := parseFixture(fields)
		if err != nil {
			t.Fatalf("refs.txt:%d: %v", line, err)
		}
		fixtures = append(fixtures, f)
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read reference manifest: %v", err)
	}
	if len(fixtures) == 0 {
		t.Fatal("reference manifest is empty; run scripts/gen-testdata.sh")
	}
	return fixtures
}

func parseFixture(fields []string) (fixture, error) {
	f := fixture{name: fields[0], yuv: fields[3], alpha: fields[4], hash: fields[5]}

	var err error
	if f.width, f.height, err = parseSize(fields[1]); err != nil {
		return fixture{}, err
	}
	if f.depth, err = strconv.Atoi(fields[2]); err != nil {
		return fixture{}, fmt.Errorf("malformed depth %q", fields[2])
	}
	switch f.depth {
	case 8, 10, 12:
	default:
		return fixture{}, fmt.Errorf("unexpected depth %d", f.depth)
	}
	switch f.yuv {
	case "400", "420", "422", "444":
	default:
		return fixture{}, fmt.Errorf("unexpected subsampling %q", f.yuv)
	}
	switch f.alpha {
	case "opaque", "straight", "premul":
	default:
		return fixture{}, fmt.Errorf("unexpected alpha %q", f.alpha)
	}
	return f, nil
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

// hashPixels reduces img to the same bytes gen-testdata.sh hashed.
//
// Both sides use unassociated (straight) alpha and no row padding, so the
// buffer is image.NRGBA's Pix at 8 bits and image.NRGBA64's at 10 and 12, the
// latter being big endian samples widened from depth to 16 bits. Widening is
// exact in both tools, while narrowing to 8 bits is not: libavif rounds and Go
// truncates, so high depth fixtures are never compared at 8 bits.
func hashPixels(img image.Image, depth int) string {
	bounds := img.Bounds()
	rect := image.Rect(0, 0, bounds.Dx(), bounds.Dy())

	var pix []uint8
	var stride int
	if depth > 8 {
		dst := image.NewNRGBA64(rect)
		draw.Draw(dst, rect, img, bounds.Min, draw.Src)
		pix, stride = dst.Pix, dst.Stride
	} else {
		dst := image.NewNRGBA(rect)
		draw.Draw(dst, rect, img, bounds.Min, draw.Src)
		pix, stride = dst.Pix, dst.Stride
	}

	sum := sha256.New()
	rowLen := rect.Dx() * 4
	if depth > 8 {
		rowLen *= 2
	}
	for y := 0; y < rect.Dy(); y++ {
		sum.Write(pix[y*stride : y*stride+rowLen])
	}
	return hex.EncodeToString(sum.Sum(nil))
}
