package av1

// Reference frame slots, section 6.10.24.
const (
	INTRA_FRAME   = 0
	LAST_FRAME    = 1
	LAST2_FRAME   = 2
	LAST3_FRAME   = 3
	GOLDEN_FRAME  = 4
	BWDREF_FRAME  = 5
	ALTREF2_FRAME = 6
	ALTREF_FRAME  = 7
)

// Transform modes, section 6.8.21.
const (
	ONLY_4X4        uint8 = 0
	TX_MODE_LARGEST uint8 = 1
	TX_MODE_SELECT  uint8 = 2
)

// Global motion model types, section 6.8.17.
const (
	IDENTITY    uint8 = 0
	TRANSLATION uint8 = 1
	ROTZOOM     uint8 = 2
	AFFINE      uint8 = 3
)

// Global motion precision, section 3.
const (
	WARPEDMODEL_PREC_BITS   = 16
	GM_ABS_TRANS_BITS       = 12
	GM_ABS_TRANS_ONLY_BITS  = 9
	GM_ABS_ALPHA_BITS       = 12
	GM_ALPHA_PREC_BITS      = 15
	GM_TRANS_PREC_BITS      = 6
	GM_TRANS_ONLY_PREC_BITS = 3
)

// Section 5.9.14.
var (
	Segmentation_Feature_Bits   = [SEG_LVL_MAX]int{8, 6, 6, 6, 6, 3, 0, 0}
	Segmentation_Feature_Signed = [SEG_LVL_MAX]bool{true, true, true, true, true, false, false, false}
	Segmentation_Feature_Max    = [SEG_LVL_MAX]int{
		255, MAX_LOOP_FILTER, MAX_LOOP_FILTER,
		MAX_LOOP_FILTER, MAX_LOOP_FILTER, 7, 0, 0,
	}
)

// Section 5.9.20.
var Remap_Lr_Type = [4]RestorationType{
	RESTORE_NONE, RESTORE_SWITCHABLE, RESTORE_WIENER, RESTORE_SGRPROJ,
}

// FrameHeader holds uncompressed_header(), section 5.9.2, together with every
// variable that section derives. Field names follow the spec: syntax elements
// keep their snake_case meaning in Go casing, derived variables keep theirs.
type FrameHeader struct {
	ShowExistingFrame bool
	FrameToShowMapIdx uint8
	DisplayFrameID    uint32

	FrameType          FrameType
	FrameIsIntra       bool
	ShowFrame          bool
	ShowableFrame      bool
	ErrorResilientMode bool

	DisableCdfUpdate        bool
	AllowScreenContentTools uint8
	ForceIntegerMv          uint8
	CurrentFrameID          uint32
	FrameSizeOverrideFlag   bool
	OrderHint               uint32
	PrimaryRefFrame         uint8

	BufferRemovalTimePresent bool
	BufferRemovalTime        [MAX_OPERATING_POINTS]uint32

	RefreshFrameFlags uint8
	RefOrderHint      [NUM_REF_FRAMES]uint32

	AllowHighPrecisionMv bool
	UseRefFrameMvs       bool
	AllowIntrabc         bool

	FrameRefsShortSignaling bool
	LastFrameIdx            uint8
	GoldFrameIdx            uint8
	RefFrameIdx             [REFS_PER_FRAME]uint8
	DeltaFrameID            [REFS_PER_FRAME]uint32

	InterpolationFilter    InterpFilter
	IsMotionModeSwitchable bool

	// Frame geometry, sections 5.9.5 to 5.9.9. FrameWidth is the coded width,
	// UpscaledWidth the width after superres, and RenderWidth/RenderHeight the
	// intended display size.
	FrameWidth    int
	FrameHeight   int
	UpscaledWidth int
	RenderWidth   int
	RenderHeight  int
	UseSuperres   bool
	SuperresDenom int
	MiCols        int
	MiRows        int

	DisableFrameEndUpdateCdf bool

	// Tiling, section 5.9.15. MiColStarts has TileCols+1 entries and
	// MiRowStarts has TileRows+1, the last being MiCols and MiRows.
	UniformTileSpacing  bool
	TileCols            int
	TileRows            int
	TileColsLog2        int
	TileRowsLog2        int
	MiColStarts         []int
	MiRowStarts         []int
	ContextUpdateTileID int
	TileSizeBytes       int

	// Quantization, section 5.9.12.
	BaseQIdx     uint8
	DeltaQYDc    int
	DeltaQUDc    int
	DeltaQUAc    int
	DeltaQVDc    int
	DeltaQVAc    int
	UsingQmatrix bool
	QmY          uint8
	QmU          uint8
	QmV          uint8

	// Segmentation, section 5.9.14.
	SegmentationEnabled        bool
	SegmentationUpdateMap      bool
	SegmentationTemporalUpdate bool
	SegmentationUpdateData     bool
	FeatureEnabled             [MAX_SEGMENTS][SEG_LVL_MAX]bool
	FeatureData                [MAX_SEGMENTS][SEG_LVL_MAX]int16
	SegIdPreSkip               bool
	LastActiveSegId            int

	// Per-block deltas, sections 5.9.17 and 5.9.18.
	DeltaQPresent  bool
	DeltaQRes      uint8
	DeltaLfPresent bool
	DeltaLfRes     uint8
	DeltaLfMulti   bool

	// Loop filter, section 5.9.11.
	LoopFilterLevel        [FRAME_LF_COUNT]uint8
	LoopFilterSharpness    uint8
	LoopFilterDeltaEnabled bool
	LoopFilterDeltaUpdate  bool
	LoopFilterRefDeltas    [TOTAL_REFS_PER_FRAME]int8
	LoopFilterModeDeltas   [2]int8

	// CDEF, section 5.9.19.
	CdefDamping       int
	CdefBits          int
	CdefYPriStrength  [8]uint8
	CdefYSecStrength  [8]uint8
	CdefUVPriStrength [8]uint8
	CdefUVSecStrength [8]uint8

	// Loop restoration, section 5.9.20.
	FrameRestorationType [MAX_PLANES]RestorationType
	UsesLr               bool
	LoopRestorationSize  [MAX_PLANES]int

	TxMode          uint8
	ReferenceSelect bool
	SkipModePresent bool
	SkipModeFrame   [2]int

	AllowWarpedMotion bool
	ReducedTxSet      bool

	GmType   [TOTAL_REFS_PER_FRAME]uint8
	GmParams [TOTAL_REFS_PER_FRAME][6]int32

	// Film grain, section 5.9.30. UpdateGrain and FilmGrainParamsRefIdx are
	// not part of the synthesis process, so they live here rather than in
	// FilmGrainParams.
	FilmGrain             FilmGrainParams
	UpdateGrain           bool
	FilmGrainParamsRefIdx uint8

	// Lossless derivation, section 5.9.2.
	CodedLossless bool
	AllLossless   bool
	LosslessArray [MAX_SEGMENTS]bool
	SegQMLevel    [3][MAX_SEGMENTS]uint8
}

