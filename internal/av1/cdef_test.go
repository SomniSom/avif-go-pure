package av1

import (
	"math/rand"
	"testing"
)

type cdefFixture struct {
	src      []Plane
	dst      []Plane
	mi       *CdefMi
	params   *CdefParams
	bitDepth int
	subX     int
	subY     int
}

func newCdefFixture(miRows, miCols, bitDepth, subX, subY, numPlanes int) *cdefFixture {
	w := miCols * MI_SIZE
	h := miRows * MI_SIZE
	src := []Plane{newFilterPlane(w, h, 0)}
	dst := []Plane{newFilterPlane(w, h, 0)}
	for p := 1; p < numPlanes; p++ {
		src = append(src, newFilterPlane(w>>subX, h>>subY, 0))
		dst = append(dst, newFilterPlane(w>>subX, h>>subY, 0))
	}
	cdefCols := (miCols + 15) / 16
	cdefRows := (miRows + 15) / 16
	idx := make([]int8, cdefRows*cdefCols)
	mi := &CdefMi{
		MiRows:     miRows,
		MiCols:     miCols,
		MiStride:   miCols,
		Skips:      make([]bool, miRows*miCols),
		CdefIdx:    idx,
		CdefStride: cdefCols,
	}
	return &cdefFixture{
		src:      src,
		dst:      dst,
		mi:       mi,
		params:   &CdefParams{Bits: 3, Damping: 3},
		bitDepth: bitDepth,
		subX:     subX,
		subY:     subY,
	}
}

func (f *cdefFixture) run() {
	CdefFrame(f.dst, f.src, f.bitDepth, f.subX, f.subY, f.mi, f.params)
}

func (f *cdefFixture) filter() *cdefFilter {
	return &cdefFilter{
		dst:       f.dst,
		src:       f.src,
		numPlanes: len(f.src),
		bitDepth:  f.bitDepth,
		subX:      f.subX,
		subY:      f.subY,
		mi:        f.mi,
		params:    f.params,
	}
}

// 7.15.3: both strengths zero makes constrain return 0 for every tap, so CDEF
// must reproduce the input exactly.
func TestCdefZeroStrengthIsCopy(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	for _, bitDepth := range []int{8, 10, 12} {
		for iter := 0; iter < 8; iter++ {
			f := newCdefFixture(20, 24, bitDepth, iter&1, (iter>>1)&1, 3)
			for i := range f.src {
				randomizeFilterPlane(rng, &f.src[i], bitDepth)
				randomizeFilterPlane(rng, &f.dst[i], bitDepth)
			}
			for i := range f.mi.Skips {
				f.mi.Skips[i] = rng.Intn(2) == 0
			}
			for i := range f.mi.CdefIdx {
				f.mi.CdefIdx[i] = int8(rng.Intn(8))
			}
			f.params.Damping = 3 + rng.Intn(4)
			f.run()
			for pi := range f.src {
				for i := range f.src[pi].Pixels {
					if f.dst[pi].Pixels[i] != f.src[pi].Pixels[i] {
						t.Fatalf("bd=%d iter=%d plane=%d idx=%d: %d != %d",
							bitDepth, iter, pi, i, f.dst[pi].Pixels[i], f.src[pi].Pixels[i])
					}
				}
			}
		}
	}
}

// A cdef_idx of -1 means the block is copied through unfiltered (7.15.1).
func TestCdefIdxMinusOneCopies(t *testing.T) {
	rng := rand.New(rand.NewSource(5))
	f := newCdefFixture(16, 16, 8, 1, 1, 3)
	for i := range f.src {
		randomizeFilterPlane(rng, &f.src[i], 8)
	}
	for i := range f.mi.CdefIdx {
		f.mi.CdefIdx[i] = -1
	}
	f.params.YPri[0] = 15
	f.params.YSec[0] = 4
	f.params.UVPri[0] = 15
	f.params.UVSec[0] = 4
	f.run()
	for pi := range f.src {
		for i := range f.src[pi].Pixels {
			if f.dst[pi].Pixels[i] != f.src[pi].Pixels[i] {
				t.Fatalf("plane=%d idx=%d: %d != %d", pi, i, f.dst[pi].Pixels[i], f.src[pi].Pixels[i])
			}
		}
	}
}

// An all-skip 8x8 block is copied without filtering (7.15.1).
func TestCdefAllSkipIsCopy(t *testing.T) {
	rng := rand.New(rand.NewSource(17))
	f := newCdefFixture(16, 16, 8, 0, 0, 1)
	randomizeFilterPlane(rng, &f.src[0], 8)
	for i := range f.mi.Skips {
		f.mi.Skips[i] = true
	}
	f.params.YPri[0] = 15
	f.params.YSec[0] = 4
	f.run()
	for i := range f.src[0].Pixels {
		if f.dst[0].Pixels[i] != f.src[0].Pixels[i] {
			t.Fatalf("idx=%d: %d != %d", i, f.dst[0].Pixels[i], f.src[0].Pixels[i])
		}
	}
}

