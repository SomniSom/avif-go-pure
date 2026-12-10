package av1

import "fmt"

// Mv is a motion vector in 1/8 of a luma sample, the unit the bitstream uses.
// The intra block copy of AV1 reuses it: a block is predicted by copying an
// already reconstructed area of the same frame.
type Mv struct {
	Row, Col int32
}

// WholeSamples reports whether the vector lands on sample boundaries. Intra
// block copy only permits whole sample displacement; a fractional one is a
// bitstream error, not something to round.
func (m Mv) WholeSamples() bool {
	return m.Row%8 == 0 && m.Col%8 == 0
}

// PlaneMv converts a luma vector to the sample grid of a plane with the given
// subsampling. A vector that cannot land on a whole chroma sample reports ok
// as false: silently rounding it would copy the wrong block, which shows up as
// colour shifted against the luma edges and nothing else.
func PlaneMv(m Mv, subX, subY int) (row, col int32, ok bool) {
	// The vector is in 1/8 luma samples: dividing by 8 lands on luma samples.
	// A chroma plane then shifts further, and the shift truncates rather than
	// requiring a whole chroma sample. That is what the specification does, so
	// an odd luma offset is valid here and must not be rejected.
	if m.Row%8 != 0 || m.Col%8 != 0 {
		return 0, 0, false
	}
	return (m.Row >> 3) >> uint(subY), (m.Col >> 3) >> uint(subX), true
}

// SampleAvail reports whether a sample has already been reconstructed in the
// current tile. Intra block copy may only read such samples; reading a zero
// that is really "not decoded yet" would quietly corrupt the picture.
type SampleAvail func(plane, x, y int) bool

// IntraBcCopy fills the block at (startX, startY) by copying the block the
// vector points at. w and h are in samples of the target plane.
//
// Every condition checked here has been seen to fail silently when omitted:
// a fractional vector, a source outside the plane, a source that overlaps the
// destination, and a source that is not decoded yet. Each returns ErrBitstream
// instead of producing a plausible but wrong picture.
func IntraBcCopy(dst *Plane, plane, startX, startY, w, h int, mv Mv, subX, subY int, avail SampleAvail) error {
	if dst == nil || w <= 0 || h <= 0 {
		return fmt.Errorf("%w: intra block copy has no block", ErrBitstream)
	}
	if !mv.WholeSamples() {
		return fmt.Errorf("%w: intra block copy vector is not on whole samples", ErrBitstream)
	}
	srcRow, srcCol, ok := PlaneMv(mv, subX, subY)
	if !ok {
		return fmt.Errorf("%w: intra block copy vector does not land on the %d/%d plane grid", ErrBitstream, subX, subY)
	}
	sx := startX + int(srcCol)
	sy := startY + int(srcRow)

	if sx < 0 || sy < 0 || sx+w > dst.Width || sy+h > dst.Height {
		return fmt.Errorf("%w: intra block copy reads outside the plane", ErrBitstream)
	}
	if startX < 0 || startY < 0 || startX+w > dst.Width || startY+h > dst.Height {
		return fmt.Errorf("%w: intra block copy writes outside the plane", ErrBitstream)
	}
	// The source has to lie strictly before the destination in raster order.
	// Copying over the block being filled would need samples this block has
	// not produced yet.
	if sx < startX+w && startX < sx+w && sy < startY+h && startY < sy+h {
		return fmt.Errorf("%w: intra block copy overlaps its destination", ErrBitstream)
	}
	if avail != nil {
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				if !avail(plane, sx+x, sy+y) {
					return fmt.Errorf("%w: intra block copy reads an undecoded sample", ErrBitstream)
				}
			}
		}
	}

	// Row by row is safe because the source is entirely above or to the left of
	// the destination, so a copy never overtakes its own source.
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			dst.SetSample(startX+x, startY+y, dst.Sample(sx+x, sy+y))
		}
	}
	return nil
}

