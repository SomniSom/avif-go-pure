package avif

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"image"
	"image/color"

	"github.com/SeriousBug/avif-go-pure/internal/isobmff"
	"os"
	"testing"
)

// skipUnsupported skips a fixture the decoder legitimately refuses. Only grid
// images are in that set: their pixels live in several coded items stitched by
// a dimg reference rather than in one AV1 frame.
func skipUnsupported(t *testing.T, f fixture, err error) {
	t.Helper()
	if f.grid() && errors.Is(err, ErrUnsupported) {
		t.Skip("grid images are not supported")
	}
}

// TestDecodeConfigMatchesReference checks the dimensions read from the ispe
// property against the ones libavif reported, without touching the bitstream.
func TestDecodeConfigMatchesReference(t *testing.T) {
	for _, f := range loadFixtures(t) {
		t.Run(f.name, func(t *testing.T) {
			config, err := DecodeConfigBytes(readFixture(t, f))
			skipUnsupported(t, f, err)
			if err != nil {
				t.Fatalf("DecodeConfig (%s): %v", f.encoder(), err)
			}
			if config.Width != f.width || config.Height != f.height {
				t.Errorf("size = %dx%d, reference is %dx%d",
					config.Width, config.Height, f.width, f.height)
			}
		})
	}
}

// TestDecodeConfigColorModelMatchesReference checks that the monochrome, alpha
// and high depth fixtures are reported with a color model that matches what
// libavif found in them. All of it comes from properties the container parser
// already reads, so this does not wait on the AV1 decoder.
func TestDecodeConfigColorModelMatchesReference(t *testing.T) {
	for _, f := range loadFixtures(t) {
		t.Run(f.name, func(t *testing.T) {
			config, err := DecodeConfigBytes(readFixture(t, f))
			skipUnsupported(t, f, err)
			if err != nil {
				t.Fatalf("DecodeConfig (%s): %v", f.encoder(), err)
			}

			want := wantColorModel(t, f)
			if config.ColorModel != want {
				t.Errorf("color model = %v, want %v (depth %d, yuv %s, alpha %s)",
					modelName(config.ColorModel), modelName(want), f.depth, f.yuv, f.alpha)
			}
		})
	}
}

func wantColorModel(t *testing.T, f fixture) color.Model {
	t.Helper()
	// The matrix comes straight out of the container rather than from
	// DecodeConfig, so the expectation is not built from the code under test.
	matrix := uint16(mcBT601)
	file, err := isobmff.Parse(readFixture(t, f))
	if err == nil {
		if item, err := file.PrimaryItem(); err == nil && item.HasNCLX {
			matrix = item.MatrixCoeffs
		}
	}
	return colorModel(f.depth, f.mono(), f.hasAlpha(), f.alpha == "premul", matrix)
}

func modelName(m color.Model) string {
	switch m {
	case color.GrayModel:
		return "Gray"
	case color.Gray16Model:
		return "Gray16"
	case color.YCbCrModel:
		return "YCbCr"
	case color.NYCbCrAModel:
		return "NYCbCrA"
	case color.NRGBAModel:
		return "NRGBA"
	case color.NRGBA64Model:
		return "NRGBA64"
	default:
		return "other"
	}
}

// TestDecodeMatchesReference decodes every fixture and compares the pixels
// against libavif's. AV1 decoding is normative, so the comparison is exact; a
// mismatch is a decoder bug, not a tolerance to widen.
//
// The manifest records a hash of libavif's RGBA output rather than of the YUV
// planes, and the YUV to RGB step is not part of the bitstream specification.
// referenceHash therefore reproduces libavif's conversion instead of using
// hashPixels, whose draw.Draw path goes through Go's own fixed point YCbCr
// approximation and disagrees with libavif by up to one in eight bit output.
// Everything the decoder produces is still covered: the conversion is a
// deterministic function of the decoded samples.
func TestDecodeMatchesReference(t *testing.T) {
	for _, f := range loadFixtures(t) {
		t.Run(f.name, func(t *testing.T) {
			data := readFixture(t, f)
			// decodeAVIF is everything DecodeBytes does bar the last step, and
			// it also reports the file's colour signalling, which the
			// reference conversion needs and image.Image cannot carry.
			d, err := decodeAVIF(data)
			skipUnsupported(t, f, err)
			if err != nil {
				t.Fatalf("Decode (%s): %v", f.encoder(), err)
			}
			img := d.toImage()

			bounds := img.Bounds()
			if bounds.Dx() != f.width || bounds.Dy() != f.height {
				t.Fatalf("size = %dx%d, reference is %dx%d",
					bounds.Dx(), bounds.Dy(), f.width, f.height)
			}

			config, err := DecodeConfigBytes(data)
			if err != nil {
				t.Fatalf("DecodeConfig (%s): %v", f.encoder(), err)
			}
			if config.Width != bounds.Dx() || config.Height != bounds.Dy() {
				t.Errorf("DecodeConfig size %dx%d, Decode returned %dx%d",
					config.Width, config.Height, bounds.Dx(), bounds.Dy())
			}
			if config.ColorModel != img.ColorModel() {
				t.Errorf("DecodeConfig color model %v, Decode returned %v",
					modelName(config.ColorModel), modelName(img.ColorModel()))
			}

			if got := referenceHash(t, img, d, f); got != f.hash {
				t.Errorf("pixels differ from reference (%s)\n got %s\nwant %s",
					f.encoder(), got, f.hash)
			}
		})
	}
}

