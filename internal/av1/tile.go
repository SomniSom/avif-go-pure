// Tile decoding: the tile group syntax of section 5.11 down to the mode info
// and transform size reads. The reconstruction half of 5.11 lives in recon.go.
//
// Identifiers keep the specification's spelling where they name a syntax
// element or a derived variable, so each function can be checked against the
// document line by line.
package av1

import (
	"fmt"

	"github.com/SomniSom/avif-go-pure/internal/av1/entropy"
	"github.com/SomniSom/avif-go-pure/internal/av1/tables"
)

// Reference frame numbering of section 6.10.24, as far as an intra frame needs
// it.
const (
	refNone       = -1
	refIntraFrame = 0
)

// Section 8.3.2, the cdf selection for intra_frame_y_mode.
var Intra_Mode_Context = [INTRA_MODES]int{0, 1, 2, 3, 4, 4, 4, 4, 3, 0, 1, 2, 0}

// FrameBuffers carries the reconstructed frame out of DecodeTiles.
//
// Planes holds CurrFrame: one entry per plane, samples as uint16 at every bit
// depth. The planes are allocated to the mode info grid rather than to
// FrameWidth by FrameHeight, because the decode writes whole 4x4 units past the
// visible edge. Post-filter stages take the visible size separately.
type FrameBuffers struct {
	Planes []Plane

	// FrameWidth and FrameHeight are the coded frame size before superres
	// upscaling, the values sections 7.14 and 7.15 crop to.
	FrameWidth  int
	FrameHeight int

	BitDepth   int
	SubX, SubY int
	NumPlanes  int
}

// frameState is every array that section 5.11 indexes by mode info position.
// It spans the whole frame because tiles share the grid even though they are
// entropy-independent.
type frameState struct {
	seq *SequenceHeader
	fh  *FrameHeader

	numPlanes  int
	subX, subY int
	bitDepth   int
	miCols     int
	miRows     int
	miStride   int
	sbSize     BlockSize
	sbSize4    int

	curr []Plane

	miSizes      []BlockSize
	yModes       []PredictionMode
	uvModes      []PredictionMode
	segmentIds   []uint8
	skips        []bool
	isInters     []bool
	txSizes      []TxSize
	interTxSizes []TxSize
	// txTypes holds TxTypes[][], the transform type of every luma 4x4 unit,
	// which a chroma block of the same inter block reuses through
	// compute_tx_type.
	txTypes   []TxType
	refFrame0 []int8
	// mvGrid and intrabcGrid keep the vector of every mode info block, so a
	// later intra block copy block can predict from its neighbours.
	mvGrid      []Mv
	intrabcGrid []bool
	deltaLFs    [][FRAME_LF_COUNT]int8

	// paletteSizes and paletteColors are PaletteSizes and PaletteColors of
	// 5.11.5, allocated only when the frame can carry palettes.
	paletteSizes  [2][]uint8
	paletteColors [2][]uint16

	// lfTxSizes is LoopfilterTxSizes, one grid per plane in that plane's 4x4
	// units.
	lfTxSizes  [MAX_PLANES][]TxSize
	lfTxStride [MAX_PLANES]int
	lfTxRows   [MAX_PLANES]int

	// cdefIdx is cdef_idx of 5.11.55, stored once per 64x64 area.
	cdefIdx    []int8
	cdefStride int

	lr [MAX_PLANES]LrPlaneParams
}

// blockDecodedStride bounds the BlockDecoded window of 5.11.3. Indices run from
// -1 to sbSize4, which is at most 32, and transform_block reads one step beyond
// the block it just wrote.
const (
	blockDecodedStride = 40
	blockDecodedOffset = 2
)

type blockDecodedGrid [MAX_PLANES][blockDecodedStride * blockDecodedStride]uint8

func (g *blockDecodedGrid) get(plane, y, x int) bool {
	if plane < 0 || plane >= MAX_PLANES {
		return false
	}
	y += blockDecodedOffset
	x += blockDecodedOffset
	if y < 0 || y >= blockDecodedStride || x < 0 || x >= blockDecodedStride {
		return false
	}
	return g[plane][y*blockDecodedStride+x] != 0
}

func (g *blockDecodedGrid) set(plane, y, x int, v bool) {
	if plane < 0 || plane >= MAX_PLANES {
		return
	}
	y += blockDecodedOffset
	x += blockDecodedOffset
	if y < 0 || y >= blockDecodedStride || x < 0 || x >= blockDecodedStride {
		return
	}
	b := uint8(0)
	if v {
		b = 1
	}
	g[plane][y*blockDecodedStride+x] = b
}

// tileDecoder holds the state of one tile: its entropy reader, its CDF copy,
// and the per-block variables that section 5.11 writes and reads back within
// the same block.
type tileDecoder struct {
	fs  *frameState
	r   *entropy.Reader
	cdf *CDFContext
	cs  *CoeffState
	is  IntraScratch

	miRowStart, miRowEnd int
	miColStart, miColEnd int

	blockDecoded blockDecodedGrid

	// Per superblock and per block state, named after the spec's variables.
	readDeltas    bool
	currentQIndex int
	deltaLF       [FRAME_LF_COUNT]int8

	miRow, miCol int
	miSize       BlockSize
	hasChroma    bool
	availU       bool
	availL       bool
	availUChroma bool
	availLChroma bool

	segmentID int
	lossless  bool
	skip      bool
	isInter   bool
	// useIntrabc marks a block predicted by copying an already decoded area of
	// the same frame (intra block copy, AV1 screen content).
	useIntrabc bool
	intrabcMv  Mv

	yMode       PredictionMode
	uvMode      PredictionMode
	angleDeltaY int
	angleDeltaU int
	cflAlphaU   int
	cflAlphaV   int

	useFilterIntra  bool
	filterIntraMode FilterIntraMode

	paletteSizeY   int
	paletteSizeUV  int
	paletteColorsY [PALETTE_COLORS]uint16
	paletteColorsU [PALETTE_COLORS]uint16
	paletteColorsV [PALETTE_COLORS]uint16
	colorMapY      ColorMap
	colorMapUV     ColorMap
	colorMapYBuf   []uint8
	colorMapUVBuf  []uint8

	txSize TxSize

	maxLumaW, maxLumaH int

	// refSgrXqd and refLrWiener are the running loop restoration predictors of
	// 5.11.2, reset once per tile.
	refSgrXqd   [MAX_PLANES][2]int
	refLrWiener [MAX_PLANES][2][WIENER_COEFFS]int

	// residualBuf is the Quant, Dequant and Residual buffer of 7.12.3, reused
	// across transform blocks.
	residualBuf [MAX_TX_SIZE * MAX_TX_SIZE]int32

	// scratch for palette color ordering, 5.11.50.
	colorOrder [PALETTE_COLORS]int
	scores     [PALETTE_COLORS]int
}

const residualStride = MAX_TX_SIZE

// DecodeTiles decodes every tile of one frame and returns the reconstructed
// planes together with the metadata the post-filters need.
//
// The returned values are, in order:
//
//   - the reconstructed frame, before deblocking, CDEF, super-resolution, loop
//     restoration and film grain;
//   - the DeblockMi grid of section 7.14, fully populated;
//   - the CdefMi grid of section 7.15, fully populated;
//   - one LrPlaneParams per plane, holding the read_lr syntax of 5.11.57.
//
// This function runs no post-filter itself. The caller applies them in the
// order deblock, CDEF, super-resolution, loop restoration, film grain.
func DecodeTiles(seq *SequenceHeader, fh *FrameHeader, tiles []Tile) (*FrameBuffers, *DeblockMi, *CdefMi, []LrPlaneParams, error) {
	if seq == nil || fh == nil {
		return nil, nil, nil, nil, fmt.Errorf("%w: nil header", ErrBitstream)
	}
	if !fh.FrameIsIntra {
		return nil, nil, nil, nil, fmt.Errorf("%w: inter frame", ErrUnsupported)
	}
	fs, err := newFrameState(seq, fh)
	if err != nil {
		return nil, nil, nil, nil, err
	}

	frameCdf := NewCDFContext(int(fh.BaseQIdx))
	for i := range tiles {
		tile := &tiles[i]
		tileNum := tile.Row*fh.TileCols + tile.Col
		saved, err := fs.decodeOneTile(tile, frameCdf, tileNum)
		if err != nil {
			return nil, nil, nil, nil, err
		}
		if saved != nil {
			frameCdf = saved
		}
	}

	return fs.buffers(), fs.deblockMi(), fs.cdefMi(), fs.lr[:fs.numPlanes], nil
}