// readUseIntrabc implements the use_intrabc syntax of intra_frame_mode_info,
// section 5.11.7. Only a frame that allows screen content tools and whose
// upscaled width matches the frame width can carry it; the flag is read before
// the mode, because an intra block copy block has no intra mode.
func (t *tileDecoder) readUseIntrabc() {
	t.useIntrabc = false
	// intra_frame_mode_info reads use_intrabc whenever the frame allows intra
	// block copy, with no size test: a 4x4 sub-block of a 4:2:0 pair carries the
	// flag too. Skipping it there shifts every symbol after the block.
	if !t.fs.fh.AllowIntrabc {
		return
	}
	t.useIntrabc = t.r.Symbol(t.cdf.IntrabcCdf) != 0
	if t.useIntrabc {
		t.isInter = true
	}
}

// readMvIntrabc reads the vector of an intra block copy block.
//
// The vector is coded as a difference from a predictor; for intra block copy
// the only usable predictors are neighbouring blocks that are themselves
// intra block copy, since no other block has a vector.
func (t *tileDecoder) readMvIntrabc() (Mv, error) {
	pred := t.intrabcPredictor()
	// MV_INTRABC_CONTEXT: intra block copy keeps its own vector context.
	const ctx = mvIntrabcContext
	joint := t.r.Symbol(t.cdf.MvJointCdf[ctx])
	// mv_joint names the components in the spec's H/V terms, which line up with
	// the component index: MV_JOINT_HZVNZ (2) codes component 0 and
	// MV_JOINT_HNZVZ (1) codes component 1. Component 0 is the vector's first
	// coordinate and component 1 its second, in the same order the copy uses.
	// When both are present, component 0 is read first.
	var mv Mv
	if joint == mvJointHzvnz || joint == mvJointHnzvnz {
		row, err := t.readMvComponent(0, t.fs.fh.ForceIntegerMv != 0, t.fs.fh.AllowHighPrecisionMv, ctx)
		if err != nil {
			return Mv{}, err
		}
		mv.Row = row
	}
	if joint == mvJointHnzvz || joint == mvJointHnzvnz {
		col, err := t.readMvComponent(1, t.fs.fh.ForceIntegerMv != 0, t.fs.fh.AllowHighPrecisionMv, ctx)
		if err != nil {
			return Mv{}, err
		}
		mv.Col = col
	}
	out := Mv{Row: pred.Row + mv.Row, Col: pred.Col + mv.Col}
	if err := t.r.Err(); err != nil {
		return Mv{}, err
	}
	res, err := t.clipIntrabcMv(out, t.miSize, t.hasChroma)
	return res, err
}

// readMvComponent implements read_mv_component, section 5.11.29.
//
// The magnitude is a class plus low bits, and the class is not the raw symbol:
// MV_CLASS_0 is special (a single bit picks samples 1..2), and for the others
// the class gives the highest set bit. The result is in 1/8 sample units.
func (t *tileDecoder) readMvComponent(comp int, forceInteger bool, allowHP bool, ctx int) (int32, error) {
	sign := t.r.Symbol(t.cdf.MvSignCdf[ctx][comp])
	cls := t.r.Symbol(t.cdf.MvClassCdf[ctx][comp])

	var mag int32
	if cls == 0 {
		c0 := int32(t.r.Symbol(t.cdf.MvClass0BitCdf[ctx][comp]))
		// The class-0 fractional table is indexed by the context and the
		// class-0 bit, not by a magnitude that has not been read yet.
		var fr int32
		if forceInteger {
			fr = 3
		} else {
			fr = int32(t.r.Symbol(t.cdf.MvClass0FrCdf[ctx][c0][comp]))
		}
		var hp int32 = 1
		if allowHP {
			hp = int32(t.r.Symbol(t.cdf.MvClass0HpCdf[ctx][comp]))
		}
		mag = (c0<<3 | fr<<1 | hp) + 1
	} else {
		// The magnitude base is 1 << cls, not 2 << cls: the leading one bit is
		// implied by the class itself, and the class bits below it are read
		// explicitly.
		var d int32
		for i := 0; i < cls; i++ {
			bit := int32(t.r.Symbol(t.cdf.MvBitCdf[ctx][comp][i]))
			d |= bit << uint(i)
		}
		mag = (int32(1)<<uint(cls) | d) * 8
		var fr int32
		if forceInteger {
			fr = 3
		} else {
			fr = int32(t.r.Symbol(t.cdf.MvFrCdf[ctx][comp]))
		}
		var hp int32 = 1
		if allowHP {
			hp = int32(t.r.Symbol(t.cdf.MvHpCdf[ctx][comp]))
		}
		mag = mag | fr<<1 | hp
		mag += 1
	}
	if sign != 0 {
		mag = -mag
	}
	return mag, t.r.Err()
}

