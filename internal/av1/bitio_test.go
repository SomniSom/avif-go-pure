package av1

import (
	"errors"
	"testing"
)

// bitPattern builds a byte slice from a string of '0' and '1', padding the last byte
// with zeros so the tests can write bit patterns the way the spec prints them.
func bitPattern(s string) []byte {
	var out []byte
	var cur byte
	n := 0
	for _, c := range s {
		if c != '0' && c != '1' {
			continue
		}
		cur = cur << 1
		if c == '1' {
			cur |= 1
		}
		n++
		if n%8 == 0 {
			out = append(out, cur)
			cur = 0
		}
	}
	if n%8 != 0 {
		out = append(out, cur<<uint(8-n%8))
	}
	return out
}

func TestF(t *testing.T) {
	tests := []struct {
		in   string
		n    []int
		want []uint32
	}{
		{"1", []int{1}, []uint32{1}},
		{"10110011", []int{8}, []uint32{0xb3}},
		{"101100111100", []int{3, 6, 3}, []uint32{5, 0b100111, 0b100}},
		{"1111111111111111111111111111111", []int{31}, []uint32{1<<31 - 1}},
	}
	for _, tt := range tests {
		r := newBitReader(bitPattern(tt.in))
		for i, n := range tt.n {
			if got := r.f(n); got != tt.want[i] {
				t.Errorf("f(%q) read %d: f(%d) = %d, want %d", tt.in, i, n, got, tt.want[i])
			}
		}
		if r.err != nil {
			t.Errorf("f(%q): %v", tt.in, r.err)
		}
	}
}

func TestFZeroBits(t *testing.T) {
	// f(OrderHintBits) is read with OrderHintBits equal to zero whenever
	// enable_order_hint is not set, and must consume nothing.
	r := newBitReader([]byte{0xff})
	if got := r.f(0); got != 0 {
		t.Errorf("f(0) = %d, want 0", got)
	}
	if r.position() != 0 {
		t.Errorf("f(0) advanced to bit %d", r.position())
	}
	if r.err != nil {
		t.Errorf("f(0): %v", r.err)
	}
}

func TestFTruncated(t *testing.T) {
	r := newBitReader([]byte{0xff})
	if got := r.f(9); got != 0 {
		t.Errorf("f(9) over one byte = %d, want 0", got)
	}
	if !errors.Is(r.err, ErrNotEnoughData) {
		t.Errorf("f(9) over one byte: err = %v, want ErrNotEnoughData", r.err)
	}
	// The error is sticky: a later read that would fit still fails.
	r2 := newBitReader([]byte{0xff})
	r2.f(9)
	if got := r2.f(1); got != 0 {
		t.Errorf("f(1) after a failed read = %d, want 0", got)
	}
}

func TestUvlc(t *testing.T) {
	tests := []struct {
		in   string
		want uint32
	}{
		{"1", 0},
		{"010", 1},
		{"011", 2},
		{"00100", 3},
		{"00111", 6},
		// Sixteen leading zeros then the value 0, the largest encoding an
		// encoder would use for a 16 bit range.
		{"00000000000000001" + "0000000000000000", 1<<16 - 1},
	}
	for _, tt := range tests {
		r := newBitReader(bitPattern(tt.in))
		if got := r.uvlc(); got != tt.want {
			t.Errorf("uvlc(%q) = %d, want %d", tt.in, got, tt.want)
		}
		if r.err != nil {
			t.Errorf("uvlc(%q): %v", tt.in, r.err)
		}
	}
}

func TestUvlcSaturates(t *testing.T) {
	// Section 4.10.3 returns (1 << 32) - 1 without reading a value once there
	// are 32 or more leading zeros.
	data := append([]byte{0, 0, 0, 0}, 0x80)
	r := newBitReader(data)
	if got := r.uvlc(); got != 1<<32-1 {
		t.Errorf("uvlc with 32 leading zeros = %d, want %d", got, uint32(1<<32-1))
	}
	if r.err != nil {
		t.Errorf("uvlc with 32 leading zeros: %v", r.err)
	}
}

func TestUvlcTruncated(t *testing.T) {
	// All zeros never terminates the leading zero loop, so it must run out of
	// data rather than spin.
	r := newBitReader([]byte{0, 0})
	r.uvlc()
	if !errors.Is(r.err, ErrNotEnoughData) {
		t.Errorf("uvlc over all zeros: err = %v, want ErrNotEnoughData", r.err)
	}
}

func TestLe(t *testing.T) {
	r := newBitReader([]byte{0x34, 0x12})
	if got := r.le(2); got != 0x1234 {
		t.Errorf("le(2) = %#x, want 0x1234", got)
	}
	// A short read leaves whatever bytes were available in the accumulator,
	// so the sticky error is the only thing worth checking.
	r = newBitReader([]byte{0x01})
	r.le(4)
	if !errors.Is(r.err, ErrNotEnoughData) {
		t.Errorf("le(4) over one byte: err = %v, want ErrNotEnoughData", r.err)
	}
}

func TestLeb128(t *testing.T) {
	tests := []struct {
		in    []byte
		want  uint64
		bytes int
	}{
		{[]byte{0x00}, 0, 1},
		{[]byte{0x7f}, 127, 1},
		{[]byte{0x80, 0x01}, 128, 2},
		{[]byte{0xe5, 0x8e, 0x26}, 624485, 3},
		// Overlong encodings are explicitly allowed: an encoder may pad a
		// value it fills in later.
		{[]byte{0x80, 0x80, 0x80, 0x00}, 0, 4},
		{[]byte{0xff, 0xff, 0xff, 0xff, 0x0f}, 1<<32 - 1, 5},
	}
	for _, tt := range tests {
		r := newBitReader(tt.in)
		got := r.leb128()
		if r.err != nil {
			t.Errorf("leb128(% x): %v", tt.in, r.err)
			continue
		}
		if got != tt.want || r.leb128Bytes != tt.bytes {
			t.Errorf("leb128(% x) = %d in %d bytes, want %d in %d",
				tt.in, got, r.leb128Bytes, tt.want, tt.bytes)
		}
	}
}

