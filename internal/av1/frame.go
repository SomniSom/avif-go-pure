package av1

// Frame level decoding: tile reconstruction followed by the post-filters of
// section 7.4, in the order that section fixes them in.

// Image is one fully decoded frame, cropped to the visible picture.
//
// Planes holds NumPlanes entries whose Width and Height are already the visible
// size of that plane, so no further cropping is needed. Samples are uint16 at
// every bit depth.
type Image struct {
	Planes     []Plane
	Width      int
	Height     int
	BitDepth   int
	SubX, SubY int
	NumPlanes  int
	// FullRange and MatrixCoeffs come from the sequence header's color config
	// and only matter to a caller that has to leave the YUV domain.
	FullRange    bool
	MatrixCoeffs uint8
}

// DecodeImage decodes one still picture: the tiles of section 5.11 followed by
// deblocking (7.14), CDEF (7.15), super-resolution (7.16), loop restoration
// (7.17) and film grain (7.18.3).
//
// cropWidth and cropHeight bound the returned picture. A value of zero, or one
// larger than the decoded frame, is read as the whole frame.
func DecodeImage(seq *SequenceHeader, fh *FrameHeader, tiles []Tile, cropWidth, cropHeight int) (*Image, error) {
	bufs, deblockMi, cdefMi, lr, err := DecodeTiles(seq, fh, tiles)
	if err != nil {
		return nil, err
	}

	numPlanes := bufs.NumPlanes
	subX, subY := bufs.SubX, bufs.SubY
	bitDepth := bufs.BitDepth

	// 7.14. CurrFrame is filtered in place, and every later stage that needs
	// the pre-CDEF frame reads this one.
	if fh.LoopFilterLevel[0] != 0 || fh.LoopFilterLevel[1] != 0 {
		DeblockFrame(bufs.Planes, bitDepth, subX, subY, fh.FrameWidth, fh.FrameHeight,
			deblockMi, deblockParams(fh), deblockSegmentation(fh))
	}
	curr := bufs.Planes

	// 7.15. The filter reads neighbours from the unfiltered frame, so it needs
	// its own destination.
	cdef := curr
	cdefRan := cdefActive(seq, fh)
	if cdefRan {
		cdef = clonePlanes(curr)
		CdefFrame(cdef, curr, bitDepth, subX, subY, cdefMi, frameCdefParams(fh))
	}

	// 7.16, run on both frames because 7.17.6 sources rows from each.
	upscaledWidth := fh.UpscaledWidth
	if fh.UseSuperres && upscaledWidth > fh.FrameWidth {
		g := SuperresGeometry{
			FrameWidth:    fh.FrameWidth,
			UpscaledWidth: upscaledWidth,
			FrameHeight:   fh.FrameHeight,
			MiCols:        fh.MiCols,
			SubX:          subX,
			SubY:          subY,
			BitDepth:      bitDepth,
		}
		upCdef := upscalePlanes(cdef, g)
		if cdefRan {
			curr = upscalePlanes(curr, g)
		} else {
			curr = upCdef
		}
		cdef = upCdef
	} else {
		upscaledWidth = fh.FrameWidth
	}

	// 7.17.
	out := cdef
	if fh.UsesLr {
		g := LrGeometry{
			UpscaledWidth: upscaledWidth,
			FrameHeight:   fh.FrameHeight,
			SubX:          subX,
			SubY:          subY,
			BitDepth:      bitDepth,
		}
		out = clonePlanes(cdef)
		for plane := 0; plane < numPlanes && plane < len(lr); plane++ {
			LoopRestorePlane(out[plane].Pixels, cdef[plane].Pixels, curr[plane].Pixels,
				out[plane].Stride, plane, g, lr[plane])
		}
	}

	width := clampCrop(cropWidth, upscaledWidth)
	height := clampCrop(cropHeight, fh.FrameHeight)
	img := &Image{
		Planes:       cropPlanes(out, numPlanes, width, height, subX, subY),
		Width:        width,
		Height:       height,
		BitDepth:     bitDepth,
		SubX:         subX,
		SubY:         subY,
		NumPlanes:    numPlanes,
		FullRange:    seq.FullRange,
		MatrixCoeffs: seq.MatrixCoeffs,
	}

	// 7.18.1 applies grain to the frame being output, never back into the
	// reconstruction, and cropPlanes has already made that copy.
	if seq.FilmGrainParamsPresent && fh.FilmGrain.ApplyGrain {
		applyFilmGrain(img, &fh.FilmGrain)
	}
	return img, nil
}

func clampCrop(want, have int) int {
	if want <= 0 || want > have {
		return have
	}
	return want
}