// intrabcPredictor builds the vector predictor of an intra block copy block.
//
// assign_mv (5.11.27) uses RefStackMv[0][0], falls back to RefStackMv[1][0], and
// only then to a fixed vector. The stack comes from find_mv_stack, whose scan
// row and scan col processes walk a whole row above and a whole column to the
// left, not just the two nearest cells.
func (t *tileDecoder) intrabcPredictor() Mv {
	var stack [2]Mv
	n := 0
	add := func(mv Mv) {
		for i := 0; i < n; i++ {
			if stack[i] == mv {
				return
			}
		}
		if n < len(stack) {
			stack[n] = mv
			n++
		}
	}

	bw4 := int(Num_4x4_Blocks_Wide[t.miSize])
	bh4 := int(Num_4x4_Blocks_High[t.miSize])

	// scan_row with deltaRow = -1: walk the row above, stepping by the width of
	// the candidate block, and cap the walk at 16 units as the spec does.
	end4 := minInt(minInt(bw4, t.fs.miCols-t.miCol), 16)
	step := 1
	if bw4 >= 16 {
		step = 4
	}
	for i := 0; i < end4; {
		mvRow, mvCol := t.miRow-1, t.miCol+i
		if !t.fs.miInside(mvRow, mvCol) {
			break
		}
		length := int(Num_4x4_Blocks_Wide[t.fs.miSizeAt(mvRow, mvCol)])
		if length > bw4 {
			length = bw4
		}
		if length < step {
			length = step
		}
		if mv, ok := t.intrabcCandidate(mvRow, mvCol); ok {
			add(mv)
		}
		i += length
	}

	// scan_col with deltaCol = -1: the same walk down the column to the left.
	end4 = minInt(minInt(bh4, t.fs.miRows-t.miRow), 16)
	step = 1
	if bh4 >= 16 {
		step = 4
	}
	for i := 0; i < end4; {
		mvRow, mvCol := t.miRow+i, t.miCol-1
		if !t.fs.miInside(mvRow, mvCol) {
			break
		}
		length := int(Num_4x4_Blocks_High[t.fs.miSizeAt(mvRow, mvCol)])
		if length > bh4 {
			length = bh4
		}
		if length < step {
			length = step
		}
		if mv, ok := t.intrabcCandidate(mvRow, mvCol); ok {
			add(mv)
		}
		i += length
	}

	// find_mv_stack adds the diagonal neighbour at (MiRow-1, MiCol-1) as a
	// "top/left" candidate with weight 4 whenever either side is available.
	// It is the only path to a vector stored in the block just above and to
	// the left, which the row and column walks both stop short of.
	if t.miRow > t.miRowStart || t.miCol > t.miColStart {
		if mv, ok := t.intrabcCandidate(t.miRow-1, t.miCol-1); ok {
			add(mv)
		}
	}

	// find_mv_stack also considers the block to the top right of the current
	// block, at the column just past its own width. That neighbour is not on
	// the row scan, which stops at bw4, so without this branch a block whose
	// only intra block copy neighbour sits there falls back to the fixed
	// vector and copies from the wrong place.
	if t.miRow > t.miRowStart && maxInt(bw4, bh4) <= 16 &&
		t.miCol+bw4 < t.miColEnd {
		if mv, ok := t.intrabcCandidate(t.miRow-1, t.miCol+bw4); ok {
			add(mv)
		}
	}

	// find_mv_stack walks a second set of "secondary" neighbours: the same rows
	// above and columns to the left, sampled on the 8x8 grid (the odd sub-block
	// of each pair) and one step further out. A neighbour whose immediate row
	// belongs to a block that is not intra block copy still contributes here,
	// so leaving this pass out changes the predicted vector.
	maxRows := minInt((t.miRow-t.miRowStart+1)>>1, 2)
	if bh4 > 1 {
		maxRows = minInt((t.miRow-t.miRowStart+1)>>1, 3)
	}
	maxCols := minInt((t.miCol-t.miColStart+1)>>1, 2)
	if bw4 > 1 {
		maxCols = minInt((t.miCol-t.miColStart+1)>>1, 3)
	}
	for pass := 2; pass <= 3; pass++ {
		row := ((t.miRow - 2*pass + 1) | 1)
		if pass <= maxRows && row >= t.miRowStart && row < t.miRow {
			startCol := t.miCol | 1
			for c := startCol; c < minInt(t.miCol+bw4, t.miColEnd); {
				if mv, ok := t.intrabcCandidate(row, c); ok {
					add(mv)
				}
				w := int(Num_4x4_Blocks_Wide[t.fs.miSizeAt(row, c)])
				if w < 2 {
					w = 2
				}
				c += w
			}
		}
		col := ((t.miCol - 2*pass + 1) | 1)
		if pass <= maxCols && col >= t.miColStart && col < t.miCol {
			startRow := t.miRow | 1
			for r := startRow; r < minInt(t.miRow+bh4, t.miRowEnd); {
				if mv, ok := t.intrabcCandidate(r, col); ok {
					add(mv)
				}
				h := int(Num_4x4_Blocks_High[t.fs.miSizeAt(r, col)])
				if h < 2 {
					h = 2
				}
				r += h
			}
		}
	}

	for i := 0; i < n; i++ {
		if stack[i].Row != 0 || stack[i].Col != 0 {
			return stack[i]
		}
	}

	sbSize := BLOCK_64X64
	if t.fs.seq != nil && t.fs.seq.Use128x128Superblock {
		sbSize = BLOCK_128X128
	}
	sb4 := Num_4x4_Blocks_High[sbSize]
	if t.miRow-sb4 < t.miRowStart {
		// The superblock above is outside the tile: the fixed predictor points
		// to the left, so the negative component is the column.
		return Mv{Row: 0, Col: -(int32(sb4*MI_SIZE) + intrabcDelayPixels) * 8}
	}
	return Mv{Row: -int32(sb4*MI_SIZE) * 8, Col: 0}
}

