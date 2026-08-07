package av1

// filtAt and filtPut access a sample the loop filter and CDEF have already
// bounds checked, so they skip the checks that Plane.Sample repeats per call.
func (p *Plane) filtAt(x, y int) int {
	return int(p.Pixels[y*p.Stride+x])
}

func (p *Plane) filtPut(x, y, v int) {
	p.Pixels[y*p.Stride+x] = uint16(v)
}

// DeblockMi is the per-4x4-block mode info that the loop filter reads
// (sections 7.14.2 and 7.14.4).
//
// MiSizes, Skips, RefFrame0, YModes, SegmentIds and DeltaLFs are indexed as
// [row*MiStride+col] for 0 <= row < MiRows and 0 <= col < MiCols, matching the
// spec's [row][col] in units of 4x4 luma blocks.
//
// TxSizes[plane] is the spec's LoopfilterTxSizes[plane] and is indexed as
// [(row>>subY)*TxStride[plane] + (col>>subX)], where subX and subY are the
// subsampling of that plane (0 for plane 0). TxRows[plane] and TxStride[plane]
// give its extent.
type DeblockMi struct {
	MiRows   int
	MiCols   int
	MiStride int

	MiSizes []BlockSize
	Skips   []bool
	// RefFrame0 is RefFrames[row][col][0]. INTRA_FRAME is 0 and NONE is -1,
	// so a value <= 0 marks an intra block (7.14.2).
	RefFrame0  []int8
	YModes     []PredictionMode
	SegmentIds []uint8
	// DeltaLFs holds DeltaLFs[row][col][0..FRAME_LF_COUNT-1].
	DeltaLFs [][FRAME_LF_COUNT]int8

	TxSizes  [MAX_PLANES][]TxSize
	TxStride [MAX_PLANES]int
	TxRows   [MAX_PLANES]int
}

// DeblockParams is the loop filter part of the frame header (5.9.11, 5.9.18).
type DeblockParams struct {
	// Level is loop_filter_level[0..3].
	Level [FRAME_LF_COUNT]uint8
	// Sharpness is loop_filter_sharpness.
	Sharpness uint8
	// DeltaEnabled is loop_filter_delta_enabled.
	DeltaEnabled bool
	// DeltaMulti is delta_lf_multi.
	DeltaMulti bool
	// RefDeltas is loop_filter_ref_deltas, indexed by reference frame.
	RefDeltas [TOTAL_REFS_PER_FRAME]int8
	// ModeDeltas is loop_filter_mode_deltas, indexed by modeType.
	ModeDeltas [2]int8
}

// DeblockSegmentation is the segmentation data that 7.14.5 consults through
// seg_feature_active_idx (5.11.14).
type DeblockSegmentation struct {
	// Enabled is segmentation_enabled.
	Enabled        bool
	FeatureEnabled [MAX_SEGMENTS][SEG_LVL_MAX]bool
	FeatureData    [MAX_SEGMENTS][SEG_LVL_MAX]int16
}

// filtClip3 is Clip3 from 4.7. The name is prefixed because several files in
// this package are written independently against the same spec conventions.
func filtClip3(low, high, v int) int {
	if v < low {
		return low
	}
	if v > high {
		return high
	}
	return v
}

// filtRound2 is Round2 from 4.7, valid for n >= 0.
func filtRound2(x, n int) int {
	if n == 0 {
		return x
	}
	return (x + (1 << (n - 1))) >> n
}

// filtAbs is Abs from 4.7.
func filtAbs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

// filtFloorLog2 is FloorLog2 from 4.7. The input must be at least 1.
func filtFloorLog2(x int) int {
	s := 0
	for x != 0 {
		x >>= 1
		s++
	}
	return s - 1
}

type deblocker struct {
	planes    []Plane
	numPlanes int
	bitDepth  int
	subX      int
	subY      int
	frameW    int
	frameH    int
	mi        *DeblockMi
	lf        *DeblockParams
	seg       *DeblockSegmentation
}

