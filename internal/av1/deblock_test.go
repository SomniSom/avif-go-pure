package av1

import (
	"math/rand"
	"testing"
)

func newFilterPlane(w, h int, val uint16) Plane {
	p := Plane{Pixels: make([]uint16, w*h), Stride: w, Width: w, Height: h}
	for i := range p.Pixels {
		p.Pixels[i] = val
	}
	return p
}

func (p *Plane) filtClone() Plane {
	q := *p
	q.Pixels = make([]uint16, len(p.Pixels))
	copy(q.Pixels, p.Pixels)
	return q
}

func cloneFilterPlanes(planes []Plane) []Plane {
	out := make([]Plane, len(planes))
	for i := range planes {
		out[i] = planes[i].filtClone()
	}
	return out
}

type dbFixture struct {
	planes   []Plane
	mi       *DeblockMi
	lf       *DeblockParams
	seg      *DeblockSegmentation
	bitDepth int
	subX     int
	subY     int
	frameW   int
	frameH   int
}

// newDbFixture builds a frame whose mode info is uniform: every 4x4 block has
// the same block size, transform size, segment and reference.
func newDbFixture(miRows, miCols, bitDepth, subX, subY, numPlanes int, txSz TxSize, bsz BlockSize) *dbFixture {
	w := miCols * MI_SIZE
	h := miRows * MI_SIZE
	planes := []Plane{newFilterPlane(w, h, 0)}
	for p := 1; p < numPlanes; p++ {
		planes = append(planes, newFilterPlane(w>>subX, h>>subY, 0))
	}
	n := miRows * miCols
	mi := &DeblockMi{
		MiRows:     miRows,
		MiCols:     miCols,
		MiStride:   miCols,
		MiSizes:    make([]BlockSize, n),
		Skips:      make([]bool, n),
		RefFrame0:  make([]int8, n),
		YModes:     make([]PredictionMode, n),
		SegmentIds: make([]uint8, n),
		DeltaLFs:   make([][FRAME_LF_COUNT]int8, n),
	}
	for i := 0; i < n; i++ {
		mi.MiSizes[i] = bsz
	}
	for p := 0; p < MAX_PLANES; p++ {
		mi.TxSizes[p] = make([]TxSize, n)
		mi.TxStride[p] = miCols
		mi.TxRows[p] = miRows
		for i := 0; i < n; i++ {
			mi.TxSizes[p][i] = txSz
		}
	}
	return &dbFixture{
		planes:   planes,
		mi:       mi,
		lf:       &DeblockParams{Level: [FRAME_LF_COUNT]uint8{20, 20, 20, 20}},
		seg:      &DeblockSegmentation{},
		bitDepth: bitDepth,
		subX:     subX,
		subY:     subY,
		frameW:   w,
		frameH:   h,
	}
}

func (f *dbFixture) run() {
	DeblockFrame(f.planes, f.bitDepth, f.subX, f.subY, f.frameW, f.frameH, f.mi, f.lf, f.seg)
}

func (f *dbFixture) newDeblocker() *deblocker {
	return &deblocker{
		planes:    f.planes,
		numPlanes: len(f.planes),
		bitDepth:  f.bitDepth,
		subX:      f.subX,
		subY:      f.subY,
		frameW:    f.frameW,
		frameH:    f.frameH,
		mi:        f.mi,
		lf:        f.lf,
		seg:       f.seg,
	}
}

func runDeblockPass(d *deblocker, plane, pass int) {
	rowStep, colStep := 1, 1
	if plane != 0 {
		rowStep = 1 << d.subY
		colStep = 1 << d.subX
	}
	for row := 0; row < d.mi.MiRows; row += rowStep {
		for col := 0; col < d.mi.MiCols; col += colStep {
			d.loopFilterEdge(plane, pass, row, col)
		}
	}
}

func fillFilterPlane(p *Plane, val uint16) {
	for i := range p.Pixels {
		p.Pixels[i] = val
	}
}

var deblockTxSizes = []TxSize{
	TX_4X4, TX_8X8, TX_16X16, TX_32X32, TX_64X64,
	TX_4X8, TX_8X4, TX_8X16, TX_16X8, TX_16X32, TX_32X16,
	TX_32X64, TX_64X32, TX_4X16, TX_16X4, TX_8X32, TX_32X8,
	TX_16X64, TX_64X16,
}

