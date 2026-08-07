package av1

import (
	"fmt"
	"math/rand"
	"testing"

	"github.com/SeriousBug/avif-go-pure/internal/av1/entropy"
	"github.com/SeriousBug/avif-go-pure/internal/av1/tables"
)

// writeCoeffs is the inverse of ReadCoeffs: it encodes want, a signed
// coefficient block in the same raster layout ReadCoeffs produces, using the
// identical context derivations. Any mismatch between the two desynchronizes
// the arithmetic coder, so the round-trip test below covers every context
// function.
//
// want must satisfy: entries at scan positions >= eob are zero, the entry at
// scan[eob-1] is non-zero, and every magnitude is at most 0xFFFFF.
func writeCoeffs(w *entropy.Writer, cdf *CDFContext, s *CoeffState, b *CoeffBlock,
	want []int32, stride, eob int, blockTxType TxType) error {

	g, err := newCoeffGrid(want, stride, b.TxSz)
	if err != nil {
		return err
	}
	w4 := Tx_Width[b.TxSz] >> 2
	h4 := Tx_Height[b.TxSz] >> 2
	txSzCtx := txSzCtxFor(b.TxSz)
	ptype := 0
	if b.Plane > 0 {
		ptype = 1
	}

	skipCtx := getTxbSkipCtx(s, b)
	if eob == 0 {
		w.Symbol(cdf.TxbSkipCdf[txSzCtx][skipCtx], 1)
		s.updateContexts(b.Plane, b.X4, b.Y4, w4, h4, 0, 0)
		return nil
	}
	w.Symbol(cdf.TxbSkipCdf[txSzCtx][skipCtx], 0)

	if b.Plane == 0 {
		writeTransformType(w, cdf, b, blockTxType)
	}
	planeTxType := computeTxType(b, blockTxType)
	txClass := getTxClass(planeTxType)
	scan := getScan(b.TxSz, planeTxType)

	eobMultisize := eobMultisizeFor(b.TxSz)
	eobCtx := 0
	if txClass != TX_CLASS_2D {
		eobCtx = 1
	}
	eobPt := eobPtForEob(eob)
	w.Symbol(eobPtCdf(cdf, eobMultisize, ptype, eobCtx), eobPt-1)

	base := eobPt
	if eobPt >= 2 {
		base = (1 << uint(eobPt-2)) + 1
	}
	extra := eob - base
	if eobPt >= 3 {
		shift := eobPt - 3
		bit := 0
		if extra&(1<<uint(shift)) != 0 {
			bit = 1
		}
		w.Symbol(cdf.EobExtraCdf[txSzCtx][ptype][eobPt-3], bit)
		hi := eobPt - 2
		for i := 1; i < hi; i++ {
			sh := hi - 1 - i
			w.Literal(uint32((extra>>uint(sh))&1), 1)
		}
	}

	// levels mirrors the grid the decoder builds in its first loop: base plus
	// bracket-range values, clamped at NUM_BASE_LEVELS + COEFF_BASE_RANGE + 1.
	levels := make([]int32, len(want))
	lg := g
	lg.quant = levels

	const maxBase = NUM_BASE_LEVELS + COEFF_BASE_RANGE + 1
	for c := eob - 1; c >= 0; c-- {
		pos := int(scan[c])
		off := lg.index(pos)
		if off < 0 {
			return fmt.Errorf("scan position %d out of range", pos)
		}
		mag := want[off]
		if mag < 0 {
			mag = -mag
		}
		level := mag
		if level > maxBase {
			level = maxBase
		}
		if c == eob-1 {
			if level < 1 {
				return fmt.Errorf("eob position %d has zero magnitude", pos)
			}
			ctx := getCoeffBaseCtx(&lg, b.TxSz, txClass, pos, c, true) - SIG_COEF_CONTEXTS + SIG_COEF_CONTEXTS_EOB
			sym := int(level) - 1
			if sym > NUM_BASE_LEVELS {
				sym = NUM_BASE_LEVELS
			}
			w.Symbol(cdf.CoeffBaseEobCdf[txSzCtx][ptype][ctx], sym)
		} else {
			ctx := getCoeffBaseCtx(&lg, b.TxSz, txClass, pos, c, false)
			sym := int(level)
			if sym > NUM_BASE_LEVELS+1 {
				sym = NUM_BASE_LEVELS + 1
			}
			w.Symbol(cdf.CoeffBaseCdf[txSzCtx][ptype][ctx], sym)
		}
		if level > NUM_BASE_LEVELS {
			brCtx := getBrCtx(&lg, txClass, pos)
			brSize := txSzCtx
			if brSize > int(TX_32X32) {
				brSize = int(TX_32X32)
			}
			brCdf := cdf.CoeffBrCdf[brSize][ptype][brCtx]
			rem := int(level) - (NUM_BASE_LEVELS + 1)
			for idx := 0; idx < COEFF_BASE_RANGE/(BR_CDF_SIZE-1); idx++ {
				v := rem
				if v > BR_CDF_SIZE-1 {
					v = BR_CDF_SIZE - 1
				}
				w.Symbol(brCdf, v)
				rem -= v
				if v < BR_CDF_SIZE-1 {
					break
				}
			}
		}
		levels[off] = level
	}

	culLevel := 0
	dcCategory := uint8(0)
	for c := 0; c < eob; c++ {
		pos := int(scan[c])
		off := lg.index(pos)
		mag := want[off]
		sign := 0
		if mag < 0 {
			sign = 1
			mag = -mag
		}
		if levels[off] != 0 {
			if c == 0 {
				ctx := getDcSignCtx(s, b)
				w.Symbol(cdf.DcSignCdf[ptype][ctx], sign)
			} else {
				w.Literal(uint32(sign), 1)
			}
		} else if sign != 0 {
			return fmt.Errorf("position %d has a sign but zero level", pos)
		}
		if levels[off] > NUM_BASE_LEVELS+COEFF_BASE_RANGE {
			if mag < NUM_BASE_LEVELS+COEFF_BASE_RANGE+1 {
				return fmt.Errorf("position %d magnitude %d below the golomb floor", pos, mag)
			}
			w.Golomb(uint32(mag - (COEFF_BASE_RANGE + NUM_BASE_LEVELS)))
		}
		if pos == 0 && mag > 0 {
			if sign != 0 {
				dcCategory = 1
			} else {
				dcCategory = 2
			}
		}
		culLevel += int(mag & 0xFFFFF)
	}
	if culLevel > 63 {
		culLevel = 63
	}
	s.updateContexts(b.Plane, b.X4, b.Y4, w4, h4, culLevel, dcCategory)
	return nil
}