// GetQIndex is the get_qindex function of section 7.12.2. currentQIndex is the
// tile decoder's CurrentQIndex and is ignored when ignoreDeltaQ is set.
func (fh *FrameHeader) GetQIndex(ignoreDeltaQ bool, segmentID int, currentQIndex int) int {
	if fh.SegmentationEnabled && fh.FeatureEnabled[segmentID][SEG_LVL_ALT_Q] {
		data := int(fh.FeatureData[segmentID][SEG_LVL_ALT_Q])
		qindex := int(fh.BaseQIdx) + data
		if !ignoreDeltaQ && fh.DeltaQPresent {
			qindex = currentQIndex + data
		}
		return clip3(0, 255, qindex)
	}
	if !ignoreDeltaQ && fh.DeltaQPresent {
		return currentQIndex
	}
	return int(fh.BaseQIdx)
}

// SegFeatureActiveIdx is section 5.11.14.
func (fh *FrameHeader) SegFeatureActiveIdx(segmentID, feature int) bool {
	return fh.SegmentationEnabled && fh.FeatureEnabled[segmentID][feature]
}

// ParseUncompressedHeader reads uncompressed_header(), section 5.9.2, from the
// start of payload. It returns the header and the bit position just past it, so
// a caller can continue into byte_alignment() and the tile group that follows.
func ParseUncompressedHeader(seq *SequenceHeader, payload []byte) (*FrameHeader, int, error) {
	if seq == nil {
		return nil, 0, ErrBitstream
	}
	r := newBitReader(payload)
	fh, err := uncompressedHeader(r, seq)
	if err != nil {
		return nil, 0, err
	}
	return fh, r.position(), nil
}

// 5.9.2.
func uncompressedHeader(r *bitReader, seq *SequenceHeader) (*FrameHeader, error) {
	fh := &FrameHeader{}

	idLen := 0
	if seq.FrameIDNumbersPresent {
		idLen = int(seq.AdditionalFrameIDLengthMinus1) +
			int(seq.DeltaFrameIDLengthMinus2) + 3
	}
	allFrames := uint8(1<<NUM_REF_FRAMES - 1)

	if seq.ReducedStillPictureHeader {
		fh.ShowExistingFrame = false
		fh.FrameType = KEY_FRAME
		fh.FrameIsIntra = true
		fh.ShowFrame = true
		fh.ShowableFrame = false
	} else {
		fh.ShowExistingFrame = r.f(1) != 0
		if fh.ShowExistingFrame {
			fh.FrameToShowMapIdx = uint8(r.f(3))
			if seq.DecoderModelInfoPresent && !seq.EqualPictureInterval {
				temporalPointInfo(r, seq)
			}
			fh.RefreshFrameFlags = 0
			if seq.FrameIDNumbersPresent {
				fh.DisplayFrameID = r.f(idLen)
			}
			// RefFrameType is decoder state this package does not keep; a
			// still image never shows an existing frame.
			return nil, ErrUnsupported
		}
		fh.FrameType = FrameType(r.f(2))
		fh.FrameIsIntra = fh.FrameType == INTRA_ONLY_FRAME || fh.FrameType == KEY_FRAME
		fh.ShowFrame = r.f(1) != 0
		if fh.ShowFrame && seq.DecoderModelInfoPresent && !seq.EqualPictureInterval {
			temporalPointInfo(r, seq)
		}
		if fh.ShowFrame {
			fh.ShowableFrame = fh.FrameType != KEY_FRAME
		} else {
			fh.ShowableFrame = r.f(1) != 0
		}
		if fh.FrameType == SWITCH_FRAME || (fh.FrameType == KEY_FRAME && fh.ShowFrame) {
			fh.ErrorResilientMode = true
		} else {
			fh.ErrorResilientMode = r.f(1) != 0
		}
	}

	if fh.FrameType == KEY_FRAME && fh.ShowFrame {
		for i := 0; i < NUM_REF_FRAMES; i++ {
			fh.RefOrderHint[i] = 0
		}
	}

	fh.DisableCdfUpdate = r.f(1) != 0
	if seq.SeqForceScreenContentTools == SELECT_SCREEN_CONTENT_TOOLS {
		fh.AllowScreenContentTools = uint8(r.f(1))
	} else {
		fh.AllowScreenContentTools = seq.SeqForceScreenContentTools
	}
	if fh.AllowScreenContentTools != 0 {
		if seq.SeqForceIntegerMv == SELECT_INTEGER_MV {
			fh.ForceIntegerMv = uint8(r.f(1))
		} else {
			fh.ForceIntegerMv = seq.SeqForceIntegerMv
		}
	} else {
		fh.ForceIntegerMv = 0
	}
	if fh.FrameIsIntra {
		fh.ForceIntegerMv = 1
	}

	if seq.FrameIDNumbersPresent {
		fh.CurrentFrameID = r.f(idLen)
	} else {
		fh.CurrentFrameID = 0
	}

	switch {
	case fh.FrameType == SWITCH_FRAME:
		fh.FrameSizeOverrideFlag = true
	case seq.ReducedStillPictureHeader:
		fh.FrameSizeOverrideFlag = false
	default:
		fh.FrameSizeOverrideFlag = r.f(1) != 0
	}

	fh.OrderHint = r.f(seq.OrderHintBits)
	if fh.FrameIsIntra || fh.ErrorResilientMode {
		fh.PrimaryRefFrame = PRIMARY_REF_NONE
	} else {
		fh.PrimaryRefFrame = uint8(r.f(3))
	}

	if seq.DecoderModelInfoPresent {
		fh.BufferRemovalTimePresent = r.f(1) != 0
		if fh.BufferRemovalTimePresent {
			for opNum := 0; opNum <= int(seq.OperatingPointsCntMinus1); opNum++ {
				if !seq.DecoderModelPresentForThisOp[opNum] {
					continue
				}
				// temporal_id and spatial_id come from the OBU extension
				// header; without one both are zero.
				opPtIdc := seq.OperatingPointIdc[opNum]
				inTemporalLayer := opPtIdc&1 != 0
				inSpatialLayer := opPtIdc>>8&1 != 0
				if opPtIdc == 0 || (inTemporalLayer && inSpatialLayer) {
					n := int(seq.BufferRemovalTimeLengthMinus1) + 1
					fh.BufferRemovalTime[opNum] = r.f(n)
				}
			}
		}
	}

	fh.AllowHighPrecisionMv = false
	fh.UseRefFrameMvs = false
	fh.AllowIntrabc = false

	if fh.FrameType == SWITCH_FRAME || (fh.FrameType == KEY_FRAME && fh.ShowFrame) {
		fh.RefreshFrameFlags = allFrames
	} else {
		fh.RefreshFrameFlags = uint8(r.f(8))
	}

	if !fh.FrameIsIntra || fh.RefreshFrameFlags != allFrames {
		if fh.ErrorResilientMode && seq.EnableOrderHint {
			for i := 0; i < NUM_REF_FRAMES; i++ {
				fh.RefOrderHint[i] = r.f(seq.OrderHintBits)
			}
		}
	}

	if fh.FrameIsIntra {
		frameSize(r, seq, fh)
		renderSize(r, fh)
		if fh.AllowScreenContentTools != 0 && fh.UpscaledWidth == fh.FrameWidth {
			fh.AllowIntrabc = r.f(1) != 0
		}
	} else {
		if !seq.EnableOrderHint {
			fh.FrameRefsShortSignaling = false
		} else {
			fh.FrameRefsShortSignaling = r.f(1) != 0
			if fh.FrameRefsShortSignaling {
				fh.LastFrameIdx = uint8(r.f(3))
				fh.GoldFrameIdx = uint8(r.f(3))
				// set_frame_refs() needs the reference frame buffers, which a
				// still image decoder does not keep.
				return nil, ErrUnsupported
			}
		}
		for i := 0; i < REFS_PER_FRAME; i++ {
			if !fh.FrameRefsShortSignaling {
				fh.RefFrameIdx[i] = uint8(r.f(3))
			}
			if seq.FrameIDNumbersPresent {
				n := int(seq.DeltaFrameIDLengthMinus2) + 2
				fh.DeltaFrameID[i] = r.f(n) + 1
			}
		}
		if fh.FrameSizeOverrideFlag && !fh.ErrorResilientMode {
			// frame_size_with_refs() reads sizes out of the reference frames.
			return nil, ErrUnsupported
		}
		frameSize(r, seq, fh)
		renderSize(r, fh)
		if fh.ForceIntegerMv != 0 {
			fh.AllowHighPrecisionMv = false
		} else {
			fh.AllowHighPrecisionMv = r.f(1) != 0
		}
		readInterpolationFilter(r, fh)
		fh.IsMotionModeSwitchable = r.f(1) != 0
		if fh.ErrorResilientMode || !seq.EnableRefFrameMvs {
			fh.UseRefFrameMvs = false
		} else {
			fh.UseRefFrameMvs = r.f(1) != 0
		}
	}

	if seq.ReducedStillPictureHeader || fh.DisableCdfUpdate {
		fh.DisableFrameEndUpdateCdf = true
	} else {
		fh.DisableFrameEndUpdateCdf = r.f(1) != 0
	}

	if fh.PrimaryRefFrame == PRIMARY_REF_NONE {
		setupPastIndependence(fh)
	} else {
		// load_previous() restores the deltas saved with the primary reference
		// frame; without reference state the defaults are all that is left.
		setupPastIndependence(fh)
	}

	if err := tileInfo(r, seq, fh); err != nil {
		return nil, err
	}
	quantizationParams(r, seq, fh)
	segmentationParams(r, fh)
	deltaQParams(r, fh)
	deltaLfParams(r, fh)

	fh.CodedLossless = true
	for segmentID := 0; segmentID < MAX_SEGMENTS; segmentID++ {
		qindex := fh.GetQIndex(true, segmentID, 0)
		fh.LosslessArray[segmentID] = qindex == 0 && fh.DeltaQYDc == 0 &&
			fh.DeltaQUAc == 0 && fh.DeltaQUDc == 0 &&
			fh.DeltaQVAc == 0 && fh.DeltaQVDc == 0
		if !fh.LosslessArray[segmentID] {
			fh.CodedLossless = false
		}
		if fh.UsingQmatrix {
			if fh.LosslessArray[segmentID] {
				fh.SegQMLevel[0][segmentID] = 15
				fh.SegQMLevel[1][segmentID] = 15
				fh.SegQMLevel[2][segmentID] = 15
			} else {
				fh.SegQMLevel[0][segmentID] = fh.QmY
				fh.SegQMLevel[1][segmentID] = fh.QmU
				fh.SegQMLevel[2][segmentID] = fh.QmV
			}
		}
	}
	fh.AllLossless = fh.CodedLossless && fh.FrameWidth == fh.UpscaledWidth

	loopFilterParams(r, seq, fh)
	cdefParams(r, seq, fh)
	lrParams(r, seq, fh)
	readTxMode(r, fh)
	frameReferenceMode(r, fh)
	skipModeParams(r, seq, fh)

	if fh.FrameIsIntra || fh.ErrorResilientMode || !seq.EnableWarpedMotion {
		fh.AllowWarpedMotion = false
	} else {
		fh.AllowWarpedMotion = r.f(1) != 0
	}
	fh.ReducedTxSet = r.f(1) != 0
	globalMotionParams(r, fh)
	filmGrainParams(r, seq, fh)

	if r.err != nil {
		return nil, r.err
	}
	return fh, nil
}

