package av1

import (
	"testing"

	"github.com/SeriousBug/avif-go-pure/internal/av1/tables"
)

// TestQLookup checks the dc_q and ac_q endpoints of section 7.12.2, including
// the Clip3 on the index and the bit depth selection.
func TestQLookup(t *testing.T) {
	cases := []struct {
		b        int
		bitDepth int
		dc, ac   int32
	}{
		{0, 8, 4, 4},
		{255, 8, 1336, 1828},
		{0, 10, 4, 4},
		{255, 10, 5347, 7312},
		{0, 12, 4, 4},
		{255, 12, 21387, 29247},
		{-40, 8, 4, 4},
		{9000, 8, 1336, 1828},
	}
	for _, c := range cases {
		if got := DcQ(c.b, c.bitDepth); got != c.dc {
			t.Errorf("DcQ(%d, %d) = %d, want %d", c.b, c.bitDepth, got, c.dc)
		}
		if got := AcQ(c.b, c.bitDepth); got != c.ac {
			t.Errorf("AcQ(%d, %d) = %d, want %d", c.b, c.bitDepth, got, c.ac)
		}
	}
}

// TestDequantBasic covers the DC versus AC quantizer split and the per plane
// deltas of section 7.12.3 step 1a.
func TestDequantBasic(t *testing.T) {
	coeffs := []int32{
		3, -2, 1, 0,
		0, 5, 0, 0,
		0, 0, 0, 0,
		0, 0, 0, -1,
	}
	p := DequantParams{Qindex: 100, DeltaQDc: 0, DeltaQAc: 0, BitDepth: 8}
	dc := DcQ(100, 8)
	ac := AcQ(100, 8)
	want := make([]int32, len(coeffs))
	for i := range coeffs {
		q := ac
		if i == 0 {
			q = dc
		}
		want[i] = coeffs[i] * q
	}
	if err := Dequant(coeffs, 4, TX_4X4, DCT_DCT, p); err != nil {
		t.Fatal(err)
	}
	for i := range coeffs {
		if coeffs[i] != want[i] {
			t.Fatalf("coefficient %d: got %d, want %d", i, coeffs[i], want[i])
		}
	}
}

