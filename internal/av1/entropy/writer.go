package entropy

// Writer is the inverse of Reader: it produces a coded partition that Reader
// decodes back to the same symbol sequence. The AV1 specification only defines
// the decoder, so this is derived by inverting section 8.2.6: the decoder
// narrows [0, SymbolRange) to the subinterval [cur, prev) belonging to the
// decoded symbol, and the encoder accumulates those subintervals into a
// low/range pair and emits the leading bytes once they can no longer change.
//
// CDFs use the layout documented on the package, and Symbol adapts them with
// the same rule the decoder applies, so an adaptive stream round-trips.
//
// The zero value is not usable; call NewWriter.
type Writer struct {
	low uint64
	rng uint32
	cnt int

	// precarry holds output bytes that may still be incremented by a carry
	// out of a later byte, so entries can exceed 255 until Finish resolves
	// them.
	precarry []uint16

	// DisableCdfUpdate mirrors the Reader field. It must match the value the
	// decoder is constructed with.
	DisableCdfUpdate bool
}

// NewWriter returns a Writer in the state that mirrors NewReader.
func NewWriter(disableCdfUpdate bool) *Writer {
	return &Writer{
		rng:              1 << 15,
		cnt:              -9,
		DisableCdfUpdate: disableCdfUpdate,
	}
}

// Symbol codes symbol against cdf and adapts cdf, inverting Reader.Symbol.
func (w *Writer) Symbol(cdf []uint16, symbol int) {
	w.symbol(cdf, symbol, !w.DisableCdfUpdate)
}

// SymbolNoUpdate codes symbol against cdf without adapting it.
func (w *Writer) SymbolNoUpdate(cdf []uint16, symbol int) {
	w.symbol(cdf, symbol, false)
}

func (w *Writer) symbol(cdf []uint16, symbol int, update bool) {
	n := len(cdf) - 1

	// The two interval bounds the decoder's search loop computes for this
	// symbol: prev is its cur for symbol-1, cur its cur for symbol.
	r := w.rng
	cur := subrange(r, cdf[symbol], n, symbol)
	if symbol > 0 {
		prev := subrange(r, cdf[symbol-1], n, symbol-1)
		w.low += uint64(r - prev)
		r = prev - cur
	} else {
		r -= cur
	}
	w.normalize(w.low, r)

	if update {
		adapt(cdf, symbol)
	}
}

// subrange is the cur computation of section 8.2.6 for one symbol index.
func subrange(rng uint32, cdfVal uint16, n, symbol int) uint32 {
	f := uint32(cdfTop) - uint32(cdfVal)
	cur := ((rng >> 8) * (f >> ecProbShift)) >> (7 - ecProbShift)
	return cur + ecMinProb*uint32(n-symbol-1)
}

// normalize rescales the interval by the same shift the decoder derives in
// section 8.2.6, flushing whole bytes of low once they are settled.
func (w *Writer) normalize(low uint64, rng uint32) {
	d := 15 - floorLog2(rng)
	c := w.cnt
	s := c + d

	if s >= 0 {
		c += 16
		m := (uint64(1) << uint(c)) - 1
		if s >= 8 {
			w.precarry = append(w.precarry, uint16(low>>uint(c)))
			low &= m
			c -= 8
			m >>= 8
		}
		w.precarry = append(w.precarry, uint16(low>>uint(c)))
		s = c + d - 24
		low &= m
	}

	w.low = low << uint(d)
	w.rng = rng << uint(d)
	w.cnt = s
}

// Bool codes one bit at equal probability, inverting section 8.2.3.
func (w *Writer) Bool(b int) {
	w.symbol(boolCdf, b&1, false)
}

// Literal codes the low n bits of x most significant first, inverting L(n).
func (w *Writer) Literal(x uint32, n int) {
	for i := n - 1; i >= 0; i-- {
		w.Bool(int(x>>uint(i)) & 1)
	}
}

// NS codes v in 0..n-1, inverting the NS(n) descriptor of section 4.10.10.
func (w *Writer) NS(v, n uint32) {
	if n <= 1 {
		return
	}
	bitWidth := floorLog2(n) + 1
	m := uint32(1<<uint(bitWidth)) - n
	if v < m {
		w.Literal(v, bitWidth-1)
		return
	}
	x := v + m
	w.Literal(x>>1, bitWidth-1)
	w.Literal(x&1, 1)
}

// Golomb codes x >= 1, inverting Reader.Golomb.
func (w *Writer) Golomb(x uint32) {
	length := floorLog2(x) + 1
	for i := 0; i < length-1; i++ {
		w.Bool(0)
	}
	w.Bool(1)
	for i := length - 2; i >= 0; i-- {
		w.Bool(int(x>>uint(i)) & 1)
	}
}

// Finish flushes the arithmetic coder and returns the coded partition. It emits
// the fewest bits that pin down every symbol coded so far, which leaves the
// terminating one bit and zero padding that exit_symbol (8.2.4) checks for.
func (w *Writer) Finish() []byte {
	l := w.low
	c := w.cnt
	s := 10 + c

	// Round low up to a multiple of 1<<14 and set bit 14, which is the
	// shortest value inside the current interval.
	const m = uint64(0x3FFF)
	e := ((l + m) &^ m) | (m + 1)

	for s > 0 {
		n := (uint64(1) << uint(c+16)) - 1
		w.precarry = append(w.precarry, uint16(e>>uint(c+16)))
		e &= n
		s -= 8
		c -= 8
	}

	out := make([]byte, len(w.precarry))
	carry := uint32(0)
	for i := len(w.precarry) - 1; i >= 0; i-- {
		carry += uint32(w.precarry[i])
		out[i] = byte(carry)
		carry >>= 8
	}
	return out
}