func newFrameState(seq *SequenceHeader, fh *FrameHeader) (*frameState, error) {
	if fh.MiCols <= 0 || fh.MiRows <= 0 {
		return nil, fmt.Errorf("%w: empty frame", ErrBitstream)
	}
	fs := &frameState{
		seq:       seq,
		fh:        fh,
		numPlanes: seq.NumPlanes,
		bitDepth:  seq.BitDepth,
		miCols:    fh.MiCols,
		miRows:    fh.MiRows,
		miStride:  fh.MiCols,
	}
	if fs.numPlanes < 1 {
		fs.numPlanes = 1
	}
	if fs.numPlanes > MAX_PLANES {
		fs.numPlanes = MAX_PLANES
	}
	if seq.SubsamplingX {
		fs.subX = 1
	}
	if seq.SubsamplingY {
		fs.subY = 1
	}
	fs.sbSize = BLOCK_64X64
	if seq.Use128x128Superblock {
		fs.sbSize = BLOCK_128X128
	}
	fs.sbSize4 = Num_4x4_Blocks_Wide[fs.sbSize]

	n := fs.miRows * fs.miCols
	fs.miSizes = make([]BlockSize, n)
	fs.yModes = make([]PredictionMode, n)
	fs.uvModes = make([]PredictionMode, n)
	fs.segmentIds = make([]uint8, n)
	fs.skips = make([]bool, n)
	fs.isInters = make([]bool, n)
	fs.txSizes = make([]TxSize, n)
	fs.interTxSizes = make([]TxSize, n)
	fs.txTypes = make([]TxType, n)
	fs.refFrame0 = make([]int8, n)
	fs.mvGrid = make([]Mv, n)
	fs.intrabcGrid = make([]bool, n)
	fs.deltaLFs = make([][FRAME_LF_COUNT]int8, n)
	if fh.AllowScreenContentTools != 0 {
		for p := 0; p < 2; p++ {
			fs.paletteSizes[p] = make([]uint8, n)
			fs.paletteColors[p] = make([]uint16, n*PALETTE_COLORS)
		}
	}

	for plane := 0; plane < fs.numPlanes; plane++ {
		subX, subY := fs.planeSubsampling(plane)
		w := ((fs.miCols + subX) >> subX) + 1
		h := ((fs.miRows + subY) >> subY) + 1
		fs.lfTxStride[plane] = w
		fs.lfTxRows[plane] = h
		fs.lfTxSizes[plane] = make([]TxSize, w*h)
	}

	fs.cdefStride = (fs.miCols + 15) >> 4
	if fs.cdefStride < 1 {
		fs.cdefStride = 1
	}
	cdefRows := (fs.miRows + 15) >> 4
	if cdefRows < 1 {
		cdefRows = 1
	}
	fs.cdefIdx = make([]int8, fs.cdefStride*cdefRows)
	for i := range fs.cdefIdx {
		fs.cdefIdx[i] = -1
	}

	fs.curr = make([]Plane, fs.numPlanes)
	for plane := 0; plane < fs.numPlanes; plane++ {
		subX, subY := fs.planeSubsampling(plane)
		// 7.11.2.1 and 7.12.3 write a whole transform block into CurrFrame
		// without clipping it, and a transform block that starts inside the mode
		// info grid can end up to MAX_TX_SIZE samples past it. 7.11.5 then reads
		// those samples back, clamped only to MaxLumaW/MaxLumaH, so they have to
		// hold the real reconstruction rather than zero.
		w := (fs.miCols*MI_SIZE + MAX_TX_SIZE) >> subX
		h := (fs.miRows*MI_SIZE + MAX_TX_SIZE) >> subY
		fs.curr[plane] = Plane{
			Pixels: make([]uint16, w*h),
			Stride: w,
			Width:  w,
			Height: h,
		}
	}

	if err := fs.initLoopRestoration(); err != nil {
		return nil, err
	}
	return fs, nil
}

func (fs *frameState) planeSubsampling(plane int) (int, int) {
	if plane == 0 {
		return 0, 0
	}
	return fs.subX, fs.subY
}

// initLoopRestoration allocates the LrType, LrWiener and LrSgrXqd arrays that
// read_lr_unit fills, sized by 7.17.1.
func (fs *frameState) initLoopRestoration() error {
	g := LrGeometry{
		UpscaledWidth: fs.fh.UpscaledWidth,
		FrameHeight:   fs.fh.FrameHeight,
		SubX:          fs.subX,
		SubY:          fs.subY,
		BitDepth:      fs.bitDepth,
	}
	for plane := 0; plane < fs.numPlanes; plane++ {
		p := LrPlaneParams{
			FrameRestorationType: fs.fh.FrameRestorationType[plane],
			UnitSize:             fs.fh.LoopRestorationSize[plane],
		}
		if p.FrameRestorationType != RESTORE_NONE {
			if p.UnitSize <= 0 {
				return fmt.Errorf("%w: loop restoration unit size", ErrBitstream)
			}
			rows, cols := LrUnitCounts(g, plane, p.UnitSize)
			if rows <= 0 || cols <= 0 {
				return fmt.Errorf("%w: loop restoration unit count", ErrBitstream)
			}
			p.Units = make([]LrUnitParams, rows*cols)
		}
		fs.lr[plane] = p
	}
	return nil
}

func (fs *frameState) buffers() *FrameBuffers {
	// The transform overhang the reconstruction needed is not part of the frame,
	// so the post-filters of 7.14 onwards see only the mode info grid.
	planes := make([]Plane, len(fs.curr))
	copy(planes, fs.curr)
	for plane := range planes {
		subX, subY := fs.planeSubsampling(plane)
		planes[plane].Width = (fs.miCols * MI_SIZE) >> subX
		planes[plane].Height = (fs.miRows * MI_SIZE) >> subY
	}
	return &FrameBuffers{
		Planes:      planes,
		FrameWidth:  fs.fh.FrameWidth,
		FrameHeight: fs.fh.FrameHeight,
		BitDepth:    fs.bitDepth,
		SubX:        fs.subX,
		SubY:        fs.subY,
		NumPlanes:   fs.numPlanes,
	}
}

func (fs *frameState) deblockMi() *DeblockMi {
	mi := &DeblockMi{
		MiRows:     fs.miRows,
		MiCols:     fs.miCols,
		MiStride:   fs.miStride,
		MiSizes:    fs.miSizes,
		Skips:      fs.skips,
		RefFrame0:  fs.refFrame0,
		YModes:     fs.yModes,
		SegmentIds: fs.segmentIds,
		DeltaLFs:   fs.deltaLFs,
	}
	for plane := 0; plane < fs.numPlanes; plane++ {
		mi.TxSizes[plane] = fs.lfTxSizes[plane]
		mi.TxStride[plane] = fs.lfTxStride[plane]
		mi.TxRows[plane] = fs.lfTxRows[plane]
	}
	return mi
}

func (fs *frameState) cdefMi() *CdefMi {
	return &CdefMi{
		MiRows:     fs.miRows,
		MiCols:     fs.miCols,
		MiStride:   fs.miStride,
		Skips:      fs.skips,
		CdefIdx:    fs.cdefIdx,
		CdefStride: fs.cdefStride,
	}
}

func (fs *frameState) miIndex(row, col int) int {
	return row*fs.miStride + col
}

func (fs *frameState) miInside(row, col int) bool {
	return row >= 0 && row < fs.miRows && col >= 0 && col < fs.miCols
}

func (fs *frameState) txTypeAt(row, col int) TxType {
	if !fs.miInside(row, col) {
		return DCT_DCT
	}
	return fs.txTypes[fs.miIndex(row, col)]
}

func (fs *frameState) isInterAt(row, col int) bool {
	if !fs.miInside(row, col) {
		return false
	}
	return fs.isInters[fs.miIndex(row, col)]
}

func (fs *frameState) miSizeAt(row, col int) BlockSize {
	if !fs.miInside(row, col) {
		return BLOCK_4X4
	}
	return fs.miSizes[fs.miIndex(row, col)]
}

func (fs *frameState) yModeAt(row, col int) PredictionMode {
	if !fs.miInside(row, col) {
		return DC_PRED
	}
	return fs.yModes[fs.miIndex(row, col)]
}

func (fs *frameState) uvModeAt(row, col int) PredictionMode {
	if !fs.miInside(row, col) {
		return DC_PRED
	}
	return fs.uvModes[fs.miIndex(row, col)]
}

func (fs *frameState) skipAt(row, col int) bool {
	if !fs.miInside(row, col) {
		return false
	}
	return fs.skips[fs.miIndex(row, col)]
}

func (fs *frameState) segmentIDAt(row, col int) int {
	if !fs.miInside(row, col) {
		return 0
	}
	return int(fs.segmentIds[fs.miIndex(row, col)])
}

func (fs *frameState) interTxSizeAt(row, col int) TxSize {
	if !fs.miInside(row, col) {
		return TX_4X4
	}
	return fs.interTxSizes[fs.miIndex(row, col)]
}

func (fs *frameState) paletteSizeAt(plane, row, col int) int {
	if plane < 0 || plane > 1 || fs.paletteSizes[plane] == nil || !fs.miInside(row, col) {
		return 0
	}
	return int(fs.paletteSizes[plane][fs.miIndex(row, col)])
}

func (fs *frameState) paletteColorAt(plane, row, col, i int) uint16 {
	if plane < 0 || plane > 1 || fs.paletteColors[plane] == nil || !fs.miInside(row, col) {
		return 0
	}
	if i < 0 || i >= PALETTE_COLORS {
		return 0
	}
	return fs.paletteColors[plane][fs.miIndex(row, col)*PALETTE_COLORS+i]
}

// decodeOneTile runs init_symbol, decode_tile and exit_symbol for one tile,
// section 5.11.1. It returns the saved frame CDF context when this tile is the
// one context_update_tile_id selects.
func (fs *frameState) decodeOneTile(tile *Tile, frameCdf *CDFContext, tileNum int) (*CDFContext, error) {
	r, err := entropy.NewReader(tile.Data, fs.fh.DisableCdfUpdate)
	if err != nil {
		return nil, err
	}
	t := &tileDecoder{
		fs:            fs,
		r:             r,
		cdf:           frameCdf.Clone(),
		cs:            NewCoeffState(fs.numPlanes, fs.miCols, fs.miRows, fs.subX, fs.subY),
		miRowStart:    tile.MiRowStart,
		miRowEnd:      tile.MiRowEnd,
		miColStart:    tile.MiColStart,
		miColEnd:      tile.MiColEnd,
		currentQIndex: int(fs.fh.BaseQIdx),
	}
	if err := t.decodeTile(); err != nil {
		return nil, err
	}
	if err := r.Exit(); err != nil {
		return nil, err
	}
	return UpdateFrameContext(t.cdf, tileNum, fs.fh.ContextUpdateTileID, fs.fh.DisableFrameEndUpdateCdf), nil
}

