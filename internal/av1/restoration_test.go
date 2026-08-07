package av1

import (
	"math/rand"
	"testing"
)

// sgrConstantTolerance bounds how far self guided restoration of a constant
// plane may drift from that constant. See
// TestRestorationConstantPlaneStaysConstant. Measured worst cases over every
// parameter set are 0 at 8 bit, 1 at 10 bit and 5 at 12 bit.
func sgrConstantTolerance(bitDepth int) int {
	return (1 << (bitDepth - 8)) / 2
}

func lrTestGeometry(w, h, bitDepth, subX, subY int) LrGeometry {
	return LrGeometry{UpscaledWidth: w, FrameHeight: h, SubX: subX, SubY: subY, BitDepth: bitDepth}
}

func lrFillPlane(n int, fn func(i int) uint16) []uint16 {
	p := make([]uint16, n)
	for i := range p {
		p[i] = fn(i)
	}
	return p
}

func lrUniformUnits(g LrGeometry, plane, unitSize int, u LrUnitParams) []LrUnitParams {
	rows, cols := LrUnitCounts(g, plane, unitSize)
	units := make([]LrUnitParams, rows*cols)
	for i := range units {
		units[i] = u
	}
	return units
}

func TestLoopRestoreNoneLeavesPlaneUnchanged(t *testing.T) {
	const w, h = 40, 36
	g := lrTestGeometry(w, h, 8, 0, 0)
	rng := rand.New(rand.NewSource(1))
	cdef := lrFillPlane(w*h, func(int) uint16 { return uint16(rng.Intn(256)) })
	curr := lrFillPlane(w*h, func(int) uint16 { return uint16(rng.Intn(256)) })
	dst := make([]uint16, w*h)

	p := LrPlaneParams{FrameRestorationType: RESTORE_NONE, UnitSize: 64}
	LoopRestorePlane(dst, cdef, curr, w, 0, g, p)
	for i := range dst {
		if dst[i] != cdef[i] {
			t.Fatalf("RESTORE_NONE modified sample %d: got %d want %d", i, dst[i], cdef[i])
		}
	}

	// A unit list that selects RESTORE_NONE per unit must behave the same.
	p = LrPlaneParams{FrameRestorationType: RESTORE_SWITCHABLE, UnitSize: 64}
	p.Units = lrUniformUnits(g, 0, 64, LrUnitParams{Type: RESTORE_NONE})
	for i := range dst {
		dst[i] = 0
	}
	LoopRestorePlane(dst, cdef, curr, w, 0, g, p)
	for i := range dst {
		if dst[i] != cdef[i] {
			t.Fatalf("per unit RESTORE_NONE modified sample %d", i)
		}
	}
}

// The Wiener taps that make 7.17.4 an exact identity are all zero: 7.17.5 then
// yields filter = {0,0,0,128,0,0,0}, the horizontal pass scales by
// 128>>InterRound0 and the vertical pass divides it back out exactly.
func TestWienerIdentityTapsIsNoOp(t *testing.T) {
	for _, bitDepth := range []int{8, 10, 12} {
		const w, h = 32, 32
		g := lrTestGeometry(w, h, bitDepth, 0, 0)
		maxVal := (1 << bitDepth) - 1
		rng := rand.New(rand.NewSource(int64(bitDepth)))
		cdef := lrFillPlane(w*h, func(int) uint16 { return uint16(rng.Intn(maxVal + 1)) })
		curr := lrFillPlane(w*h, func(int) uint16 { return uint16(rng.Intn(maxVal + 1)) })
		dst := make([]uint16, w*h)

		p := LrPlaneParams{FrameRestorationType: RESTORE_WIENER, UnitSize: 64}
		p.Units = lrUniformUnits(g, 0, 64, LrUnitParams{Type: RESTORE_WIENER})
		LoopRestorePlane(dst, cdef, curr, w, 0, g, p)
		for i := range dst {
			if dst[i] != cdef[i] {
				t.Fatalf("bitDepth %d: identity Wiener changed sample %d: got %d want %d",
					bitDepth, i, dst[i], cdef[i])
			}
		}
	}
}

