package av1

import "sync"

// Loop restoration, section 7.17.
//
// Plane buffers are []uint16 with an explicit stride in samples at every bit
// depth, so a single copy of each filter serves 8, 10 and 12 bit streams.

// The section 4.7 primitives carry a pf ("post filter") prefix because this
// package also defines Round2/Clip3/Clip1 with different signatures for the
// transform and bitstream code.
func pfRound2(x int32, n int) int32 {
	if n <= 0 {
		return x
	}
	return (x + (1 << (n - 1))) >> n
}

func pfRound2i64(x int64, n int) int64 {
	if n <= 0 {
		return x
	}
	return (x + (1 << (n - 1))) >> n
}

func pfRound2Int(x, n int) int {
	if n <= 0 {
		return x
	}
	return (x + (1 << (n - 1))) >> n
}

func pfClip3(low, high, v int32) int32 {
	if v < low {
		return low
	}
	if v > high {
		return high
	}
	return v
}

func pfClip1(v int32, bitDepth int) int32 {
	return pfClip3(0, (1<<bitDepth)-1, v)
}

// LrUnitParams holds the loop restoration syntax elements read for one
// restoration unit by read_lr_unit (5.11.58).
type LrUnitParams struct {
	// Type is LrType[plane][unitRow][unitCol].
	Type RestorationType
	// Wiener is LrWiener[plane][unitRow][unitCol]. Index 0 holds the vertical
	// taps and index 1 the horizontal taps, matching the order 7.17.4 reads
	// them in (the bitstream sends vertical first, but horizontal filters
	// first).
	Wiener [2][WIENER_COEFFS]int32
	// SgrSet is LrSgrSet[plane][unitRow][unitCol], an index into Sgr_Params.
	SgrSet int
	// Xqd is LrSgrXqd[plane][unitRow][unitCol]: the signed w0 and w1.
	Xqd [2]int32
}

// LrPlaneParams describes loop restoration for one plane.
type LrPlaneParams struct {
	// FrameRestorationType is FrameRestorationType[plane]. RESTORE_NONE skips
	// all filtering for the plane.
	FrameRestorationType RestorationType
	// UnitSize is LoopRestorationSize[plane], in samples of this plane.
	UnitSize int
	// Units holds one entry per restoration unit in raster order, indexed
	// Units[unitRow*unitCols+unitCol] with unitRows and unitCols as returned
	// by LrUnitCounts. Units beyond the end of the slice are left unfiltered
	// rather than panicking.
	Units []LrUnitParams
}

// LrGeometry is the frame level geometry that 7.17 derives its restoration
// unit grid and stripe boundaries from. Widths are in samples of the upscaled
// frame, so this must be filled in after super-resolution (7.16).
type LrGeometry struct {
	UpscaledWidth int
	FrameHeight   int
	// SubX and SubY are subsampling_x and subsampling_y. They apply to planes
	// 1 and 2 only.
	SubX, SubY int
	BitDepth   int
}

func lrPlaneSubsampling(g LrGeometry, plane int) (subX, subY int) {
	if plane == 0 {
		return 0, 0
	}
	return g.SubX, g.SubY
}

// countUnitsInFrame is the function of the same name in 5.11.57.
func countUnitsInFrame(unitSize, frameSize int) int {
	n := (frameSize + (unitSize >> 1)) / unitSize
	if n < 1 {
		return 1
	}
	return n
}

// LrUnitCounts returns unitRows and unitCols for a plane, per 7.17.1. The unit
// grid differs between luma and chroma because both the plane size and
// LoopRestorationSize are subsampled.
func LrUnitCounts(g LrGeometry, plane, unitSize int) (unitRows, unitCols int) {
	if unitSize <= 0 {
		return 0, 0
	}
	subX, subY := lrPlaneSubsampling(g, plane)
	planeW := pfRound2Int(g.UpscaledWidth, subX)
	planeH := pfRound2Int(g.FrameHeight, subY)
	return countUnitsInFrame(unitSize, planeH), countUnitsInFrame(unitSize, planeW)
}

// lrSource implements get_source_sample, 7.17.6.
type lrSource struct {
	cdef, curr   []uint16
	stride       int
	planeEndX    int
	planeEndY    int
	stripeStartY int
	stripeEndY   int
}