func writeTransformType(w *entropy.Writer, cdf *CDFContext, b *CoeffBlock, txType TxType) {
	set := getTxSet(b.TxSz, b.IsInter, b.ReducedTxSet)
	if set == TX_SET_DCTONLY || b.SegQIndex <= 0 {
		return
	}
	c, inv := txTypeCdf(cdf, b, set)
	for i, t := range inv {
		if t == txType {
			w.Symbol(c, i)
			return
		}
	}
	panic("tx type not in set")
}

// eobPtForEob inverts the eob derivation of 5.11.39.
func eobPtForEob(eob int) int {
	if eob <= 1 {
		return 1
	}
	pt := 2
	for (1 << uint(pt-1)) < eob {
		pt++
	}
	return pt
}

// coeffTxTypesForSet lists every transform type the given set can code.
func coeffTxTypesForSet(set TxSet, isInter bool) []TxType {
	var out []TxType
	if set == TX_SET_DCTONLY {
		return []TxType{DCT_DCT}
	}
	var inv []TxType
	if isInter {
		switch set {
		case TX_SET_INTER_1:
			inv = txTypeInterInvSet1[:]
		case TX_SET_INTER_2:
			inv = txTypeInterInvSet2[:]
		default:
			inv = txTypeInterInvSet3[:]
		}
	} else {
		if set == TX_SET_INTRA_1 {
			inv = txTypeIntraInvSet1[:]
		} else {
			inv = txTypeIntraInvSet2[:]
		}
	}
	out = append(out, inv...)
	return out
}

type coeffCase struct {
	block  CoeffBlock
	want   []int32
	stride int
	eob    int
	txType TxType
}

