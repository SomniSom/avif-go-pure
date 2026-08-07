package av1

import "github.com/SeriousBug/avif-go-pure/internal/av1/tables"

// Film grain synthesis, section 7.18.3.

// Array sizes implied by 5.9.30: at most 14 luma and 10 chroma scaling points,
// and 2*lag*(lag+1) luma AR coefficients at lag 3, plus one extra chroma
// coefficient for the luma correlation term.
const (
	fgMaxYPoints      = 14
	fgMaxUVPoints     = 10
	fgMaxArCoeffsY    = 24
	fgMaxArCoeffsUV   = 25
	fgLumaGrainW      = 82
	fgLumaGrainH      = 73
	fgScalingLutSize  = 256
	fgStripeLumaRows  = 34
	fgStripeLumaShift = 5
)

// FilmGrainParams mirrors the film_grain_params() syntax of section 5.9.30.
// Fields keep the spec's names so 7.18.3 can be read against them directly;
// the "plus 128" coefficient arrays are stored unbiased exactly as coded.
type FilmGrainParams struct {
	ApplyGrain bool
	GrainSeed  uint16
	// UpdateGrain is 1 for every key frame; when it is false the header copies
	// the remaining fields from the reference at FilmGrainParamsRefIdx and
	// keeps only the freshly read GrainSeed. Neither field affects synthesis.
	UpdateGrain           bool
	FilmGrainParamsRefIdx int

	NumYPoints    int
	PointYValue   [fgMaxYPoints]int32
	PointYScaling [fgMaxYPoints]int32

	ChromaScalingFromLuma bool

	NumCbPoints    int
	PointCbValue   [fgMaxUVPoints]int32
	PointCbScaling [fgMaxUVPoints]int32

	NumCrPoints    int
	PointCrValue   [fgMaxUVPoints]int32
	PointCrScaling [fgMaxUVPoints]int32

	GrainScalingMinus8 int
	ArCoeffLag         int
	ArCoeffsYPlus128   [fgMaxArCoeffsY]int32
	ArCoeffsCbPlus128  [fgMaxArCoeffsUV]int32
	ArCoeffsCrPlus128  [fgMaxArCoeffsUV]int32
	ArCoeffShiftMinus6 int
	GrainScaleShift    int

	CbMult     int32
	CbLumaMult int32
	CbOffset   int32
	CrMult     int32
	CrLumaMult int32
	CrOffset   int32

	OverlapFlag           bool
	ClipToRestrictedRange bool
}

// FilmGrainFrame describes the output frame the grain is added to.
type FilmGrainFrame struct {
	// W and H are the frame width and height in luma samples.
	W, H int
	// SubX and SubY are subsampling_x and subsampling_y.
	SubX, SubY int
	// NumPlanes is 1 for a monochrome stream, otherwise 3.
	NumPlanes int
	BitDepth  int
	// MatrixCoefficientsIsIdentity is matrix_coefficients == MC_IDENTITY. It
	// only widens the chroma clip when ClipToRestrictedRange is set.
	MatrixCoefficientsIsIdentity bool
}

// filmGrainState is the derived state of 7.18.3.1.
type filmGrainState struct {
	randomRegister uint16
	grainCenter    int32
	grainMin       int32
	grainMax       int32

	lumaGrain []int32
	cbGrain   []int32
	crGrain   []int32
	chromaW   int
	chromaH   int

	scalingLut [3][fgScalingLutSize]int32
}

// getRandomNumber is the random number process of 7.18.3.2.
func (s *filmGrainState) getRandomNumber(bits int) int32 {
	r := s.randomRegister
	bit := ((r >> 0) ^ (r >> 1) ^ (r >> 3) ^ (r >> 12)) & 1
	r = (r >> 1) | (bit << 15)
	s.randomRegister = r
	return int32((r >> (16 - uint(bits))) & ((1 << uint(bits)) - 1))
}

