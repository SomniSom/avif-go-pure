package av1

// Coefficient parsing: the coeffs() syntax of section 5.11.39 together with the
// transform type syntax of 5.11.47, the scan selection of 5.11.41, and every CDF
// context derivation those need from section 8.3.
//
// The entry point is ReadCoeffs. Its signature is fixed for the tile decoder:
//
//	func ReadCoeffs(r *entropy.Reader, cdf *CDFContext, s *CoeffState,
//		b *CoeffBlock, quant []int32, stride int) (eob, culLevel int, txType TxType, err error)
//
// quant is the caller's coefficient buffer for this transform block, written in
// raster order with the given stride. It is fully zeroed on every call, so the
// caller may reuse one buffer. txType is PlaneTxType, which for plane 0 is also
// the value transform_type assigns to TxTypes over the whole block.

import (
	"errors"
	"fmt"

	"github.com/SeriousBug/avif-go-pure/internal/av1/entropy"
	"github.com/SeriousBug/avif-go-pure/internal/av1/tables"
)

// ErrCoeffs reports a bitstream that drove the coefficient parser outside the
// ranges section 5.11.39 permits.
var ErrCoeffs = errors.New("av1: invalid coefficient data")

const coeffMaxPlanes = 3

// CoeffState holds the entropy contexts that coeffs() reads and updates: the
// above/left level and DC contexts of 5.11.39, plus the frame dimensions that
// section 8.3 uses to bound the neighbour scans.
//
// Indices are absolute 4x4 units in each plane's (possibly subsampled) grid, so
// one CoeffState covers a whole tile. Tiles decoded independently need one each.
type CoeffState struct {
	numPlanes int
	subX      int
	subY      int

	// maxX4/maxY4 are MiCols/MiRows shifted for the plane, the bounds the
	// neighbour loops of 8.3 test against.
	maxX4 [coeffMaxPlanes]int
	maxY4 [coeffMaxPlanes]int

	aboveLevel [coeffMaxPlanes][]uint8
	aboveDc    [coeffMaxPlanes][]uint8
	leftLevel  [coeffMaxPlanes][]uint8
	leftDc     [coeffMaxPlanes][]uint8
}

// contextPad covers the write loops at the end of coeffs(), which run over the
// full transform block and are not clipped to the frame edge.
const contextPad = 32

// NewCoeffState allocates the contexts for a tile. miCols and miRows are the
// frame dimensions in 4x4 luma units (MiCols, MiRows), not tile-relative.
func NewCoeffState(numPlanes, miCols, miRows, subX, subY int) *CoeffState {
	if numPlanes < 1 {
		numPlanes = 1
	}
	if numPlanes > coeffMaxPlanes {
		numPlanes = coeffMaxPlanes
	}
	s := &CoeffState{numPlanes: numPlanes, subX: subX, subY: subY}
	for plane := 0; plane < numPlanes; plane++ {
		sx, sy := 0, 0
		if plane > 0 {
			sx, sy = subX, subY
		}
		w := (miCols >> sx) + contextPad
		h := (miRows >> sy) + contextPad
		s.maxX4[plane] = miCols >> sx
		s.maxY4[plane] = miRows >> sy
		s.aboveLevel[plane] = make([]uint8, w)
		s.aboveDc[plane] = make([]uint8, w)
		s.leftLevel[plane] = make([]uint8, h)
		s.leftDc[plane] = make([]uint8, h)
	}
	return s
}

// ClearAbove implements clear_above_context, called at the start of each tile
// (5.11.2).
func (s *CoeffState) ClearAbove() {
	for plane := 0; plane < s.numPlanes; plane++ {
		clearU8(s.aboveLevel[plane])
		clearU8(s.aboveDc[plane])
	}
}

// ClearLeft implements clear_left_context, called at the start of each
// superblock row (5.11.2).
func (s *CoeffState) ClearLeft() {
	for plane := 0; plane < s.numPlanes; plane++ {
		clearU8(s.leftLevel[plane])
		clearU8(s.leftDc[plane])
	}
}

// ResetBlockContext implements reset_block_context (5.11.5). bw4 and bh4 are the
// block dimensions in luma 4x4 units.
func (s *CoeffState) ResetBlockContext(miRow, miCol, bw4, bh4 int, hasChroma bool) {
	planes := 1
	if hasChroma {
		planes = 3
	}
	if planes > s.numPlanes {
		planes = s.numPlanes
	}
	for plane := 0; plane < planes; plane++ {
		sx, sy := 0, 0
		if plane > 0 {
			sx, sy = s.subX, s.subY
		}
		for i := miCol >> sx; i < (miCol+bw4)>>sx; i++ {
			if i >= 0 && i < len(s.aboveLevel[plane]) {
				s.aboveLevel[plane][i] = 0
				s.aboveDc[plane][i] = 0
			}
		}
		for i := miRow >> sy; i < (miRow+bh4)>>sy; i++ {
			if i >= 0 && i < len(s.leftLevel[plane]) {
				s.leftLevel[plane][i] = 0
				s.leftDc[plane][i] = 0
			}
		}
	}
}

func clearU8(b []uint8) {
	for i := range b {
		b[i] = 0
	}
}

