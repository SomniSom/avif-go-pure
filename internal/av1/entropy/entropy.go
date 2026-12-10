// Package entropy implements the AV1 symbol (arithmetic) decoder and the
// matching encoder, specified in section 8 of the AV1 specification.
//
// # CDF layout
//
// A CDF for a symbol with N possible values is a slice of N+1 uint16. Elements
// 0..N-1 hold the cumulative distribution scaled so that cdf[N-1] is 1<<15, and
// cdf[N] is a saturating count of how many times the symbol has been decoded.
// The count drives the adaptation rate in section 8.2.6 and saturates at 32.
//
// This is the layout of the Default_*_Cdf tables in section 9.4 of the
// specification, so a table can be copied into a tile context and used
// directly. Note that libaom stores the complement, 32768 minus the cumulative
// frequency, and derives the count from a separate field; the decoder here
// forms that complement on the fly as the variable f of section 8.2.6.
//
// Nothing in this package reads the frame header or the CDF tables, so it
// imports only the standard library and the packages that own those tables can
// depend on it.
package entropy

import (
	"errors"
	"math/bits"
)

// Section 3, symbols and abbreviated terms.
const (
	ecProbShift = 6
	ecMinProb   = 4

	cdfTop = 1 << 15
)

// Errors reported by the symbol decoder.
var (
	// ErrTruncated means the coded data ran out further past its end than
	// section 8.2.4 permits, so the symbols decoded from the padding are
	// not trustworthy.
	ErrTruncated = errors.New("av1/entropy: symbol data truncated")

	// ErrTrailingBits means the padding after the coded data does not match
	// the pattern section 8.2.4 requires.
	ErrTrailingBits = errors.New("av1/entropy: bad trailing bits after symbol data")

	// ErrBadCdf means a CDF passed in does not follow the layout documented
	// on this package.
	ErrBadCdf = errors.New("av1/entropy: malformed cdf")
)

// Reader decodes symbols from one arithmetic-coded partition, which in AV1 is
// the coded part of a single tile.
//
// The zero value is not usable; call NewReader.
type Reader struct {
	data   []byte
	bitLen int
	bitPos int

	// Spec variables of section 8.2.2. maxBits is allowed to go negative,
	// which records how many zero padding bits the decoder has invented.
	value   uint32
	rng     uint32
	maxBits int32

	// DisableCdfUpdate mirrors the frame header field of the same name. When
	// set, Symbol decodes normally but leaves the CDF untouched (8.2.6).
	DisableCdfUpdate bool

	err error
}

// NewReader starts the symbol decoder over data, which is the whole coded
// partition and nothing else. It implements init_symbol (8.2.2); the CDF
// copying that section also describes is the caller's job.
func NewReader(data []byte, disableCdfUpdate bool) (*Reader, error) {
	r := &Reader{
		data:             data,
		bitLen:           len(data) * 8,
		DisableCdfUpdate: disableCdfUpdate,
	}

	sz := len(data)
	numBits := 15
	if sz*8 < numBits {
		numBits = sz * 8
	}
	buf := r.f(numBits)
	paddedBuf := buf << uint(15-numBits)
	r.value = uint32((1<<15)-1) ^ paddedBuf
	r.rng = 1 << 15
	r.maxBits = int32(8*sz) - 15
	return r, nil
}

// Rng reports the current range, the spec's Range variable. It exists so the
// decoder can be compared against a reference implementation symbol by symbol.
func (r *Reader) Rng() uint32 { return r.rng }

// Err reports the first error the decoder hit, or nil.
func (r *Reader) Err() error { return r.err }

func (r *Reader) fail(err error) {
	if r.err == nil {
		r.err = err
	}
}

// f implements the f(n) parsing process of section 8.1. Bits past the end of
// the data read as zero, which is how the padding of section 8.2.2 is
// materialized.
func (r *Reader) f(n int) uint32 {
	var x uint32
	for i := 0; i < n; i++ {
		var bit uint32
		if r.bitPos < r.bitLen {
			bit = uint32(r.data[r.bitPos>>3]>>(7-uint(r.bitPos&7))) & 1
			r.bitPos++
		}
		x = 2*x + bit
	}
	return x
}

// floorLog2 implements FloorLog2 of section 4.7 for a non-zero argument.
func floorLog2(x uint32) int {
	return bits.Len32(x) - 1
}

// Symbol decodes one symbol against cdf and adapts cdf, per section 8.2.6.
// len(cdf) must be N+1 for an alphabet of N values, with cdf[N-1] == 1<<15.
func (r *Reader) Symbol(cdf []uint16) int {
	return r.symbol(cdf, !r.DisableCdfUpdate)
}

// SymbolNoUpdate decodes one symbol against cdf without adapting it. It is used
// where the specification calls read_symbol on a fixed distribution, such as
// read_bool (8.2.3), whose CDF is rebuilt from scratch on every call.
func (r *Reader) SymbolNoUpdate(cdf []uint16) int {
	return r.symbol(cdf, false)
}

func (r *Reader) symbol(cdf []uint16, update bool) int {
	n := len(cdf) - 1
	// The loop below only terminates on its own because cdf[N-1] is 1<<15,
	// which makes cur zero for the last symbol (8.2.6).
	if n < 2 || cdf[n-1] != cdfTop {
		r.fail(ErrBadCdf)
		return 0
	}

	cur := r.rng
	var prev uint32
	symbol := -1
	for {
		symbol++
		prev = cur
		f := uint32(cdfTop) - uint32(cdf[symbol])
		cur = ((r.rng >> 8) * (f >> ecProbShift)) >> (7 - ecProbShift)
		cur += ecMinProb * uint32(n-symbol-1)
		if r.value >= cur {
			break
		}
	}

	r.rng = prev - cur
	r.value -= cur
	r.renormalize()

	if update {
		adapt(cdf, symbol)
	}
	return symbol
}