// AddFilmGrain implements the film grain synthesis process of section 7.18.3,
// modifying OutY, OutU and OutV in place.
//
// 7.18.1 applies film grain to the frame being output, after it has been
// copied out of the reconstruction. The buffers passed here must therefore be
// an output copy: grain must never feed back into CurrFrame or any reference
// frame.
//
// outU and outV may be nil when NumPlanes is 1.
func AddFilmGrain(outY, outU, outV []uint16, strideY, strideUV int, f FilmGrainFrame, p FilmGrainParams) {
	if !p.ApplyGrain || f.W <= 0 || f.H <= 0 || strideY <= 0 {
		return
	}
	if f.BitDepth != 8 && f.BitDepth != 10 && f.BitDepth != 12 {
		return
	}
	if f.W > strideY || len(outY) < (f.H-1)*strideY+f.W {
		return
	}
	numPlanes := f.NumPlanes
	if numPlanes != 1 && numPlanes != 3 {
		return
	}
	subX, subY := 0, 0
	if numPlanes > 1 {
		subX, subY = f.SubX, f.SubY
		if subX < 0 || subX > 1 || subY < 0 || subY > 1 {
			return
		}
		cw := (f.W + subX) >> subX
		ch := (f.H + subY) >> subY
		if strideUV <= 0 || cw > strideUV {
			return
		}
		if len(outU) < (ch-1)*strideUV+cw || len(outV) < (ch-1)*strideUV+cw {
			return
		}
	}
	if p.ArCoeffLag < 0 || p.ArCoeffLag > 3 {
		return
	}
	if p.NumYPoints < 0 || p.NumYPoints > fgMaxYPoints ||
		p.NumCbPoints < 0 || p.NumCbPoints > fgMaxUVPoints ||
		p.NumCrPoints < 0 || p.NumCrPoints > fgMaxUVPoints {
		return
	}

	var s filmGrainState
	s.randomRegister = p.GrainSeed
	s.grainCenter = int32(128 << (f.BitDepth - 8))
	s.grainMin = -s.grainCenter
	s.grainMax = int32(256<<(f.BitDepth-8)) - 1 - s.grainCenter

	s.generateGrain(f, p, numPlanes, subX, subY)
	s.initScalingLut(p, numPlanes)
	s.addNoise(outY, outU, outV, strideY, strideUV, f, p, numPlanes, subX, subY)
}

