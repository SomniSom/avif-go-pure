package entropy

import (
	"math/rand"
	"reflect"
	"testing"
)

func newTestReader(t *testing.T, data []byte) *Reader {
	t.Helper()
	r, err := NewReader(data, false)
	if err != nil {
		t.Fatalf("NewReader: %v", err)
	}
	return r
}

// The initial state is derived by hand from section 8.2.2.
func TestInitSymbol(t *testing.T) {
	tests := []struct {
		name      string
		data      []byte
		wantValue uint32
		wantMax   int32
	}{
		{"zeros", make([]byte, 4), 32767, 17},
		{"ones", []byte{0xFF, 0xFF, 0xFF, 0xFF}, 0, 17},
		// buf is the top 15 bits, 0x4000 >> 1 == 0x2000.
		{"topbit", []byte{0x80, 0x00, 0x00, 0x00}, 32767 ^ 0x4000, 17},
		// sz*8 < 15, so numBits is 8 and paddedBuf is buf << 7.
		{"short", []byte{0xFF}, 32767 ^ (0xFF << 7), -7},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			r := newTestReader(t, tc.data)
			if r.value != tc.wantValue || r.rng != 1<<15 || r.maxBits != tc.wantMax {
				t.Fatalf("value=%d rng=%d maxBits=%d, want value=%d rng=32768 maxBits=%d",
					r.value, r.rng, r.maxBits, tc.wantValue, tc.wantMax)
			}
		})
	}
}

// Worked example from section 8.2.6 over the length-3 read_bool CDF:
// prev=32768, f=16384, cur=((32768>>8)*(16384>>6))>>1 + 4*1 = 16388.
// SymbolValue 32767 >= 16388, so the symbol is 0, leaving
// SymbolRange = 32768-16388 = 16380 and SymbolValue = 32767-16388 = 16379.
// Renormalizing shifts by 15-FloorLog2(16380) = 2.
func TestBoolStateZeros(t *testing.T) {
	r := newTestReader(t, make([]byte, 4))
	if got := r.Bool(); got != 0 {
		t.Fatalf("Bool = %d, want 0", got)
	}
	if r.rng != 16380<<2 || r.value != 65519 || r.maxBits != 15 {
		t.Fatalf("rng=%d value=%d maxBits=%d, want rng=65520 value=65519 maxBits=15",
			r.rng, r.value, r.maxBits)
	}
}

// With SymbolValue 0 the search always falls through to the last symbol, and
// the renormalization feeds the all-ones data straight back in, so every bit
// decodes as 1.
func TestLiteralAllOnes(t *testing.T) {
	r := newTestReader(t, []byte{0xFF, 0xFF, 0xFF, 0xFF})
	if got := r.Literal(8); got != 255 {
		t.Fatalf("Literal(8) = %d, want 255", got)
	}
	if got := r.Literal(4); got != 15 {
		t.Fatalf("Literal(4) = %d, want 15", got)
	}
}

func TestLiteralAllZeros(t *testing.T) {
	r := newTestReader(t, make([]byte, 8))
	if got := r.Literal(8); got != 0 {
		t.Fatalf("Literal(8) = %d, want 0", got)
	}
}

// Hand-evaluated from the update formula of section 8.2.6.
func TestAdaptExact(t *testing.T) {
	// N=2: rate = 3 + 0 + 0 + Min(FloorLog2(2),2) = 4.
	cdf := []uint16{1 << 14, 1 << 15, 0}
	adapt(cdf, 0)
	if want := []uint16{17408, 32768, 1}; !reflect.DeepEqual(cdf, want) {
		t.Fatalf("after symbol 0: %v, want %v", cdf, want)
	}
	adapt(cdf, 1)
	if want := []uint16{16320, 32768, 2}; !reflect.DeepEqual(cdf, want) {
		t.Fatalf("after symbol 1: %v, want %v", cdf, want)
	}

	// N=4: rate = 3 + 0 + 0 + Min(FloorLog2(4),2) = 5.
	cdf4 := []uint16{8192, 16384, 24576, 32768, 0}
	adapt(cdf4, 2)
	if want := []uint16{7936, 15872, 24832, 32768, 1}; !reflect.DeepEqual(cdf4, want) {
		t.Fatalf("after symbol 2: %v, want %v", cdf4, want)
	}
}