// coeffRandomBlock builds a random but representable coefficient block for txSz.
func coeffRandomBlock(rng *rand.Rand, b CoeffBlock, txType TxType, big bool) coeffCase {
	adjTxSz := TxSize(tables.Adjusted_Tx_Size[b.TxSz])
	stride := Tx_Width[adjTxSz]
	height := Tx_Height[adjTxSz]
	want := make([]int32, stride*height)

	planeTxType := computeTxType(&b, txType)
	scan := getScan(b.TxSz, planeTxType)
	segEob := segEobFor(b.TxSz)

	eob := 0
	switch rng.Intn(4) {
	case 0:
		eob = 0
	case 1:
		eob = 1
	case 2:
		eob = segEob
	default:
		eob = 1 + rng.Intn(segEob)
	}

	g, err := newCoeffGrid(want, stride, b.TxSz)
	if err != nil {
		panic(err)
	}
	for c := 0; c < eob; c++ {
		off := g.index(int(scan[c]))
		var mag int32
		switch rng.Intn(8) {
		case 0, 1, 2:
			mag = int32(rng.Intn(4))
		case 3, 4:
			mag = int32(rng.Intn(16))
		case 5:
			mag = int32(rng.Intn(1000))
		default:
			if big {
				mag = int32(rng.Intn(0x100000))
			} else {
				mag = int32(rng.Intn(100))
			}
		}
		if c == eob-1 && mag == 0 {
			mag = 1
		}
		if mag != 0 && rng.Intn(2) == 0 {
			mag = -mag
		}
		want[off] = mag
	}
	return coeffCase{block: b, want: want, stride: stride, eob: eob, txType: txType}
}

func coeffRoundTrip(t *testing.T, cases []coeffCase, baseQIdx int) {
	t.Helper()

	miCols, miRows := 64, 64
	encCdf := NewCDFContext(baseQIdx)
	encState := NewCoeffState(3, miCols, miRows, 1, 1)
	w := entropy.NewWriter(false)
	for i := range cases {
		c := &cases[i]
		if err := writeCoeffs(w, encCdf, encState, &c.block, c.want, c.stride, c.eob, c.txType); err != nil {
			t.Fatalf("case %d: encode: %v", i, err)
		}
	}
	data := w.Finish()

	decCdf := NewCDFContext(baseQIdx)
	decState := NewCoeffState(3, miCols, miRows, 1, 1)
	r, err := entropy.NewReader(data, false)
	if err != nil {
		t.Fatalf("reader: %v", err)
	}
	for i := range cases {
		c := &cases[i]
		got := make([]int32, len(c.want))
		eob, _, txType, err := ReadCoeffs(r, decCdf, decState, &c.block, got, c.stride)
		if err != nil {
			t.Fatalf("case %d (txSz %d): decode: %v", i, c.block.TxSz, err)
		}
		if eob != c.eob {
			t.Fatalf("case %d (txSz %d): eob = %d, want %d", i, c.block.TxSz, eob, c.eob)
		}
		if c.eob > 0 {
			wantPlaneTxType := computeTxType(&c.block, c.txType)
			if txType != wantPlaneTxType {
				t.Fatalf("case %d: txType = %d, want %d", i, txType, wantPlaneTxType)
			}
		}
		for j := range got {
			if got[j] != c.want[j] {
				t.Fatalf("case %d (txSz %d, eob %d): coeff[%d] = %d, want %d",
					i, c.block.TxSz, c.eob, j, got[j], c.want[j])
			}
		}
	}
}

func coeffBaseBlock(plane int, txSz TxSize) CoeffBlock {
	bsize := BLOCK_64X64
	return CoeffBlock{
		Plane:     plane,
		TxSz:      txSz,
		BlockSize: bsize,
		SubX:      1,
		SubY:      1,
		YMode:     DC_PRED,
		UVMode:    DC_PRED,
		SegQIndex: 100,
	}
}

func TestCoeffsRoundTripAllTxSizes(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for txSz := TxSize(0); int(txSz) < TX_SIZES_ALL; txSz++ {
		for _, plane := range []int{0, 1} {
			for _, reduced := range []bool{false, true} {
				for _, isInter := range []bool{false, true} {
					set := getTxSet(txSz, isInter, reduced)
					for _, txType := range coeffTxTypesForSet(set, isInter) {
						name := fmt.Sprintf("tx%d/p%d/red%v/inter%v/type%d",
							txSz, plane, reduced, isInter, txType)
						t.Run(name, func(t *testing.T) {
							var cases []coeffCase
							for n := 0; n < 6; n++ {
								b := coeffBaseBlock(plane, txSz)
								b.ReducedTxSet = reduced
								b.IsInter = isInter
								// Step the block position so the
								// above/left contexts vary between
								// cases without overlapping.
								b.X4 = (n * 16) % 48
								b.Y4 = (n * 16) % 48
								cases = append(cases, coeffRandomBlock(rng, b, txType, true))
							}
							coeffRoundTrip(t, cases, 100)
						})
					}
				}
			}
		}
	}
}