// generateGrain is the generate grain process of 7.18.3.3.
func (s *filmGrainState) generateGrain(f FilmGrainFrame, p FilmGrainParams, numPlanes, subX, subY int) {
	bitDepth := f.BitDepth
	s.lumaGrain = make([]int32, fgLumaGrainW*fgLumaGrainH)

	shift := 12 - bitDepth + p.GrainScaleShift
	for y := 0; y < fgLumaGrainH; y++ {
		for x := 0; x < fgLumaGrainW; x++ {
			var g int32
			if p.NumYPoints > 0 {
				g = int32(tables.Gaussian_Sequence[s.getRandomNumber(11)])
			}
			s.lumaGrain[y*fgLumaGrainW+x] = pfRound2(g, shift)
		}
	}

	arShift := p.ArCoeffShiftMinus6 + 6
	lag := p.ArCoeffLag
	for y := 3; y < fgLumaGrainH; y++ {
		for x := 3; x < fgLumaGrainW-3; x++ {
			var acc int32
			pos := 0
			for deltaRow := -lag; deltaRow <= 0; deltaRow++ {
				for deltaCol := -lag; deltaCol <= lag; deltaCol++ {
					if deltaRow == 0 && deltaCol == 0 {
						break
					}
					c := p.ArCoeffsYPlus128[pos] - 128
					acc += s.lumaGrain[(y+deltaRow)*fgLumaGrainW+(x+deltaCol)] * c
					pos++
				}
			}
			v := s.lumaGrain[y*fgLumaGrainW+x] + pfRound2(acc, arShift)
			s.lumaGrain[y*fgLumaGrainW+x] = pfClip3(s.grainMin, s.grainMax, v)
		}
	}

	if numPlanes == 1 {
		return
	}

	s.chromaW = 82
	if subX != 0 {
		s.chromaW = 44
	}
	s.chromaH = 73
	if subY != 0 {
		s.chromaH = 38
	}
	cw, ch := s.chromaW, s.chromaH
	s.cbGrain = make([]int32, cw*ch)
	s.crGrain = make([]int32, cw*ch)

	s.randomRegister = p.GrainSeed ^ 0xb524
	for y := 0; y < ch; y++ {
		for x := 0; x < cw; x++ {
			var g int32
			if p.NumCbPoints > 0 || p.ChromaScalingFromLuma {
				g = int32(tables.Gaussian_Sequence[s.getRandomNumber(11)])
			}
			s.cbGrain[y*cw+x] = pfRound2(g, shift)
		}
	}
	s.randomRegister = p.GrainSeed ^ 0x49d8
	for y := 0; y < ch; y++ {
		for x := 0; x < cw; x++ {
			var g int32
			if p.NumCrPoints > 0 || p.ChromaScalingFromLuma {
				g = int32(tables.Gaussian_Sequence[s.getRandomNumber(11)])
			}
			s.crGrain[y*cw+x] = pfRound2(g, shift)
		}
	}

	for y := 3; y < ch; y++ {
		for x := 3; x < cw-3; x++ {
			var s0, s1 int32
			pos := 0
			for deltaRow := -lag; deltaRow <= 0; deltaRow++ {
				for deltaCol := -lag; deltaCol <= lag; deltaCol++ {
					c0 := p.ArCoeffsCbPlus128[pos] - 128
					c1 := p.ArCoeffsCrPlus128[pos] - 128
					if deltaRow == 0 && deltaCol == 0 {
						// The centre tap correlates the chroma grain with the
						// co-located (subsampling averaged) luma grain.
						if p.NumYPoints > 0 {
							var luma int32
							lumaX := ((x - 3) << subX) + 3
							lumaY := ((y - 3) << subY) + 3
							for i := 0; i <= subY; i++ {
								for j := 0; j <= subX; j++ {
									luma += s.lumaGrain[(lumaY+i)*fgLumaGrainW+(lumaX+j)]
								}
							}
							luma = pfRound2(luma, subX+subY)
							s0 += luma * c0
							s1 += luma * c1
						}
						break
					}
					s0 += s.cbGrain[(y+deltaRow)*cw+(x+deltaCol)] * c0
					s1 += s.crGrain[(y+deltaRow)*cw+(x+deltaCol)] * c1
					pos++
				}
			}
			s.cbGrain[y*cw+x] = pfClip3(s.grainMin, s.grainMax, s.cbGrain[y*cw+x]+pfRound2(s0, arShift))
			s.crGrain[y*cw+x] = pfClip3(s.grainMin, s.grainMax, s.crGrain[y*cw+x]+pfRound2(s1, arShift))
		}
	}
}

func fgGetX(p FilmGrainParams, plane, i int) int32 {
	if plane == 0 || p.ChromaScalingFromLuma {
		return p.PointYValue[i]
	}
	if plane == 1 {
		return p.PointCbValue[i]
	}
	return p.PointCrValue[i]
}

func fgGetY(p FilmGrainParams, plane, i int) int32 {
	if plane == 0 || p.ChromaScalingFromLuma {
		return p.PointYScaling[i]
	}
	if plane == 1 {
		return p.PointCbScaling[i]
	}
	return p.PointCrScaling[i]
}

