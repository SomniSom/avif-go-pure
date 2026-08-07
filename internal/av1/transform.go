// Inverse transforms, AV1 specification section 7.13. Everything here is a
// literal transcription of the specification pseudocode; the identifiers and
// the step ordering are kept as close to the document as Go allows so each
// line stays checkable against the section it cites.
package av1

// round2 is Round2( x, n ) from section 4.7. Go's >> on a signed value is an
// arithmetic shift, which is the floor division the specification asks for.
func round2(x int32, n int) int32 {
	if n == 0 {
		return x
	}
	return (x + (1 << (n - 1))) >> n
}

// round2i64 is Round2 for the widened butterfly products of section 7.13.2.1,
// where a product of a 20 bit coefficient and a 13 bit constant does not fit
// in 32 bits.
func round2i64(x int64, n int) int64 {
	if n == 0 {
		return x
	}
	return (x + (1 << (n - 1))) >> n
}

// round2Signed is Round2Signed( x, n ) from section 4.7.
func round2Signed(x int32, n int) int32 {
	if x >= 0 {
		return round2(x, n)
	}
	return -round2(-x, n)
}

// clip3i32 is Clip3( x, y, z ) from section 4.7.
func clip3i32(low, high, v int32) int32 {
	if v < low {
		return low
	}
	if v > high {
		return high
	}
	return v
}

func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func maxInt(x, y int) int {
	if x >= y {
		return x
	}
	return y
}

// Cos128_Lookup, section 7.13.2.1.
var Cos128_Lookup = [65]int32{
	4096, 4095, 4091, 4085, 4076, 4065, 4052, 4036,
	4017, 3996, 3973, 3948, 3920, 3889, 3857, 3822,
	3784, 3745, 3703, 3659, 3612, 3564, 3513, 3461,
	3406, 3349, 3290, 3229, 3166, 3102, 3035, 2967,
	2896, 2824, 2751, 2675, 2598, 2520, 2440, 2359,
	2276, 2191, 2106, 2019, 1931, 1842, 1751, 1660,
	1567, 1474, 1380, 1285, 1189, 1092, 995, 897,
	799, 700, 601, 501, 401, 301, 201, 101, 0,
}

// Section 7.13.2.6.
const (
	SINPI_1_9 = 1321
	SINPI_2_9 = 2482
	SINPI_3_9 = 3344
	SINPI_4_9 = 3803
)

// Section 7.13.3.
var Transform_Row_Shift = [TX_SIZES_ALL]int{
	0, 1, 2, 2, 2, 0, 0, 1, 1,
	1, 1, 1, 1, 1, 1, 2, 2, 2, 2,
}

// brev, section 7.13.2.1.
func brev(numBits, x int) int {
	t := 0
	for i := 0; i < numBits; i++ {
		bit := (x >> i) & 1
		t += bit << (numBits - 1 - i)
	}
	return t
}

// cos128, section 7.13.2.1.
func cos128(angle int) int32 {
	angle2 := angle & 255
	switch {
	case angle2 <= 64:
		return Cos128_Lookup[angle2]
	case angle2 <= 128:
		return -Cos128_Lookup[128-angle2]
	case angle2 <= 192:
		return -Cos128_Lookup[angle2-128]
	default:
		return Cos128_Lookup[256-angle2]
	}
}

// sin128, section 7.13.2.1.
func sin128(angle int) int32 {
	return cos128(angle - 64)
}

// txState holds the array T that section 7.13.2 transforms in place, plus the
// scratch copy the permutation processes need.
type txState struct {
	T     [64]int32
	copyT [64]int32
}

// b is B( a, bi, angle, flip, r ), section 7.13.2.1. The specification states
// a conformance requirement on the r bit range rather than a clamp, so no
// clamping happens here.
func (s *txState) b(a, bi, angle int, flip bool, r int) {
	ta := int64(s.T[a])
	tb := int64(s.T[bi])
	c := int64(cos128(angle))
	sn := int64(sin128(angle))
	x := ta*c - tb*sn
	y := ta*sn + tb*c
	s.T[a] = int32(round2i64(x, 12))
	s.T[bi] = int32(round2i64(y, 12))
	if flip {
		s.T[a], s.T[bi] = s.T[bi], s.T[a]
	}
}

// h is H( a, bi, flip, r ), section 7.13.2.1. The clamp here is part of the
// transform definition, not a safety net.
func (s *txState) h(a, bi int, flip bool, r int) {
	if flip {
		a, bi = bi, a
	}
	x := s.T[a]
	y := s.T[bi]
	lo := -(int32(1) << (r - 1))
	hi := (int32(1) << (r - 1)) - 1
	s.T[a] = clip3i32(lo, hi, x+y)
	s.T[bi] = clip3i32(lo, hi, x-y)
}