// DeblockFrame applies the loop filter of section 7.14 to planes in place. All
// vertical edges of a plane are filtered before any of its horizontal edges,
// as required by 7.14.1.
//
// frameWidth and frameHeight are FrameWidth and FrameHeight in luma samples;
// subX and subY are subsampling_x and subsampling_y. planes holds NumPlanes
// entries. seg may be nil, which is read as segmentation_enabled equal to 0.
func DeblockFrame(planes []Plane, bitDepth, subX, subY, frameWidth, frameHeight int, mi *DeblockMi, lf *DeblockParams, seg *DeblockSegmentation) {
	if mi == nil || lf == nil || len(planes) == 0 {
		return
	}
	// 7.2 step 1: the loop filter runs only when a luma level is non-zero.
	if lf.Level[0] == 0 && lf.Level[1] == 0 {
		return
	}
	if seg == nil {
		seg = &DeblockSegmentation{}
	}
	d := &deblocker{
		planes:    planes,
		numPlanes: len(planes),
		bitDepth:  bitDepth,
		subX:      subX,
		subY:      subY,
		frameW:    frameWidth,
		frameH:    frameHeight,
		mi:        mi,
		lf:        lf,
		seg:       seg,
	}
	if d.numPlanes > MAX_PLANES {
		d.numPlanes = MAX_PLANES
	}
	for plane := 0; plane < d.numPlanes; plane++ {
		if plane != 0 && lf.Level[1+plane] == 0 {
			continue
		}
		for pass := 0; pass < 2; pass++ {
			rowStep, colStep := 1, 1
			if plane != 0 {
				rowStep = 1 << subY
				colStep = 1 << subX
			}
			for row := 0; row < mi.MiRows; row += rowStep {
				for col := 0; col < mi.MiCols; col += colStep {
					d.loopFilterEdge(plane, pass, row, col)
				}
			}
		}
	}
}

// miIndex clamps a mode info position into the grid. Section 7.14.2 forms
// row|subY and col|subX, which can step one block past the last row or column
// when MiRows or MiCols is odd on a subsampled plane.
func (d *deblocker) miIndex(row, col int) int {
	row = filtClip3(0, d.mi.MiRows-1, row)
	col = filtClip3(0, d.mi.MiCols-1, col)
	return row*d.mi.MiStride + col
}

func (d *deblocker) txSize(plane, row, col int) TxSize {
	sizes := d.mi.TxSizes[plane]
	if len(sizes) == 0 {
		return TX_4X4
	}
	stride := d.mi.TxStride[plane]
	if stride <= 0 {
		return TX_4X4
	}
	row = filtClip3(0, d.mi.TxRows[plane]-1, row)
	col = filtClip3(0, stride-1, col)
	i := row*stride + col
	if i < 0 || i >= len(sizes) {
		return TX_4X4
	}
	sz := sizes[i]
	if sz >= TX_SIZES_ALL {
		return TX_4X4
	}
	return sz
}