func deblockParams(fh *FrameHeader) *DeblockParams {
	return &DeblockParams{
		Level:        fh.LoopFilterLevel,
		Sharpness:    fh.LoopFilterSharpness,
		DeltaEnabled: fh.LoopFilterDeltaEnabled,
		DeltaMulti:   fh.DeltaLfMulti,
		RefDeltas:    fh.LoopFilterRefDeltas,
		ModeDeltas:   fh.LoopFilterModeDeltas,
	}
}

func deblockSegmentation(fh *FrameHeader) *DeblockSegmentation {
	return &DeblockSegmentation{
		Enabled:        fh.SegmentationEnabled,
		FeatureEnabled: fh.FeatureEnabled,
		FeatureData:    fh.FeatureData,
	}
}

func frameCdefParams(fh *FrameHeader) *CdefParams {
	return &CdefParams{
		Bits:    fh.CdefBits,
		YPri:    fh.CdefYPriStrength,
		YSec:    fh.CdefYSecStrength,
		UVPri:   fh.CdefUVPriStrength,
		UVSec:   fh.CdefUVSecStrength,
		Damping: fh.CdefDamping,
	}
}

// cdefActive reports whether 7.15 can change any sample. With every strength at
// zero the process is the identity, so skipping it is exact rather than an
// approximation.
func cdefActive(seq *SequenceHeader, fh *FrameHeader) bool {
	if !seq.EnableCdef || fh.CodedLossless || fh.AllowIntrabc {
		return false
	}
	for i := 0; i < 1<<fh.CdefBits && i < 8; i++ {
		if fh.CdefYPriStrength[i] != 0 || fh.CdefYSecStrength[i] != 0 ||
			fh.CdefUVPriStrength[i] != 0 || fh.CdefUVSecStrength[i] != 0 {
			return true
		}
	}
	return false
}

func clonePlanes(src []Plane) []Plane {
	out := make([]Plane, len(src))
	for i, p := range src {
		out[i] = Plane{
			Pixels: append([]uint16(nil), p.Pixels...),
			Stride: p.Stride,
			Width:  p.Width,
			Height: p.Height,
		}
	}
	return out
}

func upscalePlanes(src []Plane, g SuperresGeometry) []Plane {
	out := make([]Plane, len(src))
	for plane := 0; plane < len(src); plane++ {
		_, upW, planeH, _ := SuperresPlaneGeometry(g, plane)
		stride := upW
		if stride < src[plane].Stride {
			stride = src[plane].Stride
		}
		height := planeH
		if height < src[plane].Height {
			height = src[plane].Height
		}
		dst := Plane{
			Pixels: make([]uint16, stride*height),
			Stride: stride,
			Width:  upW,
			Height: height,
		}
		SuperresUpscalePlane(dst.Pixels, dst.Stride, src[plane].Pixels, src[plane].Stride, g, plane)
		out[plane] = dst
	}
	return out
}

// cropPlanes copies the visible part of each plane into a tightly packed
// buffer. The reconstruction is allocated to the mode info grid, which runs
// past the visible edge whenever the frame size is not a multiple of four.
func cropPlanes(src []Plane, numPlanes, width, height, subX, subY int) []Plane {
	out := make([]Plane, numPlanes)
	for plane := 0; plane < numPlanes; plane++ {
		sx, sy := 0, 0
		if plane > 0 {
			sx, sy = subX, subY
		}
		w := (width + sx) >> sx
		h := (height + sy) >> sy
		dst := Plane{Pixels: make([]uint16, w*h), Stride: w, Width: w, Height: h}
		if plane < len(src) {
			s := src[plane]
			for y := 0; y < h; y++ {
				row := dst.Pixels[y*w : y*w+w]
				if y < s.Height {
					n := w
					if n > s.Width {
						n = s.Width
					}
					copy(row, s.Pixels[y*s.Stride:y*s.Stride+n])
				}
			}
		}
		out[plane] = dst
	}
	return out
}

func applyFilmGrain(img *Image, p *FilmGrainParams) {
	var u, v []uint16
	strideUV := 0
	if img.NumPlanes >= 3 {
		u, v = img.Planes[1].Pixels, img.Planes[2].Pixels
		strideUV = img.Planes[1].Stride
	}
	AddFilmGrain(img.Planes[0].Pixels, u, v, img.Planes[0].Stride, strideUV, FilmGrainFrame{
		W:                            img.Width,
		H:                            img.Height,
		SubX:                         img.SubX,
		SubY:                         img.SubY,
		NumPlanes:                    img.NumPlanes,
		BitDepth:                     img.BitDepth,
		MatrixCoefficientsIsIdentity: img.MatrixCoeffs == MC_IDENTITY,
	}, *p)
}
