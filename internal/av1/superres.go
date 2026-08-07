package av1

// Super-resolution upscaling, section 7.16.
//
// Ordering: 7.4 invokes this after deblocking (7.14) and CDEF (7.15) and
// before loop restoration (7.17), once for the CDEF output and once for the
// deblocked pre-CDEF frame, because 7.17.6 reads from both. Loop restoration
// therefore always operates on upscaled samples and its geometry is expressed
// in UpscaledWidth, not FrameWidth.

// SuperresGeometry is the frame geometry the upscaling process needs.
type SuperresGeometry struct {
	FrameWidth    int
	UpscaledWidth int
	FrameHeight   int
	// MiCols bounds the horizontal reads: 7.16 clamps source columns to
	// miW*MI_SIZE-1, the allocated frame width rather than FrameWidth.
	MiCols int
	// SubX and SubY are subsampling_x and subsampling_y, applied to planes 1
	// and 2 only.
	SubX, SubY int
	BitDepth   int
}

// SuperresPlaneGeometry returns downscaledPlaneW, upscaledPlaneW, planeH and
// maxX (the largest legal source column) for one plane, per 7.16.
func SuperresPlaneGeometry(g SuperresGeometry, plane int) (downW, upW, planeH, maxX int) {
	subX, subY := 0, 0
	if plane > 0 {
		subX, subY = g.SubX, g.SubY
	}
	downW = pfRound2Int(g.FrameWidth, subX)
	upW = pfRound2Int(g.UpscaledWidth, subX)
	planeH = pfRound2Int(g.FrameHeight, subY)
	maxX = (g.MiCols>>subX)*MI_SIZE - 1
	if maxX < downW-1 {
		maxX = downW - 1
	}
	return
}

// SuperresUpscalePlane implements section 7.16 for one plane, writing
// upscaledPlaneW samples per row into dst.
//
// When UpscaledWidth equals FrameWidth (use_superres equal to 0, equivalently
// SuperresDenom equal to SUPERRES_NUM) the plane is copied through unchanged,
// as 7.16 specifies; the filter itself is only defined for upscaledPlaneW
// strictly greater than downscaledPlaneW.
func SuperresUpscalePlane(dst []uint16, dstStride int, src []uint16, srcStride int, g SuperresGeometry, plane int) {
	downW, upW, planeH, maxX := SuperresPlaneGeometry(g, plane)
	if downW <= 0 || upW <= 0 || planeH <= 0 || srcStride <= 0 || dstStride <= 0 {
		return
	}
	if upW > dstStride || downW > srcStride {
		return
	}
	if len(dst) < (planeH-1)*dstStride+upW || len(src) < (planeH-1)*srcStride+downW {
		return
	}
	// The source is only guaranteed to hold srcStride samples per row, so the
	// spec's miW derived clamp is capped to what actually exists.
	if maxX > srcStride-1 {
		maxX = srcStride - 1
	}
	if maxX < 0 {
		return
	}

	if g.UpscaledWidth == g.FrameWidth {
		for y := 0; y < planeH; y++ {
			copy(dst[y*dstStride:y*dstStride+upW], src[y*srcStride:y*srcStride+downW])
		}
		return
	}

	stepX := ((downW << SUPERRES_SCALE_BITS) + (upW / 2)) / upW
	err := (upW * stepX) - (downW << SUPERRES_SCALE_BITS)
	initialSubpelX := (-((upW-downW)<<(SUPERRES_SCALE_BITS-1))+upW/2)/upW +
		(1 << (SUPERRES_EXTRA_BITS - 1)) - err/2
	initialSubpelX &= SUPERRES_SCALE_MASK

	const minX = 0
	for y := 0; y < planeH; y++ {
		srcRow := src[y*srcStride:]
		dstRow := dst[y*dstStride:]
		for x := 0; x < upW; x++ {
			srcX := -(1 << SUPERRES_SCALE_BITS) + initialSubpelX + x*stepX
			srcXPx := srcX >> SUPERRES_SCALE_BITS
			srcXSubpel := (srcX & SUPERRES_SCALE_MASK) >> SUPERRES_EXTRA_BITS
			var sum int32
			for k := 0; k < SUPERRES_FILTER_TAPS; k++ {
				sampleX := srcXPx + (k - SUPERRES_FILTER_OFFSET)
				if sampleX < minX {
					sampleX = minX
				}
				if sampleX > maxX {
					sampleX = maxX
				}
				sum += int32(srcRow[sampleX]) * Upscale_Filter[srcXSubpel][k]
			}
			dstRow[x] = uint16(pfClip1(pfRound2(sum, FILTER_BITS), g.BitDepth))
		}
	}
}

