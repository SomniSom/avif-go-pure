package av1

import (
	"math/rand"
	"testing"
)

func newTestPlane(w, h int) *Plane {
	return &Plane{Pixels: make([]uint16, w*h), Stride: w, Width: w, Height: h}
}

func (p *Plane) fill(v uint16) {
	for i := range p.Pixels {
		p.Pixels[i] = v
	}
}

// readBlock returns the h x w samples at (x, y) as a flat slice.
func readBlock(p *Plane, x, y, w, h int) []int32 {
	out := make([]int32, w*h)
	for i := 0; i < h; i++ {
		for j := 0; j < w; j++ {
			out[i*w+j] = p.Sample(x+j, y+i)
		}
	}
	return out
}

func flatten(rows [][]int32) []int32 {
	var out []int32
	for _, r := range rows {
		out = append(out, r...)
	}
	return out
}

func equalBlock(t *testing.T, got, want []int32, w int, msg string) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("%s: got %d samples, want %d", msg, len(got), len(want))
	}
	for i := range got {
		if got[i] != want[i] {
			t.Errorf("%s: sample [%d][%d] = %d, want %d", msg, i/w, i%w, got[i], want[i])
		}
	}
}

// setupHandVectors writes a 4x4 test block's neighbourhood into a plane.
// AboveRow comes out as 50,60,70,80,90,100,110,120, LeftCol as
// 10,20,30,40,45,46,47,48 and the corner as 55.
func setupHandVectors() (*Plane, int, int) {
	p := newTestPlane(64, 64)
	const x, y = 4, 4
	above := []uint16{50, 60, 70, 80, 90, 100, 110, 120}
	left := []uint16{10, 20, 30, 40, 45, 46, 47, 48}
	for i, v := range above {
		p.SetSample(x+i, y-1, int32(v))
	}
	for i, v := range left {
		p.SetSample(x-1, y+i, int32(v))
	}
	p.SetSample(x-1, y-1, 55)
	return p, x, y
}

func handVectorParams(mode PredictionMode, haveLeft, haveAbove bool) *IntraParams {
	return &IntraParams{
		Plane:          0,
		X:              4,
		Y:              4,
		Log2W:          2,
		Log2H:          2,
		HaveLeft:       haveLeft,
		HaveAbove:      haveAbove,
		HaveAboveRight: true,
		HaveBelowLeft:  true,
		Mode:           mode,
		MaxX:           63,
		MaxY:           63,
		BitDepth:       8,
	}
}

// 7.11.2.5, all four availability cases.
func TestDCHandVectors(t *testing.T) {
	cases := []struct {
		name                string
		haveLeft, haveAbove bool
		want                int32
	}{
		// (10+20+30+40) + (50+60+70+80) = 360, +4, /8.
		{"both", true, true, 45},
		// (100 + 2) >> 2.
		{"leftOnly", true, false, 25},
		// (260 + 2) >> 2.
		{"aboveOnly", false, true, 65},
		{"neither", false, false, 128},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p, x, y := setupHandVectors()
			s := &IntraScratch{}
			PredictIntra(p, handVectorParams(DC_PRED, tc.haveLeft, tc.haveAbove), s)
			got := readBlock(p, x, y, 4, 4)
			for i, v := range got {
				if v != tc.want {
					t.Fatalf("sample %d = %d, want %d", i, v, tc.want)
				}
			}
		})
	}
}

func TestVAndHHandVectors(t *testing.T) {
	p, x, y := setupHandVectors()
	s := &IntraScratch{}
	pr := handVectorParams(V_PRED, true, true)
	pr.EnableIntraEdgeFilter = true
	PredictIntra(p, pr, s)
	want := flatten([][]int32{
		{50, 60, 70, 80},
		{50, 60, 70, 80},
		{50, 60, 70, 80},
		{50, 60, 70, 80},
	})
	equalBlock(t, readBlock(p, x, y, 4, 4), want, 4, "V_PRED")

	p, x, y = setupHandVectors()
	pr = handVectorParams(H_PRED, true, true)
	pr.EnableIntraEdgeFilter = true
	PredictIntra(p, pr, s)
	want = flatten([][]int32{
		{10, 10, 10, 10},
		{20, 20, 20, 20},
		{30, 30, 30, 30},
		{40, 40, 40, 40},
	})
	equalBlock(t, readBlock(p, x, y, 4, 4), want, 4, "H_PRED")
}

