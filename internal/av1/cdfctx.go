package av1

import (
	"reflect"

	"github.com/SeriousBug/avif-go-pure/internal/av1/tables"
)

// mvContexts is MV_CONTEXTS from the spec's symbol table: one context for
// regular motion vectors plus MV_INTRABC_CONTEXT for intra block copy.
const mvContexts = 2

// CDFContext holds every CDF array that the tile decoder adapts while parsing,
// named after the spec's Tile*Cdf variables of section 8.2.2 without the "Tile"
// prefix. Innermost rows are slices so they can be handed to entropy.Symbol,
// which adapts them in place; every row is a private copy so adaptation never
// reaches the shared defaults in the tables package.
//
// Row layout matches the tables package and entropy.Symbol: N cumulative
// frequencies with row[N-1] == 32768, followed by the adaptation counter.
type CDFContext struct {
	// IntraFrameYModeCdf is not part of the saved frame context. Section 8.2.2
	// re-copies it from the defaults at every init_symbol, so Clone resets it.
	IntraFrameYModeCdf [5][5][]uint16

	YModeCdf               [4][]uint16
	UVModeCflNotAllowedCdf [13][]uint16
	UVModeCflAllowedCdf    [13][]uint16
	AngleDeltaCdf          [8][]uint16
	IntrabcCdf             []uint16

	PartitionW8Cdf   [4][]uint16
	PartitionW16Cdf  [4][]uint16
	PartitionW32Cdf  [4][]uint16
	PartitionW64Cdf  [4][]uint16
	PartitionW128Cdf [4][]uint16

	SegmentIdCdf          [3][]uint16
	SegmentIdPredictedCdf [3][]uint16

	Tx8x8Cdf     [3][]uint16
	Tx16x16Cdf   [3][]uint16
	Tx32x32Cdf   [3][]uint16
	Tx64x64Cdf   [3][]uint16
	TxfmSplitCdf [21][]uint16

	FilterIntraModeCdf []uint16
	FilterIntraCdf     [22][]uint16

	InterpFilterCdf [16][]uint16
	MotionModeCdf   [22][]uint16
	NewMvCdf        [6][]uint16
	ZeroMvCdf       [2][]uint16
	RefMvCdf        [6][]uint16
	CompoundModeCdf [8][]uint16
	DrlModeCdf      [3][]uint16
	IsInterCdf      [4][]uint16
	CompModeCdf     [5][]uint16
	SkipModeCdf     [3][]uint16
	SkipCdf         [3][]uint16
	CompRefCdf      [3][3][]uint16
	CompBwdRefCdf   [3][2][]uint16
	SingleRefCdf    [3][6][]uint16

	MvJointCdf     [mvContexts][]uint16
	MvClassCdf     [mvContexts][2][]uint16
	MvClass0BitCdf [mvContexts][2][]uint16
	MvFrCdf        [mvContexts][2][]uint16
	MvClass0FrCdf  [mvContexts][2][2][]uint16
	MvClass0HpCdf  [mvContexts][2][]uint16
	MvSignCdf      [mvContexts][2][]uint16
	MvBitCdf       [mvContexts][2][10][]uint16
	MvHpCdf        [mvContexts][2][]uint16

	PaletteYModeCdf        [7][3][]uint16
	PaletteUVModeCdf       [2][]uint16
	PaletteYSizeCdf        [7][]uint16
	PaletteUVSizeCdf       [7][]uint16
	PaletteSize2YColorCdf  [5][]uint16
	PaletteSize2UVColorCdf [5][]uint16
	PaletteSize3YColorCdf  [5][]uint16
	PaletteSize3UVColorCdf [5][]uint16
	PaletteSize4YColorCdf  [5][]uint16
	PaletteSize4UVColorCdf [5][]uint16
	PaletteSize5YColorCdf  [5][]uint16
	PaletteSize5UVColorCdf [5][]uint16
	PaletteSize6YColorCdf  [5][]uint16
	PaletteSize6UVColorCdf [5][]uint16
	PaletteSize7YColorCdf  [5][]uint16
	PaletteSize7UVColorCdf [5][]uint16
	PaletteSize8YColorCdf  [5][]uint16
	PaletteSize8UVColorCdf [5][]uint16

	DeltaQCdf       []uint16
	DeltaLFCdf      []uint16
	DeltaLFMultiCdf [FRAME_LF_COUNT][]uint16

	IntraTxTypeSet1Cdf [2][13][]uint16
	IntraTxTypeSet2Cdf [3][13][]uint16
	InterTxTypeSet1Cdf [2][]uint16
	InterTxTypeSet2Cdf []uint16
	InterTxTypeSet3Cdf [4][]uint16

	UseObmcCdf         [22][]uint16
	InterIntraCdf      [3][]uint16
	InterIntraModeCdf  [3][]uint16
	WedgeInterIntraCdf [22][]uint16
	WedgeIndexCdf      [22][]uint16
	CompRefTypeCdf     [5][]uint16
	UniCompRefCdf      [3][3][]uint16
	CompGroupIdxCdf    [6][]uint16
	CompoundIdxCdf     [6][]uint16
	CompoundTypeCdf    [22][]uint16

	CflSignCdf  []uint16
	CflAlphaCdf [6][]uint16

	UseWienerCdf       []uint16
	UseSgrprojCdf      []uint16
	RestorationTypeCdf []uint16

	// Coefficient CDFs, section 6.8.2 init_coeff_cdfs. The leading base_q_idx
	// dimension of the default tables is resolved at construction.
	TxbSkipCdf      [5][13][]uint16
	EobPt16Cdf      [2][2][]uint16
	EobPt32Cdf      [2][2][]uint16
	EobPt64Cdf      [2][2][]uint16
	EobPt128Cdf     [2][2][]uint16
	EobPt256Cdf     [2][2][]uint16
	EobPt512Cdf     [2][]uint16
	EobPt1024Cdf    [2][]uint16
	EobExtraCdf     [5][2][9][]uint16
	DcSignCdf       [2][3][]uint16
	CoeffBaseEobCdf [5][2][4][]uint16
	CoeffBaseCdf    [5][2][42][]uint16
	CoeffBrCdf      [5][2][21][]uint16
}