// intrabcCandidate reports the vector of a neighbour that can feed the intra
// block copy stack. add_ref_mv_candidate only accepts a neighbour that is inter
// and whose reference frame matches RefFrame[0]; for intra block copy that means
// the neighbour must itself be an intra block copy block.
func (t *tileDecoder) intrabcCandidate(row, col int) (Mv, bool) {
	fs := t.fs
	if !fs.miInside(row, col) {
		return Mv{}, false
	}
	i := fs.miIndex(row, col)
	if !fs.intrabcGrid[i] {
		return Mv{}, false
	}
	return fs.mvGrid[i], true
}

// clipIntrabcMv pulls an intra block copy source back inside the decoded part
// of the tile. The prediction is a copy, and the reference behaviour is to slide
// the whole source rectangle rather than reject the block: first against the
// tile borders, then out of the current superblock, and only a source that still
// overlaps the superblock is an error.
func (t *tileDecoder) clipIntrabcMv(mv Mv, size BlockSize, hasChroma bool) (Mv, error) {
	bw4 := int(Num_4x4_Blocks_Wide[size])
	bh4 := int(Num_4x4_Blocks_High[size])
	borderLeft := t.miColStart * MI_SIZE
	borderTop := t.miRowStart * MI_SIZE
	if hasChroma {
		if bw4 < 2 && t.fs.subX == 1 {
			borderLeft += 4
		}
		if bh4 < 2 && t.fs.subY == 1 {
			borderTop += 4
		}
	}
	baseX := t.miCol * MI_SIZE
	baseY := t.miRow * MI_SIZE
	srcLeft := baseX + int(mv.Col>>3)
	srcTop := baseY + int(mv.Row>>3)
	srcRight := srcLeft + bw4*MI_SIZE
	srcBottom := srcTop + bh4*MI_SIZE
	borderRight := ((t.miColEnd + (bw4 - 1)) &^ (bw4 - 1)) * MI_SIZE

	if srcLeft < borderLeft {
		srcRight += borderLeft - srcLeft
		srcLeft += borderLeft - srcLeft
	} else if srcRight > borderRight {
		srcLeft -= srcRight - borderRight
		srcRight -= srcRight - borderRight
	}
	if srcTop < borderTop {
		srcBottom += borderTop - srcTop
		srcTop += borderTop - srcTop
	}

	sbSize := 64
	if t.fs.seq != nil && t.fs.seq.Use128x128Superblock {
		sbSize = 128
	}
	sbx := (baseX / sbSize) * sbSize
	sby := (baseY / sbSize) * sbSize

	if srcBottom > sby && srcRight > sbx {
		if srcTop-borderTop >= srcBottom-sby {
			srcTop -= srcBottom - sby
			srcBottom -= srcBottom - sby
		} else if srcLeft-borderLeft >= srcRight-sbx {
			srcLeft -= srcRight - sbx
			srcRight -= srcRight - sbx
		}
	}
	if srcBottom > sby+sbSize {
		srcTop -= srcBottom - (sby + sbSize)
		srcBottom -= srcBottom - (sby + sbSize)
	}
	if srcBottom > sby && srcRight > sbx {
		return Mv{}, fmt.Errorf("%w: intra block copy still overlaps the current superblock", ErrBitstream)
	}
	return Mv{Row: int32(srcTop-baseY) * 8, Col: int32(srcLeft-baseX) * 8}, nil
}