// 7.11.2.2.
func TestPaethHandVector(t *testing.T) {
	p, x, y := setupHandVectors()
	PredictIntra(p, handVectorParams(PAETH_PRED, true, true), &IntraScratch{})
	want := flatten([][]int32{
		{10, 10, 10, 55},
		{20, 20, 20, 55},
		{30, 30, 55, 55},
		{40, 40, 55, 55},
	})
	equalBlock(t, readBlock(p, x, y, 4, 4), want, 4, "PAETH_PRED")
}

// 7.11.2.6.
func TestSmoothHandVector(t *testing.T) {
	p, x, y := setupHandVectors()
	PredictIntra(p, handVectorParams(SMOOTH_PRED, true, true), &IntraScratch{})
	want := flatten([][]int32{
		{30, 50, 63, 71},
		{33, 48, 59, 64},
		{37, 49, 57, 60},
		{41, 51, 57, 60},
	})
	equalBlock(t, readBlock(p, x, y, 4, 4), want, 4, "SMOOTH_PRED")
}

// 7.11.2.4, pAngle below 90. D45 with dx = Dr_Intra_Derivative[45] = 64 makes
// every base land exactly on a sample, so pred[i][j] = AboveRow[i+j+1].
func TestDirectionalBelow90HandVector(t *testing.T) {
	p, x, y := setupHandVectors()
	pr := handVectorParams(D45_PRED, true, true)
	pr.EnableIntraEdgeFilter = false
	PredictIntra(p, pr, &IntraScratch{})
	want := flatten([][]int32{
		{60, 70, 80, 90},
		{70, 80, 90, 100},
		{80, 90, 100, 110},
		{90, 100, 110, 120},
	})
	equalBlock(t, readBlock(p, x, y, 4, 4), want, 4, "D45_PRED")
}

// 7.11.2.4, pAngle between 90 and 180. dx = dy = 64, so the block is a pure
// diagonal copy of AboveRow[-1..] above the diagonal and LeftCol below it.
func TestDirectionalBetween90And180HandVector(t *testing.T) {
	p, x, y := setupHandVectors()
	pr := handVectorParams(D135_PRED, true, true)
	pr.EnableIntraEdgeFilter = false
	PredictIntra(p, pr, &IntraScratch{})
	want := flatten([][]int32{
		{55, 50, 60, 70},
		{10, 55, 50, 60},
		{20, 10, 55, 50},
		{30, 20, 10, 55},
	})
	equalBlock(t, readBlock(p, x, y, 4, 4), want, 4, "D135_PRED")
}

var allTxSizes = [...]TxSize{
	TX_4X4, TX_8X8, TX_16X16, TX_32X32, TX_64X64,
	TX_4X8, TX_8X4, TX_8X16, TX_16X8, TX_16X32, TX_32X16, TX_32X64, TX_64X32,
	TX_4X16, TX_16X4, TX_8X32, TX_32X8, TX_16X64, TX_64X16,
}

var constantModes = [...]PredictionMode{
	DC_PRED, V_PRED, H_PRED, D45_PRED, D135_PRED, D113_PRED, D157_PRED,
	D203_PRED, D67_PRED, SMOOTH_PRED, SMOOTH_V_PRED, SMOOTH_H_PRED, PAETH_PRED,
}

func log2Of(v int) int {
	n := 0
	for 1<<n < v {
		n++
	}
	return n
}