func TestCdefOutputInRange(t *testing.T) {
	rng := rand.New(rand.NewSource(23))
	for _, bitDepth := range []int{8, 10, 12} {
		maxVal := uint16(1<<bitDepth - 1)
		for iter := 0; iter < 12; iter++ {
			f := newCdefFixture(18, 22, bitDepth, iter&1, (iter>>1)&1, 3)
			for i := range f.src {
				randomizeFilterPlane(rng, &f.src[i], bitDepth)
			}
			for i := range f.mi.Skips {
				f.mi.Skips[i] = rng.Intn(4) == 0
			}
			for i := range f.mi.CdefIdx {
				f.mi.CdefIdx[i] = int8(rng.Intn(8))
			}
			for i := 0; i < 8; i++ {
				f.params.YPri[i] = uint8(rng.Intn(16))
				f.params.YSec[i] = []uint8{0, 1, 2, 4}[rng.Intn(4)]
				f.params.UVPri[i] = uint8(rng.Intn(16))
				f.params.UVSec[i] = []uint8{0, 1, 2, 4}[rng.Intn(4)]
			}
			f.params.Damping = 3 + rng.Intn(4)
			f.run()
			for pi := range f.dst {
				for i, v := range f.dst[pi].Pixels {
					if v > maxVal {
						t.Fatalf("bd=%d plane=%d idx=%d: %d exceeds %d", bitDepth, pi, i, v, maxVal)
					}
				}
			}
		}
	}
}

// setLuma8x8 fills the top left 8x8 luma block from a function of (i, j).
func setLuma8x8(f *cdefFixture, fn func(i, j int) int) {
	for i := 0; i < 8; i++ {
		for j := 0; j < 8; j++ {
			f.src[0].Pixels[i*f.src[0].Stride+j] = uint16(filtClip3(0, 255, fn(i, j)))
		}
	}
}

// 7.15.2 picks the direction whose taps run along the lines of constant value.
// Cdef_Directions[2] steps along a row, [6] along a column, [4] along the main
// diagonal and [0] along the anti-diagonal.
func TestCdefDirectionSearch(t *testing.T) {
	cases := []struct {
		name string
		fn   func(i, j int) int
		want int
	}{
		{"horizontal lines", func(i, j int) int { return 16 * i }, 2},
		{"vertical lines", func(i, j int) int { return 16 * j }, 6},
		{"main diagonal", func(i, j int) int { return 128 + 16*(i-j) }, 4},
		{"anti diagonal", func(i, j int) int { return 128 + 16*(i+j-7) }, 0},
	}
	for _, c := range cases {
		f := newCdefFixture(8, 8, 8, 0, 0, 1)
		setLuma8x8(f, c.fn)
		dir, variance := f.filter().cdefDirection(0, 0)
		if dir != c.want {
			t.Errorf("%s: dir = %d, want %d", c.name, dir, c.want)
		}
		if variance <= 0 {
			t.Errorf("%s: variance = %d, want > 0", c.name, variance)
		}
	}
}

// A clean diagonal step edge must be read as the main diagonal direction.
func TestCdefDirectionCleanDiagonalEdge(t *testing.T) {
	f := newCdefFixture(8, 8, 8, 0, 0, 1)
	setLuma8x8(f, func(i, j int) int {
		if i >= j {
			return 255
		}
		return 0
	})
	dir, _ := f.filter().cdefDirection(0, 0)
	if dir != 4 {
		t.Fatalf("dir = %d, want 4", dir)
	}
}

// A flat block has zero cost in every direction, so 7.15.2 falls back to
// direction 0 with zero variance.
func TestCdefDirectionFlatBlock(t *testing.T) {
	f := newCdefFixture(8, 8, 8, 0, 0, 1)
	setLuma8x8(f, func(i, j int) int { return 128 })
	dir, variance := f.filter().cdefDirection(0, 0)
	if dir != 0 || variance != 0 {
		t.Fatalf("dir = %d, variance = %d, want 0 and 0", dir, variance)
	}
}