// 5.9.31.
func temporalPointInfo(r *bitReader, seq *SequenceHeader) {
	r.f(int(seq.FramePresentationTimeLengthMinus1) + 1)
}

// setup_past_independence, section 6.8.2.
func setupPastIndependence(fh *FrameHeader) {
	fh.LoopFilterDeltaEnabled = true
	fh.LoopFilterRefDeltas[INTRA_FRAME] = 1
	fh.LoopFilterRefDeltas[LAST_FRAME] = 0
	fh.LoopFilterRefDeltas[LAST2_FRAME] = 0
	fh.LoopFilterRefDeltas[LAST3_FRAME] = 0
	fh.LoopFilterRefDeltas[BWDREF_FRAME] = 0
	fh.LoopFilterRefDeltas[GOLDEN_FRAME] = -1
	fh.LoopFilterRefDeltas[ALTREF_FRAME] = -1
	fh.LoopFilterRefDeltas[ALTREF2_FRAME] = -1
	fh.LoopFilterModeDeltas[0] = 0
	fh.LoopFilterModeDeltas[1] = 0
}

// 5.9.5.
func frameSize(r *bitReader, seq *SequenceHeader, fh *FrameHeader) {
	if fh.FrameSizeOverrideFlag {
		fh.FrameWidth = int(r.f(seq.FrameWidthBits)) + 1
		fh.FrameHeight = int(r.f(seq.FrameHeightBits)) + 1
	} else {
		fh.FrameWidth = seq.MaxFrameWidth
		fh.FrameHeight = seq.MaxFrameHeight
	}
	superresParams(r, seq, fh)
	computeImageSize(fh)
}

// 5.9.6.
func renderSize(r *bitReader, fh *FrameHeader) {
	if r.f(1) != 0 { // render_and_frame_size_different
		fh.RenderWidth = int(r.f(16)) + 1
		fh.RenderHeight = int(r.f(16)) + 1
	} else {
		fh.RenderWidth = fh.UpscaledWidth
		fh.RenderHeight = fh.FrameHeight
	}
}