// referenceHash reduces the decoded image to the flat RGBA layout described in
// README.md and hashes it. The image is whatever Decode returned, so the hash
// covers the public result and not an internal buffer.
func referenceHash(t *testing.T, img image.Image, d *decodedImage, f fixture) string {
	t.Helper()

	rgbDepth := 8
	if f.depth > 8 {
		rgbDepth = 16
	}
	conv := newYUVToRGB(f.depth, d.fullRange, d.matrix, rgbDepth)
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	step := 1
	if rgbDepth > 8 {
		step = 2
	}
	row := make([]uint8, w*4*step)

	sum := sha256.New()
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			r, g, b, a := referencePixel(img, conv, bounds.Min.X+x, bounds.Min.Y+y, rgbDepth)
			i := x * 4 * step
			put(row[i:], r, step)
			put(row[i+step:], g, step)
			put(row[i+2*step:], b, step)
			put(row[i+3*step:], a, step)
		}
		sum.Write(row)
	}
	return hex.EncodeToString(sum.Sum(nil))
}

func referencePixel(img image.Image, conv *yuvToRGB, x, y, rgbDepth int) (r, g, b, a uint16) {
	full := uint16((1 << uint(rgbDepth)) - 1)
	switch src := img.(type) {
	case *image.NRGBA:
		i := src.PixOffset(x, y)
		p := src.Pix[i : i+4]
		return uint16(p[0]), uint16(p[1]), uint16(p[2]), uint16(p[3])
	case *image.NRGBA64:
		i := src.PixOffset(x, y)
		p := src.Pix[i : i+8]
		return uint16(p[0])<<8 | uint16(p[1]), uint16(p[2])<<8 | uint16(p[3]),
			uint16(p[4])<<8 | uint16(p[5]), uint16(p[6])<<8 | uint16(p[7])
	case *image.Gray:
		v := uint16(src.GrayAt(x, y).Y)
		return v, v, v, full
	case *image.Gray16:
		v := src.Gray16At(x, y).Y
		return v, v, v, full
	case *image.NYCbCrA:
		r, g, b = ycbcrPixel(&src.YCbCr, conv, x, y)
		return r, g, b, uint16(src.A[src.AOffset(x, y)])
	case *image.YCbCr:
		r, g, b = ycbcrPixel(src, conv, x, y)
		return r, g, b, full
	}
	return 0, 0, 0, full
}

func ycbcrPixel(src *image.YCbCr, conv *yuvToRGB, x, y int) (r, g, b uint16) {
	subX, subY := 0, 0
	switch src.SubsampleRatio {
	case image.YCbCrSubsampleRatio420:
		subX, subY = 1, 1
	case image.YCbCrSubsampleRatio422:
		subX = 1
	}
	w, h := src.Rect.Dx(), src.Rect.Dy()
	px, py := x-src.Rect.Min.X, y-src.Rect.Min.Y

	chroma := func(plane []uint8, cx, cy int) float32 {
		cw := (w + subX) >> uint(subX)
		ch := (h + subY) >> uint(subY)
		if cx < 0 {
			cx = 0
		}
		if cy < 0 {
			cy = 0
		}
		if cx >= cw {
			cx = cw - 1
		}
		if cy >= ch {
			cy = ch - 1
		}
		return conv.tabUV[plane[cy*src.CStride+cx]]
	}

	Y := conv.tabY[src.Y[py*src.YStride+px]]
	cx, cy := px>>uint(subX), py>>uint(subY)
	var cb, cr float32
	if subX == 0 && subY == 0 {
		cb, cr = chroma(src.Cb, cx, cy), chroma(src.Cr, cx, cy)
	} else {
		dx := chromaOffset(px, w, subX)
		dy := chromaOffset(py, h, subY)
		cb = bilinear(chroma(src.Cb, cx, cy), chroma(src.Cb, cx+dx, cy),
			chroma(src.Cb, cx, cy+dy), chroma(src.Cb, cx+dx, cy+dy))
		cr = bilinear(chroma(src.Cr, cx, cy), chroma(src.Cr, cx+dx, cy),
			chroma(src.Cr, cx, cy+dy), chroma(src.Cr, cx+dx, cy+dy))
	}
	fr, fg, fb := conv.rgb(Y, cb, cr)
	return conv.store(clamp01(fr)), conv.store(clamp01(fg)), conv.store(clamp01(fb))
}

func readFixture(t *testing.T, f fixture) []byte {
	t.Helper()
	data, err := os.ReadFile(f.path())
	if err != nil {
		t.Fatal(err)
	}
	return data
}