func TestCoeffsRoundTripLossless(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	var cases []coeffCase
	for n := 0; n < 40; n++ {
		b := coeffBaseBlock(n%3, TX_4X4)
		b.Lossless = true
		b.SegQIndex = 0
		b.X4 = (n * 4) % 32
		b.Y4 = (n * 2) % 32
		cases = append(cases, coeffRandomBlock(rng, b, DCT_DCT, false))
	}
	coeffRoundTrip(t, cases, 0)
}

// TestCoeffsRoundTripSequence runs a long mixed sequence through one shared
// state so that the above/left context updates of one block feed the next.
func TestCoeffsRoundTripSequence(t *testing.T) {
	rng := rand.New(rand.NewSource(99))
	for _, baseQIdx := range []int{0, 20, 100, 200, 255} {
		t.Run(fmt.Sprintf("q%d", baseQIdx), func(t *testing.T) {
			var cases []coeffCase
			for n := 0; n < 200; n++ {
				txSz := TxSize(rng.Intn(TX_SIZES_ALL))
				plane := rng.Intn(3)
				b := coeffBaseBlock(plane, txSz)
				b.BlockSize = BlockSize(rng.Intn(BLOCK_SIZES))
				if Subsampled_Size[b.BlockSize][1][1] == BLOCK_INVALID && plane > 0 {
					b.BlockSize = BLOCK_64X64
				}
				b.ReducedTxSet = rng.Intn(2) == 0
				b.X4 = rng.Intn(40)
				b.Y4 = rng.Intn(40)
				if baseQIdx == 0 {
					b.SegQIndex = 0
				}
				set := getTxSet(txSz, false, b.ReducedTxSet)
				types := coeffTxTypesForSet(set, false)
				txType := types[rng.Intn(len(types))]
				if b.SegQIndex <= 0 {
					txType = DCT_DCT
				}
				cases = append(cases, coeffRandomBlock(rng, b, txType, false))
			}
			coeffRoundTrip(t, cases, baseQIdx)
		})
	}
}

func TestGetTxClass(t *testing.T) {
	for _, tc := range []struct {
		txType TxType
		want   TxClass
	}{
		{DCT_DCT, TX_CLASS_2D},
		{ADST_ADST, TX_CLASS_2D},
		{IDTX, TX_CLASS_2D},
		{V_DCT, TX_CLASS_VERT},
		{V_ADST, TX_CLASS_VERT},
		{V_FLIPADST, TX_CLASS_VERT},
		{H_DCT, TX_CLASS_HORIZ},
		{H_ADST, TX_CLASS_HORIZ},
		{H_FLIPADST, TX_CLASS_HORIZ},
	} {
		if got := getTxClass(tc.txType); got != tc.want {
			t.Errorf("getTxClass(%d) = %d, want %d", tc.txType, got, tc.want)
		}
	}
}

func TestGetTxbSkipCtx(t *testing.T) {
	// Luma: the transform covering the whole plane block is context 0 whatever
	// the neighbours hold (8.3).
	s := NewCoeffState(3, 64, 64, 1, 1)
	b := coeffBaseBlock(0, TX_64X64)
	if got := getTxbSkipCtx(s, &b); got != 0 {
		t.Errorf("full-block luma ctx = %d, want 0", got)
	}

	// A smaller transform in a 64x64 block with cleared neighbours is ctx 1.
	b = coeffBaseBlock(0, TX_16X16)
	if got := getTxbSkipCtx(s, &b); got != 1 {
		t.Errorf("empty-neighbour luma ctx = %d, want 1", got)
	}

	// top set, left clear: ctx 2 while top <= 3, ctx 3 above.
	for i := 0; i < 4; i++ {
		s.aboveLevel[0][i] = 3
	}
	if got := getTxbSkipCtx(s, &b); got != 2 {
		t.Errorf("top<=3 ctx = %d, want 2", got)
	}
	s.aboveLevel[0][0] = 4
	if got := getTxbSkipCtx(s, &b); got != 3 {
		t.Errorf("top>3 ctx = %d, want 3", got)
	}

	// Both sides set: 4 when both small, 5 when one large, 6 when both large.
	for i := 0; i < 4; i++ {
		s.aboveLevel[0][i] = 2
		s.leftLevel[0][i] = 2
	}
	if got := getTxbSkipCtx(s, &b); got != 4 {
		t.Errorf("both<=3 ctx = %d, want 4", got)
	}
	s.aboveLevel[0][0] = 40
	if got := getTxbSkipCtx(s, &b); got != 5 {
		t.Errorf("one>3 ctx = %d, want 5", got)
	}
	s.leftLevel[0][0] = 40
	if got := getTxbSkipCtx(s, &b); got != 6 {
		t.Errorf("both>3 ctx = %d, want 6", got)
	}

	// Chroma: base 7, plus one per non-zero side, plus 3 when the plane block
	// is larger than the transform.
	s = NewCoeffState(3, 64, 64, 1, 1)
	cb := coeffBaseBlock(1, TX_32X32)
	if got := getTxbSkipCtx(s, &cb); got != 7 {
		t.Errorf("chroma clear ctx = %d, want 7", got)
	}
	s.aboveLevel[1][0] = 1
	if got := getTxbSkipCtx(s, &cb); got != 8 {
		t.Errorf("chroma above ctx = %d, want 8", got)
	}
	s.leftDc[1][0] = 2
	if got := getTxbSkipCtx(s, &cb); got != 9 {
		t.Errorf("chroma above+left ctx = %d, want 9", got)
	}
	cb = coeffBaseBlock(1, TX_16X16)
	s = NewCoeffState(3, 64, 64, 1, 1)
	if got := getTxbSkipCtx(s, &cb); got != 10 {
		t.Errorf("chroma small-tx ctx = %d, want 10", got)
	}
}