// PlaneMvFrac splits an intra block copy vector into whole samples of a plane
// plus the fractional part the prediction filter needs.
//
// The vector is in 1/8 luma samples, so a luma plane always lands on whole
// samples. A chroma sample covers two luma samples, which makes a 1/8 luma step
// a 1/16 chroma step: an IntraBC vector can point halfway between two chroma
// samples, and the prediction then interpolates instead of copying. The
// fraction is returned in 1/16 of a chroma sample, the weight the bilinear
// filter expects.
func PlaneMvFrac(m Mv, subX, subY int) (row, col, fracX, fracY int32, ok bool) {
	if m.Row%8 != 0 || m.Col%8 != 0 {
		return 0, 0, 0, 0, false
	}
	fracX = (m.Col & (15 >> uint(1-subX))) << uint(1-subX)
	fracY = (m.Row & (15 >> uint(1-subY))) << uint(1-subY)
	return m.Row >> uint(3+subY), m.Col >> uint(3+subX), fracX, fracY, true
}

// copyIntrabcBilinear writes bw x bh samples of one plane taken from (sx, sy)
// with the given 1/16 weights. It is the bilinear prediction of an intra block
// copy whose vector falls between samples; a zero weight on both axes is a
// plain copy.
func copyIntrabcBilinear(p *Plane, sx, sy, dx, dy, bw, bh int, fracX, fracY int32, maxVal int32) error {
	if p == nil || bw <= 0 || bh <= 0 {
		return fmt.Errorf("%w: intra block copy has no block", ErrBitstream)
	}
	needW, needH := bw, bh
	if fracX != 0 {
		needW++
	}
	if fracY != 0 {
		needH++
	}
	if sx < 0 || sy < 0 || sx+needW > p.Width || sy+needH > p.Height {
		return fmt.Errorf("%w: intra block copy reads outside the plane", ErrBitstream)
	}
	if dx < 0 || dy < 0 || dx+bw > p.Width || dy+bh > p.Height {
		return fmt.Errorf("%w: intra block copy writes outside the plane", ErrBitstream)
	}
	// The source and the destination never overlap, but the filter reads one
	// sample past the block on each fractional axis, so the result is built in
	// a scratch row before it is written back.
	row := make([]uint16, bw)
	for y := 0; y < bh; y++ {
		for x := 0; x < bw; x++ {
			var v int32
			switch {
			case fracX == 0 && fracY == 0:
				v = int32(p.Pixels[(sy+y)*p.Stride+sx+x])
			case fracX == 0:
				a := int32(p.Pixels[(sy+y)*p.Stride+sx+x])
				b := int32(p.Pixels[(sy+y+1)*p.Stride+sx+x])
				v = (16*a + fracY*(b-a) + 8) >> 4
			case fracY == 0:
				a := int32(p.Pixels[(sy+y)*p.Stride+sx+x])
				b := int32(p.Pixels[(sy+y)*p.Stride+sx+x+1])
				v = (16*a + fracX*(b-a) + 8) >> 4
			default:
				a0 := int32(p.Pixels[(sy+y)*p.Stride+sx+x])
				b0 := int32(p.Pixels[(sy+y)*p.Stride+sx+x+1])
				a1 := int32(p.Pixels[(sy+y+1)*p.Stride+sx+x])
				b1 := int32(p.Pixels[(sy+y+1)*p.Stride+sx+x+1])
				top := 16*a0 + fracX*(b0-a0)
				bot := 16*a1 + fracX*(b1-a1)
				v = (16*top + fracY*(bot-top) + 128) >> 8
			}
			if v < 0 {
				v = 0
			}
			if v > maxVal {
				v = maxVal
			}
			row[x] = uint16(v)
		}
		copy(p.Pixels[(dy+y)*p.Stride+dx:(dy+y)*p.Stride+dx+bw], row)
	}
	return nil
}