// CoeffBlock describes one transform block to ReadCoeffs.
type CoeffBlock struct {
	// Plane is 0, 1 or 2.
	Plane int
	// X4, Y4 are startX>>2 and startY>>2: the block position in 4x4 units of
	// this plane's grid.
	X4, Y4 int
	// MiRow, MiCol locate the containing mode info block in luma 4x4 units.
	// Only compute_tx_type for inter chroma reads them (5.11.40).
	MiRow, MiCol int
	// TxSz is the transform size of this block.
	TxSz TxSize
	// BlockSize is MiSize.
	BlockSize BlockSize
	// SubX, SubY are subsampling_x and subsampling_y.
	SubX, SubY int

	IsInter      bool
	Lossless     bool
	ReducedTxSet bool

	YMode  PredictionMode
	UVMode PredictionMode

	// UseFilterIntra and FilterIntraMode select intraDir for the intra_tx_type
	// CDF (8.3).
	UseFilterIntra  bool
	FilterIntraMode int

	// SegQIndex is get_qindex(1, segment_id) when segmentation is enabled and
	// base_q_idx otherwise, the value transform_type tests against 0 (5.11.47).
	SegQIndex int

	// TxTypeAt returns TxTypes[row][col] in luma 4x4 units. compute_tx_type
	// needs it only for inter chroma blocks; it may be nil otherwise.
	TxTypeAt func(row, col int) TxType
}

// txTypeIntraInvSet1 and the tables below invert the transform type symbols,
// section 5.11.47.
var (
	txTypeIntraInvSet1 = [7]TxType{IDTX, DCT_DCT, V_DCT, H_DCT, ADST_ADST, ADST_DCT, DCT_ADST}
	txTypeIntraInvSet2 = [5]TxType{IDTX, DCT_DCT, ADST_ADST, ADST_DCT, DCT_ADST}
	txTypeInterInvSet1 = [16]TxType{
		IDTX, V_DCT, H_DCT, V_ADST, H_ADST, V_FLIPADST, H_FLIPADST,
		DCT_DCT, ADST_DCT, DCT_ADST, FLIPADST_DCT, DCT_FLIPADST, ADST_ADST,
		FLIPADST_FLIPADST, ADST_FLIPADST, FLIPADST_ADST,
	}
	txTypeInterInvSet2 = [12]TxType{
		IDTX, V_DCT, H_DCT, DCT_DCT, ADST_DCT, DCT_ADST, FLIPADST_DCT,
		DCT_FLIPADST, ADST_ADST, FLIPADST_FLIPADST, ADST_FLIPADST, FLIPADST_ADST,
	}
	txTypeInterInvSet3 = [2]TxType{IDTX, DCT_DCT}
)

// coeffBasePosCtxOffset is Coeff_Base_Pos_Ctx_Offset of section 8.3.
var coeffBasePosCtxOffset = [3]int{
	SIG_COEF_CONTEXTS_2D,
	SIG_COEF_CONTEXTS_2D + 5,
	SIG_COEF_CONTEXTS_2D + 10,
}

// magRefOffsetWithTxClass is Mag_Ref_Offset_With_Tx_Class of section 8.3,
// indexed by [txClass][idx][row/col].
var magRefOffsetWithTxClass = [3][3][2]int{
	{{0, 1}, {1, 0}, {1, 1}},
	{{0, 1}, {1, 0}, {0, 2}},
	{{0, 1}, {1, 0}, {2, 0}},
}

// getTxClass implements get_tx_class, section 8.3.
func getTxClass(txType TxType) TxClass {
	switch txType {
	case V_DCT, V_ADST, V_FLIPADST:
		return TX_CLASS_VERT
	case H_DCT, H_ADST, H_FLIPADST:
		return TX_CLASS_HORIZ
	}
	return TX_CLASS_2D
}

// getTxSet implements get_tx_set, section 5.11.48.
func getTxSet(txSz TxSize, isInter, reducedTxSet bool) TxSet {
	txSzSqr := Tx_Size_Sqr[txSz]
	txSzSqrUp := Tx_Size_Sqr_Up[txSz]
	if txSzSqrUp > TX_32X32 {
		return TX_SET_DCTONLY
	}
	if isInter {
		if reducedTxSet || txSzSqrUp == TX_32X32 {
			return TX_SET_INTER_3
		}
		if txSzSqr == TX_16X16 {
			return TX_SET_INTER_2
		}
		return TX_SET_INTER_1
	}
	if txSzSqrUp == TX_32X32 {
		return TX_SET_DCTONLY
	}
	if reducedTxSet || txSzSqr == TX_16X16 {
		return TX_SET_INTRA_2
	}
	return TX_SET_INTRA_1
}

// isTxTypeInSet implements is_tx_type_in_set, section 5.11.40.
func isTxTypeInSet(txSet TxSet, txType TxType, isInter bool) bool {
	if txType < 0 || int(txType) >= TX_TYPES {
		return false
	}
	if isInter {
		if int(txSet) >= len(tables.Tx_Type_In_Set_Inter) {
			return false
		}
		return tables.Tx_Type_In_Set_Inter[txSet][txType] != 0
	}
	if int(txSet) >= len(tables.Tx_Type_In_Set_Intra) {
		return false
	}
	return tables.Tx_Type_In_Set_Intra[txSet][txType] != 0
}

