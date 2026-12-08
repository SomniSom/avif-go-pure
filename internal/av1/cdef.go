package av1

// CdefMi is the per-4x4-block information the CDEF process reads.
//
// Skips is indexed as [row*MiStride+col] for 0 <= row < MiRows and
// 0 <= col < MiCols, in units of 4x4 luma blocks.
//
// CdefIdx is the syntax element cdef_idx (5.11.56), one entry per 64x64 luma
// block, indexed as [(r>>4)*CdefStride + (c>>4)] where r and c are in 4x4
// units. A value of -1 means the block is copied through unfiltered.
type CdefMi struct {
	MiRows   int
	MiCols   int
	MiStride int

	Skips []bool

	CdefIdx    []int8
	CdefStride int
}

// CdefParams is the CDEF part of the frame header (5.9.19). The strength
// arrays are indexed by cdef_idx and hold 1<<Bits valid entries. The secondary
// strengths are the post-parse values, so a coded 3 has already become 4.
type CdefParams struct {
	Bits int
	// YPri is cdef_y_pri_strength, YSec is cdef_y_sec_strength.
	YPri [8]uint8
	YSec [8]uint8
	// UVPri is cdef_uv_pri_strength, UVSec is cdef_uv_sec_strength.
	UVPri [8]uint8
	UVSec [8]uint8
	// Damping is CdefDamping.
	Damping int
}

// Section 7.15.2.
var cdefDivTable = [9]int{0, 840, 420, 280, 210, 168, 140, 120, 105}

type cdefFilter struct {
	dst       []Plane
	src       []Plane
	numPlanes int
	bitDepth  int
	subX      int
	subY      int
	mi        *CdefMi
	params    *CdefParams
	// vec is the scratch of the assembly CDEF path, allocated on first use.
	vec *cdefScratch
}

// CdefFrame applies the CDEF process of section 7.15. src holds the
// reconstructed planes (the spec's CurrFrame) and dst receives the deringed
// planes (CdefFrame).
//
// Every tap reads from src only, so dst must not alias src: the filter for one
// 8x8 block reads neighbouring samples that a previous block would already
// have replaced with its own output.
func CdefFrame(dst, src []Plane, bitDepth, subX, subY int, mi *CdefMi, params *CdefParams) {
	if mi == nil || params == nil || len(dst) == 0 || len(src) == 0 {
		return
	}
	numPlanes := min(len(dst), len(src))
	if numPlanes > MAX_PLANES {
		numPlanes = MAX_PLANES
	}
	f := &cdefFilter{
		dst:       dst,
		src:       src,
		numPlanes: numPlanes,
		bitDepth:  bitDepth,
		subX:      subX,
		subY:      subY,
		mi:        mi,
		params:    params,
	}

	step4 := Num_4x4_Blocks_Wide[BLOCK_8X8]
	cdefSize4 := Num_4x4_Blocks_Wide[BLOCK_64X64]
	cdefMask4 := ^(cdefSize4 - 1)
	for r := 0; r < mi.MiRows; r += step4 {
		for c := 0; c < mi.MiCols; c += step4 {
			baseR := r & cdefMask4
			baseC := c & cdefMask4
			f.cdefBlock(r, c, f.cdefIdxAt(baseR, baseC))
		}
	}
}

func (f *cdefFilter) cdefIdxAt(baseR, baseC int) int {
	if f.mi.CdefStride <= 0 || len(f.mi.CdefIdx) == 0 {
		return -1
	}
	i := (baseR>>4)*f.mi.CdefStride + (baseC >> 4)
	if i < 0 || i >= len(f.mi.CdefIdx) {
		return -1
	}
	return int(f.mi.CdefIdx[i])
}

func (f *cdefFilter) skipAt(r, c int) bool {
	r = filtClip3(0, f.mi.MiRows-1, r)
	c = filtClip3(0, f.mi.MiCols-1, c)
	i := r*f.mi.MiStride + c
	if i < 0 || i >= len(f.mi.Skips) {
		return true
	}
	return f.mi.Skips[i]
}