func TestGetCoeffBaseCtxEob(t *testing.T) {
	quant := make([]int32, 1024)
	g, err := newCoeffGrid(quant, 32, TX_32X32)
	if err != nil {
		t.Fatal(err)
	}
	// height<<bwl is 1024, so the thresholds are at 128 and 256 (8.3).
	for _, tc := range []struct{ c, want int }{
		{0, SIG_COEF_CONTEXTS - 4},
		{1, SIG_COEF_CONTEXTS - 3},
		{128, SIG_COEF_CONTEXTS - 3},
		{129, SIG_COEF_CONTEXTS - 2},
		{256, SIG_COEF_CONTEXTS - 2},
		{257, SIG_COEF_CONTEXTS - 1},
	} {
		if got := getCoeffBaseCtx(&g, TX_32X32, TX_CLASS_2D, 0, tc.c, true); got != tc.want {
			t.Errorf("eob ctx at c=%d = %d, want %d", tc.c, got, tc.want)
		}
	}
}

func TestGetCoeffBaseCtx2D(t *testing.T) {
	quant := make([]int32, 16)
	g, err := newCoeffGrid(quant, 4, TX_4X4)
	if err != nil {
		t.Fatal(err)
	}
	// DC is always context 0 in the 2D class.
	if got := getCoeffBaseCtx(&g, TX_4X4, TX_CLASS_2D, 0, 5, false); got != 0 {
		t.Errorf("DC ctx = %d, want 0", got)
	}
	// pos 1 is row 0, col 1. With all neighbours zero mag is 0, so
	// ctx = 0 + Coeff_Base_Ctx_Offset[TX_4X4][0][1] = 1.
	if got := getCoeffBaseCtx(&g, TX_4X4, TX_CLASS_2D, 1, 5, false); got != 1 {
		t.Errorf("pos1 empty ctx = %d, want 1", got)
	}
	// Fill the 2D neighbours of pos 1: (0,2), (1,1), (1,2), (0,3), (2,1).
	// Sig_Ref_Diff_Offset[2D] is {0,1},{1,0},{1,1},{0,2},{2,0}, so from
	// (row 0, col 1) that is (0,2),(1,1),(1,2),(0,3),(2,1).
	for _, rc := range [][2]int{{0, 2}, {1, 1}, {1, 2}, {0, 3}, {2, 1}} {
		quant[rc[0]*4+rc[1]] = 3
	}
	// mag = 15, ctx = Min((15+1)>>1, 4) = 4, plus offset 1.
	if got := getCoeffBaseCtx(&g, TX_4X4, TX_CLASS_2D, 1, 5, false); got != 5 {
		t.Errorf("pos1 full ctx = %d, want 5", got)
	}
}