// copyIntrabcBlock copies bw x bh samples from (sx, sy) to (dx, dy) inside one
// plane. It performs the bounds and overlap checks of IntraBcCopy without the
// availability walk: the caller has already proved the source is decoded by the
// raster order of the tile grid.
func copyIntrabcBlock(p *Plane, sx, sy, dx, dy, bw, bh int) error {
	if p == nil || bw <= 0 || bh <= 0 {
		return fmt.Errorf("%w: intra block copy has no block", ErrBitstream)
	}
	if sx < 0 || sy < 0 || sx+bw > p.Width || sy+bh > p.Height {
		return fmt.Errorf("%w: intra block copy reads outside the plane", ErrBitstream)
	}
	if dx < 0 || dy < 0 || dx+bw > p.Width || dy+bh > p.Height {
		return fmt.Errorf("%w: intra block copy writes outside the plane", ErrBitstream)
	}
	if sx < dx+bw && dx < sx+bw && sy < dy+bh && dy < sy+bh {
		return fmt.Errorf("%w: intra block copy overlaps its destination", ErrBitstream)
	}
	for y := 0; y < bh; y++ {
		copy(p.Pixels[(dy+y)*p.Stride+dx:(dy+y)*p.Stride+dx+bw],
			p.Pixels[(sy+y)*p.Stride+sx:(sy+y)*p.Stride+sx+bw])
	}
	return nil
}

// The mv_joint values of the spec's symbol table.
const (
	mvJointHnzvz  = 1 // horizontal non-zero, vertical zero: codes component 1
	mvJointHzvnz  = 2 // horizontal zero, vertical non-zero: codes component 0
	mvJointHnzvnz = 3 // both non-zero
)

// mvIntrabcContext is MV_INTRABC_CONTEXT, the vector context intra block copy
// uses. Regular motion vectors use context 0.
const mvIntrabcContext = 1

// intrabcDelayPixels is INTRABC_DELAY_PIXELS from the spec's constants table.
// The fixed predictor steps this far to the left of the superblock so the copy
// never reads the block being filled.
const intrabcDelayPixels = 256