// decodeTile implements decode_tile, section 5.11.2.
func (t *tileDecoder) decodeTile() error {
	t.cs.ClearAbove()
	for i := 0; i < FRAME_LF_COUNT; i++ {
		t.deltaLF[i] = 0
	}
	for plane := 0; plane < t.fs.numPlanes; plane++ {
		for pass := 0; pass < 2; pass++ {
			t.refSgrXqd[plane][pass] = int(tables.Sgrproj_Xqd_Mid[pass])
			for i := 0; i < WIENER_COEFFS; i++ {
				t.refLrWiener[plane][pass][i] = Wiener_Taps_Mid[i]
			}
		}
	}
	sbSize := t.fs.sbSize
	sbSize4 := t.fs.sbSize4
	for r := t.miRowStart; r < t.miRowEnd; r += sbSize4 {
		t.cs.ClearLeft()
		for c := t.miColStart; c < t.miColEnd; c += sbSize4 {
			t.readDeltas = t.fs.fh.DeltaQPresent
			t.clearCdef(r, c)
			t.clearBlockDecodedFlags(r, c, sbSize4)
			t.readLr(r, c, sbSize)
			if err := t.decodePartition(r, c, sbSize); err != nil {
				return err
			}
			if err := t.r.Err(); err != nil {
				return err
			}
		}
	}
	return t.r.Err()
}

// clearCdef implements clear_cdef, section 5.11.55. cdef_idx is stored once per
// 64x64 area, so the three extra writes a 128x128 superblock makes land on
// distinct entries without further work.
func (t *tileDecoder) clearCdef(r, c int) {
	cdefSize4 := Num_4x4_Blocks_Wide[BLOCK_64X64]
	t.setCdefIdx(r, c, -1)
	if t.fs.seq.Use128x128Superblock {
		t.setCdefIdx(r, c+cdefSize4, -1)
		t.setCdefIdx(r+cdefSize4, c, -1)
		t.setCdefIdx(r+cdefSize4, c+cdefSize4, -1)
	}
}

func (t *tileDecoder) cdefIdxIndex(r, c int) int {
	if r < 0 || c < 0 {
		return -1
	}
	rr := r >> 4
	cc := c >> 4
	if cc >= t.fs.cdefStride {
		return -1
	}
	i := rr*t.fs.cdefStride + cc
	if i < 0 || i >= len(t.fs.cdefIdx) {
		return -1
	}
	return i
}

func (t *tileDecoder) setCdefIdx(r, c int, v int8) {
	if i := t.cdefIdxIndex(r, c); i >= 0 {
		t.fs.cdefIdx[i] = v
	}
}

func (t *tileDecoder) getCdefIdx(r, c int) int8 {
	if i := t.cdefIdxIndex(r, c); i >= 0 {
		return t.fs.cdefIdx[i]
	}
	return -1
}

// clearBlockDecodedFlags implements clear_block_decoded_flags, section 5.11.3.
func (t *tileDecoder) clearBlockDecodedFlags(r, c, sbSize4 int) {
	for plane := 0; plane < t.fs.numPlanes; plane++ {
		subX, subY := t.fs.planeSubsampling(plane)
		sbWidth4 := (t.miColEnd - c) >> subX
		sbHeight4 := (t.miRowEnd - r) >> subY
		for y := -1; y <= sbSize4>>subY; y++ {
			for x := -1; x <= sbSize4>>subX; x++ {
				switch {
				case y < 0 && x < sbWidth4:
					t.blockDecoded.set(plane, y, x, true)
				case x < 0 && y < sbHeight4:
					t.blockDecoded.set(plane, y, x, true)
				default:
					t.blockDecoded.set(plane, y, x, false)
				}
			}
		}
		t.blockDecoded.set(plane, sbSize4>>subY, -1, false)
	}
}

// isInside implements is_inside, section 5.11.51.
func (t *tileDecoder) isInside(candidateR, candidateC int) bool {
	return candidateC >= t.miColStart && candidateC < t.miColEnd &&
		candidateR >= t.miRowStart && candidateR < t.miRowEnd
}

// partitionCdf implements the cdf selection for partition, section 8.3.2.
func (t *tileDecoder) partitionCdf(r, c int, bSize BlockSize) []uint16 {
	bsl := Mi_Width_Log2[bSize]
	above := 0
	if t.availU && Mi_Width_Log2[t.fs.miSizeAt(r-1, c)] < bsl {
		above = 1
	}
	left := 0
	if t.availL && Mi_Height_Log2[t.fs.miSizeAt(r, c-1)] < bsl {
		left = 1
	}
	ctx := left*2 + above
	switch bsl {
	case 1:
		return t.cdf.PartitionW8Cdf[ctx]
	case 2:
		return t.cdf.PartitionW16Cdf[ctx]
	case 3:
		return t.cdf.PartitionW32Cdf[ctx]
	case 4:
		return t.cdf.PartitionW64Cdf[ctx]
	default:
		return t.cdf.PartitionW128Cdf[ctx]
	}
}

// cdfProb returns cdf[i] - cdf[i-1], the probability mass the split_or_horz and
// split_or_vert derivations of section 8.3.2 sum over.
func cdfProb(cdf []uint16, i int) int {
	if i < 0 || i >= len(cdf) {
		return 0
	}
	prev := 0
	if i > 0 {
		prev = int(cdf[i-1])
	}
	return int(cdf[i]) - prev
}

// decodePartition implements decode_partition, section 5.11.4.
func (t *tileDecoder) decodePartition(r, c int, bSize BlockSize) error {
	if r >= t.fs.miRows || c >= t.fs.miCols {
		return nil
	}
	if int(bSize) >= BLOCK_SIZES {
		return fmt.Errorf("%w: partition block size", ErrBitstream)
	}
	t.availU = t.isInside(r-1, c)
	t.availL = t.isInside(r, c-1)
	num4x4 := Num_4x4_Blocks_Wide[bSize]
	halfBlock4x4 := num4x4 >> 1
	quarterBlock4x4 := halfBlock4x4 >> 1
	hasRows := (r + halfBlock4x4) < t.fs.miRows
	hasCols := (c + halfBlock4x4) < t.fs.miCols

	var partition PartitionType
	switch {
	case bSize < BLOCK_8X8:
		partition = PARTITION_NONE
	case hasRows && hasCols:
		partition = PartitionType(t.r.Symbol(t.partitionCdf(r, c, bSize)))
	case hasCols:
		partition = PARTITION_HORZ
		if t.readSplitOr(r, c, bSize, true) != 0 {
			partition = PARTITION_SPLIT
		}
	case hasRows:
		partition = PARTITION_VERT
		if t.readSplitOr(r, c, bSize, false) != 0 {
			partition = PARTITION_SPLIT
		}
	default:
		partition = PARTITION_SPLIT
	}
	if partition >= PARTITION_TYPES {
		return fmt.Errorf("%w: partition %d", ErrBitstream, partition)
	}
	subSize := Partition_Subsize[partition][bSize]
	splitSize := Partition_Subsize[PARTITION_SPLIT][bSize]

	switch partition {
	case PARTITION_NONE:
		return t.decodeBlock(r, c, subSize)
	case PARTITION_HORZ:
		if err := t.decodeBlock(r, c, subSize); err != nil {
			return err
		}
		if hasRows {
			return t.decodeBlock(r+halfBlock4x4, c, subSize)
		}
	case PARTITION_VERT:
		if err := t.decodeBlock(r, c, subSize); err != nil {
			return err
		}
		if hasCols {
			return t.decodeBlock(r, c+halfBlock4x4, subSize)
		}
	case PARTITION_SPLIT:
		if err := t.decodePartition(r, c, subSize); err != nil {
			return err
		}
		if err := t.decodePartition(r, c+halfBlock4x4, subSize); err != nil {
			return err
		}
		if err := t.decodePartition(r+halfBlock4x4, c, subSize); err != nil {
			return err
		}
		return t.decodePartition(r+halfBlock4x4, c+halfBlock4x4, subSize)
	case PARTITION_HORZ_A:
		if err := t.decodeBlock(r, c, splitSize); err != nil {
			return err
		}
		if err := t.decodeBlock(r, c+halfBlock4x4, splitSize); err != nil {
			return err
		}
		return t.decodeBlock(r+halfBlock4x4, c, subSize)
	case PARTITION_HORZ_B:
		if err := t.decodeBlock(r, c, subSize); err != nil {
			return err
		}
		if err := t.decodeBlock(r+halfBlock4x4, c, splitSize); err != nil {
			return err
		}
		return t.decodeBlock(r+halfBlock4x4, c+halfBlock4x4, splitSize)
	case PARTITION_VERT_A:
		if err := t.decodeBlock(r, c, splitSize); err != nil {
			return err
		}
		if err := t.decodeBlock(r+halfBlock4x4, c, splitSize); err != nil {
			return err
		}
		return t.decodeBlock(r, c+halfBlock4x4, subSize)
	case PARTITION_VERT_B:
		if err := t.decodeBlock(r, c, subSize); err != nil {
			return err
		}
		if err := t.decodeBlock(r, c+halfBlock4x4, splitSize); err != nil {
			return err
		}
		return t.decodeBlock(r+halfBlock4x4, c+halfBlock4x4, splitSize)
	case PARTITION_HORZ_4:
		for i := 0; i < 3; i++ {
			if err := t.decodeBlock(r+quarterBlock4x4*i, c, subSize); err != nil {
				return err
			}
		}
		if r+quarterBlock4x4*3 < t.fs.miRows {
			return t.decodeBlock(r+quarterBlock4x4*3, c, subSize)
		}
	default:
		for i := 0; i < 3; i++ {
			if err := t.decodeBlock(r, c+quarterBlock4x4*i, subSize); err != nil {
				return err
			}
		}
		if c+quarterBlock4x4*3 < t.fs.miCols {
			return t.decodeBlock(r, c+quarterBlock4x4*3, subSize)
		}
	}
	return nil
}