// initScalingLut is the scaling lookup initialization process of 7.18.3.4: a
// piecewise linear interpolation of the coded points over 256 entries.
func (s *filmGrainState) initScalingLut(p FilmGrainParams, numPlanes int) {
	for plane := 0; plane < numPlanes; plane++ {
		var numPoints int
		switch {
		case plane == 0 || p.ChromaScalingFromLuma:
			numPoints = p.NumYPoints
		case plane == 1:
			numPoints = p.NumCbPoints
		default:
			numPoints = p.NumCrPoints
		}
		if numPoints == 0 {
			for x := 0; x < fgScalingLutSize; x++ {
				s.scalingLut[plane][x] = 0
			}
			continue
		}
		for x := int32(0); x < fgGetX(p, plane, 0) && x < fgScalingLutSize; x++ {
			s.scalingLut[plane][x] = fgGetY(p, plane, 0)
		}
		for i := 0; i < numPoints-1; i++ {
			deltaY := fgGetY(p, plane, i+1) - fgGetY(p, plane, i)
			deltaX := fgGetX(p, plane, i+1) - fgGetX(p, plane, i)
			// 6.8.20 requires strictly increasing point values; a malformed
			// header would otherwise divide by zero here.
			if deltaX <= 0 {
				continue
			}
			delta := deltaY * ((65536 + (deltaX >> 1)) / deltaX)
			base := fgGetX(p, plane, i)
			for x := int32(0); x < deltaX; x++ {
				idx := base + x
				if idx < 0 || idx >= fgScalingLutSize {
					continue
				}
				s.scalingLut[plane][idx] = fgGetY(p, plane, i) + ((x*delta + 32768) >> 16)
			}
		}
		for x := fgGetX(p, plane, numPoints-1); x < fgScalingLutSize; x++ {
			if x < 0 {
				continue
			}
			s.scalingLut[plane][x] = fgGetY(p, plane, numPoints-1)
		}
	}
}

// scaleLut is the scale_lut function of 7.18.3.5.
func (s *filmGrainState) scaleLut(plane int, index int32, bitDepth int) int32 {
	shift := bitDepth - 8
	x := index >> uint(shift)
	if x < 0 {
		x = 0
	}
	if x > fgScalingLutSize-1 {
		x = fgScalingLutSize - 1
	}
	rem := index - (x << uint(shift))
	if bitDepth == 8 || x == fgScalingLutSize-1 {
		return s.scalingLut[plane][x]
	}
	start := s.scalingLut[plane][x]
	end := s.scalingLut[plane][x+1]
	return start + pfRound2((end-start)*rem, shift)
}

// grainStripes holds the noiseStripe arrays of 7.18.3.5.
type grainStripes struct {
	count int
	rows  [3]int
	width [3]int
	data  [3][]int32
}

func (g *grainStripes) at(plane, stripe, i, x int) int32 {
	return g.data[plane][(stripe*g.rows[plane]+i)*g.width[plane]+x]
}

func (g *grainStripes) set(plane, stripe, i, x int, v int32) {
	g.data[plane][(stripe*g.rows[plane]+i)*g.width[plane]+x] = v
}

func (g *grainStripes) inBounds(plane, stripe, i, x int) bool {
	if plane < 0 || plane > 2 || g.data[plane] == nil {
		return false
	}
	if stripe < 0 || stripe >= g.count || i < 0 || i >= g.rows[plane] {
		return false
	}
	return x >= 0 && x < g.width[plane]
}

