package av1

import (
	"bufio"
	"fmt"
	"math/rand"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// The reference vectors in testdata/inv_txfm_libaom.txt were produced by
// libaom's av1_inv_txfm2d_add_*_c, which is the AV1 reference decoder's
// inverse transform. testdata/inv_txfm_ref.c is the harness that generated
// them; see TestGenerateLibaomGolden for how to regenerate.

// txfmRNG is a xorshift64* generator. The reference harness contains the same
// generator so both sides see identical coefficients from a seed alone.
type txfmRNG uint64

func (r *txfmRNG) next() uint64 {
	x := uint64(*r)
	x ^= x >> 12
	x ^= x << 25
	x ^= x >> 27
	*r = txfmRNG(x)
	return x * 0x2545F4914F6CDD1D
}

type txfmCase struct {
	txSz     TxSize
	txType   TxType
	bitDepth int
	seed     uint64
	rng      int64
}

func (c txfmCase) String() string {
	return fmt.Sprintf("tx=%d type=%d bd=%d seed=%d range=%d", c.txSz, c.txType, c.bitDepth, c.seed, c.rng)
}

// txfmCases enumerates every transform size and type combination that has a
// defined 1D transform for both of its dimensions, at each bit depth.
func txfmCases() []txfmCase {
	var cases []txfmCase
	seed := uint64(0x9E3779B97F4A7C15)
	for txSz := TxSize(0); int(txSz) < TX_SIZES_ALL; txSz++ {
		log2W := Tx_Width_Log2[txSz]
		log2H := Tx_Height_Log2[txSz]
		for txType := TxType(0); int(txType) < TX_TYPES; txType++ {
			if !kindFits(rowTxKind(txType), log2W) || !kindFits(colTxKind(txType), log2H) {
				continue
			}
			for _, bd := range []int{8, 10, 12} {
				for rep := 0; rep < 2; rep++ {
					seed = seed*6364136223846793005 + 1442695040888963407
					cases = append(cases, txfmCase{
						txSz:     txSz,
						txType:   txType,
						bitDepth: bd,
						seed:     seed | 1,
						rng:      int64(1) << (bd + 2),
					})
				}
			}
		}
	}
	return cases
}

func (c txfmCase) coeffs() []int32 {
	tw := Tx_Width[c.txSz]
	if tw > 32 {
		tw = 32
	}
	th := Tx_Height[c.txSz]
	if th > 32 {
		th = 32
	}
	rng := txfmRNG(c.seed)
	out := make([]int32, th*tw)
	for i := range out {
		out[i] = int32((rng.next()>>33)%uint64(2*c.rng+1)) - int32(c.rng)
	}
	return out
}

// apply runs the inverse transform and the frame write-back of section 7.12.3
// step 3 onto a block filled with the mid-grey value, which is what the
// reference harness measures.
func (c txfmCase) apply(t *testing.T) []uint16 {
	t.Helper()
	w := Tx_Width[c.txSz]
	h := Tx_Height[c.txSz]
	tw := w
	if tw > 32 {
		tw = 32
	}
	residual := make([]int32, w*h)
	coeffs := c.coeffs()
	for i := 0; i < len(coeffs)/tw; i++ {
		copy(residual[i*w:i*w+tw], coeffs[i*tw:(i+1)*tw])
	}
	if err := InverseTransform(residual, w, c.txSz, c.txType, c.bitDepth, false); err != nil {
		t.Fatalf("%s: %v", c, err)
	}
	flipUD, flipLR := TxTypeFlips(c.txType)
	base := int32(1) << (c.bitDepth - 1)
	out := make([]uint16, w*h)
	for i := 0; i < h; i++ {
		for j := 0; j < w; j++ {
			xx, yy := j, i
			if flipLR {
				xx = w - j - 1
			}
			if flipUD {
				yy = h - i - 1
			}
			out[yy*w+xx] = uint16(clip3i32(0, (1<<c.bitDepth)-1, base+residual[i*w+j]))
		}
	}
	return out
}

func fnv64(out []uint16) uint64 {
	h := uint64(1469598103934665603)
	for _, v := range out {
		h = (h ^ uint64(v&0xFF)) * 1099511628211
		h = (h ^ uint64(v>>8)) * 1099511628211
	}
	return h
}

// TestInverseTransformAgainstLibaom checks the inverse transform bit-exactly
// against the libaom reference for every size and type combination.
func TestInverseTransformAgainstLibaom(t *testing.T) {
	f, err := os.Open("testdata/inv_txfm_libaom.txt")
	if err != nil {
		t.Fatalf("open golden: %v", err)
	}
	defer f.Close()

	var golden []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		golden = append(golden, line)
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}

	cases := txfmCases()
	if len(golden) != len(cases) {
		t.Fatalf("golden has %d entries, want %d; regenerate it", len(golden), len(cases))
	}
	bad := 0
	for i, c := range cases {
		want := golden[i]
		got := fmt.Sprintf("%d %d %d %d %d %016x", Tx_Width[c.txSz], Tx_Height[c.txSz], c.txType, c.bitDepth, c.seed, fnv64(c.apply(t)))
		if got != want {
			bad++
			if bad <= 10 {
				t.Errorf("%s:\n got %s\nwant %s", c, got, want)
			}
		}
	}
	if bad > 10 {
		t.Errorf("%d mismatches total", bad)
	}
}

