package av1

import (
	"math/rand"
	"testing"
)

func fgTestParams(rng *rand.Rand) FilmGrainParams {
	p := FilmGrainParams{
		ApplyGrain:            true,
		UpdateGrain:           true,
		GrainSeed:             uint16(rng.Intn(1 << 16)),
		NumYPoints:            2 + rng.Intn(6),
		NumCbPoints:           2 + rng.Intn(4),
		NumCrPoints:           2 + rng.Intn(4),
		GrainScalingMinus8:    rng.Intn(4),
		ArCoeffLag:            rng.Intn(4),
		ArCoeffShiftMinus6:    rng.Intn(4),
		GrainScaleShift:       rng.Intn(4),
		CbMult:                int32(rng.Intn(256)),
		CbLumaMult:            int32(rng.Intn(256)),
		CbOffset:              int32(rng.Intn(512)),
		CrMult:                int32(rng.Intn(256)),
		CrLumaMult:            int32(rng.Intn(256)),
		CrOffset:              int32(rng.Intn(512)),
		OverlapFlag:           rng.Intn(2) == 1,
		ClipToRestrictedRange: rng.Intn(2) == 1,
	}
	fgFillPoints(rng, p.NumYPoints, &p.PointYValue, &p.PointYScaling)
	var cbV, cbS [fgMaxYPoints]int32
	fgFillPoints(rng, p.NumCbPoints, &cbV, &cbS)
	var crV, crS [fgMaxYPoints]int32
	fgFillPoints(rng, p.NumCrPoints, &crV, &crS)
	copy(p.PointCbValue[:], cbV[:fgMaxUVPoints])
	copy(p.PointCbScaling[:], cbS[:fgMaxUVPoints])
	copy(p.PointCrValue[:], crV[:fgMaxUVPoints])
	copy(p.PointCrScaling[:], crS[:fgMaxUVPoints])
	for i := range p.ArCoeffsYPlus128 {
		p.ArCoeffsYPlus128[i] = int32(rng.Intn(256))
	}
	for i := range p.ArCoeffsCbPlus128 {
		p.ArCoeffsCbPlus128[i] = int32(rng.Intn(256))
		p.ArCoeffsCrPlus128[i] = int32(rng.Intn(256))
	}
	return p
}

// 6.8.20 requires strictly increasing point values.
func fgFillPoints(rng *rand.Rand, n int, values, scalings *[fgMaxYPoints]int32) {
	v := int32(0)
	for i := 0; i < n; i++ {
		values[i] = v
		scalings[i] = int32(rng.Intn(256))
		v += 1 + int32(rng.Intn(255/(n+1)+1))
		if v > 255 {
			v = 255
		}
	}
}

func fgAllocFrame(f FilmGrainFrame, rng *rand.Rand) (y, u, v []uint16, strideY, strideUV int) {
	maxVal := (1 << f.BitDepth) - 1
	strideY = f.W
	y = lrFillPlane(strideY*f.H, func(int) uint16 { return uint16(rng.Intn(maxVal + 1)) })
	if f.NumPlanes > 1 {
		cw := (f.W + f.SubX) >> f.SubX
		ch := (f.H + f.SubY) >> f.SubY
		strideUV = cw
		u = lrFillPlane(strideUV*ch, func(int) uint16 { return uint16(rng.Intn(maxVal + 1)) })
		v = lrFillPlane(strideUV*ch, func(int) uint16 { return uint16(rng.Intn(maxVal + 1)) })
	}
	return
}

func fgEqual(a, b []uint16) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestFilmGrainWithNoPointsIsNoOp(t *testing.T) {
	for _, bitDepth := range []int{8, 10, 12} {
		f := FilmGrainFrame{W: 67, H: 43, SubX: 1, SubY: 1, NumPlanes: 3, BitDepth: bitDepth}
		rng := rand.New(rand.NewSource(int64(bitDepth)))
		y, u, v, sy, suv := fgAllocFrame(f, rng)
		origY := append([]uint16(nil), y...)
		origU := append([]uint16(nil), u...)
		origV := append([]uint16(nil), v...)

		p := fgTestParams(rng)
		p.NumYPoints = 0
		p.NumCbPoints = 0
		p.NumCrPoints = 0
		p.ChromaScalingFromLuma = false
		AddFilmGrain(y, u, v, sy, suv, f, p)

		if !fgEqual(y, origY) || !fgEqual(u, origU) || !fgEqual(v, origV) {
			t.Fatalf("bitDepth %d: film grain with no scaling points modified the frame", bitDepth)
		}
	}
}

func TestFilmGrainNotAppliedWhenApplyGrainClear(t *testing.T) {
	f := FilmGrainFrame{W: 32, H: 32, NumPlanes: 1, BitDepth: 8}
	rng := rand.New(rand.NewSource(2))
	y, _, _, sy, _ := fgAllocFrame(f, rng)
	orig := append([]uint16(nil), y...)
	p := fgTestParams(rng)
	p.ApplyGrain = false
	AddFilmGrain(y, nil, nil, sy, 0, f, p)
	if !fgEqual(y, orig) {
		t.Fatal("apply_grain equal to 0 still modified the frame")
	}
}