// addNoise is the add noise synthesis process of 7.18.3.5.
func (s *filmGrainState) addNoise(outY, outU, outV []uint16, strideY, strideUV int, f FilmGrainFrame, p FilmGrainParams, numPlanes, subX, subY int) {
	w, h, bitDepth := f.W, f.H, f.BitDepth

	// Grain blocks are 32x32 luma samples, addressed in half resolution units
	// of 16 by the two outer loops.
	numStripes := ((h+1)/2 + 15) / 16
	if numStripes < 1 {
		numStripes = 1
	}
	numXBlocks := ((w+1)/2 + 15) / 16
	if numXBlocks < 1 {
		numXBlocks = 1
	}
	xLast := (numXBlocks - 1) * 16

	var stripes grainStripes
	stripes.count = numStripes
	for plane := 0; plane < numPlanes; plane++ {
		planeSubX, planeSubY := 0, 0
		if plane > 0 {
			planeSubX, planeSubY = subX, subY
		}
		stripes.rows[plane] = fgStripeLumaRows >> planeSubY
		if planeSubX == 0 {
			stripes.width[plane] = xLast*2 + fgStripeLumaRows
		} else {
			stripes.width[plane] = xLast + (fgStripeLumaRows >> 1)
		}
		stripes.data[plane] = make([]int32, numStripes*stripes.rows[plane]*stripes.width[plane])
	}

	lumaNum := 0
	for y := 0; y < (h+1)/2 && lumaNum < numStripes; y += 16 {
		s.randomRegister = p.GrainSeed
		s.randomRegister ^= uint16(((lumaNum*37 + 178) & 255) << 8)
		s.randomRegister ^= uint16((lumaNum*173 + 105) & 255)
		for x := 0; x < (w+1)/2; x += 16 {
			rand := s.getRandomNumber(8)
			offsetX := int(rand >> 4)
			offsetY := int(rand & 15)
			for plane := 0; plane < numPlanes; plane++ {
				planeSubX, planeSubY := 0, 0
				if plane > 0 {
					planeSubX, planeSubY = subX, subY
				}
				planeOffsetX := 9 + offsetX*2
				if planeSubX != 0 {
					planeOffsetX = 6 + offsetX
				}
				planeOffsetY := 9 + offsetY*2
				if planeSubY != 0 {
					planeOffsetY = 6 + offsetY
				}
				var grain []int32
				var gw int
				switch plane {
				case 0:
					grain, gw = s.lumaGrain, fgLumaGrainW
				case 1:
					grain, gw = s.cbGrain, s.chromaW
				default:
					grain, gw = s.crGrain, s.chromaW
				}
				if grain == nil {
					continue
				}
				for i := 0; i < fgStripeLumaRows>>planeSubY; i++ {
					for j := 0; j < fgStripeLumaRows>>planeSubX; j++ {
						gi := (planeOffsetY+i)*gw + (planeOffsetX + j)
						if gi < 0 || gi >= len(grain) {
							continue
						}
						g := grain[gi]
						if planeSubX == 0 {
							dst := x*2 + j
							if !stripes.inBounds(plane, lumaNum, i, dst) {
								continue
							}
							// Horizontal overlap: blend the two leftmost
							// columns with the block already written.
							if j < 2 && p.OverlapFlag && x > 0 {
								old := stripes.at(plane, lumaNum, i, dst)
								if j == 0 {
									g = old*27 + g*17
								} else {
									g = old*17 + g*27
								}
								g = pfClip3(s.grainMin, s.grainMax, pfRound2(g, 5))
							}
							stripes.set(plane, lumaNum, i, dst, g)
						} else {
							dst := x + j
							if !stripes.inBounds(plane, lumaNum, i, dst) {
								continue
							}
							if j == 0 && p.OverlapFlag && x > 0 {
								old := stripes.at(plane, lumaNum, i, dst)
								g = old*23 + g*22
								g = pfClip3(s.grainMin, s.grainMax, pfRound2(g, 5))
							}
							stripes.set(plane, lumaNum, i, dst, g)
						}
					}
				}
			}
		}
		lumaNum++
	}

	// Vertical overlap between stripes produces the final noise image.
	var noiseImage [3][]int32
	var noiseW [3]int
	for plane := 0; plane < numPlanes; plane++ {
		planeSubX, planeSubY := 0, 0
		if plane > 0 {
			planeSubX, planeSubY = subX, subY
		}
		pw := (w + planeSubX) >> planeSubX
		ph := (h + planeSubY) >> planeSubY
		noiseW[plane] = pw
		noiseImage[plane] = make([]int32, pw*ph)
		for y := 0; y < ph; y++ {
			num := y >> uint(fgStripeLumaShift-planeSubY)
			i := y - (num << uint(fgStripeLumaShift-planeSubY))
			for x := 0; x < pw; x++ {
				if !stripes.inBounds(plane, num, i, x) {
					continue
				}
				g := stripes.at(plane, num, i, x)
				if planeSubY == 0 {
					if i < 2 && num > 0 && p.OverlapFlag && stripes.inBounds(plane, num-1, i+32, x) {
						old := stripes.at(plane, num-1, i+32, x)
						if i == 0 {
							g = old*27 + g*17
						} else {
							g = old*17 + g*27
						}
						g = pfClip3(s.grainMin, s.grainMax, pfRound2(g, 5))
					}
				} else if i < 1 && num > 0 && p.OverlapFlag && stripes.inBounds(plane, num-1, i+16, x) {
					old := stripes.at(plane, num-1, i+16, x)
					g = old*23 + g*22
					g = pfClip3(s.grainMin, s.grainMax, pfRound2(g, 5))
				}
				noiseImage[plane][y*pw+x] = g
			}
		}
	}

	var minValue, maxLuma, maxChroma int32
	if p.ClipToRestrictedRange {
		minValue = int32(16 << (bitDepth - 8))
		maxLuma = int32(235 << (bitDepth - 8))
		if f.MatrixCoefficientsIsIdentity {
			maxChroma = maxLuma
		} else {
			maxChroma = int32(240 << (bitDepth - 8))
		}
	} else {
		minValue = 0
		maxLuma = int32(256<<(bitDepth-8)) - 1
		maxChroma = maxLuma
	}
	scalingShift := p.GrainScalingMinus8 + 8

	if numPlanes > 1 {
		for y := 0; y < (h+subY)>>subY; y++ {
			for x := 0; x < (w+subX)>>subX; x++ {
				lumaX := x << subX
				lumaY := y << subY
				if lumaX > w-1 {
					lumaX = w - 1
				}
				if lumaY > h-1 {
					lumaY = h - 1
				}
				lumaNextX := lumaX + 1
				if lumaNextX > w-1 {
					lumaNextX = w - 1
				}
				var averageLuma int32
				if subX != 0 {
					averageLuma = pfRound2(int32(outY[lumaY*strideY+lumaX])+int32(outY[lumaY*strideY+lumaNextX]), 1)
				} else {
					averageLuma = int32(outY[lumaY*strideY+lumaX])
				}
				if p.NumCbPoints > 0 || p.ChromaScalingFromLuma {
					orig := int32(outU[y*strideUV+x])
					merged := averageLuma
					if !p.ChromaScalingFromLuma {
						combined := averageLuma*(p.CbLumaMult-128) + orig*(p.CbMult-128)
						merged = pfClip1((combined>>6)+((p.CbOffset-256)<<uint(bitDepth-8)), bitDepth)
					}
					noise := noiseImage[1][y*noiseW[1]+x]
					noise = pfRound2(s.scaleLut(1, merged, bitDepth)*noise, scalingShift)
					outU[y*strideUV+x] = uint16(pfClip3(minValue, maxChroma, orig+noise))
				}
				if p.NumCrPoints > 0 || p.ChromaScalingFromLuma {
					orig := int32(outV[y*strideUV+x])
					merged := averageLuma
					if !p.ChromaScalingFromLuma {
						combined := averageLuma*(p.CrLumaMult-128) + orig*(p.CrMult-128)
						merged = pfClip1((combined>>6)+((p.CrOffset-256)<<uint(bitDepth-8)), bitDepth)
					}
					noise := noiseImage[2][y*noiseW[2]+x]
					noise = pfRound2(s.scaleLut(2, merged, bitDepth)*noise, scalingShift)
					outV[y*strideUV+x] = uint16(pfClip3(minValue, maxChroma, orig+noise))
				}
			}
		}
	}

	if p.NumYPoints > 0 {
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				orig := int32(outY[y*strideY+x])
				noise := noiseImage[0][y*noiseW[0]+x]
				noise = pfRound2(s.scaleLut(0, orig, bitDepth)*noise, scalingShift)
				outY[y*strideY+x] = uint16(pfClip3(minValue, maxLuma, orig+noise))
			}
		}
	}
}