// 5.9.8.
func superresParams(r *bitReader, seq *SequenceHeader, fh *FrameHeader) {
	if seq.EnableSuperres {
		fh.UseSuperres = r.f(1) != 0
	} else {
		fh.UseSuperres = false
	}
	if fh.UseSuperres {
		fh.SuperresDenom = int(r.f(SUPERRES_DENOM_BITS)) + SUPERRES_DENOM_MIN
	} else {
		fh.SuperresDenom = SUPERRES_NUM
	}
	fh.UpscaledWidth = fh.FrameWidth
	fh.FrameWidth = (fh.UpscaledWidth*SUPERRES_NUM + fh.SuperresDenom/2) / fh.SuperresDenom
}

// 5.9.9.
func computeImageSize(fh *FrameHeader) {
	fh.MiCols = 2 * ((fh.FrameWidth + 7) >> 3)
	fh.MiRows = 2 * ((fh.FrameHeight + 7) >> 3)
}

// 5.9.10.
func readInterpolationFilter(r *bitReader, fh *FrameHeader) {
	if r.f(1) != 0 { // is_filter_switchable
		fh.InterpolationFilter = SWITCHABLE
	} else {
		fh.InterpolationFilter = InterpFilter(r.f(2))
	}
}

// 5.9.15.
func tileInfo(r *bitReader, seq *SequenceHeader, fh *FrameHeader) error {
	var sbCols, sbRows, sbShift int
	if seq.Use128x128Superblock {
		sbCols = (fh.MiCols + 31) >> 5
		sbRows = (fh.MiRows + 31) >> 5
		sbShift = 5
	} else {
		sbCols = (fh.MiCols + 15) >> 4
		sbRows = (fh.MiRows + 15) >> 4
		sbShift = 4
	}
	sbSize := sbShift + 2
	maxTileWidthSb := MAX_TILE_WIDTH >> uint(sbSize)
	maxTileAreaSb := MAX_TILE_AREA >> uint(2*sbSize)
	minLog2TileCols := tileLog2(maxTileWidthSb, sbCols)
	maxLog2TileCols := tileLog2(1, min(sbCols, MAX_TILE_COLS))
	maxLog2TileRows := tileLog2(1, min(sbRows, MAX_TILE_ROWS))
	minLog2Tiles := max(minLog2TileCols, tileLog2(maxTileAreaSb, sbRows*sbCols))

	fh.MiColStarts = make([]int, 0, MAX_TILE_COLS+1)
	fh.MiRowStarts = make([]int, 0, MAX_TILE_ROWS+1)

	fh.UniformTileSpacing = r.f(1) != 0
	if fh.UniformTileSpacing {
		fh.TileColsLog2 = minLog2TileCols
		for fh.TileColsLog2 < maxLog2TileCols {
			if r.f(1) == 0 { // increment_tile_cols_log2
				break
			}
			fh.TileColsLog2++
		}
		if r.err != nil {
			return r.err
		}
		tileWidthSb := (sbCols + (1 << uint(fh.TileColsLog2)) - 1) >> uint(fh.TileColsLog2)
		if tileWidthSb <= 0 {
			return ErrBitstream
		}
		i := 0
		for startSb := 0; startSb < sbCols; startSb += tileWidthSb {
			if i >= MAX_TILE_COLS {
				return ErrBitstream
			}
			fh.MiColStarts = append(fh.MiColStarts, startSb<<uint(sbShift))
			i++
		}
		fh.MiColStarts = append(fh.MiColStarts, fh.MiCols)
		fh.TileCols = i

		minLog2TileRows := max(minLog2Tiles-fh.TileColsLog2, 0)
		fh.TileRowsLog2 = minLog2TileRows
		for fh.TileRowsLog2 < maxLog2TileRows {
			if r.f(1) == 0 { // increment_tile_rows_log2
				break
			}
			fh.TileRowsLog2++
		}
		if r.err != nil {
			return r.err
		}
		tileHeightSb := (sbRows + (1 << uint(fh.TileRowsLog2)) - 1) >> uint(fh.TileRowsLog2)
		if tileHeightSb <= 0 {
			return ErrBitstream
		}
		i = 0
		for startSb := 0; startSb < sbRows; startSb += tileHeightSb {
			if i >= MAX_TILE_ROWS {
				return ErrBitstream
			}
			fh.MiRowStarts = append(fh.MiRowStarts, startSb<<uint(sbShift))
			i++
		}
		fh.MiRowStarts = append(fh.MiRowStarts, fh.MiRows)
		fh.TileRows = i
	} else {
		widestTileSb := 0
		startSb := 0
		i := 0
		for ; startSb < sbCols; i++ {
			if i >= MAX_TILE_COLS {
				return ErrBitstream
			}
			fh.MiColStarts = append(fh.MiColStarts, startSb<<uint(sbShift))
			maxWidth := min(sbCols-startSb, maxTileWidthSb)
			sizeSb := int(r.ns(uint32(maxWidth))) + 1
			if r.err != nil {
				return r.err
			}
			widestTileSb = max(sizeSb, widestTileSb)
			startSb += sizeSb
		}
		fh.MiColStarts = append(fh.MiColStarts, fh.MiCols)
		fh.TileCols = i
		fh.TileColsLog2 = tileLog2(1, fh.TileCols)

		if minLog2Tiles > 0 {
			maxTileAreaSb = (sbRows * sbCols) >> uint(minLog2Tiles+1)
		} else {
			maxTileAreaSb = sbRows * sbCols
		}
		if widestTileSb <= 0 {
			return ErrBitstream
		}
		maxTileHeightSb := max(maxTileAreaSb/widestTileSb, 1)

		startSb = 0
		i = 0
		for ; startSb < sbRows; i++ {
			if i >= MAX_TILE_ROWS {
				return ErrBitstream
			}
			fh.MiRowStarts = append(fh.MiRowStarts, startSb<<uint(sbShift))
			maxHeight := min(sbRows-startSb, maxTileHeightSb)
			sizeSb := int(r.ns(uint32(maxHeight))) + 1
			if r.err != nil {
				return r.err
			}
			startSb += sizeSb
		}
		fh.MiRowStarts = append(fh.MiRowStarts, fh.MiRows)
		fh.TileRows = i
		fh.TileRowsLog2 = tileLog2(1, fh.TileRows)
	}

	if fh.TileColsLog2 > 0 || fh.TileRowsLog2 > 0 {
		fh.ContextUpdateTileID = int(r.f(fh.TileRowsLog2 + fh.TileColsLog2))
		fh.TileSizeBytes = int(r.f(2)) + 1
	} else {
		fh.ContextUpdateTileID = 0
	}
	return r.err
}