// cdefBlock is section 7.15.1.
func (f *cdefFilter) cdefBlock(r, c, idx int) {
	startY := r * MI_SIZE
	endY := startY + MI_SIZE*2
	startX := c * MI_SIZE
	endX := startX + MI_SIZE*2
	f.copyRegion(0, startX, startY, endX, endY)
	if f.numPlanes > 1 {
		sy := startY >> f.subY
		ey := endY >> f.subY
		sx := startX >> f.subX
		ex := endX >> f.subX
		f.copyRegion(1, sx, sy, ex, ey)
		f.copyRegion(2, sx, sy, ex, ey)
	}
	if idx < 0 {
		return
	}
	if idx >= 1<<uint(max(f.params.Bits, 0)) || idx >= 8 {
		return
	}

	coeffShift := f.bitDepth - 8
	skip := f.skipAt(r, c) && f.skipAt(r+1, c) && f.skipAt(r, c+1) && f.skipAt(r+1, c+1)
	if skip {
		return
	}

	yDir, variance := f.cdefDirection(r, c)

	priStr := int(f.params.YPri[idx]) << coeffShift
	secStr := int(f.params.YSec[idx]) << coeffShift
	dir := 0
	if priStr != 0 {
		dir = yDir
	}
	varStr := 0
	if variance>>6 != 0 {
		varStr = min(filtFloorLog2(variance>>6), 12)
	}
	if variance != 0 {
		priStr = (priStr*(4+varStr) + 8) >> 4
	} else {
		priStr = 0
	}
	damping := f.params.Damping + coeffShift
	f.cdefFilterPlane(0, r, c, priStr, secStr, damping, dir)
	if f.numPlanes == 1 {
		return
	}

	priStr = int(f.params.UVPri[idx]) << coeffShift
	secStr = int(f.params.UVSec[idx]) << coeffShift
	dir = 0
	if priStr != 0 {
		dir = Cdef_Uv_Dir[f.subX][f.subY][yDir]
	}
	damping = f.params.Damping + coeffShift - 1
	f.cdefFilterPlane(1, r, c, priStr, secStr, damping, dir)
	f.cdefFilterPlane(2, r, c, priStr, secStr, damping, dir)
}

func (f *cdefFilter) copyRegion(plane, x0, y0, x1, y1 int) {
	if plane >= f.numPlanes {
		return
	}
	s := &f.src[plane]
	d := &f.dst[plane]
	for y := y0; y < y1; y++ {
		if y < 0 || y >= s.Height || y >= d.Height {
			continue
		}
		for x := x0; x < x1; x++ {
			if x < 0 || x >= s.Width || x >= d.Width {
				continue
			}
			d.Pixels[y*d.Stride+x] = s.Pixels[y*s.Stride+x]
		}
	}
}