// Hand worked example of constrain (7.15.3).
func TestCdefConstrain(t *testing.T) {
	cases := []struct {
		diff, threshold, damping, want int
	}{
		{5, 0, 3, 0},
		// dampingAdj = 3 - FloorLog2(4) = 1, 4 - (5>>1) = 2, clipped to [0,5].
		{5, 4, 3, 2},
		{-5, 4, 3, -2},
		// 4 - (20>>1) is negative, so the result clips to 0.
		{20, 4, 3, 0},
		// Abs(diff) caps the result: 8 - (1>>1) = 8, clipped to [0,1].
		{1, 8, 3, 1},
	}
	for _, c := range cases {
		if got := cdefConstrain(c.diff, c.threshold, c.damping); got != c.want {
			t.Errorf("cdefConstrain(%d,%d,%d) = %d, want %d",
				c.diff, c.threshold, c.damping, got, c.want)
		}
	}
}

// 7.15.3 clips the output to the range of the taps that were available, so a
// filtered sample can never leave the neighbourhood's own min and max.
func TestCdefOutputWithinTapRange(t *testing.T) {
	rng := rand.New(rand.NewSource(29))
	f := newCdefFixture(16, 16, 8, 0, 0, 1)
	randomizeFilterPlane(rng, &f.src[0], 8)
	f.params.YPri[0] = 15
	f.params.YSec[0] = 4
	f.run()
	for y := 0; y < f.src[0].Height; y++ {
		for x := 0; x < f.src[0].Width; x++ {
			lo, hi := 1<<16, -1
			for dy := -2; dy <= 2; dy++ {
				for dx := -2; dx <= 2; dx++ {
					yy, xx := y+dy, x+dx
					if yy < 0 || yy >= f.src[0].Height || xx < 0 || xx >= f.src[0].Width {
						continue
					}
					v := f.src[0].filtAt(xx, yy)
					lo = min(lo, v)
					hi = max(hi, v)
				}
			}
			got := f.dst[0].filtAt(x, y)
			if got < lo || got > hi {
				t.Fatalf("(%d,%d): %d outside [%d,%d]", x, y, got, lo, hi)
			}
		}
	}
}

// CDEF must read the unfiltered reconstruction throughout, so running it twice
// from the same source gives the same output regardless of what dst held.
func TestCdefDoesNotFilterInPlace(t *testing.T) {
	rng := rand.New(rand.NewSource(31))
	f := newCdefFixture(16, 16, 8, 1, 1, 3)
	for i := range f.src {
		randomizeFilterPlane(rng, &f.src[i], 8)
	}
	for i := range f.mi.CdefIdx {
		f.mi.CdefIdx[i] = 0
	}
	f.params.YPri[0] = 15
	f.params.YSec[0] = 4
	f.params.UVPri[0] = 15
	f.params.UVSec[0] = 4
	f.run()
	first := cloneFilterPlanes(f.dst)
	for i := range f.dst {
		randomizeFilterPlane(rng, &f.dst[i], 8)
	}
	f.run()
	for pi := range f.dst {
		for i := range f.dst[pi].Pixels {
			if f.dst[pi].Pixels[i] != first[pi].Pixels[i] {
				t.Fatalf("plane=%d idx=%d: %d != %d", pi, i, f.dst[pi].Pixels[i], first[pi].Pixels[i])
			}
		}
	}
}

func FuzzCdef(f *testing.F) {
	f.Add([]byte{1, 2, 3, 4, 5, 6, 7, 8})
	f.Add(make([]byte, 96))
	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) < 8 {
			return
		}
		next := 0
		b := func() int {
			v := int(data[next%len(data)])
			next++
			return v
		}
		bitDepth := []int{8, 10, 12}[b()%3]
		miRows := 1 + b()%17
		miCols := 1 + b()%17
		subX := b() % 2
		subY := b() % 2
		numPlanes := 1 + b()%3
		fx := newCdefFixture(miRows, miCols, bitDepth, subX, subY, numPlanes)
		for pi := range fx.src {
			for i := range fx.src[pi].Pixels {
				fx.src[pi].Pixels[i] = uint16(b()<<4|b()%16) & uint16((1<<bitDepth)-1)
			}
		}
		for i := range fx.mi.Skips {
			fx.mi.Skips[i] = b()%2 == 0
		}
		for i := range fx.mi.CdefIdx {
			fx.mi.CdefIdx[i] = int8(b()%9) - 1
		}
		fx.params.Bits = b() % 4
		for i := 0; i < 8; i++ {
			fx.params.YPri[i] = uint8(b() % 16)
			fx.params.YSec[i] = uint8(b() % 5)
			fx.params.UVPri[i] = uint8(b() % 16)
			fx.params.UVSec[i] = uint8(b() % 5)
		}
		fx.params.Damping = 3 + b()%4

		fx.run()

		maxVal := uint16(1<<bitDepth - 1)
		for pi := range fx.dst {
			for i, v := range fx.dst[pi].Pixels {
				if v > maxVal {
					t.Fatalf("plane=%d idx=%d: %d exceeds %d", pi, i, v, maxVal)
				}
			}
		}
	})
}