// 5.9.13.
func readDeltaQ(r *bitReader) int {
	if r.f(1) != 0 { // delta_coded
		return int(r.su(1 + 6))
	}
	return 0
}

// 5.9.12.
func quantizationParams(r *bitReader, seq *SequenceHeader, fh *FrameHeader) {
	fh.BaseQIdx = uint8(r.f(8))
	fh.DeltaQYDc = readDeltaQ(r)
	if seq.NumPlanes > 1 {
		diffUVDelta := false
		if seq.SeparateUVDeltaQ {
			diffUVDelta = r.f(1) != 0
		}
		fh.DeltaQUDc = readDeltaQ(r)
		fh.DeltaQUAc = readDeltaQ(r)
		if diffUVDelta {
			fh.DeltaQVDc = readDeltaQ(r)
			fh.DeltaQVAc = readDeltaQ(r)
		} else {
			fh.DeltaQVDc = fh.DeltaQUDc
			fh.DeltaQVAc = fh.DeltaQUAc
		}
	} else {
		fh.DeltaQUDc = 0
		fh.DeltaQUAc = 0
		fh.DeltaQVDc = 0
		fh.DeltaQVAc = 0
	}
	fh.UsingQmatrix = r.f(1) != 0
	if fh.UsingQmatrix {
		fh.QmY = uint8(r.f(4))
		fh.QmU = uint8(r.f(4))
		if !seq.SeparateUVDeltaQ {
			fh.QmV = fh.QmU
		} else {
			fh.QmV = uint8(r.f(4))
		}
	}
}

// 5.9.14.
func segmentationParams(r *bitReader, fh *FrameHeader) {
	fh.SegmentationEnabled = r.f(1) != 0
	if fh.SegmentationEnabled {
		if fh.PrimaryRefFrame == PRIMARY_REF_NONE {
			fh.SegmentationUpdateMap = true
			fh.SegmentationTemporalUpdate = false
			fh.SegmentationUpdateData = true
		} else {
			fh.SegmentationUpdateMap = r.f(1) != 0
			if fh.SegmentationUpdateMap {
				fh.SegmentationTemporalUpdate = r.f(1) != 0
			}
			fh.SegmentationUpdateData = r.f(1) != 0
		}
		if fh.SegmentationUpdateData {
			for i := 0; i < MAX_SEGMENTS; i++ {
				for j := 0; j < SEG_LVL_MAX; j++ {
					featureEnabled := r.f(1) != 0
					fh.FeatureEnabled[i][j] = featureEnabled
					clippedValue := 0
					if featureEnabled {
						bitsToRead := Segmentation_Feature_Bits[j]
						limit := Segmentation_Feature_Max[j]
						if Segmentation_Feature_Signed[j] {
							featureValue := int(r.su(1 + bitsToRead))
							clippedValue = clip3(-limit, limit, featureValue)
						} else {
							featureValue := int(r.f(bitsToRead))
							clippedValue = clip3(0, limit, featureValue)
						}
					}
					fh.FeatureData[i][j] = int16(clippedValue)
				}
			}
		}
	} else {
		for i := 0; i < MAX_SEGMENTS; i++ {
			for j := 0; j < SEG_LVL_MAX; j++ {
				fh.FeatureEnabled[i][j] = false
				fh.FeatureData[i][j] = 0
			}
		}
	}

	fh.SegIdPreSkip = false
	fh.LastActiveSegId = 0
	for i := 0; i < MAX_SEGMENTS; i++ {
		for j := 0; j < SEG_LVL_MAX; j++ {
			if fh.FeatureEnabled[i][j] {
				fh.LastActiveSegId = i
				if j >= SEG_LVL_REF_FRAME {
					fh.SegIdPreSkip = true
				}
			}
		}
	}
}

// 5.9.17.
func deltaQParams(r *bitReader, fh *FrameHeader) {
	fh.DeltaQRes = 0
	fh.DeltaQPresent = false
	if fh.BaseQIdx > 0 {
		fh.DeltaQPresent = r.f(1) != 0
	}
	if fh.DeltaQPresent {
		fh.DeltaQRes = uint8(r.f(2))
	}
}

// 5.9.18.
func deltaLfParams(r *bitReader, fh *FrameHeader) {
	fh.DeltaLfPresent = false
	fh.DeltaLfRes = 0
	fh.DeltaLfMulti = false
	if fh.DeltaQPresent {
		if !fh.AllowIntrabc {
			fh.DeltaLfPresent = r.f(1) != 0
		}
		if fh.DeltaLfPresent {
			fh.DeltaLfRes = uint8(r.f(2))
			fh.DeltaLfMulti = r.f(1) != 0
		}
	}
}

// 5.9.11.
func loopFilterParams(r *bitReader, seq *SequenceHeader, fh *FrameHeader) {
	if fh.CodedLossless || fh.AllowIntrabc {
		fh.LoopFilterLevel[0] = 0
		fh.LoopFilterLevel[1] = 0
		fh.LoopFilterRefDeltas[INTRA_FRAME] = 1
		fh.LoopFilterRefDeltas[LAST_FRAME] = 0
		fh.LoopFilterRefDeltas[LAST2_FRAME] = 0
		fh.LoopFilterRefDeltas[LAST3_FRAME] = 0
		fh.LoopFilterRefDeltas[BWDREF_FRAME] = 0
		fh.LoopFilterRefDeltas[GOLDEN_FRAME] = -1
		fh.LoopFilterRefDeltas[ALTREF_FRAME] = -1
		fh.LoopFilterRefDeltas[ALTREF2_FRAME] = -1
		fh.LoopFilterModeDeltas[0] = 0
		fh.LoopFilterModeDeltas[1] = 0
		return
	}
	fh.LoopFilterLevel[0] = uint8(r.f(6))
	fh.LoopFilterLevel[1] = uint8(r.f(6))
	if seq.NumPlanes > 1 {
		if fh.LoopFilterLevel[0] != 0 || fh.LoopFilterLevel[1] != 0 {
			fh.LoopFilterLevel[2] = uint8(r.f(6))
			fh.LoopFilterLevel[3] = uint8(r.f(6))
		}
	}
	fh.LoopFilterSharpness = uint8(r.f(3))
	fh.LoopFilterDeltaEnabled = r.f(1) != 0
	if fh.LoopFilterDeltaEnabled {
		fh.LoopFilterDeltaUpdate = r.f(1) != 0
		if fh.LoopFilterDeltaUpdate {
			for i := 0; i < TOTAL_REFS_PER_FRAME; i++ {
				if r.f(1) != 0 { // update_ref_delta
					fh.LoopFilterRefDeltas[i] = int8(r.su(1 + 6))
				}
			}
			for i := 0; i < 2; i++ {
				if r.f(1) != 0 { // update_mode_delta
					fh.LoopFilterModeDeltas[i] = int8(r.su(1 + 6))
				}
			}
		}
	}
}