// computeTxType implements compute_tx_type, section 5.11.40. blockTxType is the
// value transform_type stored for this block, which stands in for
// TxTypes[blockY][blockX] on plane 0.
func computeTxType(b *CoeffBlock, blockTxType TxType) TxType {
	if b.Lossless || Tx_Size_Sqr_Up[b.TxSz] > TX_32X32 {
		return DCT_DCT
	}
	txSet := getTxSet(b.TxSz, b.IsInter, b.ReducedTxSet)
	if b.Plane == 0 {
		return blockTxType
	}
	if b.IsInter {
		if b.TxTypeAt == nil {
			return DCT_DCT
		}
		x4 := b.MiCol
		if v := b.X4 << b.SubX; v > x4 {
			x4 = v
		}
		y4 := b.MiRow
		if v := b.Y4 << b.SubY; v > y4 {
			y4 = v
		}
		txType := b.TxTypeAt(y4, x4)
		if !isTxTypeInSet(txSet, txType, true) {
			return DCT_DCT
		}
		return txType
	}
	if int(b.UVMode) >= len(tables.Mode_To_Txfm) {
		return DCT_DCT
	}
	txType := TxType(tables.Mode_To_Txfm[b.UVMode])
	if !isTxTypeInSet(txSet, txType, false) {
		return DCT_DCT
	}
	return txType
}

// getMrowScan, getMcolScan and getDefaultScan implement section 5.11.41.
func getMrowScan(txSz TxSize) []uint16 {
	switch txSz {
	case TX_4X4:
		return tables.Mrow_Scan_4x4[:]
	case TX_4X8:
		return tables.Mrow_Scan_4x8[:]
	case TX_8X4:
		return tables.Mrow_Scan_8x4[:]
	case TX_8X8:
		return tables.Mrow_Scan_8x8[:]
	case TX_8X16:
		return tables.Mrow_Scan_8x16[:]
	case TX_16X8:
		return tables.Mrow_Scan_16x8[:]
	case TX_16X16:
		return tables.Mrow_Scan_16x16[:]
	case TX_4X16:
		return tables.Mrow_Scan_4x16[:]
	}
	return tables.Mrow_Scan_16x4[:]
}

func getMcolScan(txSz TxSize) []uint16 {
	switch txSz {
	case TX_4X4:
		return tables.Mcol_Scan_4x4[:]
	case TX_4X8:
		return tables.Mcol_Scan_4x8[:]
	case TX_8X4:
		return tables.Mcol_Scan_8x4[:]
	case TX_8X8:
		return tables.Mcol_Scan_8x8[:]
	case TX_8X16:
		return tables.Mcol_Scan_8x16[:]
	case TX_16X8:
		return tables.Mcol_Scan_16x8[:]
	case TX_16X16:
		return tables.Mcol_Scan_16x16[:]
	case TX_4X16:
		return tables.Mcol_Scan_4x16[:]
	}
	return tables.Mcol_Scan_16x4[:]
}

func getDefaultScan(txSz TxSize) []uint16 {
	switch txSz {
	case TX_4X4:
		return tables.Default_Scan_4x4[:]
	case TX_4X8:
		return tables.Default_Scan_4x8[:]
	case TX_8X4:
		return tables.Default_Scan_8x4[:]
	case TX_8X8:
		return tables.Default_Scan_8x8[:]
	case TX_8X16:
		return tables.Default_Scan_8x16[:]
	case TX_16X8:
		return tables.Default_Scan_16x8[:]
	case TX_16X16:
		return tables.Default_Scan_16x16[:]
	case TX_16X32:
		return tables.Default_Scan_16x32[:]
	case TX_32X16:
		return tables.Default_Scan_32x16[:]
	case TX_4X16:
		return tables.Default_Scan_4x16[:]
	case TX_16X4:
		return tables.Default_Scan_16x4[:]
	case TX_8X32:
		return tables.Default_Scan_8x32[:]
	case TX_32X8:
		return tables.Default_Scan_32x8[:]
	}
	return tables.Default_Scan_32x32[:]
}

// getScan implements get_scan, section 5.11.41. The 64-point transforms code
// only the top left 32x32, so their scans address the adjusted transform size.
func getScan(txSz TxSize, planeTxType TxType) []uint16 {
	if txSz == TX_16X64 {
		return tables.Default_Scan_16x32[:]
	}
	if txSz == TX_64X16 {
		return tables.Default_Scan_32x16[:]
	}
	if Tx_Size_Sqr_Up[txSz] == TX_64X64 {
		return tables.Default_Scan_32x32[:]
	}
	if planeTxType == IDTX {
		return getDefaultScan(txSz)
	}
	switch planeTxType {
	case V_DCT, V_ADST, V_FLIPADST:
		return getMrowScan(txSz)
	case H_DCT, H_ADST, H_FLIPADST:
		return getMcolScan(txSz)
	}
	return getDefaultScan(txSz)
}