// A constant plane has no edges to smooth, so the whole loop filter must be an
// exact no-op whatever the levels and transform sizes are (7.14.6).
func TestDeblockConstantPlaneUnchanged(t *testing.T) {
	for _, bitDepth := range []int{8, 10, 12} {
		maxVal := uint16((1 << bitDepth) - 1)
		for _, val := range []uint16{0, maxVal / 2, maxVal} {
			for _, txSz := range deblockTxSizes {
				for _, lvl := range []uint8{1, 7, 20, 63} {
					for _, sharp := range []uint8{0, 3, 7} {
						f := newDbFixture(8, 8, bitDepth, 1, 1, 3, txSz, BLOCK_32X32)
						f.lf.Level = [FRAME_LF_COUNT]uint8{lvl, lvl, lvl, lvl}
						f.lf.Sharpness = sharp
						for i := range f.planes {
							fillFilterPlane(&f.planes[i], val)
						}
						f.run()
						for pi := range f.planes {
							for i, got := range f.planes[pi].Pixels {
								if got != val {
									t.Fatalf("bd=%d val=%d tx=%d lvl=%d sharp=%d plane=%d idx=%d: got %d",
										bitDepth, val, txSz, lvl, sharp, pi, i, got)
								}
							}
						}
					}
				}
			}
		}
	}
}

// 7.2: with both luma levels zero the loop filter does not run at all.
func TestDeblockLevelZeroIsNoOp(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for iter := 0; iter < 64; iter++ {
		bitDepth := []int{8, 10, 12}[iter%3]
		f := newDbFixture(12, 12, bitDepth, 1, 1, 3, deblockTxSizes[iter%len(deblockTxSizes)], BLOCK_16X16)
		randomizeDeblockMi(rng, f.mi)
		for i := range f.planes {
			randomizeFilterPlane(rng, &f.planes[i], bitDepth)
		}
		f.lf.Level = [FRAME_LF_COUNT]uint8{0, 0, uint8(rng.Intn(64)), uint8(rng.Intn(64))}
		f.lf.Sharpness = uint8(rng.Intn(8))
		f.lf.DeltaEnabled = true
		want := cloneFilterPlanes(f.planes)
		f.run()
		for pi := range f.planes {
			for i := range f.planes[pi].Pixels {
				if f.planes[pi].Pixels[i] != want[pi].Pixels[i] {
					t.Fatalf("iter=%d plane=%d idx=%d: level 0 modified a sample", iter, pi, i)
				}
			}
		}
	}
}

func randomizeFilterPlane(rng *rand.Rand, p *Plane, bitDepth int) {
	mask := uint16((1 << bitDepth) - 1)
	for i := range p.Pixels {
		p.Pixels[i] = uint16(rng.Intn(1<<bitDepth)) & mask
	}
}

func randomizeDeblockMi(rng *rand.Rand, mi *DeblockMi) {
	for i := range mi.MiSizes {
		mi.Skips[i] = rng.Intn(2) == 0
		mi.RefFrame0[i] = int8(rng.Intn(TOTAL_REFS_PER_FRAME))
		mi.YModes[i] = PredictionMode(rng.Intn(int(NEW_NEWMV) + 1))
		mi.SegmentIds[i] = uint8(rng.Intn(MAX_SEGMENTS))
		for k := 0; k < FRAME_LF_COUNT; k++ {
			mi.DeltaLFs[i][k] = int8(rng.Intn(129) - 64)
		}
	}
	for p := 0; p < MAX_PLANES; p++ {
		for i := range mi.TxSizes[p] {
			mi.TxSizes[p][i] = deblockTxSizes[rng.Intn(len(deblockTxSizes))]
		}
	}
}