// TestDequantDeltas checks that the DC and AC deltas move the lookup index,
// section 7.12.2.
func TestDequantDeltas(t *testing.T) {
	coeffs := []int32{1, 1, 1, 1, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	p := DequantParams{Qindex: 100, DeltaQDc: -7, DeltaQAc: 11, BitDepth: 10}
	if err := Dequant(coeffs, 4, TX_4X4, DCT_DCT, p); err != nil {
		t.Fatal(err)
	}
	if coeffs[0] != DcQ(93, 10) {
		t.Errorf("dc got %d, want %d", coeffs[0], DcQ(93, 10))
	}
	if coeffs[1] != AcQ(111, 10) {
		t.Errorf("ac got %d, want %d", coeffs[1], AcQ(111, 10))
	}
}

// TestDequantDenomAndClamp covers dqDenom, the 24 bit mask and the bit depth
// dependent clamp of section 7.12.3 steps 1e and 1f.
func TestDequantDenomAndClamp(t *testing.T) {
	if got := dqDenom(TX_32X32); got != 2 {
		t.Errorf("dqDenom(TX_32X32) = %d, want 2", got)
	}
	if got := dqDenom(TX_64X32); got != 4 {
		t.Errorf("dqDenom(TX_64X32) = %d, want 4", got)
	}
	if got := dqDenom(TX_8X8); got != 1 {
		t.Errorf("dqDenom(TX_8X8) = %d, want 1", got)
	}

	// ac_q( 255 ) at 8 bits is 1828, so 10000 * 1828 is 18280000, which the
	// mask reduces to 1502784 and the clamp then caps at 32767.
	coeffs := make([]int32, 16)
	coeffs[1] = 10000
	coeffs[2] = -10000
	p := DequantParams{Qindex: 255, BitDepth: 8}
	if err := Dequant(coeffs, 4, TX_4X4, DCT_DCT, p); err != nil {
		t.Fatal(err)
	}
	if coeffs[1] != 32767 {
		t.Errorf("positive overflow: got %d, want 32767", coeffs[1])
	}
	if coeffs[2] != -32768 {
		t.Errorf("negative overflow: got %d, want -32768", coeffs[2])
	}

	// The same product on a TX_32X32 block is halved before clamping.
	big := make([]int32, 32*32)
	big[1] = 20
	p32 := DequantParams{Qindex: 100, BitDepth: 8}
	acq := AcQ(100, 8)
	if err := Dequant(big, 32, TX_32X32, DCT_DCT, p32); err != nil {
		t.Fatal(err)
	}
	if want := 20 * acq / 2; big[1] != want {
		t.Errorf("dqDenom scaling: got %d, want %d", big[1], want)
	}
}

// TestDequantQMatrix checks the quantizer matrix path of section 7.12.3 step
// 1b, including that it is skipped for the identity transform types.
func TestDequantQMatrix(t *testing.T) {
	const qmLevel = 3
	p := PlaneDequantParams(0, 100, 0, 0, 8, qmLevel, true)
	if p.Qm == nil {
		t.Fatal("expected a quantizer matrix")
	}

	coeffs := make([]int32, 64)
	for i := range coeffs {
		coeffs[i] = int32(i%7) - 3
	}
	src := append([]int32(nil), coeffs...)
	if err := Dequant(coeffs, 8, TX_8X8, DCT_DCT, p); err != nil {
		t.Fatal(err)
	}
	dc := int64(DcQ(100, 8))
	ac := int64(AcQ(100, 8))
	base := int(tables.Qm_Offset[TX_8X8])
	for i := 0; i < 8; i++ {
		for j := 0; j < 8; j++ {
			q := ac
			if i == 0 && j == 0 {
				q = dc
			}
			m := int64(tables.Quantizer_Matrix[qmLevel][0][base+i*8+j])
			q2 := (q*m + 16) >> 5
			want := int32(int64(src[i*8+j]) * q2)
			if coeffs[i*8+j] != want {
				t.Fatalf("coefficient (%d,%d): got %d, want %d", i, j, coeffs[i*8+j], want)
			}
		}
	}

	// PlaneTxType of IDTX or above bypasses the matrix.
	plain := append([]int32(nil), src...)
	if err := Dequant(plain, 8, TX_8X8, IDTX, p); err != nil {
		t.Fatal(err)
	}
	for i := range plain {
		q := ac
		if i == 0 {
			q = dc
		}
		if want := int32(int64(src[i]) * q); plain[i] != want {
			t.Fatalf("IDTX coefficient %d: got %d, want %d", i, plain[i], want)
		}
	}

	// Level 15 and a disabled flag both mean no matrix.
	if got := PlaneDequantParams(0, 100, 0, 0, 8, 15, true); got.Qm != nil {
		t.Error("level 15 should not select a matrix")
	}
	if got := PlaneDequantParams(0, 100, 0, 0, 8, 3, false); got.Qm != nil {
		t.Error("using_qmatrix 0 should not select a matrix")
	}
}

// TestDequantRejectsBadInput checks that malformed arguments are reported
// rather than causing a panic.
func TestDequantRejectsBadInput(t *testing.T) {
	buf := make([]int32, 16)
	if err := Dequant(buf, 4, TxSize(TX_SIZES_ALL), DCT_DCT, DequantParams{BitDepth: 8}); err == nil {
		t.Error("bad tx size accepted")
	}
	if err := Dequant(buf, 4, TX_4X4, TxType(TX_TYPES), DequantParams{BitDepth: 8}); err == nil {
		t.Error("bad tx type accepted")
	}
	if err := Dequant(buf, 4, TX_4X4, DCT_DCT, DequantParams{BitDepth: 9}); err == nil {
		t.Error("bad bit depth accepted")
	}
	if err := Dequant(buf, 2, TX_4X4, DCT_DCT, DequantParams{BitDepth: 8}); err == nil {
		t.Error("short stride accepted")
	}
}