// sample returns the source sample at (x, y), clamped into the allowed extent.
//
// Rows inside the current stripe come from UpscaledCdefFrame and rows outside
// it from UpscaledCurrFrame, which is deblocked but NOT CDEF filtered. Loop
// restoration is specified to run in 64 luma row stripes without extra line
// buffers, so a hardware pipeline has no access to CDEF output across a stripe
// edge. Sourcing both from the CDEF output still passes any constant-input
// test but shifts every stripe edge slightly, producing horizontal banding at
// 64 row intervals.
func (s *lrSource) sample(x, y int) int32 {
	if x > s.planeEndX {
		x = s.planeEndX
	}
	if x < 0 {
		x = 0
	}
	if y > s.planeEndY {
		y = s.planeEndY
	}
	if y < 0 {
		y = 0
	}
	if y < s.stripeStartY {
		// 7.17.6 crops to two rows outside the stripe: a request for the third
		// row is answered with a copy of the second.
		if y < s.stripeStartY-2 {
			y = s.stripeStartY - 2
		}
		return int32(s.curr[s.index(x, y)])
	}
	if y > s.stripeEndY {
		if y > s.stripeEndY+2 {
			y = s.stripeEndY + 2
		}
		return int32(s.curr[s.index(x, y)])
	}
	return int32(s.cdef[s.index(x, y)])
}

func (s *lrSource) index(x, y int) int {
	if y < 0 {
		y = 0
	}
	if y > s.planeEndY {
		y = s.planeEndY
	}
	return y*s.stride + x
}

// LoopRestorePlane implements the loop restoration process of section 7.17 for
// a single plane.
//
// cdef is UpscaledCdefFrame and curr is UpscaledCurrFrame: the deblocked frame
// before CDEF was applied. Both must already be upscaled by 7.16. dst receives
// LrFrame; it is first set to a copy of cdef, then overwritten for the blocks
// that need filtering. dst must not alias curr.
//
// Stage order is deblock, CDEF, super-resolution, loop restoration.
func LoopRestorePlane(dst, cdef, curr []uint16, stride, plane int, g LrGeometry, p LrPlaneParams) {
	if stride <= 0 || g.UpscaledWidth <= 0 || g.FrameHeight <= 0 {
		return
	}
	subX, subY := lrPlaneSubsampling(g, plane)
	planeW := pfRound2Int(g.UpscaledWidth, subX)
	planeH := pfRound2Int(g.FrameHeight, subY)
	if planeW <= 0 || planeH <= 0 || planeW > stride {
		return
	}
	need := (planeH-1)*stride + planeW
	if len(dst) < need || len(cdef) < need || len(curr) < need {
		return
	}

	// 7.17: LrFrame is set equal to a copy of UpscaledCdefFrame.
	if &dst[0] != &cdef[0] {
		for y := 0; y < planeH; y++ {
			copy(dst[y*stride:y*stride+planeW], cdef[y*stride:y*stride+planeW])
		}
	}
	if p.FrameRestorationType == RESTORE_NONE || p.UnitSize <= 0 {
		return
	}

	unitRows := countUnitsInFrame(p.UnitSize, planeH)
	unitCols := countUnitsInFrame(p.UnitSize, planeW)
	planeEndX := planeW - 1
	planeEndY := planeH - 1

	src := lrSource{cdef: cdef, curr: curr, stride: stride, planeEndX: planeEndX, planeEndY: planeEndY}

	for fy := 0; fy < g.FrameHeight; fy += MI_SIZE {
		row := fy >> MI_SIZE_LOG2
		lumaY := row * MI_SIZE
		// 7.17.1: stripes are offset upwards by 8 luma rows so that a decoded
		// superblock row is enough to restore the matching stripes.
		stripeNum := (lumaY + 8) / 64
		src.stripeStartY = (-8 + stripeNum*64) >> subY
		src.stripeEndY = src.stripeStartY + (64 >> subY) - 1

		y := lumaY >> subY
		h := MI_SIZE >> subY
		if planeEndY-y+1 < h {
			h = planeEndY - y + 1
		}
		if h <= 0 {
			continue
		}
		unitRow := ((lumaY + 8) >> subY) / p.UnitSize
		if unitRow > unitRows-1 {
			unitRow = unitRows - 1
		}
		if unitRow < 0 {
			continue
		}

		for fx := 0; fx < g.UpscaledWidth; fx += MI_SIZE {
			col := fx >> MI_SIZE_LOG2
			x := (col * MI_SIZE) >> subX
			w := MI_SIZE >> subX
			if planeEndX-x+1 < w {
				w = planeEndX - x + 1
			}
			if w <= 0 {
				continue
			}
			unitCol := x / p.UnitSize
			if unitCol > unitCols-1 {
				unitCol = unitCols - 1
			}
			if unitCol < 0 {
				continue
			}
			idx := unitRow*unitCols + unitCol
			if idx < 0 || idx >= len(p.Units) {
				continue
			}
			u := p.Units[idx]
			switch u.Type {
			case RESTORE_WIENER:
				lrWienerFilter(dst, stride, &src, x, y, w, h, u.Wiener, g.BitDepth)
			case RESTORE_SGRPROJ:
				lrSelfGuidedFilter(dst, stride, &src, x, y, w, h, u.SgrSet, u.Xqd, g.BitDepth)
			}
		}
	}
}