func TestFilmGrainIsDeterministic(t *testing.T) {
	f := FilmGrainFrame{W: 96, H: 70, SubX: 1, SubY: 1, NumPlanes: 3, BitDepth: 10}
	rng := rand.New(rand.NewSource(13))
	p := fgTestParams(rng)
	p.OverlapFlag = true

	base := rand.New(rand.NewSource(99))
	y0, u0, v0, sy, suv := fgAllocFrame(f, base)
	y1 := append([]uint16(nil), y0...)
	u1 := append([]uint16(nil), u0...)
	v1 := append([]uint16(nil), v0...)
	origY := append([]uint16(nil), y0...)

	AddFilmGrain(y0, u0, v0, sy, suv, f, p)
	AddFilmGrain(y1, u1, v1, sy, suv, f, p)
	if !fgEqual(y0, y1) || !fgEqual(u0, u1) || !fgEqual(v0, v1) {
		t.Fatal("the same seed and parameters produced different output")
	}
	if fgEqual(y0, origY) {
		t.Fatal("film grain left the luma plane unchanged")
	}

	y2 := append([]uint16(nil), origY...)
	u2 := append([]uint16(nil), u1...)
	v2 := append([]uint16(nil), v1...)
	p2 := p
	p2.GrainSeed = p.GrainSeed ^ 0x5a5a
	AddFilmGrain(y2, u2, v2, sy, suv, f, p2)
	if fgEqual(y0, y2) {
		t.Fatal("different seeds produced identical luma output")
	}
}

func TestLumaGrainTemplateStatistics(t *testing.T) {
	for _, bitDepth := range []int{8, 10, 12} {
		f := FilmGrainFrame{W: 64, H: 64, NumPlanes: 1, BitDepth: bitDepth}
		rng := rand.New(rand.NewSource(int64(bitDepth) * 31))
		p := fgTestParams(rng)
		p.NumYPoints = 4
		// A zero lag AR filter leaves the raw Gaussian template in place, so
		// the statistics test the white noise generation of 7.18.3.3.
		p.ArCoeffLag = 0

		var s filmGrainState
		s.randomRegister = p.GrainSeed
		s.grainCenter = int32(128 << (bitDepth - 8))
		s.grainMin = -s.grainCenter
		s.grainMax = int32(256<<(bitDepth-8)) - 1 - s.grainCenter
		s.generateGrain(f, p, 1, 0, 0)

		var sum int64
		for _, g := range s.lumaGrain {
			if g < s.grainMin || g > s.grainMax {
				t.Fatalf("bitDepth %d: grain %d outside [%d, %d]", bitDepth, g, s.grainMin, s.grainMax)
			}
			sum += int64(g)
		}
		mean := sum / int64(len(s.lumaGrain))
		// Gaussian_Sequence is zero mean; the template is 82x73 samples so the
		// sample mean stays small.
		if mean < -8 || mean > 8 {
			t.Fatalf("bitDepth %d: luma grain mean %d is not near zero", bitDepth, mean)
		}
	}
}

func TestFilmGrainOutputInRange(t *testing.T) {
	rng := rand.New(rand.NewSource(17))
	for _, bitDepth := range []int{8, 10, 12} {
		maxVal := uint16((1 << bitDepth) - 1)
		for _, sub := range [][2]int{{0, 0}, {1, 1}, {1, 0}} {
			for trial := 0; trial < 8; trial++ {
				f := FilmGrainFrame{
					W: 1 + rng.Intn(140), H: 1 + rng.Intn(140),
					SubX: sub[0], SubY: sub[1], NumPlanes: 3, BitDepth: bitDepth,
					MatrixCoefficientsIsIdentity: rng.Intn(2) == 1,
				}
				p := fgTestParams(rng)
				p.ChromaScalingFromLuma = rng.Intn(2) == 1
				y, u, v, sy, suv := fgAllocFrame(f, rng)
				AddFilmGrain(y, u, v, sy, suv, f, p)
				for _, plane := range [][]uint16{y, u, v} {
					for i, s := range plane {
						if s > maxVal {
							t.Fatalf("bd %d: sample %d = %d exceeds %d", bitDepth, i, s, maxVal)
						}
					}
				}
				if p.ClipToRestrictedRange {
					minValue := uint16(16 << (bitDepth - 8))
					maxLuma := uint16(235 << (bitDepth - 8))
					if p.NumYPoints > 0 {
						for i, s := range y {
							if s < minValue || s > maxLuma {
								t.Fatalf("bd %d: restricted luma %d = %d outside [%d, %d]",
									bitDepth, i, s, minValue, maxLuma)
							}
						}
					}
				}
			}
		}
	}
}

func FuzzAddFilmGrain(f *testing.F) {
	f.Add(uint32(0xfeedface), uint32(0x00400040), uint8(3))
	f.Add(uint32(0), uint32(0x00010001), uint8(0))
	f.Fuzz(func(t *testing.T, seed, shape uint32, subs uint8) {
		rng := rand.New(rand.NewSource(int64(seed)))
		bitDepth := []int{8, 10, 12}[int(shape>>24)%3]
		frame := FilmGrainFrame{
			W: 1 + int(shape&0xff), H: 1 + int((shape>>8)&0xff),
			SubX: int(subs & 1), SubY: int((subs >> 1) & 1),
			NumPlanes: []int{1, 3}[int(subs>>2)&1], BitDepth: bitDepth,
			MatrixCoefficientsIsIdentity: subs&8 != 0,
		}
		p := fgTestParams(rng)
		p.ChromaScalingFromLuma = subs&16 != 0
		y, u, v, sy, suv := fgAllocFrame(frame, rng)
		AddFilmGrain(y, u, v, sy, suv, frame, p)
		maxVal := uint16((1 << bitDepth) - 1)
		for _, plane := range [][]uint16{y, u, v} {
			for i, s := range plane {
				if s > maxVal {
					t.Fatalf("sample %d = %d exceeds %d", i, s, maxVal)
				}
			}
		}
	})
}