// TestGenerateLibaomGolden rewrites testdata/inv_txfm_libaom.txt from libaom.
// It needs libaom's static library and is skipped unless AVIF_GEN_TXFM_GOLDEN
// names the compiled testdata/inv_txfm_ref.c harness.
func TestGenerateLibaomGolden(t *testing.T) {
	harness := os.Getenv("AVIF_GEN_TXFM_GOLDEN")
	if harness == "" {
		t.Skip("set AVIF_GEN_TXFM_GOLDEN to the compiled reference harness")
	}
	cases := txfmCases()
	var in strings.Builder
	for _, c := range cases {
		fmt.Fprintf(&in, "%d %d %d %d %d %d\n", Tx_Width[c.txSz], Tx_Height[c.txSz], c.txType, c.bitDepth, c.seed, c.rng)
	}
	cmd := exec.Command(harness)
	cmd.Stdin = strings.NewReader(in.String())
	outBytes, err := cmd.Output()
	if err != nil {
		t.Fatalf("run harness: %v", err)
	}
	lines := strings.Fields(string(outBytes))
	if len(lines) != len(cases) {
		t.Fatalf("harness returned %d hashes, want %d", len(lines), len(cases))
	}
	var out strings.Builder
	out.WriteString("# width height txType bitDepth seed fnv1a64(pixels)\n")
	out.WriteString("# Generated by testdata/inv_txfm_ref.c against libaom av1_inv_txfm2d_add_*_c.\n")
	for i, c := range cases {
		fmt.Fprintf(&out, "%d %d %d %d %d %s\n", Tx_Width[c.txSz], Tx_Height[c.txSz], c.txType, c.bitDepth, c.seed, lines[i])
	}
	if err := os.WriteFile("testdata/inv_txfm_libaom.txt", []byte(out.String()), 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestInverseDCTDCFlatBlock checks the identity that a DC-only coefficient
// spreads to a flat block, for every transform size.
func TestInverseDCTDCFlatBlock(t *testing.T) {
	for txSz := TxSize(0); int(txSz) < TX_SIZES_ALL; txSz++ {
		w := Tx_Width[txSz]
		h := Tx_Height[txSz]
		residual := make([]int32, w*h)
		residual[0] = 1024
		if err := InverseTransform(residual, w, txSz, DCT_DCT, 8, false); err != nil {
			t.Fatal(err)
		}
		first := residual[0]
		if first == 0 {
			t.Errorf("txSz %d: DC only produced a zero block", txSz)
		}
		for i, v := range residual {
			if v != first {
				t.Fatalf("txSz %d: sample %d is %d, want the flat value %d", txSz, i, v, first)
			}
		}
	}
}

// TestInverseWHTLossless checks that the inverse WHT of section 7.13.2.10 is
// exactly reversible, by running the forward WHT from the AV1 encoder
// definition and feeding the result back through.
func TestInverseWHTLossless(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for trial := 0; trial < 2000; trial++ {
		var src [16]int32
		for i := range src {
			src[i] = int32(rng.Intn(511) - 255)
		}
		coeffs := forwardWHT(src)
		residual := make([]int32, 16)
		copy(residual, coeffs[:])
		if err := InverseTransform(residual, 4, TX_4X4, DCT_DCT, 8, true); err != nil {
			t.Fatal(err)
		}
		for i := range src {
			if residual[i] != src[i] {
				t.Fatalf("trial %d: sample %d round-tripped to %d, want %d", trial, i, residual[i], src[i])
			}
		}
	}
}

// forwardWHT is the 4x4 Walsh-Hadamard forward transform that pairs with
// section 7.13.2.10. Columns are transformed first because the inverse ends
// with its column pass, and the final scaling by 4 matches the shift of 2 that
// the inverse row pass applies.
func forwardWHT(in [16]int32) [16]int32 {
	var tmp, out [16]int32
	for i := 0; i < 4; i++ {
		a1 := in[0*4+i]
		b1 := in[1*4+i]
		c1 := in[2*4+i]
		d1 := in[3*4+i]
		a1 += b1
		d1 -= c1
		e1 := (a1 - d1) >> 1
		b1 = e1 - b1
		c1 = e1 - c1
		a1 -= c1
		d1 += b1
		tmp[0*4+i] = a1
		tmp[1*4+i] = c1
		tmp[2*4+i] = d1
		tmp[3*4+i] = b1
	}
	for i := 0; i < 4; i++ {
		a1 := tmp[i*4+0]
		b1 := tmp[i*4+1]
		c1 := tmp[i*4+2]
		d1 := tmp[i*4+3]
		a1 += b1
		d1 -= c1
		e1 := (a1 - d1) >> 1
		b1 = e1 - b1
		c1 = e1 - c1
		a1 -= c1
		d1 += b1
		out[i*4+0] = a1 * 4
		out[i*4+1] = c1 * 4
		out[i*4+2] = d1 * 4
		out[i*4+3] = b1 * 4
	}
	return out
}

// TestInverseIdentityScaling checks the documented IDTX gains of sections
// 7.13.2.11 through 7.13.2.14 in isolation.
func TestInverseIdentityScaling(t *testing.T) {
	cases := []struct {
		n    int
		in   int32
		want int32
	}{
		{2, 4096, 5793},
		{3, 1234, 2468},
		{4, 1234, 3491},
		{5, 1234, 4936},
	}
	for _, c := range cases {
		var s txState
		s.T[0] = c.in
		s.invIdentity(c.n)
		if s.T[0] != c.want {
			t.Errorf("invIdentity n=%d: got %d, want %d", c.n, s.T[0], c.want)
		}
	}
}

// TestInverseTransformLinearity checks that the inverse transform is additive
// up to the rounding of its intermediate stages. The transform is a chain of
// linear stages with a Round2 at each butterfly, so the deviation stays small.
func TestInverseTransformLinearity(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	for _, c := range txfmCases() {
		if c.bitDepth != 8 {
			continue
		}
		w := Tx_Width[c.txSz]
		h := Tx_Height[c.txSz]
		tw := w
		if tw > 32 {
			tw = 32
		}
		th := h
		if th > 32 {
			th = 32
		}
		run := func(src []int32) []int32 {
			buf := make([]int32, w*h)
			for i := 0; i < th; i++ {
				copy(buf[i*w:i*w+tw], src[i*tw:(i+1)*tw])
			}
			if err := InverseTransform(buf, w, c.txSz, c.txType, 8, false); err != nil {
				t.Fatal(err)
			}
			return buf
		}
		a := make([]int32, th*tw)
		b := make([]int32, th*tw)
		sum := make([]int32, th*tw)
		for i := range a {
			a[i] = int32(rng.Intn(129) - 64)
			b[i] = int32(rng.Intn(129) - 64)
			sum[i] = a[i] + b[i]
		}
		ra, rb, rs := run(a), run(b), run(sum)
		for i := range rs {
			d := ra[i] + rb[i] - rs[i]
			if d < 0 {
				d = -d
			}
			if d > 4 {
				t.Fatalf("%s: sample %d deviates by %d", c, i, d)
			}
		}
	}
}

// TestInverseTransformRejectsBadInput checks that out of range sizes and
// types are reported rather than causing a panic.
func TestInverseTransformRejectsBadInput(t *testing.T) {
	buf := make([]int32, 16)
	if err := InverseTransform(buf, 4, TxSize(TX_SIZES_ALL), DCT_DCT, 8, false); err == nil {
		t.Error("bad tx size accepted")
	}
	if err := InverseTransform(buf, 4, TX_4X4, TxType(TX_TYPES), 8, false); err == nil {
		t.Error("bad tx type accepted")
	}
	if err := InverseTransform(buf, 2, TX_4X4, DCT_DCT, 8, false); err == nil {
		t.Error("short stride accepted")
	}
	if err := InverseTransform(buf, 4, TX_32X32, ADST_ADST, 8, false); err == nil {
		t.Error("ADST at 32 points accepted")
	}
	if err := InverseTransform(buf, 4, TX_8X8, DCT_DCT, 8, true); err == nil {
		t.Error("lossless at a non 4x4 size accepted")
	}
}

// TestRound2Negative pins the floor behaviour of Round2 for negative inputs,
// section 4.7.
func TestRound2Negative(t *testing.T) {
	cases := []struct{ x, n, want int32 }{
		{0, 1, 0},
		{1, 1, 1},
		{-1, 1, 0},
		{-2, 1, -1},
		{-3, 1, -1},
		{-4, 1, -2},
		{-5, 2, -1},
		{-6, 2, -1},
		{-7, 2, -2},
		{7, 3, 1},
		{-7, 3, -1},
		{-9, 0, -9},
	}
	for _, c := range cases {
		if got := round2(c.x, int(c.n)); got != c.want {
			t.Errorf("round2(%d, %d) = %d, want %d", c.x, c.n, got, c.want)
		}
	}
	if got := round2Signed(-7, 3); got != -1 {
		t.Errorf("round2Signed(-7, 3) = %d, want -1", got)
	}
}

// TestInverseTransformHandVectors pins outputs that were derived by stepping
// through the specification pseudocode by hand, so a structural error shows up
// even if every reference cross-check were unavailable.
func TestInverseTransformHandVectors(t *testing.T) {
	tests := []struct {
		name     string
		txSz     TxSize
		txType   TxType
		lossless bool
		in       []int32
		want     []int32
	}{
		{
			// Section 7.13.3 with a DC only 4x4 DCT_DCT block. The row pass
			// turns 1024 into 724 in every column, the column pass turns 724
			// into 512, and colShift of 4 rounds that to 32.
			name:   "dct4x4 dc",
			txSz:   TX_4X4,
			txType: DCT_DCT,
			in: []int32{
				1024, 0, 0, 0,
				0, 0, 0, 0,
				0, 0, 0, 0,
				0, 0, 0, 0,
			},
			want: []int32{
				32, 32, 32, 32,
				32, 32, 32, 32,
				32, 32, 32, 32,
				32, 32, 32, 32,
			},
		},
		{
			// The first horizontal AC coefficient of a 4x4 DCT_DCT block. The
			// row pass yields 3784, 1567, -1567, -3784 and each column then
			// spreads its value flat.
			name:   "dct4x4 first ac",
			txSz:   TX_4X4,
			txType: DCT_DCT,
			in: []int32{
				0, 4096, 0, 0,
				0, 0, 0, 0,
				0, 0, 0, 0,
				0, 0, 0, 0,
			},
			want: []int32{
				167, 69, -69, -167,
				167, 69, -69, -167,
				167, 69, -69, -167,
				167, 69, -69, -167,
			},
		},
		{
			// Section 7.13.2.10 with shift 2 on rows and 0 on columns. A DC of
			// 16 becomes 2 across the first row and then 1 everywhere.
			name:     "wht dc",
			txSz:     TX_4X4,
			txType:   DCT_DCT,
			lossless: true,
			in: []int32{
				16, 0, 0, 0,
				0, 0, 0, 0,
				0, 0, 0, 0,
				0, 0, 0, 0,
			},
			want: []int32{
				1, 1, 1, 1,
				1, 1, 1, 1,
				1, 1, 1, 1,
				1, 1, 1, 1,
			},
		},
		{
			name:     "wht two coefficients",
			txSz:     TX_4X4,
			txType:   DCT_DCT,
			lossless: true,
			in: []int32{
				8, 4, 0, 0,
				0, 0, 0, 0,
				0, 0, 0, 0,
				0, 0, 0, 0,
			},
			want: []int32{
				1, 1, 0, 0,
				1, 0, 0, 0,
				1, 0, 0, 0,
				1, 0, 0, 0,
			},
		},
	}
	for _, tc := range tests {
		buf := make([]int32, len(tc.in))
		copy(buf, tc.in)
		if err := InverseTransform(buf, 4, tc.txSz, tc.txType, 8, tc.lossless); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		for i := range buf {
			if buf[i] != tc.want[i] {
				t.Errorf("%s: got %v, want %v", tc.name, buf, tc.want)
				break
			}
		}
	}
}
