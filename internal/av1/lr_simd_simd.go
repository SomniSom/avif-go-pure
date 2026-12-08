//go:build goexperiment.simd

package av1

import "simd"

// lrWienerHorizontalAcc applies the horizontal seven-tap of the loop
// restoration filter rows with hardware vectors.
//
// The taps are scalar broadcasts and the samples are gathered one shifted
// vector at a time, which is exactly what the scalar loop computes: seven
// products per output sample, rounded and clipped once. Nothing about the
// integer arithmetic changes, so the result is bit-identical.
func lrWienerHorizontalAcc(dst []int32, src *lrSource, x, y, w, rows int, hfilter [7]int32, round0 int, lo, hi int32) bool {
	lanes := (simd.Int32s{}).Len()
	if lanes <= 0 || w < lanes {
		return false
	}
	taps := [7]simd.Int32s{}
	for t := range taps {
		taps[t] = simd.BroadcastInt32s(hfilter[t])
	}
	loVec := simd.BroadcastInt32s(lo)
	hiVec := simd.BroadcastInt32s(hi)
	halfVec := simd.BroadcastInt32s(int32(1) << (round0 - 1))
	line := make([]int32, w+6)
	out := make([]int32, lanes)
	for r := 0; r < rows; r++ {
		for i := 0; i < w+6; i++ {
			line[i] = src.sample(x+i-3, y+r)
		}
		for c := 0; c < w; c += lanes {
			rem := w - c
			var acc simd.Int32s
			if rem >= lanes {
				for t := 0; t < 7; t++ {
					acc = acc.Add(taps[t].Mul(simd.LoadInt32s(line[c+t : c+t+lanes])))
				}
			} else {
				for t := 0; t < 7; t++ {
					part, _ := simd.LoadInt32sPart(line[c+t : c+t+rem])
					acc = acc.Add(taps[t].Mul(part))
				}
			}
			acc = acc.Add(halfVec).ShiftAllRight(uint64(round0))
			acc = acc.Max(loVec).Min(hiVec)
			if rem >= lanes {
				acc.Store(out)
				copy(dst[r*w+c:r*w+c+lanes], out)
			} else {
				acc.StorePart(out[:rem])
				copy(dst[r*w+c:r*w+c+rem], out[:rem])
			}
		}
	}
	return true
}

// lrWienerVerticalAcc applies the vertical seven-tap with hardware vectors.
func lrWienerVerticalAcc(dst []uint16, stride int, intermediate []int32, x, y, w, h int, vfilter [7]int32, round1, bitDepth int) bool {
	lanes := (simd.Int32s{}).Len()
	if lanes <= 0 || w < lanes {
		return false
	}
	taps := [7]simd.Int32s{}
	for t := range taps {
		taps[t] = simd.BroadcastInt32s(vfilter[t])
	}
	zeroVec := simd.BroadcastInt32s(0)
	halfVec := simd.BroadcastInt32s(int32(1) << (round1 - 1))
	maxVec := simd.BroadcastInt32s(int32(1)<<bitDepth - 1)
	out := make([]int32, lanes)
	for r := 0; r < h; r++ {
		for c := 0; c < w; c += lanes {
			rem := w - c
			var acc simd.Int32s
			if rem >= lanes {
				for t := 0; t < 7; t++ {
					acc = acc.Add(taps[t].Mul(simd.LoadInt32s(intermediate[(r+t)*w+c : (r+t)*w+c+lanes])))
				}
			} else {
				for t := 0; t < 7; t++ {
					part, _ := simd.LoadInt32sPart(intermediate[(r+t)*w+c : (r+t)*w+c+rem])
					acc = acc.Add(taps[t].Mul(part))
				}
			}
			acc = acc.Add(halfVec).ShiftAllRight(uint64(round1))
			acc = acc.Max(zeroVec).Min(maxVec)
			if rem >= lanes {
				acc.Store(out)
			} else {
				acc.StorePart(out[:rem])
			}
			base := (y+r)*stride + x + c
			for k := 0; k < rem && k < lanes; k++ {
				dst[base+k] = uint16(out[k])
			}
		}
	}
	return true
}