func TestDeblockOutputInRange(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for _, bitDepth := range []int{8, 10, 12} {
		maxVal := 1<<bitDepth - 1
		for iter := 0; iter < 24; iter++ {
			f := newDbFixture(10, 14, bitDepth, iter&1, (iter>>1)&1, 3, deblockTxSizes[iter%len(deblockTxSizes)], BLOCK_16X16)
			randomizeDeblockMi(rng, f.mi)
			for i := range f.planes {
				randomizeFilterPlane(rng, &f.planes[i], bitDepth)
			}
			f.lf.Level = [FRAME_LF_COUNT]uint8{uint8(1 + rng.Intn(63)), uint8(1 + rng.Intn(63)), uint8(rng.Intn(64)), uint8(rng.Intn(64))}
			f.lf.Sharpness = uint8(rng.Intn(8))
			f.lf.DeltaEnabled = true
			f.lf.DeltaMulti = rng.Intn(2) == 0
			for i := range f.lf.RefDeltas {
				f.lf.RefDeltas[i] = int8(rng.Intn(129) - 64)
			}
			f.lf.ModeDeltas[0] = int8(rng.Intn(129) - 64)
			f.lf.ModeDeltas[1] = int8(rng.Intn(129) - 64)
			f.run()
			for pi := range f.planes {
				for i, v := range f.planes[pi].Pixels {
					if int(v) > maxVal {
						t.Fatalf("bd=%d iter=%d plane=%d idx=%d: %d out of range", bitDepth, iter, pi, i, v)
					}
				}
			}
		}
	}
}

func transposeFilterPlane(p *Plane) Plane {
	q := newFilterPlane(p.Height, p.Width, 0)
	for y := 0; y < p.Height; y++ {
		for x := 0; x < p.Width; x++ {
			q.Pixels[x*q.Stride+y] = p.Pixels[y*p.Stride+x]
		}
	}
	return q
}

// Filtering horizontal edges must be the transpose of filtering vertical
// edges, since the two passes only differ by the (dx, dy) direction of 7.14.2.
func TestDeblockPassTranspose(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	for _, txSz := range []TxSize{TX_4X4, TX_8X8, TX_16X16, TX_32X32} {
		f := newDbFixture(16, 16, 10, 0, 0, 1, txSz, BLOCK_64X64)
		randomizeFilterPlane(rng, &f.planes[0], 10)
		orig := f.planes[0].filtClone()

		d := f.newDeblocker()
		runDeblockPass(d, 0, 0)
		vertical := f.planes[0].filtClone()

		f.planes[0] = transposeFilterPlane(&orig)
		d = f.newDeblocker()
		runDeblockPass(d, 0, 1)
		horizontal := transposeFilterPlane(&f.planes[0])

		for i := range vertical.Pixels {
			if vertical.Pixels[i] != horizontal.Pixels[i] {
				t.Fatalf("tx=%d idx=%d: vertical %d, transposed horizontal %d",
					txSz, i, vertical.Pixels[i], horizontal.Pixels[i])
			}
		}
	}
}

func mirrorPlaneVertically(p *Plane) Plane {
	q := newFilterPlane(p.Width, p.Height, 0)
	for y := 0; y < p.Height; y++ {
		for x := 0; x < p.Width; x++ {
			q.Pixels[(p.Height-1-y)*q.Stride+x] = p.Pixels[y*p.Stride+x]
		}
	}
	return q
}

// Mirroring the frame vertically swaps the p and q sides of every horizontal
// edge. The masks of 7.14.6.2 and the wide filter of 7.14.6.4 are symmetric in
// p and q, so the result must mirror exactly when the wide filter is selected.
func TestDeblockMirrorSymmetryWideFilter(t *testing.T) {
	for _, txSz := range []TxSize{TX_8X8, TX_16X16} {
		f := newDbFixture(16, 8, 8, 0, 0, 1, txSz, BLOCK_64X64)
		// A flat staircase keeps flatMask and flatMask2 set, which selects the
		// wide filter for every edge.
		for y := 0; y < f.planes[0].Height; y++ {
			v := uint16(100 + 3*(y/Tx_Height[txSz]))
			for x := 0; x < f.planes[0].Width; x++ {
				f.planes[0].Pixels[y*f.planes[0].Stride+x] = v
			}
		}
		orig := f.planes[0].filtClone()

		d := f.newDeblocker()
		runDeblockPass(d, 0, 1)
		filtered := f.planes[0].filtClone()

		mirrored := mirrorPlaneVertically(&orig)
		f.planes[0] = mirrored
		d = f.newDeblocker()
		runDeblockPass(d, 0, 1)
		got := mirrorPlaneVertically(&f.planes[0])

		for i := range filtered.Pixels {
			if filtered.Pixels[i] != got.Pixels[i] {
				t.Fatalf("tx=%d idx=%d: %d vs mirrored %d", txSz, i, filtered.Pixels[i], got.Pixels[i])
			}
		}
	}
}