// readSplitOr reads split_or_horz when horz is true and split_or_vert
// otherwise, building the three entry CDF of section 8.3.2.
func (t *tileDecoder) readSplitOr(r, c int, bSize BlockSize, horz bool) int {
	base := t.partitionCdf(r, c, bSize)
	psum := 0
	if horz {
		psum = cdfProb(base, int(PARTITION_VERT)) +
			cdfProb(base, int(PARTITION_SPLIT)) +
			cdfProb(base, int(PARTITION_HORZ_A)) +
			cdfProb(base, int(PARTITION_VERT_A)) +
			cdfProb(base, int(PARTITION_VERT_B))
		if bSize != BLOCK_128X128 {
			psum += cdfProb(base, int(PARTITION_VERT_4))
		}
	} else {
		psum = cdfProb(base, int(PARTITION_HORZ)) +
			cdfProb(base, int(PARTITION_SPLIT)) +
			cdfProb(base, int(PARTITION_HORZ_A)) +
			cdfProb(base, int(PARTITION_HORZ_B)) +
			cdfProb(base, int(PARTITION_VERT_A))
		if bSize != BLOCK_128X128 {
			psum += cdfProb(base, int(PARTITION_HORZ_4))
		}
	}
	cdf := [3]uint16{uint16((1 << 15) - psum), 1 << 15, 0}
	return t.r.SymbolNoUpdate(cdf[:])
}

// decodeBlock implements decode_block, section 5.11.5.
func (t *tileDecoder) decodeBlock(r, c int, subSize BlockSize) error {
	if int(subSize) >= BLOCK_SIZES {
		return fmt.Errorf("%w: block size", ErrBitstream)
	}
	if r >= t.fs.miRows || c >= t.fs.miCols {
		return nil
	}
	t.miRow = r
	t.miCol = c
	t.miSize = subSize
	bw4 := Num_4x4_Blocks_Wide[subSize]
	bh4 := Num_4x4_Blocks_High[subSize]
	switch {
	case bh4 == 1 && t.fs.subY == 1 && (r&1) == 0:
		t.hasChroma = false
	case bw4 == 1 && t.fs.subX == 1 && (c&1) == 0:
		t.hasChroma = false
	default:
		t.hasChroma = t.fs.numPlanes > 1
	}
	t.availU = t.isInside(r-1, c)
	t.availL = t.isInside(r, c-1)
	t.availUChroma = t.availU
	t.availLChroma = t.availL
	if t.hasChroma {
		if t.fs.subY == 1 && bh4 == 1 {
			t.availUChroma = t.isInside(r-2, c)
		}
		if t.fs.subX == 1 && bw4 == 1 {
			t.availLChroma = t.isInside(r, c-2)
		}
	} else {
		t.availUChroma = false
		t.availLChroma = false
	}

	if err := t.modeInfo(); err != nil {
		return err
	}
	if err := t.paletteTokens(); err != nil {
		return err
	}
	t.readBlockTxSize()

	if t.skip {
		t.cs.ResetBlockContext(r, c, bw4, bh4, t.hasChroma)
	}
	for y := 0; y < bh4; y++ {
		for x := 0; x < bw4; x++ {
			if !t.fs.miInside(r+y, c+x) {
				continue
			}
			i := t.fs.miIndex(r+y, c+x)
			t.fs.yModes[i] = t.yMode
			if t.hasChroma {
				t.fs.uvModes[i] = t.uvMode
			}
			t.fs.refFrame0[i] = refIntraFrame
			// The size and inter flags have to be visible before the residual
			// of the block is decoded: an intra block copy predictor scans the
			// neighbours through exactly these arrays.
			t.fs.miSizes[i] = t.miSize
			t.fs.isInters[i] = t.isInter
			if t.fs.mvGrid != nil {
				t.fs.mvGrid[i] = t.intrabcMv
				t.fs.intrabcGrid[i] = t.useIntrabc
			}
		}
	}

	if err := t.residual(); err != nil {
		return err
	}

	for y := 0; y < bh4; y++ {
		for x := 0; x < bw4; x++ {
			if !t.fs.miInside(r+y, c+x) {
				continue
			}
			i := t.fs.miIndex(r+y, c+x)
			t.fs.isInters[i] = t.isInter
			t.fs.skips[i] = t.skip
			t.fs.txSizes[i] = t.txSize
			t.fs.miSizes[i] = t.miSize
			t.fs.segmentIds[i] = uint8(t.segmentID)
			if t.fs.paletteSizes[0] != nil {
				t.fs.paletteSizes[0][i] = uint8(t.paletteSizeY)
				t.fs.paletteSizes[1][i] = uint8(t.paletteSizeUV)
				for k := 0; k < t.paletteSizeY; k++ {
					t.fs.paletteColors[0][i*PALETTE_COLORS+k] = t.paletteColorsY[k]
				}
				for k := 0; k < t.paletteSizeUV; k++ {
					t.fs.paletteColors[1][i*PALETTE_COLORS+k] = t.paletteColorsU[k]
				}
			}
			t.fs.deltaLFs[i] = t.deltaLF
		}
	}
	return t.r.Err()
}

// modeInfo implements mode_info, section 5.11.6. A still image only ever
// reaches the intra frame branch.
func (t *tileDecoder) modeInfo() error {
	return t.intraFrameModeInfo()
}

// intraFrameModeInfo implements intra_frame_mode_info, section 5.11.7.
func (t *tileDecoder) intraFrameModeInfo() error {
	t.skip = false
	if t.fs.fh.SegIdPreSkip {
		t.intraSegmentID()
	}
	t.readSkip()
	if !t.fs.fh.SegIdPreSkip {
		t.intraSegmentID()
	}
	// The syntax order of intra_frame_mode_info is skip, cdef, delta_qindex,
	// delta_lf, then use_intrabc. Reading the flag earlier shifts every symbol
	// after it.
	t.readCdef()
	t.readDeltaQIndex()
	t.readDeltaLf()
	t.readDeltas = false
	t.readUseIntrabc()
	t.isInter = false

	if t.useIntrabc {
		// An intra block copy block has no intra mode: its prediction is a copy
		// of an already decoded area, so only the vector is read here.
		t.isInter = true
		t.yMode = DC_PRED
		t.uvMode = DC_PRED
		mv, err := t.readMvIntrabc()
		if err != nil {
			return err
		}
		t.intrabcMv = mv
		t.useFilterIntra = false
		t.filterIntraMode = 0
		t.paletteSizeY = 0
		t.paletteSizeUV = 0
		return t.r.Err()
	}

	abovemode := DC_PRED
	if t.availU {
		abovemode = t.fs.yModeAt(t.miRow-1, t.miCol)
	}
	leftmode := DC_PRED
	if t.availL {
		leftmode = t.fs.yModeAt(t.miRow, t.miCol-1)
	}
	t.yMode = PredictionMode(t.r.Symbol(
		t.cdf.IntraFrameYModeCdf[intraModeContext(abovemode)][intraModeContext(leftmode)]))
	t.intraAngleInfoY()

	t.uvMode = DC_PRED
	t.cflAlphaU = 0
	t.cflAlphaV = 0
	t.angleDeltaU = 0
	if t.hasChroma {
		t.uvMode = PredictionMode(t.r.Symbol(t.uvModeCdf()))
		if t.uvMode == UV_CFL_PRED {
			t.readCflAlphas()
		}
		t.intraAngleInfoUV()
	}
	t.paletteSizeY = 0
	t.paletteSizeUV = 0
	if t.miSize >= BLOCK_8X8 &&
		Block_Width[t.miSize] <= 64 &&
		Block_Height[t.miSize] <= 64 &&
		t.fs.fh.AllowScreenContentTools != 0 {
		t.paletteModeInfo()
	}
	t.filterIntraModeInfo()
	return t.r.Err()
}

func intraModeContext(mode PredictionMode) int {
	if int(mode) < 0 || int(mode) >= INTRA_MODES {
		return 0
	}
	return Intra_Mode_Context[mode]
}