// loopFilterEdge is the edge loop filter process of section 7.14.2.
func (d *deblocker) loopFilterEdge(plane, pass, row, col int) {
	subX, subY := 0, 0
	if plane != 0 {
		subX, subY = d.subX, d.subY
	}
	dx, dy := 0, 0
	if pass == 0 {
		dx = 1
	} else {
		dy = 1
	}

	x := col * MI_SIZE
	y := row * MI_SIZE

	row |= subY
	col |= subX

	// onScreen: no filtering across the frame edge.
	if x >= d.frameW || y >= d.frameH {
		return
	}
	if pass == 0 && x == 0 {
		return
	}
	if pass == 1 && y == 0 {
		return
	}

	xP := x >> subX
	yP := y >> subY
	prevRow := row - (dy << subY)
	prevCol := col - (dx << subX)

	miIdx := d.miIndex(row, col)
	miSize := d.mi.MiSizes[miIdx]
	txSz := d.txSize(plane, row>>subY, col>>subX)
	prevTxSz := d.txSize(plane, prevRow>>subY, prevCol>>subX)
	skip := d.mi.Skips[miIdx]
	isIntra := d.mi.RefFrame0[miIdx] <= 0

	// get_plane_residual_size, 5.11.38.
	if miSize >= BLOCK_SIZES {
		return
	}
	planeSize := Subsampled_Size[miSize][subX][subY]
	if planeSize >= BLOCK_SIZES {
		return
	}

	isBlockEdge := false
	if pass == 0 {
		isBlockEdge = xP%Block_Width[planeSize] == 0
	} else {
		isBlockEdge = yP%Block_Height[planeSize] == 0
	}

	isTxEdge := false
	if pass == 0 {
		isTxEdge = xP%Tx_Width[txSz] == 0
	} else {
		isTxEdge = yP%Tx_Height[txSz] == 0
	}

	applyFilter := isTxEdge && (isBlockEdge || !skip || isIntra)

	filterSize := filterSizeProcess(txSz, prevTxSz, pass, plane)

	lvl, limit, blimit, thresh := d.adaptiveFilterStrength(row, col, plane, pass)
	if lvl == 0 {
		lvl, limit, blimit, thresh = d.adaptiveFilterStrength(prevRow, prevCol, plane, pass)
	}

	if !applyFilter || lvl <= 0 {
		return
	}
	for i := 0; i < MI_SIZE; i++ {
		d.sampleFiltering(xP+dy*i, yP+dx*i, plane, limit, blimit, thresh, dx, dy, filterSize)
	}
}

// filterSizeProcess is section 7.14.3.
func filterSizeProcess(txSz, prevTxSz TxSize, pass, plane int) int {
	var baseSize int
	if pass == 0 {
		baseSize = min(Tx_Width[prevTxSz], Tx_Width[txSz])
	} else {
		baseSize = min(Tx_Height[prevTxSz], Tx_Height[txSz])
	}
	if plane == 0 {
		return min(16, baseSize)
	}
	return min(8, baseSize)
}

// adaptiveFilterStrength is section 7.14.4.
func (d *deblocker) adaptiveFilterStrength(row, col, plane, pass int) (lvl, limit, blimit, thresh int) {
	idx := d.miIndex(row, col)
	segment := int(d.mi.SegmentIds[idx])
	ref := int(d.mi.RefFrame0[idx])
	mode := d.mi.YModes[idx]

	modeType := 0
	if mode >= NEARESTMV && mode != GLOBALMV && mode != GLOBAL_GLOBALMV {
		modeType = 1
	}

	deltaLF := 0
	if len(d.mi.DeltaLFs) > idx {
		if !d.lf.DeltaMulti {
			deltaLF = int(d.mi.DeltaLFs[idx][0])
		} else {
			i := pass
			if plane != 0 {
				i = plane + 1
			}
			deltaLF = int(d.mi.DeltaLFs[idx][i])
		}
	}

	lvl = d.getDeblockFilterLevel(segment, ref, modeType, deltaLF, plane, pass)

	sharpness := int(d.lf.Sharpness)
	shift := 0
	if sharpness > 4 {
		shift = 2
	} else if sharpness > 0 {
		shift = 1
	}
	if sharpness > 0 {
		limit = filtClip3(1, 9-sharpness, lvl>>shift)
	} else {
		limit = max(1, lvl>>shift)
	}
	blimit = 2*(lvl+2) + limit
	thresh = lvl >> 4
	return
}