// getTxbSkipCtx derives the all_zero context of section 8.3.
func getTxbSkipCtx(s *CoeffState, b *CoeffBlock) int {
	plane := b.Plane
	maxX4 := s.maxX4[plane]
	maxY4 := s.maxY4[plane]

	w := Tx_Width[b.TxSz]
	h := Tx_Height[b.TxSz]
	w4 := w >> 2
	h4 := h >> 2

	sx, sy := 0, 0
	if plane > 0 {
		sx, sy = b.SubX, b.SubY
	}
	bsize := Subsampled_Size[b.BlockSize][sx][sy]
	bw, bh := 0, 0
	if int(bsize) < BLOCK_SIZES {
		bw = Block_Width[bsize]
		bh = Block_Height[bsize]
	}

	aboveLevel := s.aboveLevel[plane]
	leftLevel := s.leftLevel[plane]
	aboveDc := s.aboveDc[plane]
	leftDc := s.leftDc[plane]

	if plane == 0 {
		top, left := 0, 0
		for k := 0; k < w4; k++ {
			i := b.X4 + k
			if i < maxX4 && i >= 0 && i < len(aboveLevel) {
				if v := int(aboveLevel[i]); v > top {
					top = v
				}
			}
		}
		for k := 0; k < h4; k++ {
			i := b.Y4 + k
			if i < maxY4 && i >= 0 && i < len(leftLevel) {
				if v := int(leftLevel[i]); v > left {
					left = v
				}
			}
		}
		if top > 255 {
			top = 255
		}
		if left > 255 {
			left = 255
		}
		switch {
		case bw == w && bh == h:
			return 0
		case top == 0 && left == 0:
			return 1
		case top == 0 || left == 0:
			m := top
			if left > m {
				m = left
			}
			if m > 3 {
				return 3
			}
			return 2
		}
		mx, mn := top, left
		if left > mx {
			mx, mn = left, top
		}
		if mx <= 3 {
			return 4
		}
		if mn <= 3 {
			return 5
		}
		return 6
	}

	above, left := 0, 0
	for i := 0; i < w4; i++ {
		k := b.X4 + i
		if k < maxX4 && k >= 0 && k < len(aboveLevel) {
			above |= int(aboveLevel[k])
			above |= int(aboveDc[k])
		}
	}
	for i := 0; i < h4; i++ {
		k := b.Y4 + i
		if k < maxY4 && k >= 0 && k < len(leftLevel) {
			left |= int(leftLevel[k])
			left |= int(leftDc[k])
		}
	}
	ctx := 7
	if above != 0 {
		ctx++
	}
	if left != 0 {
		ctx++
	}
	if bw*bh > w*h {
		ctx += 3
	}
	return ctx
}

// getDcSignCtx derives the dc_sign context of section 8.3.
func getDcSignCtx(s *CoeffState, b *CoeffBlock) int {
	plane := b.Plane
	w4 := Tx_Width[b.TxSz] >> 2
	h4 := Tx_Height[b.TxSz] >> 2
	aboveDc := s.aboveDc[plane]
	leftDc := s.leftDc[plane]

	dcSign := 0
	for k := 0; k < w4; k++ {
		i := b.X4 + k
		if i < s.maxX4[plane] && i >= 0 && i < len(aboveDc) {
			switch aboveDc[i] {
			case 1:
				dcSign--
			case 2:
				dcSign++
			}
		}
	}
	for k := 0; k < h4; k++ {
		i := b.Y4 + k
		if i < s.maxY4[plane] && i >= 0 && i < len(leftDc) {
			switch leftDc[i] {
			case 1:
				dcSign--
			case 2:
				dcSign++
			}
		}
	}
	if dcSign < 0 {
		return 1
	}
	if dcSign > 0 {
		return 2
	}
	return 0
}

// coeffGrid is the coefficient buffer as coeffs() addresses it: positions from
// the scan table are indices into the adjusted transform size, which is at most
// 32x32 even for the 64-point transforms.
type coeffGrid struct {
	quant  []int32
	stride int
	bwl    int
	width  int
	height int
}

func newCoeffGrid(quant []int32, stride int, txSz TxSize) (coeffGrid, error) {
	adjTxSz := TxSize(tables.Adjusted_Tx_Size[txSz])
	bwl := Tx_Width_Log2[adjTxSz]
	g := coeffGrid{
		quant:  quant,
		stride: stride,
		bwl:    bwl,
		width:  1 << bwl,
		height: Tx_Height[adjTxSz],
	}
	if stride < g.width {
		return g, fmt.Errorf("%w: stride %d below transform width %d", ErrCoeffs, stride, g.width)
	}
	if need := (g.height-1)*stride + g.width; len(quant) < need {
		return g, fmt.Errorf("%w: buffer %d below required %d", ErrCoeffs, len(quant), need)
	}
	return g, nil
}

// index maps a scan position to an offset in the raster buffer, or -1 when the
// position lies outside the coded region.
func (g *coeffGrid) index(pos int) int {
	row := pos >> uint(g.bwl)
	col := pos - (row << uint(g.bwl))
	if row < 0 || col < 0 || row >= g.height || col >= g.width {
		return -1
	}
	return row*g.stride + col
}