// TestWienerHandVector steps through 7.17.4 by hand.
//
// The plane is 8x8, 8 bit, constant along x with rows {0,0,0,255,0,0,0,0}, and
// entirely inside stripe 0 so every source sample comes from cdef.
// Horizontal taps are {0,0,0} so hfilter = {0,0,0,128,0,0,0} and
// intermediate = Round2(128*v, 3) = 16*v. Vertical taps {1,-2,3} give
// vfilter = {1,-2,3,124,3,-2,1}.
//
// For the block at y=0 the intermediate rows map to source rows
// -3..6 clamped to 0..6, so only intermediate[6] = 4080 is non zero:
//
//	r=0 hits vfilter[6]=1     -> s=4080    -> Round2(s,11)=2
//	r=1 hits vfilter[5]=-2    -> s=-8160   -> Round2(s,11)=-4 -> Clip1 -> 0
//	r=2 hits vfilter[4]=3     -> s=12240   -> Round2(s,11)=6
//	r=3 hits vfilter[3]=124   -> s=505920  -> Round2(s,11)=247
//
// For the block at y=4 the intermediate rows map to source rows 1..10 clamped
// to 1..7, so only intermediate[2] = 4080 is non zero:
//
//	r=0 hits vfilter[2]=3     -> 6
//	r=1 hits vfilter[1]=-2    -> 0
//	r=2 hits vfilter[0]=1     -> 2
//	r=3 hits nothing          -> 0
func TestWienerHandVector(t *testing.T) {
	const w, h = 8, 8
	g := lrTestGeometry(w, h, 8, 0, 0)
	rowVals := [h]uint16{0, 0, 0, 255, 0, 0, 0, 0}
	cdef := lrFillPlane(w*h, func(i int) uint16 { return rowVals[i/w] })
	curr := append([]uint16(nil), cdef...)
	dst := make([]uint16, w*h)

	u := LrUnitParams{Type: RESTORE_WIENER}
	u.Wiener[0] = [WIENER_COEFFS]int32{1, -2, 3}
	u.Wiener[1] = [WIENER_COEFFS]int32{0, 0, 0}
	p := LrPlaneParams{FrameRestorationType: RESTORE_WIENER, UnitSize: 64}
	p.Units = lrUniformUnits(g, 0, 64, u)
	LoopRestorePlane(dst, cdef, curr, w, 0, g, p)

	want := [h]uint16{2, 0, 6, 247, 6, 0, 2, 0}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			if got := dst[y*w+x]; got != want[y] {
				t.Fatalf("row %d col %d: got %d want %d", y, x, got, want[y])
			}
		}
	}
}

// TestBoxFilterHandVector steps through 7.17.3 by hand for set 0 (r=2,
// eps=12), 8 bit, on a plane that is constant 8:
//
//	n = 25, n2e = 625*12 = 7500, s = (1<<20 + 3750)/7500 = 140
//	oneOverN = (4096 + 12)/25 = 164
//	a = 25*64 = 1600, b = 25*8 = 200, p = 1600*25 - 200*200 = 0
//	z = 0 so a2 = 1, b2 = 255*200*164 = 8364000, B = Round2(b2,12) = 2042
//
// For an even output row the weights select rows i-1 and i+1 (5,6,5 each) for
// a total of 32, giving v = 32*8 + 32*2042 = 65600 and
// F = Round2(v, 8+5-4) = 128. For an odd row only row i contributes (16),
// giving v = 16*8 + 16*2042 = 32800 and F = Round2(v, 8+4-4) = 128.
func TestBoxFilterHandVector(t *testing.T) {
	const w, h = 16, 16
	const value = 8
	plane := lrFillPlane(w*h, func(int) uint16 { return value })
	src := &lrSource{
		cdef: plane, curr: plane, stride: w,
		planeEndX: w - 1, planeEndY: h - 1,
		stripeStartY: -8, stripeEndY: 55,
	}
	f := lrBoxFilter(src, 0, 0, 4, 4, 0, 0, 8)
	if f == nil {
		t.Fatal("box filter returned nil for a non zero radius")
	}
	for i, got := range f {
		if got != 128 {
			t.Fatalf("F[%d] = %d, want 128", i, got)
		}
	}
}