// lrInterRounds is 7.11.3.2 with isCompound equal to 0.
func lrInterRounds(bitDepth int) (round0, round1 int) {
	round0, round1 = 3, 11
	if bitDepth == 12 {
		round0 += 2
		round1 -= 2
	}
	return
}

// LrWienerCoefficients is the Wiener coefficient process of 7.17.5. The filter
// is symmetric with unit DC gain, so three coded taps expand to seven.
func LrWienerCoefficients(coeff [WIENER_COEFFS]int32) [7]int32 {
	var filter [7]int32
	filter[3] = 128
	for i := 0; i < WIENER_COEFFS; i++ {
		c := coeff[i]
		filter[i] = c
		filter[6-i] = c
		filter[3] -= 2 * c
	}
	return filter
}

// lrWienerFilter is the Wiener filter process of 7.17.4: a separable 7 tap
// horizontal pass into an intermediate array, then a 7 tap vertical pass.
// wienerBuf is the scratch of one restoration unit: the intermediate rows and
// one padded sample row. The pool keeps the pass from allocating per unit.
type wienerBuf struct {
	intermediate []int32
	line         []int32
}

var wienerBufs = sync.Pool{New: func() any { return &wienerBuf{} }}

func lrWienerFilter(dst []uint16, stride int, src *lrSource, x, y, w, h int, coeffs [2][WIENER_COEFFS]int32, bitDepth int) {
	round0, round1 := lrInterRounds(bitDepth)
	vfilter := LrWienerCoefficients(coeffs[0])
	hfilter := LrWienerCoefficients(coeffs[1])

	offset := int32(1) << (bitDepth + FILTER_BITS - round0 - 1)
	limit := int32(1)<<(bitDepth+1+FILTER_BITS-round0) - 1

	buf := wienerBufs.Get().(*wienerBuf)
	needInt := (h + 6) * w
	if cap(buf.intermediate) < needInt {
		buf.intermediate = make([]int32, needInt)
	}
	if cap(buf.line) < w+6 {
		buf.line = make([]int32, w+6)
	}
	intermediate := buf.intermediate[:needInt]
	line := buf.line[:w+6]
	defer wienerBufs.Put(buf)

	if lrWienerHorizontalAcc(intermediate, src, x, y, w, h+6, hfilter, round0, offset, limit-offset) {
		// handled
	} else {
		// Every sample of the seven-tap window is fetched once per row instead of
		// seven times per pixel: only the horizontal clamp differs per offset, so
		// the row is read into a small buffer with the clamp already applied.
		// The seven shifted slices let the compiler drop the inner bounds checks.
		h0, h1, h2, h3 := hfilter[0], hfilter[1], hfilter[2], hfilter[3]
		h4, h5, h6 := hfilter[4], hfilter[5], hfilter[6]
		for r := 0; r < h+6; r++ {
			for i := 0; i < w+6; i++ {
				line[i] = src.sample(x+i-3, y+r-3)
			}
			l0 := line[0:w]
			l1 := line[1 : 1+w]
			l2 := line[2 : 2+w]
			l3 := line[3 : 3+w]
			l4 := line[4 : 4+w]
			l5 := line[5 : 5+w]
			l6 := line[6 : 6+w]
			row := intermediate[r*w : r*w+w]
			for c := 0; c < w; c++ {
				s := h0*l0[c] + h1*l1[c] + h2*l2[c] + h3*l3[c] +
					h4*l4[c] + h5*l5[c] + h6*l6[c]
				row[c] = pfClip3(-offset, limit-offset, pfRound2(s, round0))
			}
		}
	}
	if lrWienerVerticalAcc(dst, stride, intermediate, x, y, w, h, vfilter, round1, bitDepth) {
		return
	}
	for r := 0; r < h; r++ {
		for c := 0; c < w; c++ {
			var s int32
			for t := 0; t < 7; t++ {
				s += vfilter[t] * intermediate[(r+t)*w+c]
			}
			dst[(y+r)*stride+x+c] = uint16(pfClip1(pfRound2(s, round1), bitDepth))
		}
	}
}