// getDeblockFilterLevel is the adaptive filter strength selection process of
// section 7.14.5.
func (d *deblocker) getDeblockFilterLevel(segment, ref, modeType, deltaLF, plane, pass int) int {
	i := pass
	if plane != 0 {
		i = plane + 1
	}
	baseFilterLevel := filtClip3(0, MAX_LOOP_FILTER, deltaLF+int(d.lf.Level[i]))

	lvlSeg := baseFilterLevel
	feature := SEG_LVL_ALT_LF_Y_V + i
	if d.seg.Enabled && segment >= 0 && segment < MAX_SEGMENTS && feature < SEG_LVL_MAX &&
		d.seg.FeatureEnabled[segment][feature] {
		lvlSeg = int(d.seg.FeatureData[segment][feature]) + lvlSeg
		lvlSeg = filtClip3(0, MAX_LOOP_FILTER, lvlSeg)
	}
	if d.lf.DeltaEnabled {
		nShift := lvlSeg >> 5
		// INTRA_FRAME is 0; NONE (-1) never reaches here from a coded block.
		if ref <= 0 {
			lvlSeg += int(d.lf.RefDeltas[0]) << nShift
		} else if ref < TOTAL_REFS_PER_FRAME {
			lvlSeg += (int(d.lf.RefDeltas[ref]) << nShift) +
				(int(d.lf.ModeDeltas[modeType&1]) << nShift)
		}
		lvlSeg = filtClip3(0, MAX_LOOP_FILTER, lvlSeg)
	}
	return lvlSeg
}

// filterExtent gives how many samples the mask and filter read on the p side
// and on the q side for a given filterSize, so that an edge too close to the
// buffer edge can be dropped instead of reading out of range.
func filterExtent(filterSize, plane int) (neg, pos int) {
	switch {
	case filterSize == 4:
		return 2, 1
	case filterSize == 8 && plane != 0:
		return 3, 2
	case filterSize == 8:
		return 4, 3
	default:
		return 7, 6
	}
}

// sampleFiltering is section 7.14.6.1.
func (d *deblocker) sampleFiltering(x, y, plane, limit, blimit, thresh, dx, dy, filterSize int) {
	p := &d.planes[plane]
	neg, pos := filterExtent(filterSize, plane)
	// A plane allocated to whole 4x4 blocks always satisfies this; the check
	// exists so that a short buffer cannot cause an out of range access.
	if x-dx*neg < 0 || y-dy*neg < 0 || x+dx*pos >= p.Width || y+dy*pos >= p.Height {
		return
	}
	if x >= p.Width || y >= p.Height {
		return
	}

	hevMask, filterMask, flatMask, flatMask2 := d.filterMask(x, y, plane, limit, blimit, thresh, dx, dy, filterSize)
	if !filterMask {
		return
	}
	switch {
	case filterSize == 4 || !flatMask:
		d.narrowFilter(hevMask, x, y, plane, dx, dy)
	case filterSize == 8 || !flatMask2:
		d.wideFilter(x, y, plane, dx, dy, 3)
	default:
		d.wideFilter(x, y, plane, dx, dy, 4)
	}
}