// The narrow filter of 7.14.6.3 rounds with +4 on one side and +3 on the
// other, so a mirrored frame can differ by one, but no more.
func TestDeblockMirrorSymmetryWithinOne(t *testing.T) {
	rng := rand.New(rand.NewSource(13))
	f := newDbFixture(16, 8, 8, 0, 0, 1, TX_8X8, BLOCK_64X64)
	randomizeFilterPlane(rng, &f.planes[0], 8)
	orig := f.planes[0].filtClone()

	d := f.newDeblocker()
	runDeblockPass(d, 0, 1)
	filtered := f.planes[0].filtClone()

	f.planes[0] = mirrorPlaneVertically(&orig)
	d = f.newDeblocker()
	runDeblockPass(d, 0, 1)
	got := mirrorPlaneVertically(&f.planes[0])

	for i := range filtered.Pixels {
		diff := int(filtered.Pixels[i]) - int(got.Pixels[i])
		if diff < -1 || diff > 1 {
			t.Fatalf("idx=%d: %d vs mirrored %d", i, filtered.Pixels[i], got.Pixels[i])
		}
	}
}

// makeFilterRow lays out p and q samples of a vertical edge at x = edge in one row
// of a plane wide enough for the 13 tap filter.
func makeFilterRow(t *testing.T, bitDepth int, edge int, p, q []int) Plane {
	t.Helper()
	pl := newFilterPlane(edge+len(q)+8, 1, 0)
	for i, v := range p {
		pl.Pixels[edge-1-i] = uint16(v)
	}
	for i, v := range q {
		pl.Pixels[edge+i] = uint16(v)
	}
	return pl
}

func readFilterRow(pl *Plane, edge, n int) (p, q []int) {
	for i := 0; i < n; i++ {
		p = append(p, int(pl.Pixels[edge-1-i]))
		q = append(q, int(pl.Pixels[edge+i]))
	}
	return
}

func newSampleFilterer(pl Plane, bitDepth int) *deblocker {
	return &deblocker{planes: []Plane{pl, pl, pl}, numPlanes: 3, bitDepth: bitDepth}
}

// Hand worked example of the narrow filter (7.14.6.3) with hevMask 0.
func TestNarrowFilterVectorNoHev(t *testing.T) {
	edge := 16
	pl := makeFilterRow(t, 8, edge, []int{100, 100, 100, 100}, []int{110, 110, 110, 110})
	d := newSampleFilterer(pl, 8)
	// lvl 20, sharpness 0: limit 20, blimit 64, thresh 1.
	d.sampleFiltering(edge, 0, 0, 20, 64, 1, 1, 0, 4)
	p, q := readFilterRow(&d.planes[0], edge, 2)
	wantP := []int{104, 102}
	wantQ := []int{106, 108}
	for i := range wantP {
		if p[i] != wantP[i] || q[i] != wantQ[i] {
			t.Fatalf("i=%d: p=%v q=%v, want p=%v q=%v", i, p, q, wantP, wantQ)
		}
	}
}

// Hand worked example of the narrow filter with hevMask 1: only p0 and q0 move.
func TestNarrowFilterVectorHev(t *testing.T) {
	edge := 16
	pl := makeFilterRow(t, 8, edge, []int{100, 90, 90, 90}, []int{140, 150, 150, 150})
	d := newSampleFilterer(pl, 8)
	// lvl 63, sharpness 0: limit 63, blimit 193, thresh 3.
	d.sampleFiltering(edge, 0, 0, 63, 193, 3, 1, 0, 4)
	p, q := readFilterRow(&d.planes[0], edge, 2)
	if p[0] != 107 || p[1] != 90 || q[0] != 132 || q[1] != 150 {
		t.Fatalf("got p=%v q=%v, want p0=107 p1=90 q0=132 q1=150", p, q)
	}
}