// cdefDirection is the CDEF direction process of section 7.15.2. It returns
// yDir and the variance of the 8x8 luma block at (r, c).
func (f *cdefFilter) cdefDirection(r, c int) (int, int) {
	var cost [8]int
	var partial [8][15]int

	bestCost := 0
	yDir := 0
	x0 := c << MI_SIZE_LOG2
	y0 := r << MI_SIZE_LOG2
	src := &f.src[0]
	for i := 0; i < 8; i++ {
		for j := 0; j < 8; j++ {
			x := (f.lumaAt(src, x0+j, y0+i) >> (f.bitDepth - 8)) - 128
			partial[0][i+j] += x
			partial[1][i+j/2] += x
			partial[2][i] += x
			partial[3][3+i-j/2] += x
			partial[4][7+i-j] += x
			partial[5][3-i/2+j] += x
			partial[6][j] += x
			partial[7][i/2+j] += x
		}
	}
	for i := 0; i < 8; i++ {
		cost[2] += partial[2][i] * partial[2][i]
		cost[6] += partial[6][i] * partial[6][i]
	}
	cost[2] *= cdefDivTable[8]
	cost[6] *= cdefDivTable[8]
	for i := 0; i < 7; i++ {
		cost[0] += (partial[0][i]*partial[0][i] +
			partial[0][14-i]*partial[0][14-i]) *
			cdefDivTable[i+1]
		cost[4] += (partial[4][i]*partial[4][i] +
			partial[4][14-i]*partial[4][14-i]) *
			cdefDivTable[i+1]
	}
	cost[0] += partial[0][7] * partial[0][7] * cdefDivTable[8]
	cost[4] += partial[4][7] * partial[4][7] * cdefDivTable[8]
	for i := 1; i < 8; i += 2 {
		for j := 0; j < 4+1; j++ {
			cost[i] += partial[i][3+j] * partial[i][3+j]
		}
		cost[i] *= cdefDivTable[8]
		for j := 0; j < 4-1; j++ {
			cost[i] += (partial[i][j]*partial[i][j] +
				partial[i][10-j]*partial[i][10-j]) *
				cdefDivTable[2*j+2]
		}
	}
	for i := 0; i < 8; i++ {
		if cost[i] > bestCost {
			bestCost = cost[i]
			yDir = i
		}
	}
	variance := (bestCost - cost[(yDir+4)&7]) >> 10
	return yDir, variance
}

// lumaAt clamps to the allocated plane. A plane sized to whole 4x4 blocks
// always contains the full 8x8 direction search window.
func (f *cdefFilter) lumaAt(p *Plane, x, y int) int {
	if p.Width <= 0 || p.Height <= 0 {
		return 0
	}
	return p.filtAt(filtClip3(0, p.Width-1, x), filtClip3(0, p.Height-1, y))
}

// cdefConstrain is the constrain function of section 7.15.3.
func cdefConstrain(diff, threshold, damping int) int {
	if threshold == 0 {
		return 0
	}
	dampingAdj := max(0, damping-filtFloorLog2(threshold))
	a := filtAbs(diff)
	// threshold-(a>>dampingAdj) is the upper bound the magnitude is clipped to;
	// it is never negative for the thresholds the bitstream can code, so the
	// clip collapses to two comparisons.
	lim := threshold - (a >> dampingAdj)
	if lim < 0 {
		return 0
	}
	if a > lim {
		a = lim
	}
	if diff < 0 {
		return -a
	}
	return a
}

// cdefGetAt is the cdef_get_at function of section 7.15.3. The second return
// value is CdefAvailable. Unavailable samples contribute nothing to the sum,
// which is what libaom expresses by filling the border with CDEF_VERY_LARGE.
func (f *cdefFilter) cdefGetAt(plane, x0, y0, i, j, dir, k, sign, subX, subY int) (int, bool) {
	y := y0 + i + sign*Cdef_Directions[dir][k][0]
	x := x0 + j + sign*Cdef_Directions[dir][k][1]
	candidateR := (y << subY) >> MI_SIZE_LOG2
	candidateC := (x << subX) >> MI_SIZE_LOG2
	// is_inside_filter_region, 5.11.52.
	if candidateC < 0 || candidateC >= f.mi.MiCols || candidateR < 0 || candidateR >= f.mi.MiRows {
		return 0, false
	}
	p := &f.src[plane]
	if x < 0 || x >= p.Width || y < 0 || y >= p.Height {
		return 0, false
	}
	return p.filtAt(x, y), true
}

// cdefVecJob carries one block to the optional vector path.
type cdefVecJob struct {
	plane, x0, y0, w, h int
	subX, subY, taps    int
	priStr, secStr      int
	damping, dir        int
}