// The count element saturates at 32 and raises the rate on the way, per the
// note in section 8.2.6.
func TestAdaptRateFromCount(t *testing.T) {
	cdf := []uint16{1 << 14, 1 << 15, 0}
	for i := 0; i < 100; i++ {
		adapt(cdf, 0)
	}
	if cdf[2] != 32 {
		t.Fatalf("count = %d, want 32", cdf[2])
	}
}

func TestDisableCdfUpdate(t *testing.T) {
	r, err := NewReader([]byte{0x12, 0x34, 0x56, 0x78}, true)
	if err != nil {
		t.Fatal(err)
	}
	cdf := []uint16{1 << 14, 1 << 15, 0}
	before := append([]uint16(nil), cdf...)
	r.Symbol(cdf)
	if !reflect.DeepEqual(cdf, before) {
		t.Fatalf("cdf changed to %v with DisableCdfUpdate set", cdf)
	}
}

func TestBadCdf(t *testing.T) {
	r := newTestReader(t, make([]byte, 4))
	if got := r.Symbol([]uint16{100, 200, 0}); got != 0 {
		t.Fatalf("Symbol = %d, want 0", got)
	}
	if r.Err() != ErrBadCdf {
		t.Fatalf("Err = %v, want %v", r.Err(), ErrBadCdf)
	}
}

// Section 8.2.2 says the decoder invents zero padding bits past the end of the
// data; section 8.2.4 caps that at 14 bits.
func TestTruncatedData(t *testing.T) {
	r := newTestReader(t, []byte{0xFF})
	for i := 0; i < 64; i++ {
		r.Bool()
	}
	if r.Err() != ErrTruncated {
		t.Fatalf("Err = %v, want %v", r.Err(), ErrTruncated)
	}
}

func TestEmptyData(t *testing.T) {
	r := newTestReader(t, nil)
	r.Literal(8)
	if r.Err() == nil {
		t.Fatal("expected an error decoding from empty data")
	}
	if err := r.Exit(); err == nil {
		t.Fatal("expected Exit to fail on empty data")
	}
}

func randCdf(rng *rand.Rand, n int) []uint16 {
	// Pick n-1 strictly increasing split points so every symbol keeps a
	// non-zero probability, then terminate with 1<<15 and a zero count.
	picks := make(map[int]bool)
	for len(picks) < n-1 {
		picks[1+rng.Intn(cdfTop-1)] = true
	}
	vals := make([]int, 0, n-1)
	for v := range picks {
		vals = append(vals, v)
	}
	for i := 1; i < len(vals); i++ {
		for j := i; j > 0 && vals[j] < vals[j-1]; j-- {
			vals[j], vals[j-1] = vals[j-1], vals[j]
		}
	}
	cdf := make([]uint16, 0, n+1)
	for _, v := range vals {
		cdf = append(cdf, uint16(v))
	}
	return append(cdf, cdfTop, 0)
}