func TestGetCoeffBaseCtx1D(t *testing.T) {
	quant := make([]int32, 16)
	g, err := newCoeffGrid(quant, 4, TX_4X4)
	if err != nil {
		t.Fatal(err)
	}
	// Horizontal class: idx is the column, offsets are
	// SIG_COEF_CONTEXTS_2D + 5*Min(col,2).
	for col, want := range map[int]int{
		0: SIG_COEF_CONTEXTS_2D,
		1: SIG_COEF_CONTEXTS_2D + 5,
		2: SIG_COEF_CONTEXTS_2D + 10,
		3: SIG_COEF_CONTEXTS_2D + 10,
	} {
		if got := getCoeffBaseCtx(&g, TX_4X4, TX_CLASS_HORIZ, col, 5, false); got != want {
			t.Errorf("horiz col %d ctx = %d, want %d", col, got, want)
		}
	}
	// Vertical class: idx is the row.
	for row, want := range map[int]int{
		0: SIG_COEF_CONTEXTS_2D,
		1: SIG_COEF_CONTEXTS_2D + 5,
		2: SIG_COEF_CONTEXTS_2D + 10,
		3: SIG_COEF_CONTEXTS_2D + 10,
	} {
		if got := getCoeffBaseCtx(&g, TX_4X4, TX_CLASS_VERT, row*4, 5, false); got != want {
			t.Errorf("vert row %d ctx = %d, want %d", row, got, want)
		}
	}
	// Vertical class with magnitude: Sig_Ref_Diff_Offset[VERT] reaches rows
	// +1..+4 in the same column plus (0,1).
	quant[1*4+0] = 3
	quant[2*4+0] = 3
	quant[3*4+0] = 3
	// mag = 9 -> Min(5,4) = 4.
	if got := getCoeffBaseCtx(&g, TX_4X4, TX_CLASS_VERT, 0, 5, false); got != 4+SIG_COEF_CONTEXTS_2D {
		t.Errorf("vert mag ctx = %d, want %d", got, 4+SIG_COEF_CONTEXTS_2D)
	}
}

func TestGetBrCtx(t *testing.T) {
	quant := make([]int32, 16)
	g, err := newCoeffGrid(quant, 4, TX_4X4)
	if err != nil {
		t.Fatal(err)
	}
	// pos 0 with no neighbours: ctx = mag = 0.
	if got := getBrCtx(&g, TX_CLASS_2D, 0); got != 0 {
		t.Errorf("br ctx at DC = %d, want 0", got)
	}
	// Mag_Ref_Offset_With_Tx_Class[2D] is (0,1),(1,0),(1,1); each is capped at
	// COEFF_BASE_RANGE + NUM_BASE_LEVELS + 1 = 15, so mag saturates at 6.
	quant[1] = 15
	quant[4] = 15
	quant[5] = 15
	if got := getBrCtx(&g, TX_CLASS_2D, 0); got != 6 {
		t.Errorf("br ctx saturated = %d, want 6", got)
	}
	// A 2D position inside the top-left 2x2 gets +7, outside +14.
	if got := getBrCtx(&g, TX_CLASS_2D, 5); got < 7 || got > 13 {
		t.Errorf("br ctx at (1,1) = %d, want 7..13", got)
	}
	if got := getBrCtx(&g, TX_CLASS_2D, 10); got < 14 {
		t.Errorf("br ctx at (2,2) = %d, want >= 14", got)
	}
	// Horizontal class splits on col == 0, vertical on row == 0.
	if got := getBrCtx(&g, TX_CLASS_HORIZ, 4); got < 7 || got > 13 {
		t.Errorf("horiz br ctx at col 0 = %d, want 7..13", got)
	}
	if got := getBrCtx(&g, TX_CLASS_HORIZ, 6); got < 14 {
		t.Errorf("horiz br ctx at col 2 = %d, want >= 14", got)
	}
	if got := getBrCtx(&g, TX_CLASS_VERT, 2); got < 7 || got > 13 {
		t.Errorf("vert br ctx at row 0 = %d, want 7..13", got)
	}
	if got := getBrCtx(&g, TX_CLASS_VERT, 9); got < 14 {
		t.Errorf("vert br ctx at row 2 = %d, want >= 14", got)
	}
}

func TestGetDcSignCtx(t *testing.T) {
	s := NewCoeffState(3, 64, 64, 1, 1)
	b := coeffBaseBlock(0, TX_8X8)
	if got := getDcSignCtx(s, &b); got != 0 {
		t.Errorf("cleared dc sign ctx = %d, want 0", got)
	}
	s.aboveDc[0][0] = 1
	if got := getDcSignCtx(s, &b); got != 1 {
		t.Errorf("negative dc sign ctx = %d, want 1", got)
	}
	s.leftDc[0][0] = 2
	s.leftDc[0][1] = 2
	if got := getDcSignCtx(s, &b); got != 2 {
		t.Errorf("positive dc sign ctx = %d, want 2", got)
	}
	s.aboveDc[0][1] = 1
	if got := getDcSignCtx(s, &b); got != 0 {
		t.Errorf("balanced dc sign ctx = %d, want 0", got)
	}
}