// uvModeCdf implements the cdf selection for uv_mode, section 8.3.2.
func (t *tileDecoder) uvModeCdf() []uint16 {
	yMode := int(t.yMode)
	if yMode < 0 || yMode >= INTRA_MODES {
		yMode = 0
	}
	cflAllowed := false
	if t.lossless {
		cflAllowed = t.getPlaneResidualSize(t.miSize, 1) == BLOCK_4X4
	} else {
		cflAllowed = maxInt(Block_Width[t.miSize], Block_Height[t.miSize]) <= 32
	}
	if cflAllowed {
		return t.cdf.UVModeCflAllowedCdf[yMode]
	}
	return t.cdf.UVModeCflNotAllowedCdf[yMode]
}

// intraSegmentID implements intra_segment_id, section 5.11.8.
func (t *tileDecoder) intraSegmentID() {
	if t.fs.fh.SegmentationEnabled {
		t.readSegmentID()
	} else {
		t.segmentID = 0
	}
	if t.segmentID >= 0 && t.segmentID < MAX_SEGMENTS {
		t.lossless = t.fs.fh.LosslessArray[t.segmentID]
	}
}

// readSegmentID implements read_segment_id, section 5.11.9.
func (t *tileDecoder) readSegmentID() {
	prevUL := -1
	if t.availU && t.availL {
		prevUL = t.fs.segmentIDAt(t.miRow-1, t.miCol-1)
	}
	prevU := -1
	if t.availU {
		prevU = t.fs.segmentIDAt(t.miRow-1, t.miCol)
	}
	prevL := -1
	if t.availL {
		prevL = t.fs.segmentIDAt(t.miRow, t.miCol-1)
	}
	var pred int
	switch {
	case prevU == -1:
		if prevL == -1 {
			pred = 0
		} else {
			pred = prevL
		}
	case prevL == -1:
		pred = prevU
	default:
		if prevUL == prevU {
			pred = prevU
		} else {
			pred = prevL
		}
	}
	if t.skip {
		t.segmentID = pred
		return
	}
	ctx := 0
	switch {
	case prevUL < 0:
		ctx = 0
	case prevUL == prevU && prevUL == prevL:
		ctx = 2
	case prevUL == prevU || prevUL == prevL || prevU == prevL:
		ctx = 1
	}
	diff := t.r.Symbol(t.cdf.SegmentIdCdf[ctx])
	t.segmentID = negDeinterleave(diff, pred, t.fs.fh.LastActiveSegId+1)
	if t.segmentID < 0 {
		t.segmentID = 0
	}
	if t.segmentID >= MAX_SEGMENTS {
		t.segmentID = MAX_SEGMENTS - 1
	}
}

// negDeinterleave is the function of the same name in section 5.11.9.
func negDeinterleave(diff, ref, max int) int {
	if ref == 0 {
		return diff
	}
	if ref >= max-1 {
		return max - diff - 1
	}
	if 2*ref < max {
		if diff <= 2*ref {
			if diff&1 != 0 {
				return ref + ((diff + 1) >> 1)
			}
			return ref - (diff >> 1)
		}
		return diff
	}
	if diff <= 2*(max-ref-1) {
		if diff&1 != 0 {
			return ref + ((diff + 1) >> 1)
		}
		return ref - (diff >> 1)
	}
	return max - (diff + 1)
}

// segFeatureActive implements seg_feature_active, section 5.11.14.
func (t *tileDecoder) segFeatureActive(feature int) bool {
	if !t.fs.fh.SegmentationEnabled {
		return false
	}
	if t.segmentID < 0 || t.segmentID >= MAX_SEGMENTS {
		return false
	}
	return t.fs.fh.FeatureEnabled[t.segmentID][feature]
}

// readSkip implements read_skip, section 5.11.11.
func (t *tileDecoder) readSkip() {
	if t.fs.fh.SegIdPreSkip && t.segFeatureActive(SEG_LVL_SKIP) {
		t.skip = true
		return
	}
	ctx := 0
	if t.availU && t.fs.skipAt(t.miRow-1, t.miCol) {
		ctx++
	}
	if t.availL && t.fs.skipAt(t.miRow, t.miCol-1) {
		ctx++
	}
	t.skip = t.r.Symbol(t.cdf.SkipCdf[ctx]) != 0
}

// readCdef implements read_cdef, section 5.11.56.
func (t *tileDecoder) readCdef() {
	// read_cdef also returns early when the frame allows intra block copy: the
	// spec and the reference decoder both skip the symbol there.
	if t.skip || t.fs.fh.CodedLossless || !t.fs.seq.EnableCdef || t.fs.fh.AllowIntrabc {
		return
	}
	cdefSize4 := Num_4x4_Blocks_Wide[BLOCK_64X64]
	cdefMask4 := ^(cdefSize4 - 1)
	r := t.miRow & cdefMask4
	c := t.miCol & cdefMask4
	if t.getCdefIdx(r, c) != -1 {
		return
	}
	idx := int8(t.r.Literal(t.fs.fh.CdefBits))
	w4 := Num_4x4_Blocks_Wide[t.miSize]
	h4 := Num_4x4_Blocks_High[t.miSize]
	for i := r; i < r+h4; i += cdefSize4 {
		for j := c; j < c+w4; j += cdefSize4 {
			t.setCdefIdx(i, j, idx)
		}
	}
}

// readDeltaQIndex implements read_delta_qindex, section 5.11.12.
func (t *tileDecoder) readDeltaQIndex() {
	if t.miSize == t.fs.sbSize && t.skip {
		return
	}
	if !t.readDeltas {
		return
	}
	deltaQAbs := t.r.Symbol(t.cdf.DeltaQCdf)
	if deltaQAbs == DELTA_Q_SMALL {
		remBits := int(t.r.Literal(3)) + 1
		absBits := int(t.r.Literal(remBits))
		deltaQAbs = absBits + (1 << remBits) + 1
	}
	if deltaQAbs != 0 {
		reduced := deltaQAbs
		if t.r.Literal(1) != 0 {
			reduced = -deltaQAbs
		}
		t.currentQIndex = clip3(1, 255, t.currentQIndex+(reduced<<t.fs.fh.DeltaQRes))
	}
}

// readDeltaLf implements read_delta_lf, section 5.11.13.
func (t *tileDecoder) readDeltaLf() {
	if t.miSize == t.fs.sbSize && t.skip {
		return
	}
	if !t.readDeltas || !t.fs.fh.DeltaLfPresent {
		return
	}
	frameLfCount := 1
	if t.fs.fh.DeltaLfMulti {
		frameLfCount = FRAME_LF_COUNT - 2
		if t.fs.numPlanes > 1 {
			frameLfCount = FRAME_LF_COUNT
		}
	}
	for i := 0; i < frameLfCount; i++ {
		cdf := t.cdf.DeltaLFCdf
		if t.fs.fh.DeltaLfMulti {
			cdf = t.cdf.DeltaLFMultiCdf[i]
		}
		deltaLfAbs := t.r.Symbol(cdf)
		if deltaLfAbs == DELTA_LF_SMALL {
			n := int(t.r.Literal(3)) + 1
			bits := int(t.r.Literal(n))
			deltaLfAbs = bits + (1 << n) + 1
		}
		if deltaLfAbs != 0 {
			reduced := deltaLfAbs
			if t.r.Literal(1) != 0 {
				reduced = -deltaLfAbs
			}
			v := clip3(-MAX_LOOP_FILTER, MAX_LOOP_FILTER,
				int(t.deltaLF[i])+(reduced<<t.fs.fh.DeltaLfRes))
			t.deltaLF[i] = int8(v)
		}
	}
}

// intraAngleInfoY implements intra_angle_info_y, section 5.11.42.
func (t *tileDecoder) intraAngleInfoY() {
	t.angleDeltaY = 0
	if t.miSize >= BLOCK_8X8 && isDirectionalMode(t.yMode) {
		t.angleDeltaY = t.r.Symbol(t.cdf.AngleDeltaCdf[t.yMode-V_PRED]) - MAX_ANGLE_DELTA
	}
}

// intraAngleInfoUV implements intra_angle_info_uv, section 5.11.43.
func (t *tileDecoder) intraAngleInfoUV() {
	t.angleDeltaU = 0
	if t.miSize >= BLOCK_8X8 && isDirectionalMode(t.uvMode) {
		t.angleDeltaU = t.r.Symbol(t.cdf.AngleDeltaCdf[t.uvMode-V_PRED]) - MAX_ANGLE_DELTA
	}
}

// readCflAlphas implements read_cfl_alphas, section 5.11.45.
func (t *tileDecoder) readCflAlphas() {
	signs := t.r.Symbol(t.cdf.CflSignCdf)
	signU := (signs + 1) / 3
	signV := (signs + 1) % 3
	const cflSignZero = 0
	const cflSignNeg = 1
	if signU != cflSignZero {
		ctx := (signU-1)*3 + signV
		t.cflAlphaU = 1 + t.r.Symbol(t.cdf.CflAlphaCdf[ctx])
		if signU == cflSignNeg {
			t.cflAlphaU = -t.cflAlphaU
		}
	} else {
		t.cflAlphaU = 0
	}
	if signV != cflSignZero {
		ctx := (signV-1)*3 + signU
		t.cflAlphaV = 1 + t.r.Symbol(t.cdf.CflAlphaCdf[ctx])
		if signV == cflSignNeg {
			t.cflAlphaV = -t.cflAlphaV
		}
	} else {
		t.cflAlphaV = 0
	}
}