// Hand worked example of the 8 tap wide filter (7.14.6.4, log2Size 3, luma).
func TestWideFilterVectorLuma8(t *testing.T) {
	edge := 16
	pl := makeFilterRow(t, 8, edge, []int{100, 100, 100, 100}, []int{104, 104, 104, 104})
	d := newSampleFilterer(pl, 8)
	d.sampleFiltering(edge, 0, 0, 20, 64, 1, 1, 0, 8)
	p, q := readFilterRow(&d.planes[0], edge, 4)
	wantP := []int{102, 101, 101, 100}
	wantQ := []int{103, 103, 104, 104}
	for i := range wantP {
		if p[i] != wantP[i] || q[i] != wantQ[i] {
			t.Fatalf("p=%v q=%v, want p=%v q=%v", p, q, wantP, wantQ)
		}
	}
}

// Hand worked example of the 6 tap wide filter (7.14.6.4, log2Size 3, chroma).
func TestWideFilterVectorChroma6(t *testing.T) {
	edge := 16
	pl := makeFilterRow(t, 8, edge, []int{100, 100, 100, 100}, []int{104, 104, 104, 104})
	d := newSampleFilterer(pl, 8)
	d.sampleFiltering(edge, 0, 1, 20, 64, 1, 1, 0, 8)
	p, q := readFilterRow(&d.planes[1], edge, 3)
	wantP := []int{102, 101, 100}
	wantQ := []int{103, 104, 104}
	for i := range wantP {
		if p[i] != wantP[i] || q[i] != wantQ[i] {
			t.Fatalf("p=%v q=%v, want p=%v q=%v", p, q, wantP, wantQ)
		}
	}
}

// Hand worked example of the 13 tap wide filter (7.14.6.4, log2Size 4).
func TestWideFilterVectorLuma13(t *testing.T) {
	edge := 16
	pl := makeFilterRow(t, 8, edge,
		[]int{100, 100, 100, 100, 100, 100, 100},
		[]int{104, 104, 104, 104, 104, 104, 104})
	d := newSampleFilterer(pl, 8)
	d.sampleFiltering(edge, 0, 0, 20, 64, 1, 1, 0, 16)
	p, q := readFilterRow(&d.planes[0], edge, 7)
	wantP := []int{102, 101, 101, 101, 101, 100, 100}
	wantQ := []int{102, 103, 103, 103, 104, 104, 104}
	for i := range wantP {
		if p[i] != wantP[i] || q[i] != wantQ[i] {
			t.Fatalf("p=%v q=%v, want p=%v q=%v", p, q, wantP, wantQ)
		}
	}
}

func TestFilterSizeProcess(t *testing.T) {
	cases := []struct {
		txSz, prevTxSz TxSize
		pass, plane    int
		want           int
	}{
		{TX_4X4, TX_4X4, 0, 0, 4},
		{TX_64X64, TX_64X64, 0, 0, 16},
		{TX_64X64, TX_64X64, 0, 1, 8},
		{TX_8X8, TX_32X32, 0, 0, 8},
		{TX_16X4, TX_16X16, 1, 0, 4},
		{TX_16X4, TX_16X16, 0, 0, 16},
	}
	for _, c := range cases {
		if got := filterSizeProcess(c.txSz, c.prevTxSz, c.pass, c.plane); got != c.want {
			t.Errorf("filterSizeProcess(%d,%d,%d,%d) = %d, want %d",
				c.txSz, c.prevTxSz, c.pass, c.plane, got, c.want)
		}
	}
}