// filterMask is section 7.14.6.2.
func (d *deblocker) filterMask(x, y, plane, limit, blimit, thresh, dx, dy, filterSize int) (hevMask, filterMask, flatMask, flatMask2 bool) {
	p := &d.planes[plane]
	q := func(n int) int { return p.filtAt(x+dx*n, y+dy*n) }
	pv := func(n int) int { return p.filtAt(x-dx*(n+1), y-dy*(n+1)) }

	q0, q1 := q(0), q(1)
	p0, p1 := pv(0), pv(1)

	shift := d.bitDepth - 8
	threshBd := thresh << shift
	hevMask = filtAbs(p1-p0) > threshBd || filtAbs(q1-q0) > threshBd

	filterLen := 16
	switch {
	case filterSize == 4:
		filterLen = 4
	case plane != 0:
		filterLen = 6
	case filterSize == 8:
		filterLen = 8
	}

	limitBd := limit << shift
	blimitBd := blimit << shift
	mask := false
	mask = mask || filtAbs(p1-p0) > limitBd
	mask = mask || filtAbs(q1-q0) > limitBd
	mask = mask || filtAbs(p0-q0)*2+filtAbs(p1-q1)/2 > blimitBd
	if filterLen >= 6 {
		mask = mask || filtAbs(pv(2)-p1) > limitBd
		mask = mask || filtAbs(q(2)-q1) > limitBd
	}
	if filterLen >= 8 {
		mask = mask || filtAbs(pv(3)-pv(2)) > limitBd
		mask = mask || filtAbs(q(3)-q(2)) > limitBd
	}
	filterMask = !mask

	thresholdBd := 1 << shift
	if filterSize >= 8 {
		m := false
		m = m || filtAbs(p1-p0) > thresholdBd
		m = m || filtAbs(q1-q0) > thresholdBd
		m = m || filtAbs(pv(2)-p0) > thresholdBd
		m = m || filtAbs(q(2)-q0) > thresholdBd
		if filterLen >= 8 {
			m = m || filtAbs(pv(3)-p0) > thresholdBd
			m = m || filtAbs(q(3)-q0) > thresholdBd
		}
		flatMask = !m
	}
	if filterSize >= 16 {
		m := false
		m = m || filtAbs(pv(6)-p0) > thresholdBd
		m = m || filtAbs(q(6)-q0) > thresholdBd
		m = m || filtAbs(pv(5)-p0) > thresholdBd
		m = m || filtAbs(q(5)-q0) > thresholdBd
		m = m || filtAbs(pv(4)-p0) > thresholdBd
		m = m || filtAbs(q(4)-q0) > thresholdBd
		flatMask2 = !m
	}
	return
}

// narrowFilter is section 7.14.6.3.
func (d *deblocker) narrowFilter(hevMask bool, x, y, plane, dx, dy int) {
	pl := &d.planes[plane]
	lo := -(1 << (d.bitDepth - 1))
	hi := (1 << (d.bitDepth - 1)) - 1
	clamp := func(v int) int { return filtClip3(lo, hi, v) }
	bias := 0x80 << (d.bitDepth - 8)

	q0 := pl.filtAt(x, y)
	q1 := pl.filtAt(x+dx, y+dy)
	p0 := pl.filtAt(x-dx, y-dy)
	p1 := pl.filtAt(x-dx*2, y-dy*2)

	ps1 := p1 - bias
	ps0 := p0 - bias
	qs0 := q0 - bias
	qs1 := q1 - bias

	filter := 0
	if hevMask {
		filter = clamp(ps1 - qs1)
	}
	filter = clamp(filter + 3*(qs0-ps0))
	filter1 := clamp(filter+4) >> 3
	filter2 := clamp(filter+3) >> 3
	oq0 := clamp(qs0-filter1) + bias
	op0 := clamp(ps0+filter2) + bias
	pl.filtPut(x, y, oq0)
	pl.filtPut(x-dx, y-dy, op0)
	if !hevMask {
		f := filtRound2(filter1, 1)
		oq1 := clamp(qs1-f) + bias
		op1 := clamp(ps1+f) + bias
		pl.filtPut(x+dx, y+dy, oq1)
		pl.filtPut(x-dx*2, y-dy*2, op1)
	}
}

// wideFilter is section 7.14.6.4.
func (d *deblocker) wideFilter(x, y, plane, dx, dy, log2Size int) {
	pl := &d.planes[plane]
	var n int
	switch {
	case log2Size == 4:
		n = 6
	case plane == 0:
		n = 3
	default:
		n = 2
	}
	n2 := 1
	if log2Size == 3 && plane == 0 {
		n2 = 0
	}

	// F must be complete before any sample is written back, because the taps
	// of later positions read samples that earlier positions overwrite.
	var f [12]int
	for i := -n; i < n; i++ {
		t := 0
		for j := -n; j <= n; j++ {
			p := filtClip3(-(n + 1), n, i+j)
			tap := 1
			if filtAbs(j) <= n2 {
				tap = 2
			}
			t += pl.filtAt(x+p*dx, y+p*dy) * tap
		}
		f[i+n] = filtRound2(t, log2Size)
	}
	for i := -n; i < n; i++ {
		pl.filtPut(x+i*dx, y+i*dy, f[i+n])
	}
}