// CoeffCDFSetIndex implements the idx derivation of init_coeff_cdfs
// (section 6.8.2 semantics).
func CoeffCDFSetIndex(baseQIdx int) int {
	switch {
	case baseQIdx <= 20:
		return 0
	case baseQIdx <= 60:
		return 1
	case baseQIdx <= 120:
		return 2
	default:
		return 3
	}
}

// NewCDFContext performs init_non_coeff_cdfs and init_coeff_cdfs
// (section 6.8.2), deep copying every default so the tile decoder's in-place
// adaptation cannot corrupt the tables package.
func NewCDFContext(baseQIdx int) *CDFContext {
	c := &CDFContext{}
	idx := CoeffCDFSetIndex(baseQIdx)
	for _, p := range c.defaultPairs(idx) {
		initCdf(reflect.ValueOf(p.dst).Elem(), reflect.ValueOf(p.src))
	}
	return c
}

type cdfPair struct {
	dst any
	src any
}

func (c *CDFContext) defaultPairs(idx int) []cdfPair {
	return []cdfPair{
		{&c.IntraFrameYModeCdf, tables.Default_Intra_Frame_Y_Mode_Cdf},

		{&c.YModeCdf, tables.Default_Y_Mode_Cdf},
		{&c.UVModeCflNotAllowedCdf, tables.Default_Uv_Mode_Cfl_Not_Allowed_Cdf},
		{&c.UVModeCflAllowedCdf, tables.Default_Uv_Mode_Cfl_Allowed_Cdf},
		{&c.AngleDeltaCdf, tables.Default_Angle_Delta_Cdf},
		{&c.IntrabcCdf, tables.Default_Intrabc_Cdf},

		{&c.PartitionW8Cdf, tables.Default_Partition_W8_Cdf},
		{&c.PartitionW16Cdf, tables.Default_Partition_W16_Cdf},
		{&c.PartitionW32Cdf, tables.Default_Partition_W32_Cdf},
		{&c.PartitionW64Cdf, tables.Default_Partition_W64_Cdf},
		{&c.PartitionW128Cdf, tables.Default_Partition_W128_Cdf},

		{&c.SegmentIdCdf, tables.Default_Segment_Id_Cdf},
		{&c.SegmentIdPredictedCdf, tables.Default_Segment_Id_Predicted_Cdf},

		{&c.Tx8x8Cdf, tables.Default_Tx_8x8_Cdf},
		{&c.Tx16x16Cdf, tables.Default_Tx_16x16_Cdf},
		{&c.Tx32x32Cdf, tables.Default_Tx_32x32_Cdf},
		{&c.Tx64x64Cdf, tables.Default_Tx_64x64_Cdf},
		{&c.TxfmSplitCdf, tables.Default_Txfm_Split_Cdf},

		{&c.FilterIntraModeCdf, tables.Default_Filter_Intra_Mode_Cdf},
		{&c.FilterIntraCdf, tables.Default_Filter_Intra_Cdf},

		{&c.InterpFilterCdf, tables.Default_Interp_Filter_Cdf},
		{&c.MotionModeCdf, tables.Default_Motion_Mode_Cdf},
		{&c.NewMvCdf, tables.Default_New_Mv_Cdf},
		{&c.ZeroMvCdf, tables.Default_Zero_Mv_Cdf},
		{&c.RefMvCdf, tables.Default_Ref_Mv_Cdf},
		{&c.CompoundModeCdf, tables.Default_Compound_Mode_Cdf},
		{&c.DrlModeCdf, tables.Default_Drl_Mode_Cdf},
		{&c.IsInterCdf, tables.Default_Is_Inter_Cdf},
		{&c.CompModeCdf, tables.Default_Comp_Mode_Cdf},
		{&c.SkipModeCdf, tables.Default_Skip_Mode_Cdf},
		{&c.SkipCdf, tables.Default_Skip_Cdf},
		{&c.CompRefCdf, tables.Default_Comp_Ref_Cdf},
		{&c.CompBwdRefCdf, tables.Default_Comp_Bwd_Ref_Cdf},
		{&c.SingleRefCdf, tables.Default_Single_Ref_Cdf},

		{&c.MvJointCdf, tables.Default_Mv_Joint_Cdf},
		{&c.MvClassCdf, tables.Default_Mv_Class_Cdf},
		{&c.MvClass0BitCdf, tables.Default_Mv_Class0_Bit_Cdf},
		{&c.MvFrCdf, tables.Default_Mv_Fr_Cdf},
		{&c.MvClass0FrCdf, tables.Default_Mv_Class0_Fr_Cdf},
		{&c.MvClass0HpCdf, tables.Default_Mv_Class0_Hp_Cdf},
		{&c.MvSignCdf, tables.Default_Mv_Sign_Cdf},
		{&c.MvBitCdf, tables.Default_Mv_Bit_Cdf},
		{&c.MvHpCdf, tables.Default_Mv_Hp_Cdf},

		{&c.PaletteYModeCdf, tables.Default_Palette_Y_Mode_Cdf},
		{&c.PaletteUVModeCdf, tables.Default_Palette_Uv_Mode_Cdf},
		{&c.PaletteYSizeCdf, tables.Default_Palette_Y_Size_Cdf},
		{&c.PaletteUVSizeCdf, tables.Default_Palette_Uv_Size_Cdf},
		{&c.PaletteSize2YColorCdf, tables.Default_Palette_Size_2_Y_Color_Cdf},
		{&c.PaletteSize2UVColorCdf, tables.Default_Palette_Size_2_Uv_Color_Cdf},
		{&c.PaletteSize3YColorCdf, tables.Default_Palette_Size_3_Y_Color_Cdf},
		{&c.PaletteSize3UVColorCdf, tables.Default_Palette_Size_3_Uv_Color_Cdf},
		{&c.PaletteSize4YColorCdf, tables.Default_Palette_Size_4_Y_Color_Cdf},
		{&c.PaletteSize4UVColorCdf, tables.Default_Palette_Size_4_Uv_Color_Cdf},
		{&c.PaletteSize5YColorCdf, tables.Default_Palette_Size_5_Y_Color_Cdf},
		{&c.PaletteSize5UVColorCdf, tables.Default_Palette_Size_5_Uv_Color_Cdf},
		{&c.PaletteSize6YColorCdf, tables.Default_Palette_Size_6_Y_Color_Cdf},
		{&c.PaletteSize6UVColorCdf, tables.Default_Palette_Size_6_Uv_Color_Cdf},
		{&c.PaletteSize7YColorCdf, tables.Default_Palette_Size_7_Y_Color_Cdf},
		{&c.PaletteSize7UVColorCdf, tables.Default_Palette_Size_7_Uv_Color_Cdf},
		{&c.PaletteSize8YColorCdf, tables.Default_Palette_Size_8_Y_Color_Cdf},
		{&c.PaletteSize8UVColorCdf, tables.Default_Palette_Size_8_Uv_Color_Cdf},

		{&c.DeltaQCdf, tables.Default_Delta_Q_Cdf},
		{&c.DeltaLFCdf, tables.Default_Delta_Lf_Cdf},
		{&c.DeltaLFMultiCdf, tables.Default_Delta_Lf_Cdf},

		{&c.IntraTxTypeSet1Cdf, tables.Default_Intra_Tx_Type_Set1_Cdf},
		{&c.IntraTxTypeSet2Cdf, tables.Default_Intra_Tx_Type_Set2_Cdf},
		{&c.InterTxTypeSet1Cdf, tables.Default_Inter_Tx_Type_Set1_Cdf},
		{&c.InterTxTypeSet2Cdf, tables.Default_Inter_Tx_Type_Set2_Cdf},
		{&c.InterTxTypeSet3Cdf, tables.Default_Inter_Tx_Type_Set3_Cdf},

		{&c.UseObmcCdf, tables.Default_Use_Obmc_Cdf},
		{&c.InterIntraCdf, tables.Default_Inter_Intra_Cdf},
		{&c.InterIntraModeCdf, tables.Default_Inter_Intra_Mode_Cdf},
		{&c.WedgeInterIntraCdf, tables.Default_Wedge_Inter_Intra_Cdf},
		{&c.WedgeIndexCdf, tables.Default_Wedge_Index_Cdf},
		{&c.CompRefTypeCdf, tables.Default_Comp_Ref_Type_Cdf},
		{&c.UniCompRefCdf, tables.Default_Uni_Comp_Ref_Cdf},
		{&c.CompGroupIdxCdf, tables.Default_Comp_Group_Idx_Cdf},
		{&c.CompoundIdxCdf, tables.Default_Compound_Idx_Cdf},
		{&c.CompoundTypeCdf, tables.Default_Compound_Type_Cdf},

		{&c.CflSignCdf, tables.Default_Cfl_Sign_Cdf},
		{&c.CflAlphaCdf, tables.Default_Cfl_Alpha_Cdf},

		{&c.UseWienerCdf, tables.Default_Use_Wiener_Cdf},
		{&c.UseSgrprojCdf, tables.Default_Use_Sgrproj_Cdf},
		{&c.RestorationTypeCdf, tables.Default_Restoration_Type_Cdf},

		{&c.TxbSkipCdf, tables.Default_Txb_Skip_Cdf[idx]},
		{&c.EobPt16Cdf, tables.Default_Eob_Pt_16_Cdf[idx]},
		{&c.EobPt32Cdf, tables.Default_Eob_Pt_32_Cdf[idx]},
		{&c.EobPt64Cdf, tables.Default_Eob_Pt_64_Cdf[idx]},
		{&c.EobPt128Cdf, tables.Default_Eob_Pt_128_Cdf[idx]},
		{&c.EobPt256Cdf, tables.Default_Eob_Pt_256_Cdf[idx]},
		{&c.EobPt512Cdf, tables.Default_Eob_Pt_512_Cdf[idx]},
		{&c.EobPt1024Cdf, tables.Default_Eob_Pt_1024_Cdf[idx]},
		{&c.EobExtraCdf, tables.Default_Eob_Extra_Cdf[idx]},
		{&c.DcSignCdf, tables.Default_Dc_Sign_Cdf[idx]},
		{&c.CoeffBaseEobCdf, tables.Default_Coeff_Base_Eob_Cdf[idx]},
		{&c.CoeffBaseCdf, tables.Default_Coeff_Base_Cdf[idx]},
		{&c.CoeffBrCdf, tables.Default_Coeff_Br_Cdf[idx]},
	}
}