// A constant edge must reproduce itself exactly for every non-recursive mode,
// which pins down the rounding of every predictor plus the edge filter and
// upsample kernels (all of which have taps summing to their scale).
func TestConstantEdgeIsIdentity(t *testing.T) {
	const k = 137
	const blockX, blockY = 128, 128
	p := newTestPlane(384, 384)
	s := &IntraScratch{}

	availCases := []struct{ left, above, aboveRight, belowLeft bool }{
		{true, true, false, false},
		{true, true, true, false},
		{true, true, false, true},
		{true, true, true, true},
		{true, false, false, false},
		{true, false, false, true},
		{false, true, false, false},
		{false, true, true, false},
	}

	for _, txSz := range allTxSizes {
		w := Tx_Width[txSz]
		h := Tx_Height[txSz]
		for _, mode := range constantModes {
			deltas := []int{0}
			if isDirectionalMode(mode) {
				deltas = []int{-3, -2, -1, 0, 1, 2, 3}
			}
			for _, delta := range deltas {
				for _, edgeFilter := range []bool{false, true} {
					for _, filterType := range []int{0, 1} {
						if !edgeFilter && filterType == 1 {
							continue
						}
						for _, av := range availCases {
							p.fill(k)
							PredictIntra(p, &IntraParams{
								X:                     blockX,
								Y:                     blockY,
								Log2W:                 log2Of(w),
								Log2H:                 log2Of(h),
								HaveLeft:              av.left,
								HaveAbove:             av.above,
								HaveAboveRight:        av.aboveRight,
								HaveBelowLeft:         av.belowLeft,
								Mode:                  mode,
								AngleDelta:            delta,
								FilterType:            filterType,
								EnableIntraEdgeFilter: edgeFilter,
								MaxX:                  383,
								MaxY:                  383,
								BitDepth:              8,
							}, s)
							for i := 0; i < h; i++ {
								for j := 0; j < w; j++ {
									if got := p.Sample(blockX+j, blockY+i); got != k {
										t.Fatalf("mode %d tx %dx%d delta %d edgeFilter %v filterType %d avail %+v: pred[%d][%d] = %d, want %d",
											mode, w, h, delta, edgeFilter, filterType, av, i, j, got, k)
									}
								}
							}
						}
					}
				}
			}
		}
	}
}

func TestOutputRange(t *testing.T) {
	const blockX, blockY = 128, 128
	s := &IntraScratch{}
	rng := rand.New(rand.NewSource(7))

	for _, bitDepth := range []int{8, 10, 12} {
		maxVal := int32(1)<<bitDepth - 1
		p := newTestPlane(384, 384)
		for _, txSz := range allTxSizes {
			w := Tx_Width[txSz]
			h := Tx_Height[txSz]
			for _, mode := range constantModes {
				for _, filterIntra := range []bool{false, true} {
					for i := range p.Pixels {
						p.Pixels[i] = uint16(rng.Int31n(maxVal + 1))
					}
					PredictIntra(p, &IntraParams{
						X:                     blockX,
						Y:                     blockY,
						Log2W:                 log2Of(w),
						Log2H:                 log2Of(h),
						HaveLeft:              rng.Intn(2) == 0,
						HaveAbove:             rng.Intn(2) == 0,
						HaveAboveRight:        rng.Intn(2) == 0,
						HaveBelowLeft:         rng.Intn(2) == 0,
						Mode:                  mode,
						AngleDelta:            rng.Intn(7) - 3,
						UseFilterIntra:        filterIntra,
						FilterIntraMode:       FilterIntraMode(rng.Intn(INTRA_FILTER_MODES)),
						FilterType:            rng.Intn(2),
						EnableIntraEdgeFilter: true,
						MaxX:                  383,
						MaxY:                  383,
						BitDepth:              bitDepth,
					}, s)
					for i := 0; i < h; i++ {
						for j := 0; j < w; j++ {
							got := p.Sample(blockX+j, blockY+i)
							if got < 0 || got > maxVal {
								t.Fatalf("bitDepth %d mode %d tx %dx%d filterIntra %v: pred[%d][%d] = %d out of range",
									bitDepth, mode, w, h, filterIntra, i, j, got)
							}
						}
					}
				}
			}
		}
	}
}

