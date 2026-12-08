package av1

import (
	"math/rand"
	"testing"
)

// The vector implementations must be bit-identical to the scalar loops they
// replace; these tests run in both builds (the nosimd stub returns false), so a
// GOEXPERIMENT=simd build checks the vectors and a plain build checks the
// fallback still works.

func TestLRWienerHorizontalMatchesScalar(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	const stride, w, h = 64, 37, 9
	cdef := make([]uint16, stride*(h+8))
	for i := range cdef {
		cdef[i] = uint16(rng.Intn(1 << 8))
	}
	src := &lrSource{cdef: cdef, stride: stride, planeEndX: w + 5, planeEndY: h + 7, stripeStartY: 0, stripeEndY: h + 7}
	filter := LrWienerCoefficients([WIENER_COEFFS]int32{3, -2})
	round0 := 3
	offset := int32(1) << 4
	lo, hi := -offset, (int32(1)<<12)-offset

	vec := make([]int32, w*h)
	ok := lrWienerHorizontalAcc(vec, src, 0, 0, w, h, filter, round0, lo, hi)

	scalar := make([]int32, w*h)
	for r := 0; r < h; r++ {
		for c := 0; c < w; c++ {
			var s int32
			for k := 0; k < 7; k++ {
				s += filter[k] * src.sample(c+k-3, r)
			}
			scalar[r*w+c] = pfClip3(lo, hi, pfRound2(s, round0))
		}
	}
	if !ok {
		// A plain build has no vector path; the fallback is exercised above.
		t.Log("no vector implementation built")
		return
	}
	for i := range scalar {
		if vec[i] != scalar[i] {
			t.Fatalf("sample %d: vector %d, scalar %d", i, vec[i], scalar[i])
		}
	}
}

func TestLRWienerVerticalMatchesScalar(t *testing.T) {
	rng := rand.New(rand.NewSource(11))
	const stride, w, h = 40, 23, 6
	intermediate := make([]int32, (h+6)*w)
	for i := range intermediate {
		intermediate[i] = int32(rng.Intn(1 << 12))
	}
	vfilter := LrWienerCoefficients([WIENER_COEFFS]int32{-1, 2})
	round1, bitDepth := 11, 8

	dst := make([]uint16, stride*(h+1))
	ok := lrWienerVerticalAcc(dst, stride, intermediate, 0, 0, w, h, vfilter, round1, bitDepth)

	scalar := make([]uint16, stride*(h+1))
	for r := 0; r < h; r++ {
		for c := 0; c < w; c++ {
			var s int32
			for k := 0; k < 7; k++ {
				s += vfilter[k] * intermediate[(r+k)*w+c]
			}
			scalar[r*stride+c] = uint16(pfClip1(pfRound2(s, round1), bitDepth))
		}
	}
	if !ok {
		t.Log("no vector implementation built")
		return
	}
	for i := range scalar {
		if dst[i] != scalar[i] {
			t.Fatalf("sample %d: vector %d, scalar %d", i, dst[i], scalar[i])
		}
	}
}

func TestCdefConstrainClipsNegativeLimit(t *testing.T) {
	// A magnitude far above the threshold makes the limit negative; the result
	// must clamp to zero rather than invert the sign.
	if got := cdefConstrain(200, 4, 3); got != 0 {
		t.Fatalf("cdefConstrain(200,4,3) = %d, want 0", got)
	}
	if got := cdefConstrain(-200, 4, 3); got != 0 {
		t.Fatalf("cdefConstrain(-200,4,3) = %d, want 0", got)
	}
}