func TestLeb128Invalid(t *testing.T) {
	tests := []struct {
		name string
		in   []byte
		want error
	}{
		{"never terminates", []byte{0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80, 0x80}, ErrBitstream},
		{"exceeds 32 bits", []byte{0x80, 0x80, 0x80, 0x80, 0x10}, ErrBitstream},
		{"truncated", []byte{0x80}, ErrNotEnoughData},
	}
	for _, tt := range tests {
		r := newBitReader(tt.in)
		if got := r.leb128(); got != 0 {
			t.Errorf("%s: leb128 = %d, want 0", tt.name, got)
		}
		if !errors.Is(r.err, tt.want) {
			t.Errorf("%s: err = %v, want %v", tt.name, r.err, tt.want)
		}
	}
}

func TestSu(t *testing.T) {
	tests := []struct {
		in   string
		n    int
		want int32
	}{
		{"0000", 4, 0},
		{"0111", 4, 7},
		{"1000", 4, -8},
		{"1111", 4, -1},
		{"0111111", 7, 63},
		{"1000000", 7, -64},
	}
	for _, tt := range tests {
		r := newBitReader(bitPattern(tt.in))
		if got := r.su(tt.n); got != tt.want {
			t.Errorf("su(%d) over %q = %d, want %d", tt.n, tt.in, got, tt.want)
		}
	}
}

func TestNs(t *testing.T) {
	// The worked example of section 4.10.7 for n equal to 5.
	tests := []struct {
		in   string
		want uint32
	}{
		{"00", 0},
		{"01", 1},
		{"10", 2},
		{"110", 3},
		{"111", 4},
	}
	for _, tt := range tests {
		r := newBitReader(bitPattern(tt.in))
		if got := r.ns(5); got != tt.want {
			t.Errorf("ns(5) over %q = %d, want %d", tt.in, got, tt.want)
		}
	}

	// n equal to 1 has a single value and reads no bits at all, which tile_info
	// relies on for a frame one superblock wide.
	r := newBitReader([]byte{0xff})
	if got := r.ns(1); got != 0 || r.position() != 0 {
		t.Errorf("ns(1) = %d at bit %d, want 0 at bit 0", got, r.position())
	}

	// A power of two range degenerates to a fixed width read.
	for v := uint32(0); v < 4; v++ {
		r := newBitReader([]byte{byte(v << 6)})
		if got := r.ns(4); got != v {
			t.Errorf("ns(4) of %d = %d", v, got)
		}
	}

	r = newBitReader([]byte{0xff})
	if got := r.ns(0); got != 0 || !errors.Is(r.err, ErrBitstream) {
		t.Errorf("ns(0) = %d, err %v, want 0 and ErrBitstream", got, r.err)
	}
}

func TestByteAlignment(t *testing.T) {
	r := newBitReader([]byte{0x80, 0x00})
	r.f(1)
	r.byteAlignment()
	if r.position() != 8 {
		t.Errorf("byte_alignment left position at %d, want 8", r.position())
	}
	r.byteAlignment()
	if r.position() != 8 {
		t.Errorf("byte_alignment moved an aligned position to %d", r.position())
	}
}

func TestTrailingBits(t *testing.T) {
	// One byte of payload followed by the trailing one bit and seven zeros.
	r := newBitReader([]byte{0xa5, 0x80})
	r.f(8)
	if err := r.trailingBits(8); err != nil {
		t.Errorf("trailing_bits over valid padding: %v", err)
	}

	r = newBitReader([]byte{0xa5, 0x40})
	r.f(8)
	if err := r.trailingBits(8); !errors.Is(err, ErrBitstream) {
		t.Errorf("trailing_bits with a misplaced one bit: %v, want ErrBitstream", err)
	}
}

func TestFloorLog2(t *testing.T) {
	for _, tt := range []struct {
		in   uint32
		want int
	}{{1, 0}, {2, 1}, {3, 1}, {4, 2}, {255, 7}, {256, 8}, {1<<31 - 1, 30}} {
		if got := floorLog2(tt.in); got != tt.want {
			t.Errorf("floorLog2(%d) = %d, want %d", tt.in, got, tt.want)
		}
	}
}

func TestTileLog2(t *testing.T) {
	for _, tt := range []struct {
		blkSize, target, want int
	}{{1, 1, 0}, {1, 2, 1}, {1, 3, 2}, {4, 16, 2}, {64, 1, 0}} {
		if got := tileLog2(tt.blkSize, tt.target); got != tt.want {
			t.Errorf("tileLog2(%d, %d) = %d, want %d", tt.blkSize, tt.target, got, tt.want)
		}
	}
}

func TestAppendLeb128RoundTrip(t *testing.T) {
	for _, v := range []uint64{0, 1, 127, 128, 624485, 1<<32 - 1} {
		encoded := appendLeb128(nil, v)
		r := newBitReader(encoded)
		if got := r.leb128(); got != v || r.err != nil {
			t.Errorf("leb128(appendLeb128(%d)) = %d, err %v", v, got, r.err)
		}
	}
}