// filterIntraModeInfo implements filter_intra_mode_info, section 5.11.24.
func (t *tileDecoder) filterIntraModeInfo() {
	t.useFilterIntra = false
	t.filterIntraMode = FILTER_DC_PRED
	if t.fs.seq.EnableFilterIntra &&
		t.yMode == DC_PRED && t.paletteSizeY == 0 &&
		maxInt(Block_Width[t.miSize], Block_Height[t.miSize]) <= 32 {
		t.useFilterIntra = t.r.Symbol(t.cdf.FilterIntraCdf[t.miSize]) != 0
		if t.useFilterIntra {
			t.filterIntraMode = FilterIntraMode(t.r.Symbol(t.cdf.FilterIntraModeCdf))
		}
	}
}

// readTxSize implements read_tx_size, section 5.11.15.
func (t *tileDecoder) readTxSize(allowSelect bool) {
	if t.lossless {
		t.txSize = TX_4X4
		return
	}
	maxRectTxSize := Max_Tx_Size_Rect[t.miSize]
	maxTxDepth := Max_Tx_Depth[t.miSize]
	t.txSize = maxRectTxSize
	if t.miSize > BLOCK_4X4 && allowSelect && t.fs.fh.TxMode == TX_MODE_SELECT {
		depth := t.r.Symbol(t.txDepthCdf(maxRectTxSize, maxTxDepth))
		for i := 0; i < depth; i++ {
			t.txSize = Split_Tx_Size[t.txSize]
		}
	}
}

// txDepthCdf implements the cdf selection for tx_depth, section 8.3.2.
func (t *tileDecoder) txDepthCdf(maxRectTxSize TxSize, maxTxDepth int) []uint16 {
	maxTxWidth := Tx_Width[maxRectTxSize]
	maxTxHeight := Tx_Height[maxRectTxSize]

	// The tx_depth context takes a neighbour's block size when that neighbour
	// is inter, and only its transform size when it is intra. An intra block
	// copy block counts as inter, so skipping this branch reads a different
	// CDF for the blocks that border one.
	aboveW := 0
	if t.availU {
		if t.fs.isInterAt(t.miRow-1, t.miCol) {
			aboveW = Block_Width[t.fs.miSizeAt(t.miRow-1, t.miCol)]
		} else {
			aboveW = t.getAboveTxWidth(t.miRow, t.miCol)
		}
	}
	leftH := 0
	if t.availL {
		if t.fs.isInterAt(t.miRow, t.miCol-1) {
			leftH = Block_Height[t.fs.miSizeAt(t.miRow, t.miCol-1)]
		} else {
			leftH = t.getLeftTxHeight(t.miRow, t.miCol)
		}
	}
	ctx := 0
	if aboveW >= maxTxWidth {
		ctx++
	}
	if leftH >= maxTxHeight {
		ctx++
	}
	switch maxTxDepth {
	case 4:
		return t.cdf.Tx64x64Cdf[ctx]
	case 3:
		return t.cdf.Tx32x32Cdf[ctx]
	case 2:
		return t.cdf.Tx16x16Cdf[ctx]
	default:
		return t.cdf.Tx8x8Cdf[ctx]
	}
}

// getAboveTxWidth is the function of the same name in section 8.3.2. An intra
// frame never satisfies the IsInters test, so only the InterTxSizes branch and
// the unavailable branch can be taken.
func (t *tileDecoder) getAboveTxWidth(row, col int) int {
	if row == t.miRow && !t.availU {
		return 64
	}
	return Tx_Width[t.fs.interTxSizeAt(row-1, col)]
}

func (t *tileDecoder) getLeftTxHeight(row, col int) int {
	if col == t.miCol && !t.availL {
		return 64
	}
	return Tx_Height[t.fs.interTxSizeAt(row, col-1)]
}

// readBlockTxSize implements read_block_tx_size, section 5.11.16.
//
// An intra block copy block sets is_inter, so it takes the read_var_tx_size
// branch with the rest of the inter blocks; only a plain intra block reads a
// single transform size for the whole block.
func (t *tileDecoder) readBlockTxSize() {
	bw4 := Num_4x4_Blocks_Wide[t.miSize]
	bh4 := Num_4x4_Blocks_High[t.miSize]
	if t.fs.fh.TxMode == TX_MODE_SELECT && t.miSize > BLOCK_4X4 &&
		t.isInter && !t.skip && !t.lossless {
		maxTxSz := Max_Tx_Size_Rect[t.miSize]
		txW4 := Tx_Width[maxTxSz] / MI_SIZE
		txH4 := Tx_Height[maxTxSz] / MI_SIZE
		// A skipped inter block still runs the tree walk: txfm_split is only
		// read while the node is larger than 8x8 and the recursion is at most
		// two deep, so a fully split 8x8 reads nothing at all.
		for row := t.miRow; row < t.miRow+bh4; row += txH4 {
			for col := t.miCol; col < t.miCol+bw4; col += txW4 {
				t.readVarTxSize(row, col, maxTxSz, 0)
			}
		}
		return
	}
	t.readTxSize(!t.skip || !t.isInter)
	for row := t.miRow; row < t.miRow+bh4; row++ {
		for col := t.miCol; col < t.miCol+bw4; col++ {
			if t.fs.miInside(row, col) {
				t.fs.interTxSizes[t.fs.miIndex(row, col)] = t.txSize
			}
		}
	}
}

// readVarTxSize implements read_var_tx_size, section 5.11.16: it reads the
// transform size tree of an inter block and records the leaf sizes.
func (t *tileDecoder) readVarTxSize(row, col int, txSz TxSize, depth int) {
	if row >= t.fs.miRows || col >= t.fs.miCols {
		return
	}
	w4 := Tx_Width[txSz] / MI_SIZE
	h4 := Tx_Height[txSz] / MI_SIZE
	split := 0
	if txSz != TX_4X4 && depth != MAX_VARTX_DEPTH {
		split = t.r.Symbol(t.txfmSplitCdf(row, col, txSz, depth))
	}
	if split != 0 {
		subTxSz := Split_Tx_Size[txSz]
		stepW := Tx_Width[subTxSz] / MI_SIZE
		stepH := Tx_Height[subTxSz] / MI_SIZE
		for i := 0; i < h4; i += stepH {
			for j := 0; j < w4; j += stepW {
				t.readVarTxSize(row+i, col+j, subTxSz, depth+1)
			}
		}
		return
	}
	for i := 0; i < h4; i++ {
		for j := 0; j < w4; j++ {
			if t.fs.miInside(row+i, col+j) {
				t.fs.interTxSizes[t.fs.miIndex(row+i, col+j)] = txSz
			}
		}
	}
	if t.miRow == row && t.miCol == col {
		t.txSize = txSz
	}
}

// txfmSplitCdf picks the CDF of txfm_split.
//
// The table is not indexed by the transform size. The context is built from how
// deep the tree already is and whether the transforms above and to the left are
// smaller than this node, which is what keeps encoder and decoder in step.
func (t *tileDecoder) txfmSplitCdf(row, col int, txSz TxSize, depth int) []uint16 {
	lw := Tx_Width_Log2[txSz] - 2
	lh := Tx_Height_Log2[txSz] - 2
	maxDim := lw
	if lh > maxDim {
		maxDim = lh
	}
	cat := 2*(4-maxDim) - depth
	ctx := 0
	if t.aboveTxLog2Width(row, col) < lw {
		ctx++
	}
	if t.leftTxLog2Height(row, col) < lh {
		ctx++
	}
	idx := cat*3 + ctx
	if idx < 0 {
		idx = 0
	}
	if idx >= len(t.cdf.TxfmSplitCdf) {
		idx = len(t.cdf.TxfmSplitCdf) - 1
	}
	return t.cdf.TxfmSplitCdf[idx]
}

// aboveTxLog2Width is log2 of the transform width above a position in 4x4
// units; a position with no coded neighbour above counts as the widest
// transform, which clears the context bit.
func (t *tileDecoder) aboveTxLog2Width(row, col int) int {
	if row == t.miRow && !t.availU {
		return 4
	}
	if row <= 0 || col < 0 || col >= t.fs.miCols || row > t.fs.miRows {
		return 4
	}
	up := t.fs.miIndex(row-1, col)
	if t.fs.skips[up] && t.fs.isInters[up] {
		return Mi_Width_Log2[t.fs.miSizes[up]]
	}
	return Tx_Width_Log2[t.fs.interTxSizeAt(row-1, col)] - 2
}

// leftTxLog2Height is the vertical counterpart of aboveTxLog2Width.
func (t *tileDecoder) leftTxLog2Height(row, col int) int {
	if col == t.miCol && !t.availL {
		return 4
	}
	if col <= 0 || row < 0 || row >= t.fs.miRows || col > t.fs.miCols {
		return 4
	}
	l := t.fs.miIndex(row, col-1)
	if t.fs.skips[l] && t.fs.isInters[l] {
		return Mi_Height_Log2[t.fs.miSizes[l]]
	}
	return Tx_Height_Log2[t.fs.interTxSizeAt(row, col-1)] - 2
}

