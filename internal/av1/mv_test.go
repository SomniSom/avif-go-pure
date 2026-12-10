package av1

import (
	"errors"
	"testing"
)

// planeWithCoords fills a plane so every sample encodes its own coordinates;
// a copy that lands in the wrong place then shows the wrong value.
func planeWithCoords(w, h int) *Plane {
	p := newTestPlane(w, h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			p.SetSample(x, y, int32(y*256+x))
		}
	}
	return p
}

func TestPlaneMvScalesBySubsampling(t *testing.T) {
	// Vectors are in 1/8 luma samples: -16 is two luma samples, -8 is one.
	cases := []struct {
		name       string
		mv         Mv
		subX, subY int
		row, col   int32
		ok         bool
	}{
		{"444 keeps luma samples", Mv{Row: -16, Col: -8}, 0, 0, -2, -1, true},
		{"420 halves both axes", Mv{Row: -32, Col: -16}, 1, 1, -2, -1, true},
		{"422 halves only horizontally", Mv{Row: -16, Col: -16}, 1, 0, -2, -1, true},
		{"440 halves only vertically", Mv{Row: -16, Col: -8}, 0, 1, -1, -1, true},
		// Chroma offsets truncate, as the spec's scaling does. The shift is
		// arithmetic, so a negative half sample rounds down to one whole
		// chroma sample to the left rather than to zero or to an error.
		{"420 truncates a half chroma sample", Mv{Row: -8, Col: 0}, 1, 1, -1, 0, true},
		{"422 truncates a half chroma column", Mv{Row: 0, Col: -8}, 1, 0, 0, -1, true},
		{"rejects a fractional luma vector", Mv{Row: -4, Col: 0}, 0, 0, 0, 0, false},
	}
	for _, c := range cases {
		row, col, ok := PlaneMv(c.mv, c.subX, c.subY)
		if ok != c.ok {
			t.Errorf("%s: ok=%v want %v", c.name, ok, c.ok)
			continue
		}
		if ok && (row != c.row || col != c.col) {
			t.Errorf("%s: got (%d,%d) want (%d,%d)", c.name, row, col, c.row, c.col)
		}
	}
}

func TestIntraBcCopyCopiesTheBlock(t *testing.T) {
	p := planeWithCoords(64, 64)
	// Copy the 8x8 block at (0,0) to (16,16): sixteen samples is 128 in 1/8.
	if err := IntraBcCopy(p, 0, 16, 16, 8, 8, Mv{Row: -16 * 8, Col: -16 * 8}, 0, 0, nil); err != nil {
		t.Fatalf("copy: %v", err)
	}
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			got := p.Sample(16+x, 16+y)
			want := int32(y*256 + x)
			if got != want {
				t.Fatalf("sample %d,%d = %d want %d", x, y, got, want)
			}
		}
	}
}

func TestIntraBcCopyRejectsFractionalVector(t *testing.T) {
	p := planeWithCoords(32, 32)
	err := IntraBcCopy(p, 0, 8, 8, 4, 4, Mv{Row: -4, Col: -8}, 0, 0, nil)
	if !errors.Is(err, ErrBitstream) {
		t.Fatalf("err=%v want ErrBitstream", err)
	}
}

func TestIntraBcCopyRejectsOutOfPlane(t *testing.T) {
	p := planeWithCoords(32, 32)
	// The source starts left of the plane.
	if err := IntraBcCopy(p, 0, 4, 4, 8, 8, Mv{Row: 0, Col: -8 * 8}, 0, 0, nil); !errors.Is(err, ErrBitstream) {
		t.Fatalf("left of plane: err=%v", err)
	}
	// The block itself runs past the right edge.
	if err := IntraBcCopy(p, 0, 28, 4, 8, 8, Mv{Row: 0, Col: -8 * 8}, 0, 0, nil); !errors.Is(err, ErrBitstream) {
		t.Fatalf("past the edge: err=%v", err)
	}
}

func TestIntraBcCopyRejectsOverlap(t *testing.T) {
	p := planeWithCoords(32, 32)
	// Source (8,8) and destination (12,12) overlap for an 8x8 block.
	err := IntraBcCopy(p, 0, 12, 12, 8, 8, Mv{Row: -4 * 8, Col: -4 * 8}, 0, 0, nil)
	if !errors.Is(err, ErrBitstream) {
		t.Fatalf("err=%v want ErrBitstream", err)
	}
	// Touching but not overlapping is fine.
	if err := IntraBcCopy(p, 0, 8, 8, 8, 8, Mv{Row: 0, Col: -8 * 8}, 0, 0, nil); err != nil {
		t.Fatalf("adjacent copy: %v", err)
	}
}

func TestIntraBcCopyRejectsUndecodedSource(t *testing.T) {
	p := planeWithCoords(32, 32)
	// Everything is undecoded except the source block.
	avail := func(plane, x, y int) bool { return x == 0 && y == 0 }
	err := IntraBcCopy(p, 0, 16, 16, 8, 8, Mv{Row: -16 * 8, Col: -16 * 8}, 0, 0, avail)
	if !errors.Is(err, ErrBitstream) {
		t.Fatalf("err=%v want ErrBitstream", err)
	}
	all := func(plane, x, y int) bool { return true }
	if err := IntraBcCopy(p, 0, 16, 16, 8, 8, Mv{Row: -16 * 8, Col: -16 * 8}, 0, 0, all); err != nil {
		t.Fatalf("available source: %v", err)
	}
}

func TestIntraBcCopyPlaneSubsampled(t *testing.T) {
	// A 420 chroma plane is half the luma size; a luma vector of -16 samples
	// becomes -8 chroma samples.
	p := planeWithCoords(32, 32)
	want := p.Sample(8, 8)
	if err := IntraBcCopy(p, 1, 16, 16, 4, 4, Mv{Row: -16 * 8, Col: -16 * 8}, 1, 1, nil); err != nil {
		t.Fatalf("420 copy: %v", err)
	}
	if got := p.Sample(16, 16); got != want {
		t.Fatalf("chroma copy read %d, want %d from (8,8)", got, want)
	}
}