func (g *coeffGrid) at(row, col int) int32 {
	if row < 0 || col < 0 || row >= g.height || col >= g.width {
		return 0
	}
	return g.quant[row*g.stride+col]
}

// getCoeffBaseCtx implements get_coeff_base_ctx, section 8.3.
func getCoeffBaseCtx(g *coeffGrid, txSz TxSize, txClass TxClass, pos, c int, isEob bool) int {
	if isEob {
		if c == 0 {
			return SIG_COEF_CONTEXTS - 4
		}
		if c <= (g.height<<uint(g.bwl))/8 {
			return SIG_COEF_CONTEXTS - 3
		}
		if c <= (g.height<<uint(g.bwl))/4 {
			return SIG_COEF_CONTEXTS - 2
		}
		return SIG_COEF_CONTEXTS - 1
	}
	row := pos >> uint(g.bwl)
	col := pos - (row << uint(g.bwl))
	mag := 0
	for idx := 0; idx < SIG_REF_DIFF_OFFSET_NUM; idx++ {
		refRow := row + Sig_Ref_Diff_Offset[txClass][idx][0]
		refCol := col + Sig_Ref_Diff_Offset[txClass][idx][1]
		if refRow >= 0 && refCol >= 0 && refRow < g.height && refCol < g.width {
			v := g.at(refRow, refCol)
			if v < 0 {
				v = -v
			}
			if v > 3 {
				v = 3
			}
			mag += int(v)
		}
	}
	ctx := (mag + 1) >> 1
	if ctx > 4 {
		ctx = 4
	}
	if txClass == TX_CLASS_2D {
		if row == 0 && col == 0 {
			return 0
		}
		r, cc := row, col
		if r > 4 {
			r = 4
		}
		if cc > 4 {
			cc = 4
		}
		return ctx + coeffBaseCtxOffset[txSz][r][cc]
	}
	idx := col
	if txClass == TX_CLASS_VERT {
		idx = row
	}
	if idx > 2 {
		idx = 2
	}
	return ctx + coeffBasePosCtxOffset[idx]
}

// getBrCtx implements the coeff_br context of section 8.3.
func getBrCtx(g *coeffGrid, txClass TxClass, pos int) int {
	row := pos >> uint(g.bwl)
	col := pos - (row << uint(g.bwl))

	mag := int32(0)
	const magCap = COEFF_BASE_RANGE + NUM_BASE_LEVELS + 1
	for idx := 0; idx < 3; idx++ {
		refRow := row + magRefOffsetWithTxClass[txClass][idx][0]
		refCol := col + magRefOffsetWithTxClass[txClass][idx][1]
		if refRow >= 0 && refCol >= 0 && refRow < g.height && refCol < g.width {
			v := g.at(refRow, refCol)
			if v > magCap {
				v = magCap
			}
			mag += v
		}
	}
	m := int((mag + 1) >> 1)
	if m > 6 {
		m = 6
	}
	if pos == 0 {
		return m
	}
	switch txClass {
	case TX_CLASS_2D:
		if row < 2 && col < 2 {
			return m + 7
		}
	case TX_CLASS_HORIZ:
		if col == 0 {
			return m + 7
		}
	default:
		if row == 0 {
			return m + 7
		}
	}
	return m + 14
}

// eobPtCdf returns the CDF for the eob_pt_N symbol matching eobMultisize, per
// section 8.3.
func eobPtCdf(cdf *CDFContext, eobMultisize, ptype, ctx int) []uint16 {
	switch eobMultisize {
	case 0:
		return cdf.EobPt16Cdf[ptype][ctx]
	case 1:
		return cdf.EobPt32Cdf[ptype][ctx]
	case 2:
		return cdf.EobPt64Cdf[ptype][ctx]
	case 3:
		return cdf.EobPt128Cdf[ptype][ctx]
	case 4:
		return cdf.EobPt256Cdf[ptype][ctx]
	case 5:
		return cdf.EobPt512Cdf[ptype]
	default:
		return cdf.EobPt1024Cdf[ptype]
	}
}

// intraDirForTxType derives intraDir for the intra_tx_type CDF, section 8.3.
func intraDirForTxType(b *CoeffBlock) PredictionMode {
	if b.UseFilterIntra {
		m := b.FilterIntraMode
		if m < 0 || m >= len(tables.Filter_Intra_Mode_To_Intra_Dir) {
			m = 0
		}
		return PredictionMode(tables.Filter_Intra_Mode_To_Intra_Dir[m])
	}
	return b.YMode
}

// txTypeCdf returns the CDF and the inverse mapping table for transform_type,
// sections 5.11.47 and 8.3.
func txTypeCdf(cdf *CDFContext, b *CoeffBlock, set TxSet) ([]uint16, []TxType) {
	txSzSqr := int(Tx_Size_Sqr[b.TxSz])
	if b.IsInter {
		switch set {
		case TX_SET_INTER_1:
			return cdf.InterTxTypeSet1Cdf[txSzSqr], txTypeInterInvSet1[:]
		case TX_SET_INTER_2:
			return cdf.InterTxTypeSet2Cdf, txTypeInterInvSet2[:]
		default:
			return cdf.InterTxTypeSet3Cdf[txSzSqr], txTypeInterInvSet3[:]
		}
	}
	intraDir := int(intraDirForTxType(b))
	if intraDir < 0 || intraDir >= INTRA_MODES {
		intraDir = 0
	}
	if set == TX_SET_INTRA_1 {
		return cdf.IntraTxTypeSet1Cdf[txSzSqr][intraDir], txTypeIntraInvSet1[:]
	}
	return cdf.IntraTxTypeSet2Cdf[txSzSqr][intraDir], txTypeIntraInvSet2[:]
}

