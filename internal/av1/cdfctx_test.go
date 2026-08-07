package av1

import (
	"fmt"
	"reflect"
	"testing"

	"github.com/SeriousBug/avif-go-pure/internal/av1/entropy"
	"github.com/SeriousBug/avif-go-pure/internal/av1/tables"
)

type cdfRow struct {
	path string
	row  []uint16
}

func collectCdfRows(t *testing.T, c *CDFContext) []cdfRow {
	t.Helper()
	var rows []cdfRow
	var walk func(v reflect.Value, path string)
	walk = func(v reflect.Value, path string) {
		switch v.Kind() {
		case reflect.Struct:
			for i := 0; i < v.NumField(); i++ {
				walk(v.Field(i), v.Type().Field(i).Name)
			}
		case reflect.Array:
			for i := 0; i < v.Len(); i++ {
				walk(v.Index(i), fmt.Sprintf("%s[%d]", path, i))
			}
		case reflect.Slice:
			rows = append(rows, cdfRow{path, v.Interface().([]uint16)})
		default:
			t.Fatalf("%s: unexpected kind %v in CDFContext", path, v.Kind())
		}
	}
	walk(reflect.ValueOf(c).Elem(), "")
	return rows
}

func TestCDFContextEveryRowWellFormed(t *testing.T) {
	for _, q := range []int{0, 21, 61, 121, 255} {
		c := NewCDFContext(q)
		rows := collectCdfRows(t, c)
		if len(rows) == 0 {
			t.Fatal("no CDF rows found")
		}
		for _, r := range rows {
			n := len(r.row)
			if n < 2 {
				t.Fatalf("q=%d %s: row length %d", q, r.path, n)
			}
			// The final entry is the adaptation counter, so the CDF proper is
			// r.row[:n-1] and must end at 32768 (section 8.2.6).
			if r.row[n-2] != 32768 {
				t.Fatalf("q=%d %s: terminator %d, want 32768", q, r.path, r.row[n-2])
			}
			if r.row[n-1] != 0 {
				t.Fatalf("q=%d %s: counter %d, want 0", q, r.path, r.row[n-1])
			}
			for i := 1; i < n-1; i++ {
				if r.row[i] <= r.row[i-1] {
					t.Fatalf("q=%d %s: not strictly increasing at %d (%d <= %d)",
						q, r.path, i, r.row[i], r.row[i-1])
				}
			}
			if r.row[0] == 0 {
				t.Fatalf("q=%d %s: first entry is 0", q, r.path)
			}
		}
	}
}

func TestCDFContextRowsAcceptedByEntropy(t *testing.T) {
	c := NewCDFContext(100)
	r, err := entropy.NewReader(make([]byte, 1<<16), false)
	if err != nil {
		t.Fatalf("NewReader: %v", err)
	}
	for _, row := range collectCdfRows(t, c) {
		r.Symbol(row.row)
		if err := r.Err(); err != nil {
			t.Fatalf("%s: %v", row.path, err)
		}
	}
}

func TestCDFContextPairsCoverEveryField(t *testing.T) {
	c := &CDFContext{}
	got := len(c.defaultPairs(0))
	want := reflect.TypeOf(CDFContext{}).NumField()
	if got != want {
		t.Fatalf("defaultPairs has %d entries, CDFContext has %d fields", got, want)
	}
}

// A CDF context that shares backing storage with the defaults would corrupt
// every subsequent decode once the tile decoder adapts it in place.
func TestCDFContextIsDeepCopy(t *testing.T) {
	pristine := NewCDFContext(64)
	first := NewCDFContext(64)
	for _, r := range collectCdfRows(t, first) {
		for i := range r.row {
			r.row[i] = 0xBEEF
		}
	}
	second := NewCDFContext(64)
	if !reflect.DeepEqual(pristine, second) {
		t.Fatal("mutating a CDF context changed the defaults seen by later contexts")
	}
	if reflect.DeepEqual(first, second) {
		t.Fatal("mutation did not take effect, test is not exercising anything")
	}
}

