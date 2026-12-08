package avif

import (
	"errors"
	"testing"

	"github.com/SomniSom/avif-go-pure/internal/av1"
)

func TestParseGridLayout(t *testing.T) {
	// 16 bit sizes: 1x1 grid of 100x50.
	b := []byte{0, 0, 0, 0, 0x00, 0x64, 0x00, 0x32}
	g, err := parseGridLayout(b)
	if err != nil {
		t.Fatal(err)
	}
	if g.rows != 1 || g.cols != 1 || g.width != 100 || g.height != 50 {
		t.Fatalf("layout = %+v", g)
	}

	// 32 bit sizes: 2 rows, 3 columns, 1000x700.
	b = []byte{0, 1, 1, 2, 0, 0, 0x03, 0xE8, 0, 0, 0x02, 0xBC}
	g, err = parseGridLayout(b)
	if err != nil {
		t.Fatal(err)
	}
	if g.rows != 2 || g.cols != 3 || g.width != 1000 || g.height != 700 {
		t.Fatalf("layout = %+v", g)
	}

	for _, bad := range [][]byte{nil, {0, 0, 0}, {0, 0, 0, 0, 0}} {
		if _, err := parseGridLayout(bad); !errors.Is(err, ErrBitstream) {
			t.Fatalf("parseGridLayout(%v) err = %v", bad, err)
		}
	}
}

// gridTile builds a uniform 4x4 8-bit 4:2:0 tile filled with v.
func gridTile(v uint16) *av1.Image {
	luma := make([]uint16, 16)
	chroma := make([]uint16, 4)
	for i := range luma {
		luma[i] = v
	}
	for i := range chroma {
		chroma[i] = 128
	}
	return &av1.Image{
		Width: 4, Height: 4, BitDepth: 8, SubX: 1, SubY: 1, NumPlanes: 3,
		Planes: []av1.Plane{
			{Pixels: luma, Stride: 4, Width: 4, Height: 4},
			{Pixels: chroma, Stride: 2, Width: 2, Height: 2},
			{Pixels: append([]uint16(nil), chroma...), Stride: 2, Width: 2, Height: 2},
		},
	}
}

func TestComposeGridOrdersAndCrops(t *testing.T) {
	tiles := []*av1.Image{gridTile(1), gridTile(2), gridTile(3), gridTile(4)}
	out, err := composeGrid(tiles, gridLayout{rows: 2, cols: 2, width: 8, height: 8})
	if err != nil {
		t.Fatal(err)
	}
	if out.Width != 8 || out.Height != 8 {
		t.Fatalf("size %dx%d", out.Width, out.Height)
	}
	y := out.Planes[0]
	// Raster order: 1 2 / 3 4.
	for _, tc := range []struct {
		x, y int
		want uint16
	}{
		{0, 0, 1}, {7, 0, 2}, {0, 7, 3}, {7, 7, 4},
	} {
		if got := y.Pixels[tc.y*y.Stride+tc.x]; got != tc.want {
			t.Fatalf("pixel %d,%d = %d, want %d", tc.x, tc.y, got, tc.want)
		}
	}
	if out.Planes[1].Width != 4 || out.Planes[1].Height != 4 {
		t.Fatalf("chroma %dx%d", out.Planes[1].Width, out.Planes[1].Height)
	}

	// A crop smaller than the tile mosaic keeps only the top left part.
	cropped, err := composeGrid(tiles, gridLayout{rows: 2, cols: 2, width: 5, height: 5})
	if err != nil {
		t.Fatal(err)
	}
	if cropped.Width != 5 || cropped.Height != 5 {
		t.Fatalf("cropped size %dx%d", cropped.Width, cropped.Height)
	}
}

func TestComposeGridRejectsMismatch(t *testing.T) {
	a := gridTile(1)
	b := gridTile(2)
	b.SubX = 0
	if _, err := composeGrid([]*av1.Image{a, b}, gridLayout{rows: 1, cols: 2, width: 8, height: 4}); !errors.Is(err, ErrBitstream) {
		t.Fatalf("err = %v, want ErrBitstream", err)
	}
}