func TestGetDeblockFilterLevel(t *testing.T) {
	d := &deblocker{
		lf: &DeblockParams{
			Level:        [FRAME_LF_COUNT]uint8{32, 32, 32, 32},
			DeltaEnabled: true,
			RefDeltas:    [TOTAL_REFS_PER_FRAME]int8{1, 0, 0, 0, -1, 0, -1, -1},
			ModeDeltas:   [2]int8{0, -1},
		},
		seg: &DeblockSegmentation{},
	}
	// 7.14.5: baseFilterLevel 32, nShift = 32>>5 = 1, intra delta 1 << 1.
	if got := d.getDeblockFilterLevel(0, 0, 0, 0, 0, 0); got != 34 {
		t.Errorf("intra level = %d, want 34", got)
	}
	// ref 4 gives -1 << 1, mode type 1 gives -1 << 1.
	if got := d.getDeblockFilterLevel(0, 4, 1, 0, 0, 0); got != 28 {
		t.Errorf("inter level = %d, want 28", got)
	}
	// deltaLF is added before clipping to MAX_LOOP_FILTER.
	if got := d.getDeblockFilterLevel(0, 0, 0, 100, 0, 0); got != MAX_LOOP_FILTER {
		t.Errorf("clipped level = %d, want %d", got, MAX_LOOP_FILTER)
	}
	d.seg.Enabled = true
	d.seg.FeatureEnabled[3][SEG_LVL_ALT_LF_Y_V] = true
	d.seg.FeatureData[3][SEG_LVL_ALT_LF_Y_V] = -30
	// lvlSeg 2, nShift 0, intra delta 1.
	if got := d.getDeblockFilterLevel(3, 0, 0, 0, 0, 0); got != 3 {
		t.Errorf("segmented level = %d, want 3", got)
	}
}

func FuzzDeblock(f *testing.F) {
	f.Add([]byte{1, 2, 3, 4, 5, 6, 7, 8})
	f.Add(make([]byte, 64))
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
		miRows := 1 + b()%9
		miCols := 1 + b()%9
		subX := b() % 2
		subY := b() % 2
		numPlanes := 1 + b()%3
		fx := newDbFixture(miRows, miCols, bitDepth, subX, subY, numPlanes, TX_4X4, BLOCK_8X8)
		for i := range fx.mi.MiSizes {
			fx.mi.MiSizes[i] = BlockSize(b() % BLOCK_SIZES)
			fx.mi.Skips[i] = b()%2 == 0
			fx.mi.RefFrame0[i] = int8(b()%(TOTAL_REFS_PER_FRAME+1)) - 1
			fx.mi.YModes[i] = PredictionMode(b() % (int(NEW_NEWMV) + 1))
			fx.mi.SegmentIds[i] = uint8(b() % MAX_SEGMENTS)
			for k := 0; k < FRAME_LF_COUNT; k++ {
				fx.mi.DeltaLFs[i][k] = int8(b() - 128)
			}
		}
		for p := 0; p < MAX_PLANES; p++ {
			for i := range fx.mi.TxSizes[p] {
				fx.mi.TxSizes[p][i] = TxSize(b() % TX_SIZES_ALL)
			}
		}
		for pi := range fx.planes {
			for i := range fx.planes[pi].Pixels {
				fx.planes[pi].Pixels[i] = uint16(b()<<4|b()%16) & uint16((1<<bitDepth)-1)
			}
		}
		for i := range fx.lf.Level {
			fx.lf.Level[i] = uint8(b() % 64)
		}
		fx.lf.Sharpness = uint8(b() % 8)
		fx.lf.DeltaEnabled = b()%2 == 0
		fx.lf.DeltaMulti = b()%2 == 0
		for i := range fx.lf.RefDeltas {
			fx.lf.RefDeltas[i] = int8(b() - 128)
		}
		fx.lf.ModeDeltas[0] = int8(b() - 128)
		fx.lf.ModeDeltas[1] = int8(b() - 128)
		fx.seg.Enabled = b()%2 == 0
		for s := 0; s < MAX_SEGMENTS; s++ {
			for k := 0; k < SEG_LVL_MAX; k++ {
				fx.seg.FeatureEnabled[s][k] = b()%2 == 0
				fx.seg.FeatureData[s][k] = int16(b() - 128)
			}
		}
		// Frame dimensions may be smaller than the mode info grid.
		fx.frameW = 1 + b()%(miCols*MI_SIZE)
		fx.frameH = 1 + b()%(miRows*MI_SIZE)

		fx.run()

		maxVal := uint16(1<<bitDepth - 1)
		for pi := range fx.planes {
			for i, v := range fx.planes[pi].Pixels {
				if v > maxVal {
					t.Fatalf("plane=%d idx=%d: %d exceeds %d", pi, i, v, maxVal)
				}
			}
		}
	})
}