func TestGetScanSelection(t *testing.T) {
	for txSz := TxSize(0); int(txSz) < TX_SIZES_ALL; txSz++ {
		adjTxSz := TxSize(tables.Adjusted_Tx_Size[txSz])
		area := Tx_Width[adjTxSz] * Tx_Height[adjTxSz]
		if segEobFor(txSz) != area {
			t.Errorf("txSz %d: segEob %d, adjusted area %d", txSz, segEobFor(txSz), area)
		}
		// Sweep only the transform types each size can actually code, since
		// get_mrow_scan and get_mcol_scan have no tables for the larger sizes.
		for _, isInter := range []bool{false, true} {
			for _, reduced := range []bool{false, true} {
				set := getTxSet(txSz, isInter, reduced)
				for _, txType := range coeffTxTypesForSet(set, isInter) {
					scan := getScan(txSz, txType)
					var want []uint16
					switch {
					case txSz == TX_16X64:
						want = tables.Default_Scan_16x32[:]
					case txSz == TX_64X16:
						want = tables.Default_Scan_32x16[:]
					case Tx_Size_Sqr_Up[txSz] == TX_64X64:
						want = tables.Default_Scan_32x32[:]
					case txType == IDTX:
						want = getDefaultScan(txSz)
					case getTxClass(txType) == TX_CLASS_VERT:
						want = getMrowScan(txSz)
					case getTxClass(txType) == TX_CLASS_HORIZ:
						want = getMcolScan(txSz)
					default:
						want = getDefaultScan(txSz)
					}
					if len(scan) != len(want) || &scan[0] != &want[0] {
						t.Fatalf("txSz %d type %d: wrong scan table", txSz, txType)
					}
					if len(scan) != area {
						t.Fatalf("txSz %d type %d: scan length %d, coded positions %d",
							txSz, txType, len(scan), area)
					}
					for _, pos := range scan {
						if int(pos) >= area {
							t.Fatalf("txSz %d: scan position %d beyond area %d", txSz, pos, area)
						}
					}
				}
			}
		}
	}
}

func TestEobPtMapping(t *testing.T) {
	cdf := NewCDFContext(100)
	for txSz := TxSize(0); int(txSz) < TX_SIZES_ALL; txSz++ {
		ms := eobMultisizeFor(txSz)
		if ms < 0 || ms > 6 {
			t.Fatalf("txSz %d: eobMultisize %d out of range", txSz, ms)
		}
		c := eobPtCdf(cdf, ms, 0, 0)
		// A CDF of length n codes n-1 symbols, so eobPt runs 1..n-1.
		maxEobPt := len(c) - 1
		maxEob := 1
		if maxEobPt >= 2 {
			maxEob = 1 << uint(maxEobPt-1)
		}
		if maxEob != segEobFor(txSz) {
			t.Errorf("txSz %d: eob_pt_%d reaches eob %d, segEob %d",
				txSz, 16<<uint(ms), maxEob, segEobFor(txSz))
		}
		for eob := 1; eob <= segEobFor(txSz); eob++ {
			pt := eobPtForEob(eob)
			if pt < 1 || pt > maxEobPt {
				t.Fatalf("txSz %d eob %d: eobPt %d out of 1..%d", txSz, eob, pt, maxEobPt)
			}
			base := pt
			if pt >= 2 {
				base = (1 << uint(pt-2)) + 1
			}
			span := 0
			if pt >= 3 {
				span = (1 << uint(pt-2)) - 1
			}
			if eob < base || eob > base+span {
				t.Fatalf("txSz %d eob %d: eobPt %d covers %d..%d", txSz, eob, pt, base, base+span)
			}
		}
	}
}