func TestCDFContextDoesNotAliasTables(t *testing.T) {
	c := NewCDFContext(64)
	if &c.YModeCdf[0][0] == &tables.Default_Y_Mode_Cdf[0][0] {
		t.Fatal("YModeCdf aliases the default table")
	}
	if &c.CoeffBaseCdf[0][0][0][0] == &tables.Default_Coeff_Base_Cdf[1][0][0][0][0] {
		t.Fatal("CoeffBaseCdf aliases the default table")
	}
	// Every row must have its own storage, including the ones the spec
	// broadcasts from a single default table.
	seen := map[*uint16]string{}
	for _, r := range collectCdfRows(t, c) {
		p := &r.row[0]
		if prev, ok := seen[p]; ok {
			t.Fatalf("%s shares backing storage with %s", r.path, prev)
		}
		seen[p] = r.path
	}
}

func TestCloneIsIndependent(t *testing.T) {
	frame := NewCDFContext(64)
	tile := frame.Clone()
	if !reflect.DeepEqual(frame, tile) {
		t.Fatal("Clone differs from its source")
	}
	for _, r := range collectCdfRows(t, tile) {
		for i := range r.row {
			r.row[i] = 0x1234
		}
	}
	if !reflect.DeepEqual(frame, NewCDFContext(64)) {
		t.Fatal("mutating a clone changed the source context")
	}
}

// Section 8.2.2 sets TileIntraFrameYModeCdf from the defaults at every
// init_symbol rather than from the frame context.
func TestCloneResetsIntraFrameYMode(t *testing.T) {
	frame := NewCDFContext(64)
	frame.IntraFrameYModeCdf[2][3][0] = 7
	tile := frame.Clone()
	if got := tile.IntraFrameYModeCdf[2][3][0]; got != tables.Default_Intra_Frame_Y_Mode_Cdf[2][3][0] {
		t.Fatalf("IntraFrameYModeCdf[2][3][0] = %d, want the default %d",
			got, tables.Default_Intra_Frame_Y_Mode_Cdf[2][3][0])
	}
	if frame.IntraFrameYModeCdf[2][3][0] != 7 {
		t.Fatal("Clone modified the source context")
	}
}

func TestSaveIsIndependentAndVerbatim(t *testing.T) {
	tile := NewCDFContext(64)
	tile.SkipCdf[1][0] = 100
	tile.SkipCdf[1][2] = 5
	tile.IntraFrameYModeCdf[0][0][0] = 9
	saved := tile.Save()
	if saved.SkipCdf[1][0] != 100 || saved.SkipCdf[1][2] != 5 {
		t.Fatal("Save did not preserve adapted values or the counter")
	}
	if saved.IntraFrameYModeCdf[0][0][0] != 9 {
		t.Fatal("Save is not verbatim")
	}
	saved.SkipCdf[1][0] = 200
	if tile.SkipCdf[1][0] != 100 {
		t.Fatal("Save shares storage with its source")
	}
}

func TestResetCounters(t *testing.T) {
	c := NewCDFContext(64)
	rows := collectCdfRows(t, c)
	for _, r := range rows {
		r.row[len(r.row)-1] = 31
	}
	c.ResetCounters()
	for _, r := range rows {
		if got := r.row[len(r.row)-1]; got != 0 {
			t.Fatalf("%s: counter %d after reset", r.path, got)
		}
		if r.row[len(r.row)-2] != 32768 {
			t.Fatalf("%s: reset damaged the terminator", r.path)
		}
	}
}

func TestUpdateFrameContext(t *testing.T) {
	tile := NewCDFContext(64)
	tile.SkipCdf[0][0] = 123
	if got := UpdateFrameContext(tile, 2, 2, true); got != nil {
		t.Fatal("saved a context while disable_frame_end_update_cdf is set")
	}
	if got := UpdateFrameContext(tile, 1, 2, false); got != nil {
		t.Fatal("saved a context for a tile other than context_update_tile_id")
	}
	got := UpdateFrameContext(tile, 2, 2, false)
	if got == nil {
		t.Fatal("no context saved for context_update_tile_id")
	}
	if got.SkipCdf[0][0] != 123 {
		t.Fatal("saved context does not hold the tile's final values")
	}
	got.SkipCdf[0][0] = 1
	if tile.SkipCdf[0][0] != 123 {
		t.Fatal("saved context shares storage with the tile")
	}
}