// Upscale_Filter, section 7.16. Indexed by [subpel phase][tap].
var Upscale_Filter = [SUPERRES_FILTER_SHIFTS][SUPERRES_FILTER_TAPS]int32{
	{0, 0, 0, 128, 0, 0, 0, 0}, {0, 0, -1, 128, 2, -1, 0, 0},
	{0, 1, -3, 127, 4, -2, 1, 0}, {0, 1, -4, 127, 6, -3, 1, 0},
	{0, 2, -6, 126, 8, -3, 1, 0}, {0, 2, -7, 125, 11, -4, 1, 0},
	{-1, 2, -8, 125, 13, -5, 2, 0}, {-1, 3, -9, 124, 15, -6, 2, 0},
	{-1, 3, -10, 123, 18, -6, 2, -1}, {-1, 3, -11, 122, 20, -7, 3, -1},
	{-1, 4, -12, 121, 22, -8, 3, -1}, {-1, 4, -13, 120, 25, -9, 3, -1},
	{-1, 4, -14, 118, 28, -9, 3, -1}, {-1, 4, -15, 117, 30, -10, 4, -1},
	{-1, 5, -16, 116, 32, -11, 4, -1}, {-1, 5, -16, 114, 35, -12, 4, -1},
	{-1, 5, -17, 112, 38, -12, 4, -1}, {-1, 5, -18, 111, 40, -13, 5, -1},
	{-1, 5, -18, 109, 43, -14, 5, -1}, {-1, 6, -19, 107, 45, -14, 5, -1},
	{-1, 6, -19, 105, 48, -15, 5, -1}, {-1, 6, -19, 103, 51, -16, 5, -1},
	{-1, 6, -20, 101, 53, -16, 6, -1}, {-1, 6, -20, 99, 56, -17, 6, -1},
	{-1, 6, -20, 97, 58, -17, 6, -1}, {-1, 6, -20, 95, 61, -18, 6, -1},
	{-2, 7, -20, 93, 64, -18, 6, -2}, {-2, 7, -20, 91, 66, -19, 6, -1},
	{-2, 7, -20, 88, 69, -19, 6, -1}, {-2, 7, -20, 86, 71, -19, 6, -1},
	{-2, 7, -20, 84, 74, -20, 7, -2}, {-2, 7, -20, 81, 76, -20, 7, -1},
	{-2, 7, -20, 79, 79, -20, 7, -2}, {-1, 7, -20, 76, 81, -20, 7, -2},
	{-2, 7, -20, 74, 84, -20, 7, -2}, {-1, 6, -19, 71, 86, -20, 7, -2},
	{-1, 6, -19, 69, 88, -20, 7, -2}, {-1, 6, -19, 66, 91, -20, 7, -2},
	{-2, 6, -18, 64, 93, -20, 7, -2}, {-1, 6, -18, 61, 95, -20, 6, -1},
	{-1, 6, -17, 58, 97, -20, 6, -1}, {-1, 6, -17, 56, 99, -20, 6, -1},
	{-1, 6, -16, 53, 101, -20, 6, -1}, {-1, 5, -16, 51, 103, -19, 6, -1},
	{-1, 5, -15, 48, 105, -19, 6, -1}, {-1, 5, -14, 45, 107, -19, 6, -1},
	{-1, 5, -14, 43, 109, -18, 5, -1}, {-1, 5, -13, 40, 111, -18, 5, -1},
	{-1, 4, -12, 38, 112, -17, 5, -1}, {-1, 4, -12, 35, 114, -16, 5, -1},
	{-1, 4, -11, 32, 116, -16, 5, -1}, {-1, 4, -10, 30, 117, -15, 4, -1},
	{-1, 3, -9, 28, 118, -14, 4, -1}, {-1, 3, -9, 25, 120, -13, 4, -1},
	{-1, 3, -8, 22, 121, -12, 4, -1}, {-1, 3, -7, 20, 122, -11, 3, -1},
	{-1, 2, -6, 18, 123, -10, 3, -1}, {0, 2, -6, 15, 124, -9, 3, -1},
	{0, 2, -5, 13, 125, -8, 2, -1}, {0, 1, -4, 11, 125, -7, 2, 0},
	{0, 1, -3, 8, 126, -6, 2, 0}, {0, 1, -3, 6, 127, -4, 1, 0},
	{0, 1, -2, 4, 127, -3, 1, 0}, {0, 0, -1, 2, 128, -1, 0, 0},
}