// readTransformType implements transform_type, section 5.11.47. The caller
// stores the result across the block's 4x4 units.
func readTransformType(r *entropy.Reader, cdf *CDFContext, b *CoeffBlock) TxType {
	set := getTxSet(b.TxSz, b.IsInter, b.ReducedTxSet)
	if set == TX_SET_DCTONLY || b.SegQIndex <= 0 {
		return DCT_DCT
	}
	c, inv := txTypeCdf(cdf, b, set)
	sym := r.Symbol(c)
	if sym < 0 || sym >= len(inv) {
		return DCT_DCT
	}
	return inv[sym]
}

// segEobFor is the segEob of section 5.11.39: the number of coded positions.
func segEobFor(txSz TxSize) int {
	if txSz == TX_16X64 || txSz == TX_64X16 {
		return 512
	}
	n := Tx_Width[txSz] * Tx_Height[txSz]
	if n > 1024 {
		n = 1024
	}
	return n
}

// txSzCtxFor is the txSzCtx of section 5.11.39.
func txSzCtxFor(txSz TxSize) int {
	return (int(Tx_Size_Sqr[txSz]) + int(Tx_Size_Sqr_Up[txSz]) + 1) >> 1
}

// eobMultisizeFor is the eobMultisize of section 5.11.39.
func eobMultisizeFor(txSz TxSize) int {
	w := Tx_Width_Log2[txSz]
	if w > 5 {
		w = 5
	}
	h := Tx_Height_Log2[txSz]
	if h > 5 {
		h = 5
	}
	return w + h - 4
}

// ReadCoeffs parses one transform block, implementing coeffs() of section
// 5.11.39. quant is zeroed and then filled in raster order with the given
// stride; positions come from the scan of the adjusted transform size, so for
// the 64-point transforms only the top left 32x32 is written.
//
// The returned txType is PlaneTxType. For plane 0 it is also the value
// transform_type assigns to TxTypes over every 4x4 unit of the block, which the
// caller must record for later chroma blocks.
func ReadCoeffs(r *entropy.Reader, cdf *CDFContext, s *CoeffState, b *CoeffBlock,
	quant []int32, stride int) (eob int, culLevel int, txType TxType, err error) {

	if b.Plane < 0 || b.Plane >= s.numPlanes {
		return 0, 0, DCT_DCT, fmt.Errorf("%w: plane %d", ErrCoeffs, b.Plane)
	}
	if int(b.TxSz) < 0 || int(b.TxSz) >= TX_SIZES_ALL {
		return 0, 0, DCT_DCT, fmt.Errorf("%w: tx size %d", ErrCoeffs, b.TxSz)
	}
	g, gerr := newCoeffGrid(quant, stride, b.TxSz)
	if gerr != nil {
		return 0, 0, DCT_DCT, gerr
	}

	w4 := Tx_Width[b.TxSz] >> 2
	h4 := Tx_Height[b.TxSz] >> 2
	txSzCtx := txSzCtxFor(b.TxSz)
	ptype := 0
	if b.Plane > 0 {
		ptype = 1
	}

	for i := range quant {
		quant[i] = 0
	}

	dcCategory := uint8(0)
	txType = DCT_DCT

	skipCtx := getTxbSkipCtx(s, b)
	allZero := r.Symbol(cdf.TxbSkipCdf[txSzCtx][skipCtx])
	if allZero == 0 {
		eob, culLevel, dcCategory, txType, err = readCoeffsNonZero(r, cdf, s, b, &g, txSzCtx, ptype)
		if err != nil {
			return 0, 0, DCT_DCT, err
		}
	}

	s.updateContexts(b.Plane, b.X4, b.Y4, w4, h4, culLevel, dcCategory)
	return eob, culLevel, txType, r.Err()
}

// updateContexts is the trailing write loop of coeffs() (5.11.39), which
// propagates culLevel and dcCategory to the above and left contexts.
func (s *CoeffState) updateContexts(plane, x4, y4, w4, h4, culLevel int, dcCategory uint8) {
	level := uint8(culLevel)
	for i := 0; i < w4; i++ {
		k := x4 + i
		if k >= 0 && k < len(s.aboveLevel[plane]) {
			s.aboveLevel[plane][k] = level
			s.aboveDc[plane][k] = dcCategory
		}
	}
	for i := 0; i < h4; i++ {
		k := y4 + i
		if k >= 0 && k < len(s.leftLevel[plane]) {
			s.leftLevel[plane][k] = level
			s.leftDc[plane][k] = dcCategory
		}
	}
}