// dctPermute is the inverse DCT array permutation process, section 7.13.2.2.
func (s *txState) dctPermute(n int) {
	n0 := 1 << n
	copy(s.copyT[:n0], s.T[:n0])
	for i := 0; i < n0; i++ {
		s.T[i] = s.copyT[brev(n, i)]
	}
}

// invDCT is the inverse DCT process, section 7.13.2.3. The numbered comments
// are the specification's ordered steps.
func (s *txState) invDCT(n, r int) {
	// 1
	s.dctPermute(n)
	// 2
	if n == 6 {
		for i := 0; i < 16; i++ {
			s.b(32+i, 63-i, 63-4*brev(4, i), false, r)
		}
	}
	// 3
	if n >= 5 {
		for i := 0; i < 8; i++ {
			s.b(16+i, 31-i, 6+(brev(3, 7-i)<<3), false, r)
		}
	}
	// 4
	if n == 6 {
		for i := 0; i < 16; i++ {
			s.h(32+i*2, 33+i*2, i&1 == 1, r)
		}
	}
	// 5
	if n >= 4 {
		for i := 0; i < 4; i++ {
			s.b(8+i, 15-i, 12+(brev(2, 3-i)<<4), false, r)
		}
	}
	// 6
	if n >= 5 {
		for i := 0; i < 8; i++ {
			s.h(16+2*i, 17+2*i, i&1 == 1, r)
		}
	}
	// 7
	if n == 6 {
		for i := 0; i < 4; i++ {
			for j := 0; j < 2; j++ {
				s.b(62-i*4-j, 33+i*4+j, 60-16*brev(2, i)+64*j, true, r)
			}
		}
	}
	// 8
	if n >= 3 {
		for i := 0; i < 2; i++ {
			s.b(4+i, 7-i, 56-32*i, false, r)
		}
	}
	// 9
	if n >= 4 {
		for i := 0; i < 4; i++ {
			s.h(8+2*i, 9+2*i, i&1 == 1, r)
		}
	}
	// 10
	if n >= 5 {
		for i := 0; i < 2; i++ {
			for j := 0; j < 2; j++ {
				s.b(30-4*i-j, 17+4*i+j, 24+(j<<6)+((1-i)<<5), true, r)
			}
		}
	}
	// 11
	if n == 6 {
		for i := 0; i < 8; i++ {
			for j := 0; j < 2; j++ {
				s.h(32+i*4+j, 35+i*4-j, i&1 == 1, r)
			}
		}
	}
	// 12
	for i := 0; i < 2; i++ {
		s.b(2*i, 2*i+1, 32+16*i, 1-i == 1, r)
	}
	// 13
	if n >= 3 {
		for i := 0; i < 2; i++ {
			s.h(4+2*i, 5+2*i, i == 1, r)
		}
	}
	// 14
	if n >= 4 {
		for i := 0; i < 2; i++ {
			s.b(14-i, 9+i, 48+64*i, true, r)
		}
	}
	// 15
	if n >= 5 {
		for i := 0; i < 4; i++ {
			for j := 0; j < 2; j++ {
				s.h(16+4*i+j, 19+4*i-j, i&1 == 1, r)
			}
		}
	}
	// 16
	if n == 6 {
		for i := 0; i < 2; i++ {
			for j := 0; j < 4; j++ {
				s.b(61-i*8-j, 34+i*8+j, 56-i*32+(j>>1)*64, true, r)
			}
		}
	}
	// 17
	for i := 0; i < 2; i++ {
		s.h(i, 3-i, false, r)
	}
	// 18
	if n >= 3 {
		s.b(6, 5, 32, true, r)
	}
	// 19
	if n >= 4 {
		for i := 0; i < 2; i++ {
			for j := 0; j < 2; j++ {
				s.h(8+4*i+j, 11+4*i-j, i == 1, r)
			}
		}
	}
	// 20
	if n >= 5 {
		for i := 0; i < 4; i++ {
			s.b(29-i, 18+i, 48+(i>>1)*64, true, r)
		}
	}
	// 21
	if n == 6 {
		for i := 0; i < 4; i++ {
			for j := 0; j < 4; j++ {
				s.h(32+8*i+j, 39+8*i-j, i&1 == 1, r)
			}
		}
	}
	// 22
	if n >= 3 {
		for i := 0; i < 4; i++ {
			s.h(i, 7-i, false, r)
		}
	}
	// 23
	if n >= 4 {
		for i := 0; i < 2; i++ {
			s.b(13-i, 10+i, 32, true, r)
		}
	}
	// 24
	if n >= 5 {
		for i := 0; i < 2; i++ {
			for j := 0; j < 4; j++ {
				s.h(16+i*8+j, 23+i*8-j, i == 1, r)
			}
		}
	}
	// 25
	if n == 6 {
		for i := 0; i < 8; i++ {
			angle := 112
			if i < 4 {
				angle = 48
			}
			s.b(59-i, 36+i, angle, true, r)
		}
	}
	// 26
	if n >= 4 {
		for i := 0; i < 8; i++ {
			s.h(i, 15-i, false, r)
		}
	}
	// 27
	if n >= 5 {
		for i := 0; i < 4; i++ {
			s.b(27-i, 20+i, 32, true, r)
		}
	}
	// 28
	if n == 6 {
		for i := 0; i < 8; i++ {
			s.h(32+i, 47-i, false, r)
			s.h(48+i, 63-i, true, r)
		}
	}
	// 29
	if n >= 5 {
		for i := 0; i < 16; i++ {
			s.h(i, 31-i, false, r)
		}
	}
	// 30
	if n == 6 {
		for i := 0; i < 8; i++ {
			s.b(55-i, 40+i, 32, true, r)
		}
	}
	// 31
	if n == 6 {
		for i := 0; i < 32; i++ {
			s.h(i, 63-i, false, r)
		}
	}
}