func TestRoundTripProperty(t *testing.T) {
	rng := rand.New(rand.NewSource(1))
	for iter := 0; iter < 10000; iter++ {
		nCdfs := 1 + rng.Intn(4)
		cdfs := make([][]uint16, nCdfs)
		for i := range cdfs {
			cdfs[i] = randCdf(rng, 2+rng.Intn(15))
		}

		count := 1 + rng.Intn(200)
		which := make([]int, count)
		syms := make([]int, count)
		enc := NewWriter(false)
		encCdfs := make([][]uint16, nCdfs)
		for i := range cdfs {
			encCdfs[i] = append([]uint16(nil), cdfs[i]...)
		}
		for i := 0; i < count; i++ {
			w := rng.Intn(nCdfs)
			s := rng.Intn(len(encCdfs[w]) - 1)
			which[i], syms[i] = w, s
			enc.Symbol(encCdfs[w], s)
		}
		data := enc.Finish()

		dec := newTestReader(t, data)
		decCdfs := make([][]uint16, nCdfs)
		for i := range cdfs {
			decCdfs[i] = append([]uint16(nil), cdfs[i]...)
		}
		for i := 0; i < count; i++ {
			got := dec.Symbol(decCdfs[which[i]])
			if got != syms[i] {
				t.Fatalf("iter %d symbol %d: got %d, want %d (%d bytes)",
					iter, i, got, syms[i], len(data))
			}
		}
		if dec.Err() != nil {
			t.Fatalf("iter %d: decode error %v", iter, dec.Err())
		}
		for i := range cdfs {
			if !reflect.DeepEqual(encCdfs[i], decCdfs[i]) {
				t.Fatalf("iter %d: cdf %d diverged", iter, i)
			}
		}
	}
}

func TestRoundTripNoUpdate(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for iter := 0; iter < 500; iter++ {
		cdf := randCdf(rng, 2+rng.Intn(15))
		count := 1 + rng.Intn(100)
		syms := make([]int, count)
		enc := NewWriter(true)
		for i := range syms {
			syms[i] = rng.Intn(len(cdf) - 1)
			enc.Symbol(cdf, syms[i])
		}
		data := enc.Finish()

		dec, err := NewReader(data, true)
		if err != nil {
			t.Fatal(err)
		}
		for i, want := range syms {
			if got := dec.Symbol(cdf); got != want {
				t.Fatalf("iter %d symbol %d: got %d, want %d", iter, i, got, want)
			}
		}
	}
}

func TestRoundTripLiterals(t *testing.T) {
	rng := rand.New(rand.NewSource(3))
	type op struct {
		kind    int
		val, n  uint32
		nsRange uint32
	}
	for iter := 0; iter < 2000; iter++ {
		ops := make([]op, 1+rng.Intn(50))
		enc := NewWriter(false)
		for i := range ops {
			switch rng.Intn(4) {
			case 0:
				n := uint32(1 + rng.Intn(24))
				v := uint32(rng.Int63()) & ((1 << n) - 1)
				ops[i] = op{kind: 0, val: v, n: n}
				enc.Literal(v, int(n))
			case 1:
				ops[i] = op{kind: 1, val: uint32(rng.Intn(2))}
				enc.Bool(int(ops[i].val))
			case 2:
				n := uint32(2 + rng.Intn(60))
				v := uint32(rng.Intn(int(n)))
				ops[i] = op{kind: 2, val: v, nsRange: n}
				enc.NS(v, n)
			case 3:
				// Golomb lengths are capped at 20 by conformance, so x
				// stays below 1<<20.
				v := uint32(1 + rng.Intn(1<<19))
				ops[i] = op{kind: 3, val: v}
				enc.Golomb(v)
			}
		}
		data := enc.Finish()
		dec := newTestReader(t, data)
		for i, o := range ops {
			var got uint32
			switch o.kind {
			case 0:
				got = dec.Literal(int(o.n))
			case 1:
				got = uint32(dec.Bool())
			case 2:
				got = dec.NS(o.nsRange)
			case 3:
				got = dec.Golomb()
			}
			if got != o.val {
				t.Fatalf("iter %d op %d kind %d: got %d, want %d", iter, i, o.kind, got, o.val)
			}
		}
		if dec.Err() != nil {
			t.Fatalf("iter %d: %v", iter, dec.Err())
		}
	}
}