// readCoeffsNonZero is the all_zero == 0 branch of coeffs(), section 5.11.39.
func readCoeffsNonZero(r *entropy.Reader, cdf *CDFContext, s *CoeffState, b *CoeffBlock,
	g *coeffGrid, txSzCtx, ptype int) (int, int, uint8, TxType, error) {

	blockTxType := DCT_DCT
	if b.Plane == 0 {
		blockTxType = readTransformType(r, cdf, b)
	}
	planeTxType := computeTxType(b, blockTxType)
	txClass := getTxClass(planeTxType)
	scan := getScan(b.TxSz, planeTxType)

	segEob := segEobFor(b.TxSz)
	if segEob > len(scan) {
		return 0, 0, 0, planeTxType, fmt.Errorf("%w: segEob %d exceeds scan %d", ErrCoeffs, segEob, len(scan))
	}

	eobMultisize := eobMultisizeFor(b.TxSz)
	eobCtx := 0
	if txClass != TX_CLASS_2D {
		eobCtx = 1
	}
	eobPt := r.Symbol(eobPtCdf(cdf, eobMultisize, ptype, eobCtx)) + 1

	eob := eobPt
	if eobPt >= 2 {
		eob = (1 << uint(eobPt-2)) + 1
	}
	eobShift := eobPt - 3
	if eobShift >= 0 {
		if idx := eobPt - 3; idx >= 0 && idx < len(cdf.EobExtraCdf[txSzCtx][ptype]) {
			if r.Symbol(cdf.EobExtraCdf[txSzCtx][ptype][idx]) != 0 {
				eob += 1 << uint(eobShift)
			}
		} else {
			return 0, 0, 0, planeTxType, fmt.Errorf("%w: eobPt %d", ErrCoeffs, eobPt)
		}
		hi := eobPt - 2
		for i := 1; i < hi; i++ {
			shift := hi - 1 - i
			if r.Literal(1) != 0 {
				eob += 1 << uint(shift)
			}
		}
	}
	if eob < 0 || eob > segEob {
		return 0, 0, 0, planeTxType, fmt.Errorf("%w: eob %d out of range for segEob %d", ErrCoeffs, eob, segEob)
	}

	for c := eob - 1; c >= 0; c-- {
		pos := int(scan[c])
		off := g.index(pos)
		if off < 0 {
			return 0, 0, 0, planeTxType, fmt.Errorf("%w: scan position %d out of range", ErrCoeffs, pos)
		}
		var level int32
		if c == eob-1 {
			ctx := getCoeffBaseCtx(g, b.TxSz, txClass, pos, c, true) - SIG_COEF_CONTEXTS + SIG_COEF_CONTEXTS_EOB
			if ctx < 0 || ctx >= len(cdf.CoeffBaseEobCdf[txSzCtx][ptype]) {
				return 0, 0, 0, planeTxType, fmt.Errorf("%w: coeff_base_eob ctx %d", ErrCoeffs, ctx)
			}
			level = int32(r.Symbol(cdf.CoeffBaseEobCdf[txSzCtx][ptype][ctx])) + 1
		} else {
			ctx := getCoeffBaseCtx(g, b.TxSz, txClass, pos, c, false)
			if ctx < 0 || ctx >= len(cdf.CoeffBaseCdf[txSzCtx][ptype]) {
				return 0, 0, 0, planeTxType, fmt.Errorf("%w: coeff_base ctx %d", ErrCoeffs, ctx)
			}
			level = int32(r.Symbol(cdf.CoeffBaseCdf[txSzCtx][ptype][ctx]))
		}
		if level > NUM_BASE_LEVELS {
			brCtx := getBrCtx(g, txClass, pos)
			brSize := txSzCtx
			if brSize > int(TX_32X32) {
				brSize = int(TX_32X32)
			}
			if brCtx < 0 || brCtx >= len(cdf.CoeffBrCdf[brSize][ptype]) {
				return 0, 0, 0, planeTxType, fmt.Errorf("%w: coeff_br ctx %d", ErrCoeffs, brCtx)
			}
			brCdf := cdf.CoeffBrCdf[brSize][ptype][brCtx]
			for idx := 0; idx < COEFF_BASE_RANGE/(BR_CDF_SIZE-1); idx++ {
				coeffBr := r.Symbol(brCdf)
				level += int32(coeffBr)
				if coeffBr < BR_CDF_SIZE-1 {
					break
				}
			}
		}
		g.quant[off] = level
	}

	culLevel := 0
	dcCategory := uint8(0)
	for c := 0; c < eob; c++ {
		pos := int(scan[c])
		off := g.index(pos)
		if off < 0 {
			return 0, 0, 0, planeTxType, fmt.Errorf("%w: scan position %d out of range", ErrCoeffs, pos)
		}
		sign := 0
		if g.quant[off] != 0 {
			if c == 0 {
				ctx := getDcSignCtx(s, b)
				sign = r.Symbol(cdf.DcSignCdf[ptype][ctx])
			} else {
				sign = int(r.Literal(1))
			}
		}
		if g.quant[off] > NUM_BASE_LEVELS+COEFF_BASE_RANGE {
			g.quant[off] = int32(r.Golomb()) + COEFF_BASE_RANGE + NUM_BASE_LEVELS
		}
		if pos == 0 && g.quant[off] > 0 {
			if sign != 0 {
				dcCategory = 1
			} else {
				dcCategory = 2
			}
		}
		g.quant[off] &= 0xFFFFF
		culLevel += int(g.quant[off])
		if sign != 0 {
			g.quant[off] = -g.quant[off]
		}
	}
	if culLevel > 63 {
		culLevel = 63
	}
	if err := r.Err(); err != nil {
		return 0, 0, 0, planeTxType, err
	}
	return eob, culLevel, dcCategory, planeTxType, nil
}