// cdfArrayDepth counts the fixed array dimensions of t, stopping at the first
// slice. For a default table this includes the innermost CDF row.
func cdfArrayDepth(t reflect.Type) int {
	n := 0
	for t.Kind() == reflect.Array {
		n++
		t = t.Elem()
	}
	return n
}

// initCdf copies src into dst, allocating a fresh row for every innermost
// slice. When dst has more index dimensions than src has above its row, src is
// broadcast across the extra dimension, which is how the spec initializes the
// per-MvCtx and per-DeltaLFMulti copies of a single default table.
func initCdf(dst, src reflect.Value) {
	if dst.Kind() == reflect.Slice {
		row := make([]uint16, src.Len())
		for i := range row {
			row[i] = uint16(src.Index(i).Uint())
		}
		dst.Set(reflect.ValueOf(row))
		return
	}
	if cdfArrayDepth(dst.Type()) > cdfArrayDepth(src.Type())-1 {
		for i := 0; i < dst.Len(); i++ {
			initCdf(dst.Index(i), src)
		}
		return
	}
	for i := 0; i < dst.Len(); i++ {
		initCdf(dst.Index(i), src.Index(i))
	}
}

// Clone produces the per-tile starting state of section 8.2.2: every CDF array
// is copied from the frame context, and TileIntraFrameYModeCdf is taken from
// the defaults rather than from the frame context. Adaptation counters are
// copied verbatim; the spec zeroes them in load_cdfs (section 6.8.2), not here.
func (c *CDFContext) Clone() *CDFContext {
	out := &CDFContext{}
	cloneCdf(reflect.ValueOf(out).Elem(), reflect.ValueOf(c).Elem())
	initCdf(reflect.ValueOf(&out.IntraFrameYModeCdf).Elem(),
		reflect.ValueOf(tables.Default_Intra_Frame_Y_Mode_Cdf))
	return out
}