// 7.11.2.4 steps 10 and 11: the directional path at exactly 90 and 180 degrees
// must degenerate to a copy of AboveRow and LeftCol.
func TestDirectional90And180(t *testing.T) {
	const blockX, blockY = 128, 128
	s := &IntraScratch{}
	rng := rand.New(rand.NewSource(11))
	p := newTestPlane(384, 384)

	for _, txSz := range allTxSizes {
		w := Tx_Width[txSz]
		h := Tx_Height[txSz]
		for i := range p.Pixels {
			p.Pixels[i] = uint16(rng.Intn(256))
		}
		above := make([]int32, w)
		for j := 0; j < w; j++ {
			above[j] = p.Sample(blockX+j, blockY-1)
		}
		left := make([]int32, h)
		for i := 0; i < h; i++ {
			left[i] = p.Sample(blockX-1, blockY+i)
		}
		base := IntraParams{
			X: blockX, Y: blockY,
			Log2W: log2Of(w), Log2H: log2Of(h),
			HaveLeft: true, HaveAbove: true,
			EnableIntraEdgeFilter: true,
			MaxX:                  383, MaxY: 383,
			BitDepth: 8,
		}

		v := base
		v.Mode = V_PRED
		PredictIntra(p, &v, s)
		for i := 0; i < h; i++ {
			for j := 0; j < w; j++ {
				if got := p.Sample(blockX+j, blockY+i); got != above[j] {
					t.Fatalf("tx %dx%d V_PRED: pred[%d][%d] = %d, want AboveRow[%d] = %d", w, h, i, j, got, j, above[j])
				}
			}
		}

		// Restore the block, which V_PRED just overwrote.
		for i := 0; i < h; i++ {
			for j := 0; j < w; j++ {
				p.SetSample(blockX+j, blockY+i, int32(rng.Intn(256)))
			}
		}
		hp := base
		hp.Mode = H_PRED
		PredictIntra(p, &hp, s)
		for i := 0; i < h; i++ {
			for j := 0; j < w; j++ {
				if got := p.Sample(blockX+j, blockY+i); got != left[i] {
					t.Fatalf("tx %dx%d H_PRED: pred[%d][%d] = %d, want LeftCol[%d] = %d", w, h, i, j, got, i, left[i])
				}
			}
		}
	}
}

// 7.11.5: alpha 0 contributes nothing, so CfL must leave the DC prediction
// untouched.
func TestCflAlphaZeroIsDC(t *testing.T) {
	s := &IntraScratch{}
	rng := rand.New(rand.NewSource(13))
	luma := newTestPlane(256, 256)
	for i := range luma.Pixels {
		luma.Pixels[i] = uint16(rng.Intn(256))
	}
	for _, txSz := range []TxSize{TX_4X4, TX_8X8, TX_16X16, TX_32X32, TX_8X16, TX_16X4} {
		w := Tx_Width[txSz]
		h := Tx_Height[txSz]
		chroma := newTestPlane(128, 128)
		for i := range chroma.Pixels {
			chroma.Pixels[i] = uint16(rng.Intn(256))
		}
		const cx, cy = 32, 32
		PredictIntra(chroma, &IntraParams{
			Plane: 1, X: cx, Y: cy,
			Log2W: log2Of(w), Log2H: log2Of(h),
			HaveLeft: true, HaveAbove: true,
			Mode: DC_PRED,
			MaxX: 127, MaxY: 127,
			BitDepth: 8,
		}, s)
		want := readBlock(chroma, cx, cy, w, h)

		PredictChromaFromLuma(chroma, luma, &CflParams{
			StartX: cx, StartY: cy,
			TxSz:     txSz,
			Alpha:    0,
			SubX:     1,
			SubY:     1,
			MaxLumaW: 256, MaxLumaH: 256,
			BitDepth: 8,
		}, s)
		equalBlock(t, readBlock(chroma, cx, cy, w, h), want, w, "CfL alpha 0")
	}
}

func TestPredictPalette(t *testing.T) {
	p := newTestPlane(32, 32)
	palette := []uint16{5, 90, 200}
	m := &ColorMap{Entries: make([]uint8, 16*16), Stride: 16}
	for i := 0; i < 16; i++ {
		for j := 0; j < 16; j++ {
			m.Entries[i*16+j] = uint8((i + j) % 3)
		}
	}
	PredictPalette(p, 8, 8, 1, 1, TX_4X4, palette, m)
	for i := 0; i < 4; i++ {
		for j := 0; j < 4; j++ {
			want := int32(palette[((4+i)+(4+j))%3])
			if got := p.Sample(8+j, 8+i); got != want {
				t.Fatalf("pred[%d][%d] = %d, want %d", i, j, got, want)
			}
		}
	}
	// An out of range color index must be skipped, not panic.
	m.Entries[0] = 250
	PredictPalette(p, 0, 0, 0, 0, TX_4X4, palette, m)
}

