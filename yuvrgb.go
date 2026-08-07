package avif

import "math"

// YUV to RGB conversion.
//
// AV1 decoding is normative and stops at the YUV samples; turning those into
// RGB is a display side choice. This file reproduces libavif's choice, because
// libavif is what the reference decodes in testdata/refs.txt were made with and
// what most callers will be compared against: BT.601 style coefficients applied
// in 32 bit floating point, bilinear chroma upsampling, and a round that is
// truncation of value+0.5.
//
// Every arithmetic step below is a single precision operation in the same order
// libavif performs it, including the fused multiply-adds, because at 16 bits
// per channel a one ulp difference in an intermediate changes the stored
// sample.

// fma32 is a correctly rounded single precision fused multiply-add.
func fma32(a, b, c float32) float32 {
	// The product of two float32 values needs at most 48 mantissa bits, so it
	// is exact in float64 and the only rounding is the addition.
	p := float64(a) * float64(b)
	cc := float64(c)
	s := p + cc
	if math.Float64bits(s)&((1<<29)-1) == 1<<28 {
		// s sits exactly halfway between two float32 values, the one case
		// where rounding it a second time can disagree with rounding the exact
		// sum once. The residual of the float64 addition breaks the tie.
		b2 := s - p
		err := (p - (s - b2)) + (cc - b2)
		if err > 0 {
			s = math.Nextafter(s, math.Inf(1))
		} else if err < 0 {
			s = math.Nextafter(s, math.Inf(-1))
		}
	}
	return float32(s)
}

// Matrix coefficients of ITU-T H.273, as far as a still image uses them.
const (
	mcIdentity = 0
	mcBT709    = 1
	mcFCC      = 4
	mcBT470BG  = 5
	mcBT601    = 6
	mcSMPTE240 = 7
	mcBT2020   = 9
	mcBT2020CL = 10
)

// yuvToRGB holds the per-image conversion constants: the two unorm to float
// tables and the folded matrix coefficients.
type yuvToRGB struct {
	tabY  []float32
	tabUV []float32

	kR, kB   float32
	cR, cB   float32
	negKg    float32
	identity bool

	rgbMax float32
}

// newYUVToRGB builds the conversion for one image. rgbDepth is 8 or 16.
func newYUVToRGB(depth int, fullRange bool, matrix uint16, rgbDepth int) *yuvToRGB {
	if depth < 8 || depth > 12 {
		depth = 8
	}
	maxChannel := (1 << uint(depth)) - 1
	biasY, rangeY := float32(0), float32(maxChannel)
	rangeUV := float32(maxChannel)
	if !fullRange {
		shift := uint(depth - 8)
		biasY = float32(int(16) << shift)
		rangeY = float32(int(219) << shift)
		rangeUV = float32(int(224) << shift)
	}
	biasUV := float32(int(1) << uint(depth-1))

	c := &yuvToRGB{
		tabY:   make([]float32, maxChannel+1),
		tabUV:  make([]float32, maxChannel+1),
		rgbMax: float32(int(1)<<uint(rgbDepth) - 1),
	}
	for i := range c.tabY {
		c.tabY[i] = (float32(i) - biasY) / rangeY
		c.tabUV[i] = (float32(i) - biasUV) / rangeUV
	}

	kr, kb := float32(0.299), float32(0.114)
	switch matrix {
	case mcIdentity:
		// The planes are G, B and R rather than luma and chroma, so both
		// tables are the luma one.
		c.identity = true
		c.tabUV = c.tabY
	case mcBT709:
		kr, kb = 0.2126, 0.0722
	case mcFCC:
		kr, kb = 0.30, 0.11
	case mcSMPTE240:
		kr, kb = 0.212, 0.087
	case mcBT2020, mcBT2020CL:
		kr, kb = 0.2627, 0.0593
	case mcBT470BG, mcBT601:
	}
	kg := float32(1) - kr - kb
	c.kR = 2 * (1 - kr)
	c.kB = 2 * (1 - kb)
	c.cR = kr * (1 - kr)
	c.cB = kb * (1 - kb)
	c.negKg = -kg
	return c
}

// rgb converts one pixel. Y, Cb and Cr are table values, already normalized.
func (c *yuvToRGB) rgb(y, cb, cr float32) (r, g, b float32) {
	if c.identity {
		// Formulas 41 to 43 of H.273: the planes are G, B and R already.
		return cr, y, cb
	}
	r = fma32(cr, c.kR, y)
	b = fma32(cb, c.kB, y)
	t := cb * c.cB
	sum := fma32(cr, c.cR, t)
	g = y + (sum+sum)/c.negKg
	return
}

// store rounds a clamped 0..1 channel to the output depth.
func (c *yuvToRGB) store(v float32) uint16 {
	if v < 0 {
		v = 0
	} else if v > 1 {
		v = 1
	}
	return uint16(fma32(v, c.rgbMax, 0.5))
}

// bilinear is the 9/3/3/1 chroma upsampling filter, weighting the closest
// sample, the neighbour in the same row, the neighbour in the same column and
// the diagonal one.
func bilinear(closest, adjCol, adjRow, diag float32) float32 {
	t := adjCol * (3.0 / 16.0)
	t = fma32(closest, 9.0/16.0, t)
	t = fma32(adjRow, 3.0/16.0, t)
	t = fma32(diag, 1.0/16.0, t)
	return t
}

// chromaOffsets returns the direction of the adjacent chroma sample for one
// output coordinate. A zero means the closest sample is duplicated, which is
// what happens on the first and last line of a subsampled axis.
func chromaOffset(i, extent, sub int) int {
	if sub == 0 {
		return 0
	}
	if i == 0 || (i == extent-1 && i%2 != 0) {
		return 0
	}
	if i%2 != 0 {
		return 1
	}
	return -1
}

// scaleAlpha converts an alpha sample from the coded depth to the output depth.
func scaleAlpha(v uint16, srcDepth, dstDepth int) uint16 {
	if srcDepth == dstDepth {
		return v
	}
	srcMax := float32(int(1)<<uint(srcDepth) - 1)
	dstMax := float32(int(1)<<uint(dstDepth) - 1)
	out := int(fma32(float32(v)/srcMax, dstMax, 0.5))
	if out < 0 {
		out = 0
	}
	if out > int(dstMax) {
		out = int(dstMax)
	}
	return uint16(out)
}