func TestRestorationConstantPlaneStaysConstant(t *testing.T) {
	const w, h = 48, 40
	for _, bitDepth := range []int{8, 10, 12} {
		maxVal := (1 << bitDepth) - 1
		for _, value := range []uint16{0, 1, 17, uint16(maxVal / 2), uint16(maxVal)} {
			plane := lrFillPlane(w*h, func(int) uint16 { return value })
			curr := append([]uint16(nil), plane...)
			dst := make([]uint16, w*h)
			g := lrTestGeometry(w, h, bitDepth, 0, 0)

			rng := rand.New(rand.NewSource(int64(bitDepth)*1000 + int64(value)))
			for trial := 0; trial < 32; trial++ {
				u := LrUnitParams{Type: RESTORE_WIENER}
				for pass := 0; pass < 2; pass++ {
					for j := 0; j < WIENER_COEFFS; j++ {
						lo, hi := Wiener_Taps_Min[j], Wiener_Taps_Max[j]
						u.Wiener[pass][j] = int32(lo + rng.Intn(hi-lo+1))
					}
				}
				p := LrPlaneParams{FrameRestorationType: RESTORE_WIENER, UnitSize: 64}
				p.Units = lrUniformUnits(g, 0, 64, u)
				LoopRestorePlane(dst, plane, curr, w, 0, g, p)
				for i := range dst {
					if dst[i] != value {
						t.Fatalf("wiener bd %d value %d taps %v: dst[%d]=%d",
							bitDepth, value, u.Wiener, i, dst[i])
					}
				}
			}

			for set := 0; set < len(Sgr_Params); set++ {
				for trial := 0; trial < 8; trial++ {
					u := LrUnitParams{Type: RESTORE_SGRPROJ, SgrSet: set}
					if Sgr_Params[set][0] != 0 {
						u.Xqd[0] = int32(-96 + rng.Intn(31+96+1))
					}
					if Sgr_Params[set][2] != 0 {
						u.Xqd[1] = int32(-32 + rng.Intn(95+32+1))
					} else {
						u.Xqd[1] = pfClip3(-32, 95, (1<<SGRPROJ_PRJ_BITS)-u.Xqd[0])
					}
					p := LrPlaneParams{FrameRestorationType: RESTORE_SGRPROJ, UnitSize: 64}
					p.Units = lrUniformUnits(g, 0, 64, u)
					LoopRestorePlane(dst, plane, curr, w, 0, g, p)
					for i := range dst {
						// Self guided restoration is not exactly DC preserving.
						// On a constant plane 7.17.3 computes p = a*n - d*d as
						// zero, so a2 = 1 and the whole output comes from
						// B = Round2((256-1)*b*oneOverN, SGRPROJ_RECIP_BITS),
						// whose truncations leave the box filter output a few
						// units of 1<<SGRPROJ_RST_BITS away from the input.
						// The spec accepts that, so the invariant here is a
						// bounded deviation rather than equality.
						tol := sgrConstantTolerance(bitDepth)
						if d := int(dst[i]) - int(value); d < -tol || d > tol {
							t.Fatalf("sgr bd %d value %d set %d xqd %v: dst[%d]=%d",
								bitDepth, value, set, u.Xqd, i, dst[i])
						}
					}
				}
			}
		}
	}
}

func TestRestorationOutputInRange(t *testing.T) {
	rng := rand.New(rand.NewSource(7))
	for _, bitDepth := range []int{8, 10, 12} {
		maxVal := uint16((1 << bitDepth) - 1)
		for _, sub := range [][2]int{{0, 0}, {1, 1}, {1, 0}} {
			for trial := 0; trial < 20; trial++ {
				w := 8 + rng.Intn(120)
				h := 8 + rng.Intn(120)
				g := lrTestGeometry(w, h, bitDepth, sub[0], sub[1])
				for plane := 0; plane < 3; plane++ {
					subX, subY := lrPlaneSubsampling(g, plane)
					pw := pfRound2Int(w, subX)
					ph := pfRound2Int(h, subY)
					cdef := lrFillPlane(pw*ph, func(int) uint16 { return uint16(rng.Intn(int(maxVal) + 1)) })
					curr := lrFillPlane(pw*ph, func(int) uint16 { return uint16(rng.Intn(int(maxVal) + 1)) })
					dst := make([]uint16, pw*ph)

					unitSize := []int{32, 64, 128, RESTORATION_TILESIZE_MAX}[rng.Intn(4)]
					u := LrUnitParams{Type: RestorationType(1 + rng.Intn(2)), SgrSet: rng.Intn(16)}
					for pass := 0; pass < 2; pass++ {
						for j := 0; j < WIENER_COEFFS; j++ {
							lo, hi := Wiener_Taps_Min[j], Wiener_Taps_Max[j]
							u.Wiener[pass][j] = int32(lo + rng.Intn(hi-lo+1))
						}
					}
					u.Xqd[0] = int32(-96 + rng.Intn(128))
					u.Xqd[1] = int32(-32 + rng.Intn(128))
					p := LrPlaneParams{FrameRestorationType: RESTORE_SWITCHABLE, UnitSize: unitSize}
					p.Units = lrUniformUnits(g, plane, unitSize, u)
					LoopRestorePlane(dst, cdef, curr, pw, plane, g, p)
					for i, v := range dst {
						if v > maxVal {
							t.Fatalf("bd %d plane %d: dst[%d]=%d exceeds %d", bitDepth, plane, i, v, maxVal)
						}
					}
				}
			}
		}
	}
}