// adstInputPermute is the inverse ADST input array permutation process,
// section 7.13.2.4.
func (s *txState) adstInputPermute(n int) {
	n0 := 1 << n
	copy(s.copyT[:n0], s.T[:n0])
	for i := 0; i < n0; i++ {
		idx := n0 - i - 1
		if i&1 == 1 {
			idx = i - 1
		}
		s.T[i] = s.copyT[idx]
	}
}

// adstOutputPermute is the inverse ADST output array permutation process,
// section 7.13.2.5.
func (s *txState) adstOutputPermute(n int) {
	n0 := 1 << n
	copy(s.copyT[:n0], s.T[:n0])
	for i := 0; i < n0; i++ {
		a := (i >> 3) & 1
		b := ((i >> 2) & 1) ^ ((i >> 3) & 1)
		c := ((i >> 1) & 1) ^ ((i >> 2) & 1)
		d := (i & 1) ^ ((i >> 1) & 1)
		idx := ((d << 3) | (c << 2) | (b << 1) | a) >> (4 - n)
		if i&1 == 1 {
			s.T[i] = -s.copyT[idx]
		} else {
			s.T[i] = s.copyT[idx]
		}
	}
}

// invADST4 is the inverse ADST4 process, section 7.13.2.6. The s and x arrays
// need r+12 bits, so they are computed in int64.
func (s *txState) invADST4(r int) {
	var v [7]int64
	t0 := int64(s.T[0])
	t1 := int64(s.T[1])
	t2 := int64(s.T[2])
	t3 := int64(s.T[3])
	v[0] = SINPI_1_9 * t0
	v[1] = SINPI_2_9 * t0
	v[2] = SINPI_3_9 * t1
	v[3] = SINPI_4_9 * t2
	v[4] = SINPI_1_9 * t2
	v[5] = SINPI_2_9 * t3
	v[6] = SINPI_4_9 * t3
	a7 := t0 - t2
	b7 := a7 + t3

	v[0] = v[0] + v[3]
	v[1] = v[1] - v[4]
	v[3] = v[2]
	v[2] = SINPI_3_9 * b7

	v[0] = v[0] + v[5]
	v[1] = v[1] - v[6]

	var x [4]int64
	x[0] = v[0] + v[3]
	x[1] = v[1] + v[3]
	x[2] = v[2]
	x[3] = v[0] + v[1]

	x[3] = x[3] - v[3]

	s.T[0] = int32(round2i64(x[0], 12))
	s.T[1] = int32(round2i64(x[1], 12))
	s.T[2] = int32(round2i64(x[2], 12))
	s.T[3] = int32(round2i64(x[3], 12))
}