// The encoder's flush leaves exactly the terminating one bit and zero padding
// that exit_symbol (8.2.4) requires.
func TestExitAfterRoundTrip(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	for iter := 0; iter < 2000; iter++ {
		cdf := randCdf(rng, 2+rng.Intn(15))
		count := 1 + rng.Intn(80)
		syms := make([]int, count)
		enc := NewWriter(false)
		encCdf := append([]uint16(nil), cdf...)
		for i := range syms {
			syms[i] = rng.Intn(len(cdf) - 1)
			enc.Symbol(encCdf, syms[i])
		}
		data := enc.Finish()

		dec := newTestReader(t, data)
		decCdf := append([]uint16(nil), cdf...)
		for i, want := range syms {
			if got := dec.Symbol(decCdf); got != want {
				t.Fatalf("iter %d symbol %d: got %d, want %d", iter, i, got, want)
			}
		}
		if err := dec.Exit(); err != nil {
			t.Fatalf("iter %d: Exit: %v (%d bytes)", iter, err, len(data))
		}
	}
}

func TestExitRejectsBadPadding(t *testing.T) {
	enc := NewWriter(false)
	cdf := []uint16{1 << 14, 1 << 15, 0}
	for i := 0; i < 20; i++ {
		enc.Symbol(cdf, i&1)
	}
	data := enc.Finish()
	data = append(data, 0x01)

	dec := newTestReader(t, data)
	cdf2 := []uint16{1 << 14, 1 << 15, 0}
	for i := 0; i < 20; i++ {
		dec.Symbol(cdf2)
	}
	if err := dec.Exit(); err != ErrTrailingBits {
		t.Fatalf("Exit = %v, want %v", err, ErrTrailingBits)
	}
}

func TestNSSmallRanges(t *testing.T) {
	// Section 4.10.7 tabulates the n=5 encoding; NS(5) uses the same
	// structure over arithmetic-coded bits.
	for v := uint32(0); v < 5; v++ {
		enc := NewWriter(false)
		enc.NS(v, 5)
		dec := newTestReader(t, enc.Finish())
		if got := dec.NS(5); got != v {
			t.Fatalf("NS(5) round trip of %d gave %d", v, got)
		}
	}
	dec := newTestReader(t, []byte{0xFF, 0xFF})
	if got := dec.NS(1); got != 0 {
		t.Fatalf("NS(1) = %d, want 0", got)
	}
}

// Malformed input must never panic or read out of bounds.
func FuzzReader(f *testing.F) {
	f.Add([]byte{}, uint8(0))
	f.Add([]byte{0x00}, uint8(3))
	f.Add([]byte{0xFF, 0xFF, 0xFF, 0xFF}, uint8(5))
	f.Add([]byte{0x12, 0x34, 0x56, 0x78, 0x9A}, uint8(9))

	f.Fuzz(func(t *testing.T, data []byte, script uint8) {
		for _, disable := range []bool{false, true} {
			r, err := NewReader(data, disable)
			if err != nil {
				continue
			}
			cdf := []uint16{1 << 14, 1 << 15, 0}
			cdf4 := []uint16{8192, 16384, 24576, 32768, 0}
			for i := 0; i < 64; i++ {
				switch (int(script) + i) % 6 {
				case 0:
					r.Symbol(cdf)
				case 1:
					r.Symbol(cdf4)
				case 2:
					r.Bool()
				case 3:
					r.Literal(int(script)%17 + 1)
				case 4:
					r.NS(uint32(script)%63 + 1)
				case 5:
					r.Golomb()
				}
			}
			_ = r.Exit()
			_ = r.Err()
		}
	})
}

func BenchmarkSymbol(b *testing.B) {
	rng := rand.New(rand.NewSource(5))
	data := make([]byte, 1<<16)
	rng.Read(data)
	cdf := []uint16{4096, 8192, 16384, 24576, 32768, 0}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r, _ := NewReader(data, false)
		for j := 0; j < 1000; j++ {
			r.Symbol(cdf)
		}
	}
}