// cdefFilterPlane is the CDEF filter process of section 7.15.3.
func (f *cdefFilter) cdefFilterPlane(plane, r, c, priStr, secStr, damping, dir int) {
	if plane >= f.numPlanes {
		return
	}
	coeffShift := f.bitDepth - 8
	subX, subY := 0, 0
	if plane > 0 {
		subX, subY = f.subX, f.subY
	}
	x0 := (c * MI_SIZE) >> subX
	y0 := (r * MI_SIZE) >> subY
	w := 8 >> subX
	h := 8 >> subY
	taps := (priStr >> coeffShift) & 1
	job := cdefVecJob{
		plane: plane, x0: x0, y0: y0, w: w, h: h,
		subX: subX, subY: subY, taps: taps,
		priStr: priStr, secStr: secStr, damping: damping, dir: dir,
	}
	if cdefFilterPlaneAVX2(f, job) {
		return
	}
	cdefFilterPlaneScalar(f, job)
}

// cdefFilterPlaneScalar is the reference implementation of 7.15.3, used for
// every block the vector path declines.
func cdefFilterPlaneScalar(f *cdefFilter, job cdefVecJob) {
	plane, x0, y0, w, h := job.plane, job.x0, job.y0, job.w, job.h
	subX, subY, taps := job.subX, job.subY, job.taps
	priStr, secStr, damping, dir := job.priStr, job.secStr, job.damping, job.dir
	src := &f.src[plane]
	dst := &f.dst[plane]

	// The twelve neighbours of a block never move, so their offsets, weights
	// and thresholds are resolved once here. What remains per sample is a
	// bounds check and one multiply, with the plane and the mode info grid
	// hoisted out of the inner loop. The checks keep the exact order and the
	// exact predicates of cdefGetAt, so the arithmetic is unchanged.
	type cdefTap struct {
		dy, dx int
		weight int
		thresh int
	}
	var list [12]cdefTap
	n := 0
	for k := 0; k < 2; k++ {
		for sign := -1; sign <= 1; sign += 2 {
			for which := 0; which < 3; which++ {
				dd := dir
				weight := Cdef_Pri_Taps[taps][k]
				thresh := priStr
				if which == 1 {
					dd = (dir - 2) & 7
					weight = Cdef_Sec_Taps[taps][k]
					thresh = secStr
				} else if which == 2 {
					dd = (dir + 2) & 7
					weight = Cdef_Sec_Taps[taps][k]
					thresh = secStr
				}
				list[n] = cdefTap{
					dy:     sign * Cdef_Directions[dd][k][0],
					dx:     sign * Cdef_Directions[dd][k][1],
					weight: weight,
					thresh: thresh,
				}
				n++
			}
		}
	}

	pix := src.Pixels
	stride := src.Stride
	pw, ph := src.Width, src.Height
	dw, dh := dst.Width, dst.Height
	miCols, miRows := f.mi.MiCols, f.mi.MiRows

	for i := 0; i < h; i++ {
		yy := y0 + i
		if yy < 0 || yy >= ph || yy >= dh {
			continue
		}
		for j := 0; j < w; j++ {
			xx := x0 + j
			if xx < 0 || xx >= pw || xx >= dw {
				continue
			}
			anchor := int(pix[yy*stride+xx])
			sum := 0
			maxV := anchor
			minV := anchor
			for t := 0; t < n; t++ {
				y := yy + list[t].dy
				x := xx + list[t].dx
				candidateR := (y << subY) >> MI_SIZE_LOG2
				candidateC := (x << subX) >> MI_SIZE_LOG2
				if candidateC < 0 || candidateC >= miCols || candidateR < 0 || candidateR >= miRows {
					continue
				}
				if x < 0 || x >= pw || y < 0 || y >= ph {
					continue
				}
				v := int(pix[y*stride+x])
				sum += list[t].weight * cdefConstrain(v-anchor, list[t].thresh, damping)
				if v > maxV {
					maxV = v
				}
				if v < minV {
					minV = v
				}
			}
			adj := 0
			if sum < 0 {
				adj = 1
			}
			dst.filtPut(xx, yy, filtClip3(minV, maxV, anchor+((8+sum-adj)>>4)))
		}
	}
}