// coeffBaseCtxOffset is Coeff_Base_Ctx_Offset of section 8.3.
var coeffBaseCtxOffset = [TX_SIZES_ALL][5][5]int{
	{
		{0, 1, 6, 6, 0},
		{1, 6, 6, 21, 0},
		{6, 6, 21, 21, 0},
		{6, 21, 21, 21, 0},
		{0, 0, 0, 0, 0},
	},
	{
		{0, 1, 6, 6, 21},
		{1, 6, 6, 21, 21},
		{6, 6, 21, 21, 21},
		{6, 21, 21, 21, 21},
		{21, 21, 21, 21, 21},
	},
	{
		{0, 1, 6, 6, 21},
		{1, 6, 6, 21, 21},
		{6, 6, 21, 21, 21},
		{6, 21, 21, 21, 21},
		{21, 21, 21, 21, 21},
	},
	{
		{0, 1, 6, 6, 21},
		{1, 6, 6, 21, 21},
		{6, 6, 21, 21, 21},
		{6, 21, 21, 21, 21},
		{21, 21, 21, 21, 21},
	},
	{
		{0, 1, 6, 6, 21},
		{1, 6, 6, 21, 21},
		{6, 6, 21, 21, 21},
		{6, 21, 21, 21, 21},
		{21, 21, 21, 21, 21},
	},
	{
		{0, 11, 11, 11, 0},
		{11, 11, 11, 11, 0},
		{6, 6, 21, 21, 0},
		{6, 21, 21, 21, 0},
		{21, 21, 21, 21, 0},
	},
	{
		{0, 16, 6, 6, 21},
		{16, 16, 6, 21, 21},
		{16, 16, 21, 21, 21},
		{16, 16, 21, 21, 21},
		{0, 0, 0, 0, 0},
	},
	{
		{0, 11, 11, 11, 11},
		{11, 11, 11, 11, 11},
		{6, 6, 21, 21, 21},
		{6, 21, 21, 21, 21},
		{21, 21, 21, 21, 21},
	},
	{
		{0, 16, 6, 6, 21},
		{16, 16, 6, 21, 21},
		{16, 16, 21, 21, 21},
		{16, 16, 21, 21, 21},
		{16, 16, 21, 21, 21},
	},
	{
		{0, 11, 11, 11, 11},
		{11, 11, 11, 11, 11},
		{6, 6, 21, 21, 21},
		{6, 21, 21, 21, 21},
		{21, 21, 21, 21, 21},
	},
	{
		{0, 16, 6, 6, 21},
		{16, 16, 6, 21, 21},
		{16, 16, 21, 21, 21},
		{16, 16, 21, 21, 21},
		{16, 16, 21, 21, 21},
	},
	{
		{0, 11, 11, 11, 11},
		{11, 11, 11, 11, 11},
		{6, 6, 21, 21, 21},
		{6, 21, 21, 21, 21},
		{21, 21, 21, 21, 21},
	},
	{
		{0, 16, 6, 6, 21},
		{16, 16, 6, 21, 21},
		{16, 16, 21, 21, 21},
		{16, 16, 21, 21, 21},
		{16, 16, 21, 21, 21},
	},
	{
		{0, 11, 11, 11, 0},
		{11, 11, 11, 11, 0},
		{6, 6, 21, 21, 0},
		{6, 21, 21, 21, 0},
		{21, 21, 21, 21, 0},
	},
	{
		{0, 16, 6, 6, 21},
		{16, 16, 6, 21, 21},
		{16, 16, 21, 21, 21},
		{16, 16, 21, 21, 21},
		{0, 0, 0, 0, 0},
	},
	{
		{0, 11, 11, 11, 11},
		{11, 11, 11, 11, 11},
		{6, 6, 21, 21, 21},
		{6, 21, 21, 21, 21},
		{21, 21, 21, 21, 21},
	},
	{
		{0, 16, 6, 6, 21},
		{16, 16, 6, 21, 21},
		{16, 16, 21, 21, 21},
		{16, 16, 21, 21, 21},
		{16, 16, 21, 21, 21},
	},
	{
		{0, 11, 11, 11, 11},
		{11, 11, 11, 11, 11},
		{6, 6, 21, 21, 21},
		{6, 21, 21, 21, 21},
		{21, 21, 21, 21, 21},
	},
	{
		{0, 16, 6, 6, 21},
		{16, 16, 6, 21, 21},
		{16, 16, 21, 21, 21},
		{16, 16, 21, 21, 21},
		{16, 16, 21, 21, 21},
	},
}