// invADST8 is the inverse ADST8 process, section 7.13.2.7.
func (s *txState) invADST8(r int) {
	s.adstInputPermute(3)
	for i := 0; i < 4; i++ {
		s.b(2*i, 2*i+1, 60-16*i, true, r)
	}
	for i := 0; i < 4; i++ {
		s.h(i, 4+i, false, r)
	}
	for i := 0; i < 2; i++ {
		s.b(4+3*i, 5+i, 48-32*i, true, r)
	}
	for i := 0; i < 2; i++ {
		for j := 0; j < 2; j++ {
			s.h(4*j+i, 2+4*j+i, false, r)
		}
	}
	for i := 0; i < 2; i++ {
		s.b(2+4*i, 3+4*i, 32, true, r)
	}
	s.adstOutputPermute(3)
}

// invADST16 is the inverse ADST16 process, section 7.13.2.8.
func (s *txState) invADST16(r int) {
	s.adstInputPermute(4)
	for i := 0; i < 8; i++ {
		s.b(2*i, 2*i+1, 62-8*i, true, r)
	}
	for i := 0; i < 8; i++ {
		s.h(i, 8+i, false, r)
	}
	for i := 0; i < 2; i++ {
		s.b(8+2*i, 9+2*i, 56-32*i, true, r)
		s.b(13+2*i, 12+2*i, 8+32*i, true, r)
	}
	for i := 0; i < 4; i++ {
		for j := 0; j < 2; j++ {
			s.h(8*j+i, 4+8*j+i, false, r)
		}
	}
	for i := 0; i < 2; i++ {
		for j := 0; j < 2; j++ {
			s.b(4+8*j+3*i, 5+8*j+i, 48-32*i, true, r)
		}
	}
	for i := 0; i < 2; i++ {
		for j := 0; j < 4; j++ {
			s.h(4*j+i, 2+4*j+i, false, r)
		}
	}
	for i := 0; i < 4; i++ {
		s.b(2+4*i, 3+4*i, 32, true, r)
	}
	s.adstOutputPermute(4)
}

// invADST is the inverse ADST process, section 7.13.2.9.
func (s *txState) invADST(n, r int) {
	switch n {
	case 2:
		s.invADST4(r)
	case 3:
		s.invADST8(r)
	default:
		s.invADST16(r)
	}
}

// invWHT is the inverse Walsh-Hadamard transform process, section 7.13.2.10.
func (s *txState) invWHT(shift int) {
	a := s.T[0] >> shift
	c := s.T[1] >> shift
	d := s.T[2] >> shift
	b := s.T[3] >> shift
	a += c
	d -= b
	e := (a - d) >> 1
	b = e - b
	c = e - c
	a -= b
	d += c
	s.T[0] = a
	s.T[1] = b
	s.T[2] = c
	s.T[3] = d
}

// invIdentity is the inverse identity transform process, section 7.13.2.15,
// dispatching to sections 7.13.2.11 through 7.13.2.14.
func (s *txState) invIdentity(n int) {
	switch n {
	case 2:
		for i := 0; i < 4; i++ {
			s.T[i] = int32(round2i64(int64(s.T[i])*5793, 12))
		}
	case 3:
		for i := 0; i < 8; i++ {
			s.T[i] = s.T[i] * 2
		}
	case 4:
		for i := 0; i < 16; i++ {
			s.T[i] = int32(round2i64(int64(s.T[i])*11586, 12))
		}
	default:
		for i := 0; i < 32; i++ {
			s.T[i] = s.T[i] * 4
		}
	}
}

// txKind is which of the three 1D transform families section 7.13.3 selects
// for a given direction.
type txKind int

const (
	kindDCT txKind = iota
	kindADST
	kindIdentity
)

// rowTxKind is the row transform selection of section 7.13.3.
func rowTxKind(txType TxType) txKind {
	switch txType {
	case DCT_DCT, ADST_DCT, FLIPADST_DCT, H_DCT:
		return kindDCT
	case DCT_ADST, ADST_ADST, DCT_FLIPADST, FLIPADST_FLIPADST,
		ADST_FLIPADST, FLIPADST_ADST, H_ADST, H_FLIPADST:
		return kindADST
	default:
		return kindIdentity
	}
}

// colTxKind is the column transform selection of section 7.13.3.
func colTxKind(txType TxType) txKind {
	switch txType {
	case DCT_DCT, DCT_ADST, DCT_FLIPADST, V_DCT:
		return kindDCT
	case ADST_DCT, ADST_ADST, FLIPADST_DCT, FLIPADST_FLIPADST,
		ADST_FLIPADST, FLIPADST_ADST, V_ADST, V_FLIPADST:
		return kindADST
	default:
		return kindIdentity
	}
}