// paletteModeInfo implements palette_mode_info, section 5.11.46.
func (t *tileDecoder) paletteModeInfo() {
	bsizeCtx := Mi_Width_Log2[t.miSize] + Mi_Height_Log2[t.miSize] - 2
	if bsizeCtx < 0 || bsizeCtx >= PALETTE_BLOCK_SIZE_CONTEXTS {
		return
	}
	bitDepth := t.fs.bitDepth
	var cache [2 * PALETTE_COLORS]uint16

	if t.yMode == DC_PRED {
		ctx := 0
		if t.availU && t.fs.paletteSizeAt(0, t.miRow-1, t.miCol) > 0 {
			ctx++
		}
		if t.availL && t.fs.paletteSizeAt(0, t.miRow, t.miCol-1) > 0 {
			ctx++
		}
		if t.r.Symbol(t.cdf.PaletteYModeCdf[bsizeCtx][ctx]) != 0 {
			t.paletteSizeY = t.r.Symbol(t.cdf.PaletteYSizeCdf[bsizeCtx]) + 2
			cacheN := t.getPaletteCache(0, cache[:])
			idx := 0
			for i := 0; i < cacheN && idx < t.paletteSizeY; i++ {
				if t.r.Literal(1) != 0 {
					t.paletteColorsY[idx] = cache[i]
					idx++
				}
			}
			paletteBits := 0
			if idx < t.paletteSizeY {
				t.paletteColorsY[idx] = uint16(t.r.Literal(bitDepth))
				idx++
			}
			if idx < t.paletteSizeY {
				paletteBits = bitDepth - 3 + int(t.r.Literal(2))
			}
			for idx < t.paletteSizeY {
				delta := int(t.r.Literal(paletteBits)) + 1
				v := clip1(int(t.paletteColorsY[idx-1])+delta, bitDepth)
				t.paletteColorsY[idx] = uint16(v)
				rng := (1 << bitDepth) - v - 1
				paletteBits = minInt(paletteBits, ceilLog2(rng))
				idx++
			}
			sortColors(t.paletteColorsY[:t.paletteSizeY])
		}
	}

	if t.hasChroma && t.uvMode == DC_PRED {
		ctx := 0
		if t.paletteSizeY > 0 {
			ctx = 1
		}
		if t.r.Symbol(t.cdf.PaletteUVModeCdf[ctx]) != 0 {
			t.paletteSizeUV = t.r.Symbol(t.cdf.PaletteUVSizeCdf[bsizeCtx]) + 2
			cacheN := t.getPaletteCache(1, cache[:])
			idx := 0
			for i := 0; i < cacheN && idx < t.paletteSizeUV; i++ {
				if t.r.Literal(1) != 0 {
					t.paletteColorsU[idx] = cache[i]
					idx++
				}
			}
			paletteBits := 0
			if idx < t.paletteSizeUV {
				t.paletteColorsU[idx] = uint16(t.r.Literal(bitDepth))
				idx++
			}
			if idx < t.paletteSizeUV {
				paletteBits = bitDepth - 3 + int(t.r.Literal(2))
			}
			for idx < t.paletteSizeUV {
				delta := int(t.r.Literal(paletteBits))
				v := clip1(int(t.paletteColorsU[idx-1])+delta, bitDepth)
				t.paletteColorsU[idx] = uint16(v)
				rng := (1 << bitDepth) - v
				paletteBits = minInt(paletteBits, ceilLog2(rng))
				idx++
			}
			sortColors(t.paletteColorsU[:t.paletteSizeUV])

			if t.r.Literal(1) != 0 {
				maxVal := 1 << bitDepth
				paletteBits := bitDepth - 4 + int(t.r.Literal(2))
				t.paletteColorsV[0] = uint16(t.r.Literal(bitDepth))
				for idx := 1; idx < t.paletteSizeUV; idx++ {
					delta := int(t.r.Literal(paletteBits))
					if delta != 0 && t.r.Literal(1) != 0 {
						delta = -delta
					}
					val := int(t.paletteColorsV[idx-1]) + delta
					if val < 0 {
						val += maxVal
					}
					if val >= maxVal {
						val -= maxVal
					}
					t.paletteColorsV[idx] = uint16(clip1(val, bitDepth))
				}
			} else {
				for idx := 0; idx < t.paletteSizeUV; idx++ {
					t.paletteColorsV[idx] = uint16(t.r.Literal(bitDepth))
				}
			}
		}
	}
}

// getPaletteCache implements get_palette_cache, section 5.11.46.
func (t *tileDecoder) getPaletteCache(plane int, cache []uint16) int {
	aboveN := 0
	if (t.miRow*MI_SIZE)%64 != 0 {
		aboveN = t.fs.paletteSizeAt(plane, t.miRow-1, t.miCol)
	}
	leftN := 0
	if t.availL {
		leftN = t.fs.paletteSizeAt(plane, t.miRow, t.miCol-1)
	}
	aboveIdx, leftIdx, n := 0, 0, 0
	push := func(v uint16) {
		if n == 0 || v != cache[n-1] {
			if n < len(cache) {
				cache[n] = v
				n++
			}
		}
	}
	for aboveIdx < aboveN && leftIdx < leftN {
		aboveC := t.fs.paletteColorAt(plane, t.miRow-1, t.miCol, aboveIdx)
		leftC := t.fs.paletteColorAt(plane, t.miRow, t.miCol-1, leftIdx)
		if leftC < aboveC {
			push(leftC)
			leftIdx++
		} else {
			push(aboveC)
			aboveIdx++
			if leftC == aboveC {
				leftIdx++
			}
		}
	}
	for aboveIdx < aboveN {
		v := t.fs.paletteColorAt(plane, t.miRow-1, t.miCol, aboveIdx)
		aboveIdx++
		push(v)
	}
	for leftIdx < leftN {
		v := t.fs.paletteColorAt(plane, t.miRow, t.miCol-1, leftIdx)
		leftIdx++
		push(v)
	}
	return n
}

// paletteTokens implements palette_tokens, section 5.11.49.
func (t *tileDecoder) paletteTokens() error {
	blockHeight := Block_Height[t.miSize]
	blockWidth := Block_Width[t.miSize]
	onscreenHeight := minInt(blockHeight, (t.fs.miRows-t.miRow)*MI_SIZE)
	onscreenWidth := minInt(blockWidth, (t.fs.miCols-t.miCol)*MI_SIZE)

	if t.paletteSizeY > 0 {
		t.colorMapYBuf = resizeU8(t.colorMapYBuf, blockWidth*blockHeight)
		t.colorMapY = ColorMap{Entries: t.colorMapYBuf, Stride: blockWidth}
		if err := t.readColorMap(&t.colorMapY, t.paletteSizeY,
			blockWidth, blockHeight, onscreenWidth, onscreenHeight, true); err != nil {
			return err
		}
	}

	if t.paletteSizeUV > 0 {
		blockHeight >>= t.fs.subY
		blockWidth >>= t.fs.subX
		onscreenHeight >>= t.fs.subY
		onscreenWidth >>= t.fs.subX
		if blockWidth < 4 {
			blockWidth += 2
			onscreenWidth += 2
		}
		if blockHeight < 4 {
			blockHeight += 2
			onscreenHeight += 2
		}
		t.colorMapUVBuf = resizeU8(t.colorMapUVBuf, blockWidth*blockHeight)
		t.colorMapUV = ColorMap{Entries: t.colorMapUVBuf, Stride: blockWidth}
		if err := t.readColorMap(&t.colorMapUV, t.paletteSizeUV,
			blockWidth, blockHeight, onscreenWidth, onscreenHeight, false); err != nil {
			return err
		}
	}
	return t.r.Err()
}

// readColorMap is the body palette_tokens repeats for the luma and the chroma
// color map, section 5.11.49.
func (t *tileDecoder) readColorMap(m *ColorMap, paletteSize, blockWidth, blockHeight, onscreenWidth, onscreenHeight int, luma bool) error {
	if onscreenWidth <= 0 || onscreenHeight <= 0 {
		return fmt.Errorf("%w: palette block off screen", ErrBitstream)
	}
	m.setAt(0, 0, uint8(t.r.NS(uint32(paletteSize))))
	for i := 1; i < onscreenHeight+onscreenWidth-1; i++ {
		for j := minInt(i, onscreenWidth-1); j >= maxInt(0, i-onscreenHeight+1); j-- {
			hash := t.getPaletteColorContext(m, i-j, j, paletteSize)
			ctx := 0
			if hash >= 0 && hash < len(tables.Palette_Color_Context) {
				ctx = int(tables.Palette_Color_Context[hash])
			}
			if ctx < 0 || ctx >= PALETTE_COLOR_CONTEXTS {
				ctx = 0
			}
			idx := t.r.Symbol(t.paletteColorCdf(paletteSize, ctx, luma))
			if idx < 0 || idx >= PALETTE_COLORS {
				return fmt.Errorf("%w: palette color index", ErrBitstream)
			}
			m.setAt(i-j, j, uint8(t.colorOrder[idx]))
		}
	}
	for i := 0; i < onscreenHeight; i++ {
		v := uint8(m.at(i, onscreenWidth-1))
		for j := onscreenWidth; j < blockWidth; j++ {
			m.setAt(i, j, v)
		}
	}
	for i := onscreenHeight; i < blockHeight; i++ {
		for j := 0; j < blockWidth; j++ {
			m.setAt(i, j, uint8(m.at(onscreenHeight-1, j)))
		}
	}
	return nil
}