// 5.9.19.
func cdefParams(r *bitReader, seq *SequenceHeader, fh *FrameHeader) {
	if fh.CodedLossless || fh.AllowIntrabc || !seq.EnableCdef {
		fh.CdefBits = 0
		fh.CdefYPriStrength[0] = 0
		fh.CdefYSecStrength[0] = 0
		fh.CdefUVPriStrength[0] = 0
		fh.CdefUVSecStrength[0] = 0
		fh.CdefDamping = 3
		return
	}
	fh.CdefDamping = int(r.f(2)) + 3
	fh.CdefBits = int(r.f(2))
	for i := 0; i < 1<<uint(fh.CdefBits); i++ {
		fh.CdefYPriStrength[i] = uint8(r.f(4))
		fh.CdefYSecStrength[i] = uint8(r.f(2))
		if fh.CdefYSecStrength[i] == 3 {
			fh.CdefYSecStrength[i]++
		}
		if seq.NumPlanes > 1 {
			fh.CdefUVPriStrength[i] = uint8(r.f(4))
			fh.CdefUVSecStrength[i] = uint8(r.f(2))
			if fh.CdefUVSecStrength[i] == 3 {
				fh.CdefUVSecStrength[i]++
			}
		}
	}
}

// 5.9.20.
func lrParams(r *bitReader, seq *SequenceHeader, fh *FrameHeader) {
	if fh.AllLossless || fh.AllowIntrabc || !seq.EnableRestoration {
		fh.FrameRestorationType[0] = RESTORE_NONE
		fh.FrameRestorationType[1] = RESTORE_NONE
		fh.FrameRestorationType[2] = RESTORE_NONE
		fh.UsesLr = false
		return
	}
	fh.UsesLr = false
	usesChromaLr := false
	for i := 0; i < seq.NumPlanes; i++ {
		lrType := r.f(2)
		fh.FrameRestorationType[i] = Remap_Lr_Type[lrType&3]
		if fh.FrameRestorationType[i] != RESTORE_NONE {
			fh.UsesLr = true
			if i > 0 {
				usesChromaLr = true
			}
		}
	}
	if fh.UsesLr {
		var lrUnitShift int
		if seq.Use128x128Superblock {
			lrUnitShift = int(r.f(1))
			lrUnitShift++
		} else {
			lrUnitShift = int(r.f(1))
			if lrUnitShift != 0 {
				lrUnitShift += int(r.f(1))
			}
		}
		fh.LoopRestorationSize[0] = RESTORATION_TILESIZE_MAX >> uint(2-lrUnitShift)
		lrUvShift := 0
		if seq.SubsamplingX && seq.SubsamplingY && usesChromaLr {
			lrUvShift = int(r.f(1))
		}
		fh.LoopRestorationSize[1] = fh.LoopRestorationSize[0] >> uint(lrUvShift)
		fh.LoopRestorationSize[2] = fh.LoopRestorationSize[0] >> uint(lrUvShift)
	}
}

// 5.9.21.
func readTxMode(r *bitReader, fh *FrameHeader) {
	if fh.CodedLossless {
		fh.TxMode = ONLY_4X4
		return
	}
	if r.f(1) != 0 { // tx_mode_select
		fh.TxMode = TX_MODE_SELECT
	} else {
		fh.TxMode = TX_MODE_LARGEST
	}
}

// 5.9.23.
func frameReferenceMode(r *bitReader, fh *FrameHeader) {
	if fh.FrameIsIntra {
		fh.ReferenceSelect = false
	} else {
		fh.ReferenceSelect = r.f(1) != 0
	}
}

// 5.9.3.
func getRelativeDist(seq *SequenceHeader, a, b uint32) int {
	if !seq.EnableOrderHint {
		return 0
	}
	diff := int(a) - int(b)
	m := 1 << uint(seq.OrderHintBits-1)
	return (diff & (m - 1)) - (diff & m)
}

// 5.9.22.
func skipModeParams(r *bitReader, seq *SequenceHeader, fh *FrameHeader) {
	skipModeAllowed := false
	if fh.FrameIsIntra || !fh.ReferenceSelect || !seq.EnableOrderHint {
		skipModeAllowed = false
	} else {
		forwardIdx, backwardIdx := -1, -1
		var forwardHint, backwardHint uint32
		for i := 0; i < REFS_PER_FRAME; i++ {
			refHint := fh.RefOrderHint[fh.RefFrameIdx[i]]
			if getRelativeDist(seq, refHint, fh.OrderHint) < 0 {
				if forwardIdx < 0 || getRelativeDist(seq, refHint, forwardHint) > 0 {
					forwardIdx = i
					forwardHint = refHint
				}
			} else if getRelativeDist(seq, refHint, fh.OrderHint) > 0 {
				if backwardIdx < 0 || getRelativeDist(seq, refHint, backwardHint) < 0 {
					backwardIdx = i
					backwardHint = refHint
				}
			}
		}
		switch {
		case forwardIdx < 0:
			skipModeAllowed = false
		case backwardIdx >= 0:
			skipModeAllowed = true
			fh.SkipModeFrame[0] = LAST_FRAME + min(forwardIdx, backwardIdx)
			fh.SkipModeFrame[1] = LAST_FRAME + max(forwardIdx, backwardIdx)
		default:
			secondForwardIdx := -1
			var secondForwardHint uint32
			for i := 0; i < REFS_PER_FRAME; i++ {
				refHint := fh.RefOrderHint[fh.RefFrameIdx[i]]
				if getRelativeDist(seq, refHint, forwardHint) < 0 {
					if secondForwardIdx < 0 || getRelativeDist(seq, refHint, secondForwardHint) > 0 {
						secondForwardIdx = i
						secondForwardHint = refHint
					}
				}
			}
			if secondForwardIdx < 0 {
				skipModeAllowed = false
			} else {
				skipModeAllowed = true
				fh.SkipModeFrame[0] = LAST_FRAME + min(forwardIdx, secondForwardIdx)
				fh.SkipModeFrame[1] = LAST_FRAME + max(forwardIdx, secondForwardIdx)
			}
		}
	}
	if skipModeAllowed {
		fh.SkipModePresent = r.f(1) != 0
	} else {
		fh.SkipModePresent = false
	}
}

// 5.9.29.
func inverseRecenter(r, v int) int {
	if v > 2*r {
		return v
	}
	if v&1 != 0 {
		return r - ((v + 1) >> 1)
	}
	return r + (v >> 1)
}

// 5.9.28.
func decodeSubexp(r *bitReader, numSyms int) int {
	i := 0
	mk := 0
	k := 3
	for {
		b2 := k
		if i != 0 {
			b2 = k + i - 1
		}
		if b2 > 30 {
			r.fail(ErrBitstream)
			return 0
		}
		a := 1 << uint(b2)
		if numSyms <= mk+3*a {
			return int(r.ns(uint32(numSyms-mk))) + mk
		}
		if r.f(1) != 0 { // subexp_more_bits
			i++
			mk += a
		} else {
			return int(r.f(b2)) + mk
		}
		if r.err != nil {
			return 0
		}
	}
}