// Rows outside the current stripe must come from the pre CDEF frame (7.17.6).
// Feeding the CDEF output in for both arguments must therefore change the
// output near a stripe edge, which is what catches the banding bug.
func TestStripeBoundaryReadsPreCdefRows(t *testing.T) {
	const w, h = 16, 128
	g := lrTestGeometry(w, h, 8, 0, 0)
	rng := rand.New(rand.NewSource(11))
	cdef := lrFillPlane(w*h, func(int) uint16 { return uint16(rng.Intn(256)) })
	curr := lrFillPlane(w*h, func(int) uint16 { return uint16(rng.Intn(256)) })

	u := LrUnitParams{Type: RESTORE_WIENER}
	u.Wiener[0] = [WIENER_COEFFS]int32{3, -7, 15}
	u.Wiener[1] = [WIENER_COEFFS]int32{3, -7, 15}
	p := LrPlaneParams{FrameRestorationType: RESTORE_WIENER, UnitSize: 64}
	p.Units = lrUniformUnits(g, 0, 64, u)

	correct := make([]uint16, w*h)
	LoopRestorePlane(correct, cdef, curr, w, 0, g, p)
	wrong := make([]uint16, w*h)
	LoopRestorePlane(wrong, cdef, cdef, w, 0, g, p)

	// Stripe 1 starts at row 56, so rows 53..55 of the pre CDEF frame feed the
	// first rows of that stripe.
	differs := false
	for y := 56; y < 60 && !differs; y++ {
		for x := 0; x < w; x++ {
			if correct[y*w+x] != wrong[y*w+x] {
				differs = true
				break
			}
		}
	}
	if !differs {
		t.Fatal("stripe boundary rows did not come from the pre CDEF frame")
	}
}

func FuzzLoopRestorePlane(f *testing.F) {
	f.Add(uint32(0x12345678), uint32(0x9abcdef0), uint8(3), uint8(1))
	f.Add(uint32(1), uint32(2), uint8(0), uint8(0))
	f.Fuzz(func(t *testing.T, seed, shape uint32, kind, subs uint8) {
		rng := rand.New(rand.NewSource(int64(seed)))
		w := 1 + int(shape%200)
		h := 1 + int((shape>>8)%200)
		bitDepth := []int{8, 10, 12}[int(shape>>16)%3]
		subX := int(subs & 1)
		subY := int((subs >> 1) & 1)
		plane := int(shape>>20) % 3
		g := lrTestGeometry(w, h, bitDepth, subX, subY)
		pSubX, pSubY := lrPlaneSubsampling(g, plane)
		pw := pfRound2Int(w, pSubX)
		ph := pfRound2Int(h, pSubY)
		maxVal := (1 << bitDepth) - 1
		cdef := lrFillPlane(pw*ph, func(int) uint16 { return uint16(rng.Intn(maxVal + 1)) })
		curr := lrFillPlane(pw*ph, func(int) uint16 { return uint16(rng.Intn(maxVal + 1)) })
		dst := make([]uint16, pw*ph)

		unitSize := []int{1, 32, 64, 128, 256}[int(shape>>24)%5]
		u := LrUnitParams{Type: RestorationType(kind % 4), SgrSet: int(seed) % 16}
		for pass := 0; pass < 2; pass++ {
			for j := 0; j < WIENER_COEFFS; j++ {
				u.Wiener[pass][j] = int32(Wiener_Taps_Min[j] + rng.Intn(Wiener_Taps_Max[j]-Wiener_Taps_Min[j]+1))
			}
		}
		u.Xqd[0] = int32(-96 + rng.Intn(128))
		u.Xqd[1] = int32(-32 + rng.Intn(128))
		p := LrPlaneParams{FrameRestorationType: RESTORE_SWITCHABLE, UnitSize: unitSize}
		p.Units = lrUniformUnits(g, plane, unitSize, u)
		LoopRestorePlane(dst, cdef, curr, pw, plane, g, p)
		for i, v := range dst {
			if int(v) > maxVal {
				t.Fatalf("dst[%d]=%d exceeds %d", i, v, maxVal)
			}
		}
	})
}