// Save implements the "Saved" copy of section 8.2.4, taken from the tile whose
// TileNum equals context_update_tile_id.
func (c *CDFContext) Save() *CDFContext {
	out := &CDFContext{}
	cloneCdf(reflect.ValueOf(out).Elem(), reflect.ValueOf(c).Elem())
	return out
}

func cloneCdf(dst, src reflect.Value) {
	switch dst.Kind() {
	case reflect.Struct:
		for i := 0; i < dst.NumField(); i++ {
			cloneCdf(dst.Field(i), src.Field(i))
		}
	case reflect.Array:
		for i := 0; i < dst.Len(); i++ {
			cloneCdf(dst.Index(i), src.Index(i))
		}
	case reflect.Slice:
		row := make([]uint16, src.Len())
		copy(row, src.Interface().([]uint16))
		dst.Set(reflect.ValueOf(row))
	}
}

// ResetCounters zeroes the trailing adaptation counter of every CDF row, which
// load_cdfs (section 6.8.2) requires after restoring a saved frame context.
func (c *CDFContext) ResetCounters() {
	resetCdfCounters(reflect.ValueOf(c).Elem())
}

func resetCdfCounters(v reflect.Value) {
	switch v.Kind() {
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			resetCdfCounters(v.Field(i))
		}
	case reflect.Array:
		for i := 0; i < v.Len(); i++ {
			resetCdfCounters(v.Index(i))
		}
	case reflect.Slice:
		if n := v.Len(); n > 0 {
			v.Index(n - 1).SetUint(0)
		}
	}
}

// UpdateFrameContext implements the end-of-tile CDF save of section 8.2.4. It
// returns the new frame context when the finished tile is the one selected by
// context_update_tile_id, and nil when nothing should be saved.
func UpdateFrameContext(tile *CDFContext, tileNum, contextUpdateTileID int, disableFrameEndUpdateCdf bool) *CDFContext {
	if disableFrameEndUpdateCdf || tileNum != contextUpdateTileID {
		return nil
	}
	return tile.Save()
}