// paletteColorCdf implements the cdf selection for palette_color_idx_y and
// palette_color_idx_uv, section 8.3.2.
func (t *tileDecoder) paletteColorCdf(paletteSize, ctx int, luma bool) []uint16 {
	if luma {
		switch paletteSize {
		case 2:
			return t.cdf.PaletteSize2YColorCdf[ctx]
		case 3:
			return t.cdf.PaletteSize3YColorCdf[ctx]
		case 4:
			return t.cdf.PaletteSize4YColorCdf[ctx]
		case 5:
			return t.cdf.PaletteSize5YColorCdf[ctx]
		case 6:
			return t.cdf.PaletteSize6YColorCdf[ctx]
		case 7:
			return t.cdf.PaletteSize7YColorCdf[ctx]
		default:
			return t.cdf.PaletteSize8YColorCdf[ctx]
		}
	}
	switch paletteSize {
	case 2:
		return t.cdf.PaletteSize2UVColorCdf[ctx]
	case 3:
		return t.cdf.PaletteSize3UVColorCdf[ctx]
	case 4:
		return t.cdf.PaletteSize4UVColorCdf[ctx]
	case 5:
		return t.cdf.PaletteSize5UVColorCdf[ctx]
	case 6:
		return t.cdf.PaletteSize6UVColorCdf[ctx]
	case 7:
		return t.cdf.PaletteSize7UVColorCdf[ctx]
	default:
		return t.cdf.PaletteSize8UVColorCdf[ctx]
	}
}

// getPaletteColorContext implements get_palette_color_context, section 5.11.50.
// It fills t.colorOrder and returns ColorContextHash.
func (t *tileDecoder) getPaletteColorContext(m *ColorMap, r, c, n int) int {
	for i := 0; i < PALETTE_COLORS; i++ {
		t.scores[i] = 0
		t.colorOrder[i] = i
	}
	add := func(pos, weight int) {
		if pos >= 0 && pos < PALETTE_COLORS {
			t.scores[pos] += weight
		}
	}
	if c > 0 {
		add(m.at(r, c-1), 2)
	}
	if r > 0 && c > 0 {
		add(m.at(r-1, c-1), 1)
	}
	if r > 0 {
		add(m.at(r-1, c), 2)
	}
	for i := 0; i < PALETTE_NUM_NEIGHBORS; i++ {
		maxScore := t.scores[i]
		maxIdx := i
		for j := i + 1; j < n && j < PALETTE_COLORS; j++ {
			if t.scores[j] > maxScore {
				maxScore = t.scores[j]
				maxIdx = j
			}
		}
		if maxIdx != i {
			maxScore = t.scores[maxIdx]
			maxColorOrder := t.colorOrder[maxIdx]
			for k := maxIdx; k > i; k-- {
				t.scores[k] = t.scores[k-1]
				t.colorOrder[k] = t.colorOrder[k-1]
			}
			t.scores[i] = maxScore
			t.colorOrder[i] = maxColorOrder
		}
	}
	hash := 0
	for i := 0; i < PALETTE_NUM_NEIGHBORS; i++ {
		hash += t.scores[i] * Palette_Color_Hash_Multipliers[i]
	}
	return hash
}

// readLr implements read_lr, section 5.11.57.
func (t *tileDecoder) readLr(r, c int, bSize BlockSize) {
	if t.fs.fh.AllowIntrabc {
		return
	}
	w := Num_4x4_Blocks_Wide[bSize]
	h := Num_4x4_Blocks_High[bSize]
	for plane := 0; plane < t.fs.numPlanes; plane++ {
		p := &t.fs.lr[plane]
		if p.FrameRestorationType == RESTORE_NONE {
			continue
		}
		subX, subY := t.fs.planeSubsampling(plane)
		unitSize := p.UnitSize
		unitRows := countUnitsInFrame(unitSize, round2Int(t.fs.fh.FrameHeight, subY))
		unitCols := countUnitsInFrame(unitSize, round2Int(t.fs.fh.UpscaledWidth, subX))
		unitRowStart := (r*(MI_SIZE>>subY) + unitSize - 1) / unitSize
		unitRowEnd := minInt(unitRows, ((r+h)*(MI_SIZE>>subY)+unitSize-1)/unitSize)
		var numerator, denominator int
		if t.fs.fh.UseSuperres {
			numerator = (MI_SIZE >> subX) * t.fs.fh.SuperresDenom
			denominator = unitSize * SUPERRES_NUM
		} else {
			numerator = MI_SIZE >> subX
			denominator = unitSize
		}
		unitColStart := (c*numerator + denominator - 1) / denominator
		unitColEnd := minInt(unitCols, ((c+w)*numerator+denominator-1)/denominator)
		for unitRow := unitRowStart; unitRow < unitRowEnd; unitRow++ {
			for unitCol := unitColStart; unitCol < unitColEnd; unitCol++ {
				t.readLrUnit(plane, unitRow, unitCol, unitCols)
			}
		}
	}
}

// readLrUnit implements read_lr_unit, section 5.11.58.
func (t *tileDecoder) readLrUnit(plane, unitRow, unitCol, unitCols int) {
	p := &t.fs.lr[plane]
	var restorationType RestorationType
	switch p.FrameRestorationType {
	case RESTORE_WIENER:
		restorationType = RESTORE_NONE
		if t.r.Symbol(t.cdf.UseWienerCdf) != 0 {
			restorationType = RESTORE_WIENER
		}
	case RESTORE_SGRPROJ:
		restorationType = RESTORE_NONE
		if t.r.Symbol(t.cdf.UseSgrprojCdf) != 0 {
			restorationType = RESTORE_SGRPROJ
		}
	default:
		restorationType = RestorationType(t.r.Symbol(t.cdf.RestorationTypeCdf))
	}

	var unit LrUnitParams
	unit.Type = restorationType
	switch restorationType {
	case RESTORE_WIENER:
		for pass := 0; pass < 2; pass++ {
			firstCoeff := 0
			if plane != 0 {
				firstCoeff = 1
				unit.Wiener[pass][0] = 0
			}
			for j := firstCoeff; j < WIENER_COEFFS; j++ {
				v := t.decodeSignedSubexpWithRefBool(
					Wiener_Taps_Min[j], Wiener_Taps_Max[j]+1, Wiener_Taps_K[j],
					t.refLrWiener[plane][pass][j])
				unit.Wiener[pass][j] = int32(v)
				t.refLrWiener[plane][pass][j] = v
			}
		}
	case RESTORE_SGRPROJ:
		set := int(t.r.Literal(SGRPROJ_PARAMS_BITS))
		unit.SgrSet = set
		for i := 0; i < 2; i++ {
			radius := Sgr_Params[set][i*2]
			lo := int(tables.Sgrproj_Xqd_Min[i])
			hi := int(tables.Sgrproj_Xqd_Max[i])
			v := 0
			if radius != 0 {
				v = t.decodeSignedSubexpWithRefBool(lo, hi+1, SGRPROJ_PRJ_SUBEXP_K,
					t.refSgrXqd[plane][i])
			} else if i == 1 {
				v = clip3(lo, hi, (1<<SGRPROJ_PRJ_BITS)-t.refSgrXqd[plane][0])
			}
			unit.Xqd[i] = int32(v)
			t.refSgrXqd[plane][i] = v
		}
	}

	if unitCols > 0 {
		i := unitRow*unitCols + unitCol
		if i >= 0 && i < len(p.Units) {
			p.Units[i] = unit
		}
	}
}

// decodeSignedSubexpWithRefBool is the function of the same name in section
// 5.11.58.
func (t *tileDecoder) decodeSignedSubexpWithRefBool(low, high, k, r int) int {
	return t.decodeUnsignedSubexpWithRefBool(high-low, k, r-low) + low
}

func (t *tileDecoder) decodeUnsignedSubexpWithRefBool(mx, k, r int) int {
	v := t.decodeSubexpBool(mx, k)
	if (r << 1) <= mx {
		return inverseRecenter(r, v)
	}
	return mx - 1 - inverseRecenter(mx-1-r, v)
}

func (t *tileDecoder) decodeSubexpBool(numSyms, k int) int {
	i := 0
	mk := 0
	for {
		b2 := k
		if i != 0 {
			b2 = k + i - 1
		}
		if b2 < 0 || b2 > 30 {
			return mk
		}
		a := 1 << b2
		if numSyms <= mk+3*a {
			return int(t.r.NS(uint32(numSyms-mk))) + mk
		}
		if t.r.Literal(1) != 0 {
			i++
			mk += a
		} else {
			return int(t.r.Literal(b2)) + mk
		}
		if t.r.Err() != nil {
			return mk
		}
	}
}

// setAt writes one ColorMap entry, ignoring positions outside the block.
func (m *ColorMap) setAt(row, col int, v uint8) {
	if m == nil || row < 0 || col < 0 || col >= m.Stride {
		return
	}
	i := row*m.Stride + col
	if i < 0 || i >= len(m.Entries) {
		return
	}
	m.Entries[i] = v
}

func resizeU8(b []uint8, n int) []uint8 {
	if cap(b) < n {
		return make([]uint8, n)
	}
	b = b[:n]
	for i := range b {
		b[i] = 0
	}
	return b
}

func sortColors(c []uint16) {
	for i := 1; i < len(c); i++ {
		v := c[i]
		j := i - 1
		for j >= 0 && c[j] > v {
			c[j+1] = c[j]
			j--
		}
		c[j+1] = v
	}
}

func clip1(v, bitDepth int) int {
	return clip3(0, (1<<bitDepth)-1, v)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// round2Int is Round2 for plain integers, section 4.7.
func round2Int(x, n int) int {
	if n <= 0 {
		return x
	}
	return (x + (1 << (n - 1))) >> n
}

// ceilLog2 is the function of the same name in section 4.7.
func ceilLog2(x int) int {
	if x < 2 {
		return 0
	}
	i := 1
	p := 2
	for p < x {
		i++
		p = p << 1
	}
	return i
}