func FuzzPredictIntra(f *testing.F) {
	f.Add([]byte{0, 0, 0, 0, 0, 0, 0, 0})
	f.Add([]byte{255, 255, 255, 255, 255, 255, 255, 255})
	f.Add([]byte{3, 7, 11, 200, 1, 0, 9, 4, 6, 2})

	s := &IntraScratch{}
	p := newTestPlane(200, 200)

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) < 10 {
			return
		}
		b := func(i int) int { return int(data[i%len(data)]) }
		txSz := allTxSizes[b(0)%len(allTxSizes)]
		bitDepths := [...]int{8, 10, 12}
		bitDepth := bitDepths[b(1)%3]
		maxVal := 1<<bitDepth - 1
		for i := range p.Pixels {
			p.Pixels[i] = uint16((int(data[i%len(data)]) * (i + 1)) % (maxVal + 1))
		}
		params := &IntraParams{
			Plane:                 b(2) % 3,
			X:                     b(3) % 200,
			Y:                     b(4) % 200,
			Log2W:                 log2Of(Tx_Width[txSz]),
			Log2H:                 log2Of(Tx_Height[txSz]),
			HaveLeft:              b(5)&1 == 1,
			HaveAbove:             b(5)&2 == 2,
			HaveAboveRight:        b(5)&4 == 4,
			HaveBelowLeft:         b(5)&8 == 8,
			Mode:                  PredictionMode(b(6) % (INTRA_MODES + 1)),
			AngleDelta:            b(7)%13 - 6,
			UseFilterIntra:        b(8)&1 == 1,
			FilterIntraMode:       FilterIntraMode(b(8) % INTRA_FILTER_MODES),
			FilterType:            b(9) & 1,
			EnableIntraEdgeFilter: b(9)&2 == 2,
			MaxX:                  b(0)%256 - 8,
			MaxY:                  b(1)%256 - 8,
			BitDepth:              bitDepth,
		}
		PredictIntra(p, params, s)

		PredictChromaFromLuma(p, p, &CflParams{
			StartX: params.X, StartY: params.Y,
			TxSz:     txSz,
			Alpha:    b(2)%33 - 16,
			SubX:     b(3) & 1,
			SubY:     b(4) & 1,
			MaxLumaW: b(5) % 300, MaxLumaH: b(6) % 300,
			BitDepth: bitDepth,
		}, s)

		m := &ColorMap{Entries: data, Stride: 1 + b(7)%16}
		PredictPalette(p, params.X, params.Y, b(8)%4, b(9)%4, txSz,
			[]uint16{1, 2, 3, 4}, m)
	})
}

func newEdgeCtx(s *IntraScratch, w, h, bitDepth int) intraCtx {
	return intraCtx{
		above:    edgeArray{buf: s.aboveBuf[:]},
		left:     edgeArray{buf: s.leftBuf[:]},
		s:        s,
		bitDepth: bitDepth,
		w:        w,
		h:        h,
	}
}

// 7.11.2.12 with strength 1, kernel { 0, 4, 8, 4, 0 }. An impulse edge makes
// every tap sum land on a value where the ( s + 8 ) >> 4 rounding matters.
func TestIntraEdgeFilterHandVector(t *testing.T) {
	s := &IntraScratch{}
	c := newEdgeCtx(s, 4, 4, 8)
	in := []int32{0, 0, 1, 0, 0}
	for i, v := range in {
		c.above.set(i-1, v)
	}
	c.intraEdgeFilter(len(in), 1, 0)
	want := []int32{0, 0, 1, 0, 0}
	for i, v := range want {
		if got := c.above.get(i - 1); got != v {
			t.Errorf("AboveRow[%d] = %d, want %d", i-1, got, v)
		}
	}
}

// 7.11.2.11. An impulse spreads into the 9-tap kernel, and the negative lobes
// exercise Round2 on a negative value followed by Clip1.
func TestIntraEdgeUpsampleHandVector(t *testing.T) {
	s := &IntraScratch{}
	c := newEdgeCtx(s, 4, 4, 8)
	in := []int32{0, 0, 16, 0, 0}
	for i, v := range in {
		c.above.set(i-1, v)
	}
	c.intraEdgeUpsample(4, 0)
	want := []int32{0, 0, 0, 9, 16, 9, 0, 0, 0}
	for i, v := range want {
		if got := c.above.get(i - 2); got != v {
			t.Errorf("AboveRow[%d] = %d, want %d", i-2, got, v)
		}
	}
}