// renormalize is the ordered steps of section 8.2.6 that follow the symbol
// search.
func (r *Reader) renormalize() {
	if r.rng == 0 {
		r.fail(ErrBadCdf)
		r.rng = 1
	}
	shift := 15 - floorLog2(r.rng)
	r.rng <<= uint(shift)

	numBits := shift
	avail := r.maxBits
	if avail < 0 {
		avail = 0
	}
	if int32(numBits) > avail {
		numBits = int(avail)
	}
	newData := r.f(numBits)
	paddedData := newData << uint(shift-numBits)
	r.value = paddedData ^ (((r.value + 1) << uint(shift)) - 1)
	r.maxBits -= int32(shift)

	// Section 8.2.4 permits at most 14 invented padding bits, so anything
	// beyond that is decoding noise rather than data.
	if r.maxBits < -14 {
		r.fail(ErrTruncated)
	}
}

// adapt is the CDF update of section 8.2.6.
func adapt(cdf []uint16, symbol int) {
	n := len(cdf) - 1
	count := cdf[n]
	rate := 3
	if count > 15 {
		rate++
	}
	if count > 31 {
		rate++
	}
	if lg := floorLog2(uint32(n)); lg < 2 {
		rate += lg
	} else {
		rate += 2
	}

	var tmp uint16
	for i := 0; i < n-1; i++ {
		if i == symbol {
			tmp = cdfTop
		}
		if tmp < cdf[i] {
			cdf[i] -= (cdf[i] - tmp) >> uint(rate)
		} else {
			cdf[i] += (tmp - cdf[i]) >> uint(rate)
		}
	}
	if cdf[n] < 32 {
		cdf[n]++
	}
}

// boolCdf is the length-3 CDF of section 8.2.3. The note there says the update
// read_symbol would perform is never observed, so one shared copy is safe.
var boolCdf = []uint16{1 << 14, 1 << 15, 0}

// Bool decodes one bit at equal probability, per section 8.2.3.
func (r *Reader) Bool() int {
	return r.symbol(boolCdf, false)
}

// Literal implements read_literal(n) / the L(n) descriptor, sections 8.2.5 and
// 4.10.8. Bits arrive most significant first.
func (r *Reader) Literal(n int) uint32 {
	var x uint32
	for i := 0; i < n; i++ {
		x = 2*x + uint32(r.Bool())
	}
	return x
}

// NS implements the NS(n) descriptor of section 4.10.10, an arithmetic-coded
// integer in 0..n-1 that spends one fewer bit on the low part of the range.
func (r *Reader) NS(n uint32) uint32 {
	if n <= 1 {
		return 0
	}
	w := floorLog2(n) + 1
	m := uint32(1<<uint(w)) - n
	v := r.Literal(w - 1)
	if v < m {
		return v
	}
	extraBit := r.Literal(1)
	return (v << 1) - m + extraBit
}

// golombMaxLength is the conformance limit of section 6.10.34: a length of 20
// must be terminated, so a longer run means the data is not conformant.
const golombMaxLength = 20

// Golomb reads the Exp-Golomb suffix that codes coefficient magnitudes above
// NUM_BASE_LEVELS + COEFF_BASE_RANGE, per the coeffs syntax of section 5.11.39.
// The return value is the variable x of that syntax, which is at least 1.
func (r *Reader) Golomb() uint32 {
	length := 0
	for {
		length++
		if r.Literal(1) == 1 {
			break
		}
		if length >= golombMaxLength {
			r.fail(ErrTruncated)
			return 1
		}
	}
	x := uint32(1)
	for i := length - 2; i >= 0; i-- {
		x = (x << 1) | r.Literal(1)
	}
	return x
}

// Exit implements exit_symbol (8.2.4): it skips the bits the symbol decoder
// never needed and checks the trailing-bit padding around them. The CDF saving
// that section also describes is the caller's job.
func (r *Reader) Exit() error {
	if r.err != nil {
		return r.err
	}
	if r.maxBits < -14 {
		r.fail(ErrTruncated)
		return r.err
	}

	sub := int(r.maxBits) + 15
	if sub > 15 {
		sub = 15
	}
	trailingBitPosition := r.bitPos - sub

	if r.maxBits > 0 {
		r.bitPos += int(r.maxBits)
	}
	paddingEndPosition := r.bitPos

	if trailingBitPosition < 0 || trailingBitPosition >= paddingEndPosition {
		r.fail(ErrTrailingBits)
		return r.err
	}
	if r.bitAt(trailingBitPosition) != 1 {
		r.fail(ErrTrailingBits)
		return r.err
	}
	for x := trailingBitPosition + 1; x < paddingEndPosition; x++ {
		if r.bitAt(x) != 0 {
			r.fail(ErrTrailingBits)
			return r.err
		}
	}
	return nil
}

func (r *Reader) bitAt(pos int) int {
	if pos < 0 || pos >= r.bitLen {
		return 0
	}
	return int(r.data[pos>>3]>>(7-uint(pos&7))) & 1
}