// 5.9.27.
func decodeUnsignedSubexpWithRef(r *bitReader, mx, ref int) int {
	v := decodeSubexp(r, mx)
	if ref<<1 <= mx {
		return inverseRecenter(ref, v)
	}
	return mx - 1 - inverseRecenter(mx-1-ref, v)
}

// 5.9.26.
func decodeSignedSubexpWithRef(r *bitReader, low, high, ref int) int {
	return decodeUnsignedSubexpWithRef(r, high-low, ref-low) + low
}

// 5.9.25. PrevGmParams is the setup_past_independence default, since this
// package never carries global motion across frames.
func readGlobalParam(r *bitReader, fh *FrameHeader, typ uint8, ref, idx int) {
	absBits := GM_ABS_ALPHA_BITS
	precBits := GM_ALPHA_PREC_BITS
	if idx < 2 {
		if typ == TRANSLATION {
			notHighPrec := 1
			if fh.AllowHighPrecisionMv {
				notHighPrec = 0
			}
			absBits = GM_ABS_TRANS_ONLY_BITS - notHighPrec
			precBits = GM_TRANS_ONLY_PREC_BITS - notHighPrec
		} else {
			absBits = GM_ABS_TRANS_BITS
			precBits = GM_TRANS_PREC_BITS
		}
	}
	precDiff := WARPEDMODEL_PREC_BITS - precBits
	round, sub := 0, 0
	if idx%3 == 2 {
		round = 1 << WARPEDMODEL_PREC_BITS
		sub = 1 << uint(precBits)
	}
	mx := 1 << uint(absBits)
	prev := 0
	if idx%3 == 2 {
		prev = 1 << WARPEDMODEL_PREC_BITS
	}
	ref2 := (prev >> uint(precDiff)) - sub
	fh.GmParams[ref][idx] = int32(decodeSignedSubexpWithRef(r, -mx, mx+1, ref2)<<uint(precDiff) + round)
}

// 5.9.24.
func globalMotionParams(r *bitReader, fh *FrameHeader) {
	for ref := LAST_FRAME; ref <= ALTREF_FRAME; ref++ {
		fh.GmType[ref] = IDENTITY
		for i := 0; i < 6; i++ {
			if i%3 == 2 {
				fh.GmParams[ref][i] = 1 << WARPEDMODEL_PREC_BITS
			} else {
				fh.GmParams[ref][i] = 0
			}
		}
	}
	if fh.FrameIsIntra {
		return
	}
	for ref := LAST_FRAME; ref <= ALTREF_FRAME; ref++ {
		var typ uint8
		if r.f(1) != 0 { // is_global
			if r.f(1) != 0 { // is_rot_zoom
				typ = ROTZOOM
			} else if r.f(1) != 0 { // is_translation
				typ = TRANSLATION
			} else {
				typ = AFFINE
			}
		} else {
			typ = IDENTITY
		}
		fh.GmType[ref] = typ

		if typ >= ROTZOOM {
			readGlobalParam(r, fh, typ, ref, 2)
			readGlobalParam(r, fh, typ, ref, 3)
			if typ == AFFINE {
				readGlobalParam(r, fh, typ, ref, 4)
				readGlobalParam(r, fh, typ, ref, 5)
			} else {
				fh.GmParams[ref][4] = -fh.GmParams[ref][3]
				fh.GmParams[ref][5] = fh.GmParams[ref][2]
			}
		}
		if typ >= TRANSLATION {
			readGlobalParam(r, fh, typ, ref, 0)
			readGlobalParam(r, fh, typ, ref, 1)
		}
		if r.err != nil {
			return
		}
	}
}

// 5.9.30.
func filmGrainParams(r *bitReader, seq *SequenceHeader, fh *FrameHeader) {
	fg := &fh.FilmGrain
	*fg = FilmGrainParams{}
	fh.UpdateGrain = false
	fh.FilmGrainParamsRefIdx = 0
	if !seq.FilmGrainParamsPresent || (!fh.ShowFrame && !fh.ShowableFrame) {
		return
	}
	fg.ApplyGrain = r.f(1) != 0
	if !fg.ApplyGrain {
		*fg = FilmGrainParams{}
		return
	}
	fg.GrainSeed = uint16(r.f(16))
	if fh.FrameType == INTER_FRAME {
		fh.UpdateGrain = r.f(1) != 0
	} else {
		fh.UpdateGrain = true
	}
	if !fh.UpdateGrain {
		fh.FilmGrainParamsRefIdx = uint8(r.f(3))
		// load_grain_params() reads the parameters back out of a reference
		// frame, which a still image decoder does not keep.
		r.fail(ErrUnsupported)
		return
	}

	fg.NumYPoints = int(r.f(4))
	if fg.NumYPoints > fgMaxYPoints {
		r.fail(ErrBitstream)
		return
	}
	for i := 0; i < fg.NumYPoints; i++ {
		fg.PointYValue[i] = int32(r.f(8))
		fg.PointYScaling[i] = int32(r.f(8))
	}

	if seq.Monochrome {
		fg.ChromaScalingFromLuma = false
	} else {
		fg.ChromaScalingFromLuma = r.f(1) != 0
	}

	if seq.Monochrome || fg.ChromaScalingFromLuma ||
		(seq.SubsamplingX && seq.SubsamplingY && fg.NumYPoints == 0) {
		fg.NumCbPoints = 0
		fg.NumCrPoints = 0
	} else {
		fg.NumCbPoints = int(r.f(4))
		if fg.NumCbPoints > fgMaxUVPoints {
			r.fail(ErrBitstream)
			return
		}
		for i := 0; i < fg.NumCbPoints; i++ {
			fg.PointCbValue[i] = int32(r.f(8))
			fg.PointCbScaling[i] = int32(r.f(8))
		}
		fg.NumCrPoints = int(r.f(4))
		if fg.NumCrPoints > fgMaxUVPoints {
			r.fail(ErrBitstream)
			return
		}
		for i := 0; i < fg.NumCrPoints; i++ {
			fg.PointCrValue[i] = int32(r.f(8))
			fg.PointCrScaling[i] = int32(r.f(8))
		}
	}

	fg.GrainScalingMinus8 = int(r.f(2))
	fg.ArCoeffLag = int(r.f(2))
	numPosLuma := 2 * fg.ArCoeffLag * (fg.ArCoeffLag + 1)
	numPosChroma := numPosLuma
	if fg.NumYPoints > 0 {
		numPosChroma = numPosLuma + 1
		for i := 0; i < numPosLuma; i++ {
			fg.ArCoeffsYPlus128[i] = int32(r.f(8))
		}
	}
	if fg.ChromaScalingFromLuma || fg.NumCbPoints > 0 {
		for i := 0; i < numPosChroma; i++ {
			fg.ArCoeffsCbPlus128[i] = int32(r.f(8))
		}
	}
	if fg.ChromaScalingFromLuma || fg.NumCrPoints > 0 {
		for i := 0; i < numPosChroma; i++ {
			fg.ArCoeffsCrPlus128[i] = int32(r.f(8))
		}
	}
	fg.ArCoeffShiftMinus6 = int(r.f(2))
	fg.GrainScaleShift = int(r.f(2))
	if fg.NumCbPoints > 0 {
		fg.CbMult = int32(r.f(8))
		fg.CbLumaMult = int32(r.f(8))
		fg.CbOffset = int32(r.f(9))
	}
	if fg.NumCrPoints > 0 {
		fg.CrMult = int32(r.f(8))
		fg.CrLumaMult = int32(r.f(8))
		fg.CrOffset = int32(r.f(9))
	}
	fg.OverlapFlag = r.f(1) != 0
	fg.ClipToRestrictedRange = r.f(1) != 0
}