// TxTypeFlips reports the flipUD and flipLR variables of section 7.12.3. The
// flip is applied when the residual is added to the frame, not by
// InverseTransform, so the caller of the reconstruct process needs these.
func TxTypeFlips(txType TxType) (flipUD, flipLR bool) {
	switch txType {
	case FLIPADST_DCT, FLIPADST_ADST, V_FLIPADST, FLIPADST_FLIPADST:
		flipUD = true
	}
	switch txType {
	case DCT_FLIPADST, ADST_FLIPADST, H_FLIPADST, FLIPADST_FLIPADST:
		flipLR = true
	}
	return flipUD, flipLR
}

// kindFits reports whether a 1D transform family is defined for a dimension of
// 2^n. ADST is specified for n = 2..4 and the identity transform for n = 2..5;
// the transform set restrictions of section 5.11.40 never pair a larger
// dimension with those families.
func kindFits(k txKind, n int) bool {
	switch k {
	case kindADST:
		return n >= 2 && n <= 4
	case kindIdentity:
		return n >= 2 && n <= 5
	default:
		return n >= 2 && n <= 6
	}
}

// InverseTransform is the 2D inverse transform block process of section
// 7.13.3, run in place over residual.
//
// On entry residual holds the Dequant array: element [i*stride+j] for
// i < Min(32, height) and j < Min(32, width). Coefficients outside that
// low-frequency corner are treated as zero regardless of what the buffer
// holds. On return residual holds the Residual array over the full
// width x height block. stride must be at least the transform width, and
// residual must be long enough to address (height-1)*stride + width.
//
// The FLIPADST variants are not flipped here. Section 7.12.3 applies the flip
// when adding the residual to the frame; see TxTypeFlips.
func InverseTransform(residual []int32, stride int, txSz TxSize, txType TxType, bitDepth int, lossless bool) error {
	if int(txSz) >= TX_SIZES_ALL || int(txType) >= TX_TYPES {
		return ErrBitstream
	}
	log2W := Tx_Width_Log2[txSz]
	log2H := Tx_Height_Log2[txSz]
	w := 1 << log2W
	h := 1 << log2H
	if stride < w || len(residual) < (h-1)*stride+w {
		return ErrBitstream
	}
	if lossless && txSz != TX_4X4 {
		return ErrBitstream
	}

	rowKind := rowTxKind(txType)
	colKind := colTxKind(txType)
	if !lossless && (!kindFits(rowKind, log2W) || !kindFits(colKind, log2H)) {
		return ErrUnsupported
	}

	rowShift := 0
	colShift := 0
	if !lossless {
		rowShift = Transform_Row_Shift[txSz]
		colShift = 4
	}
	rowClampRange := bitDepth + 8
	colClampRange := maxInt(bitDepth+6, 16)

	var s txState

	for i := 0; i < h; i++ {
		for j := 0; j < w; j++ {
			if i < 32 && j < 32 {
				s.T[j] = residual[i*stride+j]
			} else {
				s.T[j] = 0
			}
		}
		// Rect2 sqrt(2) scaling for transforms whose sides differ by one
		// octave, section 7.13.3.
		if absInt(log2W-log2H) == 1 {
			for j := 0; j < w; j++ {
				s.T[j] = int32(round2i64(int64(s.T[j])*2896, 12))
			}
		}
		switch {
		case lossless:
			s.invWHT(2)
		case rowKind == kindDCT:
			s.invDCT(log2W, rowClampRange)
		case rowKind == kindADST:
			s.invADST(log2W, rowClampRange)
		default:
			s.invIdentity(log2W)
		}
		for j := 0; j < w; j++ {
			residual[i*stride+j] = round2(s.T[j], rowShift)
		}
	}

	lo := -(int32(1) << (colClampRange - 1))
	hi := (int32(1) << (colClampRange - 1)) - 1
	for i := 0; i < h; i++ {
		for j := 0; j < w; j++ {
			residual[i*stride+j] = clip3i32(lo, hi, residual[i*stride+j])
		}
	}

	for j := 0; j < w; j++ {
		for i := 0; i < h; i++ {
			s.T[i] = residual[i*stride+j]
		}
		switch {
		case lossless:
			s.invWHT(0)
		case colKind == kindDCT:
			s.invDCT(log2H, colClampRange)
		case colKind == kindADST:
			s.invADST(log2H, colClampRange)
		default:
			s.invIdentity(log2H)
		}
		for i := 0; i < h; i++ {
			residual[i*stride+j] = round2(s.T[i], colShift)
		}
	}

	return nil
}