// lrSelfGuidedFilter is the self guided filter process of 7.17.2.
func lrSelfGuidedFilter(dst []uint16, stride int, src *lrSource, x, y, w, h, set int, xqd [2]int32, bitDepth int) {
	if set < 0 || set >= len(Sgr_Params) {
		return
	}
	r0 := Sgr_Params[set][0]
	r1 := Sgr_Params[set][2]
	flt0 := lrBoxFilter(src, x, y, w, h, set, 0, bitDepth)
	flt1 := lrBoxFilter(src, x, y, w, h, set, 1, bitDepth)

	w0 := xqd[0]
	w1 := xqd[1]
	w2 := int32(1<<SGRPROJ_PRJ_BITS) - w0 - w1

	for i := 0; i < h; i++ {
		for j := 0; j < w; j++ {
			u := int32(src.cdef[(y+i)*stride+x+j]) << SGRPROJ_RST_BITS
			v := w1 * u
			if r0 != 0 && flt0 != nil {
				v += w0 * flt0[i*w+j]
			} else {
				v += w0 * u
			}
			if r1 != 0 && flt1 != nil {
				v += w2 * flt1[i*w+j]
			} else {
				v += w2 * u
			}
			s := pfRound2(v, SGRPROJ_RST_BITS+SGRPROJ_PRJ_BITS)
			dst[(y+i)*stride+x+j] = uint16(pfClip1(s, bitDepth))
		}
	}
}

// lrBoxFilter is the box filter process of 7.17.3. It returns the h*w array F
// in row major order, or nil when the radius for this pass is zero.
func lrBoxFilter(src *lrSource, x, y, w, h, set, pass, bitDepth int) []int32 {
	r := Sgr_Params[set][pass*2+0]
	if r == 0 {
		return nil
	}
	eps := int32(Sgr_Params[set][pass*2+1])
	n := int32((2*r + 1) * (2*r + 1))
	n2e := n * n * eps
	if n2e == 0 {
		return nil
	}
	s := ((int32(1) << SGRPROJ_MTABLE_BITS) + n2e/2) / n2e
	oneOverN := ((int32(1) << SGRPROJ_RECIP_BITS) + n/2) / n

	// A and B are valid for one extra sample around the block boundary, so
	// they are stored with a one sample origin offset.
	aw := w + 2
	arrA := make([]int32, (h+2)*aw)
	arrB := make([]int32, (h+2)*aw)
	for i := -1; i < h+1; i++ {
		for j := -1; j < w+1; j++ {
			var a, b int32
			for dy := -r; dy <= r; dy++ {
				for dx := -r; dx <= r; dx++ {
					c := src.sample(x+j+dx, y+i+dy)
					a += c * c
					b += c
				}
			}
			a = pfRound2(a, 2*(bitDepth-8))
			d := pfRound2(b, bitDepth-8)
			p := a*n - d*d
			if p < 0 {
				p = 0
			}
			// p reaches ~4e7 and s ~4e2, so the product needs 64 bits.
			z := int32(pfRound2i64(int64(p)*int64(s), SGRPROJ_MTABLE_BITS))
			var a2 int32
			switch {
			case z >= 255:
				a2 = 256
			case z == 0:
				a2 = 1
			default:
				a2 = ((z << SGRPROJ_SGR_BITS) + z/2) / (z + 1)
			}
			b2 := int64((1<<SGRPROJ_SGR_BITS)-a2) * int64(b) * int64(oneOverN)
			arrA[(i+1)*aw+(j+1)] = a2
			arrB[(i+1)*aw+(j+1)] = int32(pfRound2i64(b2, SGRPROJ_RECIP_BITS))
		}
	}

	f := make([]int32, h*w)
	for i := 0; i < h; i++ {
		shift := 5
		if pass == 0 && (i&1) != 0 {
			shift = 4
		}
		for j := 0; j < w; j++ {
			var a, b int32
			for dy := -1; dy <= 1; dy++ {
				for dx := -1; dx <= 1; dx++ {
					var weight int32
					if pass == 0 {
						// Pass 0 only ever reads odd rows of A and B.
						if (i+dy)&1 != 0 {
							if dx == 0 {
								weight = 6
							} else {
								weight = 5
							}
						}
					} else if dx == 0 || dy == 0 {
						weight = 4
					} else {
						weight = 3
					}
					a += weight * arrA[(i+dy+1)*aw+(j+dx+1)]
					b += weight * arrB[(i+dy+1)*aw+(j+dx+1)]
				}
			}
			v := a*int32(src.cdef[(y+i)*src.stride+x+j]) + b
			f[i*w+j] = pfRound2(v, SGRPROJ_SGR_BITS+shift-SGRPROJ_RST_BITS)
		}
	}
	return f
}