// Tile is one tile's coded data together with the mode info range it covers.
// The tile decoder consumes Data with the symbol decoder of section 8.2.
type Tile struct {
	Row        int
	Col        int
	MiRowStart int
	MiRowEnd   int
	MiColStart int
	MiColEnd   int
	Data       []byte
}

// ParseFrameOBU reads frame_obu(), section 5.10: an uncompressed header
// followed by the tile group that shares its OBU.
func ParseFrameOBU(seq *SequenceHeader, payload []byte) (*FrameHeader, []Tile, error) {
	fh, bitPos, err := ParseUncompressedHeader(seq, payload)
	if err != nil {
		return nil, nil, err
	}
	headerBytes := (bitPos + 7) / 8
	if headerBytes > len(payload) {
		return nil, nil, ErrNotEnoughData
	}
	tiles, err := parseTileGroup(payload[headerBytes:], fh)
	if err != nil {
		return nil, nil, err
	}
	return fh, tiles, nil
}

// ParseTileGroupOBU reads tile_group_obu(), section 5.11.1, for a tile group
// that arrived in its own OBU after a separate frame header OBU.
func ParseTileGroupOBU(fh *FrameHeader, payload []byte) ([]Tile, error) {
	if fh == nil {
		return nil, ErrBitstream
	}
	return parseTileGroup(payload, fh)
}

// 5.11.1. data starts at the byte aligned start of the tile group.
func parseTileGroup(data []byte, fh *FrameHeader) ([]Tile, error) {
	numTiles := fh.TileCols * fh.TileRows
	if numTiles <= 0 {
		return nil, ErrBitstream
	}
	r := newBitReader(data)
	tileStartAndEndPresentFlag := false
	if numTiles > 1 {
		tileStartAndEndPresentFlag = r.f(1) != 0
	}
	tgStart, tgEnd := 0, numTiles-1
	if numTiles != 1 && tileStartAndEndPresentFlag {
		tileBits := fh.TileColsLog2 + fh.TileRowsLog2
		tgStart = int(r.f(tileBits))
		tgEnd = int(r.f(tileBits))
	}
	r.byteAlignment()
	if r.err != nil {
		return nil, r.err
	}
	if tgEnd < tgStart || tgEnd >= numTiles {
		return nil, ErrBitstream
	}

	pos := r.position() / 8
	sz := len(data) - pos

	tiles := make([]Tile, 0, tgEnd-tgStart+1)
	for tileNum := tgStart; tileNum <= tgEnd; tileNum++ {
		tileRow := tileNum / fh.TileCols
		tileCol := tileNum % fh.TileCols
		lastTile := tileNum == tgEnd

		var tileSize int
		if lastTile {
			tileSize = sz
		} else {
			if fh.TileSizeBytes < 1 || fh.TileSizeBytes > 4 {
				return nil, ErrBitstream
			}
			if pos+fh.TileSizeBytes > len(data) {
				return nil, ErrNotEnoughData
			}
			var v uint64
			for i := 0; i < fh.TileSizeBytes; i++ {
				v += uint64(data[pos+i]) << uint(i*8)
			}
			tileSize = int(v) + 1
			pos += fh.TileSizeBytes
			sz -= tileSize + fh.TileSizeBytes
		}
		if tileSize < 0 || pos+tileSize > len(data) {
			return nil, ErrNotEnoughData
		}

		tiles = append(tiles, Tile{
			Row:        tileRow,
			Col:        tileCol,
			MiRowStart: fh.MiRowStarts[tileRow],
			MiRowEnd:   fh.MiRowStarts[tileRow+1],
			MiColStart: fh.MiColStarts[tileCol],
			MiColEnd:   fh.MiColStarts[tileCol+1],
			Data:       data[pos : pos+tileSize],
		})
		pos += tileSize
	}
	return tiles, nil
}

// ParseFrameOBUs walks an OBU stream, such as the payload of an AVIF image
// item, and returns the first frame's header and tiles. Temporal delimiters,
// metadata, padding and reserved OBUs are skipped.
//
// seq is the sequence header from the av1C property and may be nil: an AVIF
// item is allowed to carry its own sequence header OBU instead, and most
// encoders do. A sequence header found in the stream replaces seq, and the one
// in force is returned.
func ParseFrameOBUs(seq *SequenceHeader, data []byte) (*SequenceHeader, *FrameHeader, []Tile, error) {
	obus, err := SplitOBUs(data)
	if err != nil {
		return nil, nil, nil, err
	}
	var fh *FrameHeader
	var tiles []Tile
	for _, obu := range obus {
		switch obu.Type {
		case OBUSequenceHeader:
			seq, err = parseSequenceHeaderOBU(obu.Payload)
			if err != nil {
				return nil, nil, nil, err
			}
		case OBUFrame:
			if seq == nil {
				return nil, nil, nil, ErrBitstream
			}
			fh, tiles, err = ParseFrameOBU(seq, obu.Payload)
			return seq, fh, tiles, err
		case OBUFrameHeader:
			if seq == nil {
				return nil, nil, nil, ErrBitstream
			}
			if fh != nil {
				continue
			}
			fh, _, err = ParseUncompressedHeader(seq, obu.Payload)
			if err != nil {
				return nil, nil, nil, err
			}
		case OBUTileGroup:
			if fh == nil {
				return nil, nil, nil, ErrBitstream
			}
			group, err := parseTileGroup(obu.Payload, fh)
			if err != nil {
				return nil, nil, nil, err
			}
			tiles = append(tiles, group...)
			if len(tiles) == fh.TileCols*fh.TileRows {
				return seq, fh, tiles, nil
			}
		}
	}
	if fh == nil {
		return nil, nil, nil, ErrBitstream
	}
	return seq, fh, tiles, nil
}