func TestCoeffCDFSetIndexBoundaries(t *testing.T) {
	tests := []struct {
		baseQIdx int
		want     int
	}{
		{0, 0}, {19, 0}, {20, 0},
		{21, 1}, {59, 1}, {60, 1},
		{61, 2}, {119, 2}, {120, 2},
		{121, 3}, {200, 3}, {255, 3},
	}
	for _, tc := range tests {
		if got := CoeffCDFSetIndex(tc.baseQIdx); got != tc.want {
			t.Errorf("CoeffCDFSetIndex(%d) = %d, want %d", tc.baseQIdx, got, tc.want)
		}
	}
}

func TestCoeffCDFSetsAreDistinctAndSelected(t *testing.T) {
	// One representative base_q_idx per set, taken at the boundaries.
	qForSet := [4]int{20, 60, 120, 121}
	var ctxs [4]*CDFContext
	for i, q := range qForSet {
		ctxs[i] = NewCDFContext(q)
	}
	for i := range ctxs {
		for j := i + 1; j < len(ctxs); j++ {
			if reflect.DeepEqual(ctxs[i].CoeffBaseCdf, ctxs[j].CoeffBaseCdf) {
				t.Errorf("coefficient sets %d and %d are identical", i, j)
			}
		}
	}
	for i, c := range ctxs {
		if c.TxbSkipCdf[0][0][0] != tables.Default_Txb_Skip_Cdf[i][0][0][0] {
			t.Errorf("base_q_idx %d picked the wrong TxbSkipCdf set", qForSet[i])
		}
		if c.CoeffBrCdf[0][0][0][0] != tables.Default_Coeff_Br_Cdf[i][0][0][0][0] {
			t.Errorf("base_q_idx %d picked the wrong CoeffBrCdf set", qForSet[i])
		}
		if c.EobPt1024Cdf[0][0] != tables.Default_Eob_Pt_1024_Cdf[i][0][0] {
			t.Errorf("base_q_idx %d picked the wrong EobPt1024Cdf set", qForSet[i])
		}
	}
	// The non-coefficient CDFs must not depend on base_q_idx.
	if !reflect.DeepEqual(ctxs[0].YModeCdf, ctxs[3].YModeCdf) {
		t.Error("YModeCdf depends on base_q_idx")
	}
}

// The spec broadcasts one default table across MV_CONTEXTS and across both
// motion vector components, and Default_Delta_Lf_Cdf across FRAME_LF_COUNT.
func TestBroadcastInitialization(t *testing.T) {
	c := NewCDFContext(64)
	for ctx := 0; ctx < mvContexts; ctx++ {
		if !reflect.DeepEqual(c.MvJointCdf[ctx], tables.Default_Mv_Joint_Cdf[:]) {
			t.Errorf("MvJointCdf[%d] is not the default", ctx)
		}
		for comp := 0; comp < 2; comp++ {
			if !reflect.DeepEqual(c.MvClassCdf[ctx][comp], tables.Default_Mv_Class_Cdf[comp][:]) {
				t.Errorf("MvClassCdf[%d][%d] is not the default", ctx, comp)
			}
			if !reflect.DeepEqual(c.MvSignCdf[ctx][comp], tables.Default_Mv_Sign_Cdf[:]) {
				t.Errorf("MvSignCdf[%d][%d] is not the default", ctx, comp)
			}
			for i := 0; i < 10; i++ {
				if !reflect.DeepEqual(c.MvBitCdf[ctx][comp][i], tables.Default_Mv_Bit_Cdf[i][:]) {
					t.Errorf("MvBitCdf[%d][%d][%d] is not the default", ctx, comp, i)
				}
			}
			for b := 0; b < 2; b++ {
				if !reflect.DeepEqual(c.MvClass0FrCdf[ctx][comp][b], tables.Default_Mv_Class0_Fr_Cdf[comp][b][:]) {
					t.Errorf("MvClass0FrCdf[%d][%d][%d] is not the default", ctx, comp, b)
				}
			}
		}
	}
	for i := 0; i < FRAME_LF_COUNT; i++ {
		if !reflect.DeepEqual(c.DeltaLFMultiCdf[i], tables.Default_Delta_Lf_Cdf[:]) {
			t.Errorf("DeltaLFMultiCdf[%d] is not Default_Delta_Lf_Cdf", i)
		}
	}
}
