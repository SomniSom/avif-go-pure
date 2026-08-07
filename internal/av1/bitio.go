package av1

import "math/bits"

// bitReader implements the bitstream descriptors of section 4.10 over a byte
// slice. A read past the end of the data sets a sticky error and returns zero
// instead of panicking, so a truncated bitstream is reported once by Err rather
// than checked at every call site.
type bitReader struct {
	data []byte
	pos  int
	err  error
	// leb128Bytes is the Leb128Bytes variable of section 4.10.5, valid until
	// the next leb128 call.
	leb128Bytes int
}

func newBitReader(data []byte) *bitReader { return &bitReader{data: data} }

// position is the get_position() function of section 4.8.
func (r *bitReader) position() int { return r.pos }

func (r *bitReader) bitsLeft() int { return len(r.data)*8 - r.pos }

func (r *bitReader) fail(err error) {
	if r.err == nil {
		r.err = err
	}
}

// f reads an unsigned n bit number, section 4.10.2. n may be zero, which the
// spec relies on for f(OrderHintBits) and for the ns() descriptor.
func (r *bitReader) f(n int) uint32 {
	if n <= 0 {
		if n < 0 {
			r.fail(ErrBitstream)
		}
		return 0
	}
	if n > 32 {
		r.fail(ErrBitstream)
		return 0
	}
	if r.err != nil || n > r.bitsLeft() {
		r.fail(ErrNotEnoughData)
		return 0
	}
	var x uint32
	for i := 0; i < n; i++ {
		bit := (r.data[r.pos>>3] >> (7 - uint(r.pos&7))) & 1
		x = x<<1 | uint32(bit)
		r.pos++
	}
	return x
}

// uvlc reads a variable length unsigned number, section 4.10.3.
func (r *bitReader) uvlc() uint32 {
	leadingZeros := 0
	for {
		done := r.f(1)
		if r.err != nil {
			return 0
		}
		if done != 0 {
			break
		}
		leadingZeros++
	}
	if leadingZeros >= 32 {
		return 1<<32 - 1
	}
	value := r.f(leadingZeros)
	return value + 1<<uint(leadingZeros) - 1
}

// le reads an unsigned little-endian n byte number, section 4.10.4.
func (r *bitReader) le(n int) uint64 {
	var t uint64
	for i := 0; i < n; i++ {
		t += uint64(r.f(8)) << (i * 8)
	}
	return t
}

// leb128 reads a variable length little-endian unsigned integer,
// section 4.10.5, and records the byte count in leb128Bytes.
func (r *bitReader) leb128() uint64 {
	var value uint64
	r.leb128Bytes = 0
	more := true
	for i := 0; i < 8; i++ {
		b := r.f(8)
		if r.err != nil {
			return 0
		}
		value |= uint64(b&0x7f) << (i * 7)
		r.leb128Bytes++
		if b&0x80 == 0 {
			more = false
			break
		}
	}
	// Both conditions are bitstream conformance requirements of section
	// 4.10.5: the encoding never exceeds 8 bytes and never exceeds 32 bits.
	if more || value > 1<<32-1 {
		r.fail(ErrBitstream)
		return 0
	}
	return value
}

// su reads a signed integer from n bits, section 4.10.6.
func (r *bitReader) su(n int) int32 {
	if n < 1 || n > 32 {
		r.fail(ErrBitstream)
		return 0
	}
	value := int64(r.f(n))
	signMask := int64(1) << uint(n-1)
	if value&signMask != 0 {
		value -= 2 * signMask
	}
	return int32(value)
}

// ns reads a non-symmetric unsigned integer in the range 0..n-1,
// section 4.10.7.
func (r *bitReader) ns(n uint32) uint32 {
	if n == 0 {
		r.fail(ErrBitstream)
		return 0
	}
	w := floorLog2(n) + 1
	m := uint32(1)<<uint(w) - n
	v := r.f(w - 1)
	if v < m {
		return v
	}
	extraBit := r.f(1)
	return v<<1 - m + extraBit
}

// byteAlignment consumes bits up to the next byte boundary, section 5.3.5.
func (r *bitReader) byteAlignment() {
	for r.pos&7 != 0 {
		r.f(1)
		if r.err != nil {
			return
		}
	}
}

// trailingBits checks the padding that closes an OBU, section 5.3.4.
func (r *bitReader) trailingBits(nbBits int) error {
	if nbBits <= 0 {
		return ErrBitstream
	}
	if r.f(1) != 1 {
		r.fail(ErrBitstream)
	}
	for nbBits--; nbBits > 0; nbBits-- {
		if r.f(1) != 0 {
			r.fail(ErrBitstream)
		}
	}
	return r.err
}

// floorLog2 is the FloorLog2 function of section 4.7, defined for x >= 1.
func floorLog2(x uint32) int {
	if x == 0 {
		return 0
	}
	return bits.Len32(x) - 1
}

// clip3 is the Clip3 function of section 4.7.
func clip3(low, high, v int) int {
	if v < low {
		return low
	}
	if v > high {
		return high
	}
	return v
}

// tileLog2 returns the smallest k with blkSize << k >= target, section 5.9.16.
func tileLog2(blkSize, target int) int {
	k := 0
	for (blkSize << uint(k)) < target {
		k++
	}
	return k
}

// appendLeb128 writes value in the encoding of section 4.10.5.
func appendLeb128(dst []byte, value uint64) []byte {
	for {
		b := byte(value & 0x7f)
		value >>= 7
		if value != 0 {
			b |= 0x80
		}
		dst = append(dst, b)
		if value == 0 {
			return dst
		}
	}
}