func TestNewCoeffGridRejectsSmallBuffers(t *testing.T) {
	if _, err := newCoeffGrid(make([]int32, 16), 2, TX_4X4); err == nil {
		t.Error("expected an error for a stride below the transform width")
	}
	if _, err := newCoeffGrid(make([]int32, 8), 4, TX_4X4); err == nil {
		t.Error("expected an error for an undersized buffer")
	}
	// The 64-point transforms code only the top left 32x32, so a 64x64 buffer
	// is more than enough and a 32x32 one exactly fits.
	if _, err := newCoeffGrid(make([]int32, 4096), 64, TX_64X64); err != nil {
		t.Errorf("64x64 buffer rejected: %v", err)
	}
	if _, err := newCoeffGrid(make([]int32, 1024), 32, TX_64X64); err != nil {
		t.Errorf("32x32 buffer rejected: %v", err)
	}
}

// TestCoeffs64PointStride checks that a 64-point transform writes only inside
// the top left 32x32 of a 64-wide buffer, which is where reconstruct expects it.
func TestCoeffs64PointStride(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	for _, txSz := range []TxSize{TX_64X64, TX_64X32, TX_32X64, TX_16X64, TX_64X16} {
		b := coeffBaseBlock(0, txSz)
		c := coeffRandomBlock(rng, b, DCT_DCT, false)
		if c.eob == 0 {
			c.eob = 1
			c.want[0] = 5
		}

		encCdf := NewCDFContext(100)
		encState := NewCoeffState(3, 64, 64, 1, 1)
		w := entropy.NewWriter(false)
		if err := writeCoeffs(w, encCdf, encState, &c.block, c.want, c.stride, c.eob, DCT_DCT); err != nil {
			t.Fatalf("txSz %d: encode: %v", txSz, err)
		}
		data := w.Finish()

		decCdf := NewCDFContext(100)
		decState := NewCoeffState(3, 64, 64, 1, 1)
		r, err := entropy.NewReader(data, false)
		if err != nil {
			t.Fatal(err)
		}
		got := make([]int32, 64*64)
		if _, _, _, err := ReadCoeffs(r, decCdf, decState, &c.block, got, 64); err != nil {
			t.Fatalf("txSz %d: decode: %v", txSz, err)
		}
		adjTxSz := TxSize(tables.Adjusted_Tx_Size[txSz])
		for row := 0; row < 64; row++ {
			for col := 0; col < 64; col++ {
				v := got[row*64+col]
				inCoded := row < Tx_Height[adjTxSz] && col < Tx_Width[adjTxSz]
				if !inCoded && v != 0 {
					t.Fatalf("txSz %d: wrote %d outside the coded region at (%d,%d)",
						txSz, v, row, col)
				}
				if inCoded && v != c.want[row*c.stride+col] {
					t.Fatalf("txSz %d: coeff (%d,%d) = %d, want %d",
						txSz, row, col, v, c.want[row*c.stride+col])
				}
			}
		}
	}
}

func FuzzReadCoeffs(f *testing.F) {
	f.Add([]byte{0x00, 0x01, 0x02, 0x03}, uint32(0))
	f.Add([]byte{0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff, 0xff}, uint32(0x1234))
	f.Add(make([]byte, 64), uint32(0xdeadbeef))

	f.Fuzz(func(t *testing.T, data []byte, cfg uint32) {
		if len(data) == 0 {
			return
		}
		txSz := TxSize(cfg % TX_SIZES_ALL)
		cfg /= TX_SIZES_ALL
		plane := int(cfg % 3)
		cfg /= 3
		bsize := BlockSize(cfg % BLOCK_SIZES)
		cfg /= BLOCK_SIZES
		baseQIdx := int(cfg % 256)
		cfg /= 256

		b := CoeffBlock{
			Plane:        plane,
			TxSz:         txSz,
			BlockSize:    bsize,
			SubX:         1,
			SubY:         1,
			X4:           int(cfg % 40),
			Y4:           int((cfg / 40) % 40),
			IsInter:      cfg&1 != 0,
			Lossless:     cfg&2 != 0,
			ReducedTxSet: cfg&4 != 0,
			UVMode:       PredictionMode(cfg % INTRA_MODES),
			YMode:        PredictionMode((cfg / 7) % INTRA_MODES),
			SegQIndex:    baseQIdx,
			TxTypeAt:     func(row, col int) TxType { return TxType(cfg % TX_TYPES) },
		}

		r, err := entropy.NewReader(data, false)
		if err != nil {
			return
		}
		cdf := NewCDFContext(baseQIdx)
		s := NewCoeffState(3, 64, 64, 1, 1)
		quant := make([]int32, 64*64)
		for i := 0; i < 8; i++ {
			if _, _, _, err := ReadCoeffs(r, cdf, s, &b, quant, 64); err != nil {
				return
			}
		}
	})
}
