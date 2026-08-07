package avif

import (
	"errors"
	"image/color"
	"os"
	"testing"
)

// skipUntilImplemented skips the calling test while the decoder is still a
// stub, so the fixture tests activate on their own as soon as decoding works.
// Grid fixtures also skip on ErrUnsupported, since refusing a grid image is a
// decoder choice this package has not made yet.
func skipUntilImplemented(t *testing.T, f fixture, err error) {
	t.Helper()
	switch {
	case errors.Is(err, ErrUnimplemented):
		t.Skip("decoder is not implemented yet")
	case f.grid() && errors.Is(err, ErrUnsupported):
		t.Skip("grid images are not supported")
	}
}

// TestDecodeConfigMatchesReference checks the dimensions read from the ispe
// property against the ones libavif reported, without touching the bitstream.
func TestDecodeConfigMatchesReference(t *testing.T) {
	for _, f := range loadFixtures(t) {
		t.Run(f.name, func(t *testing.T) {
			config, err := DecodeConfigBytes(readFixture(t, f))
			skipUntilImplemented(t, f, err)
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

// TestDecodeConfigColorModelMatchesReference checks that the monochrome and alpha fixtures are
// reported with a color model that matches what libavif found in them. Both
// come from properties the container parser already reads, so this does not
// wait on the AV1 decoder.
func TestDecodeConfigColorModelMatchesReference(t *testing.T) {
	for _, f := range loadFixtures(t) {
		t.Run(f.name, func(t *testing.T) {
			config, err := DecodeConfigBytes(readFixture(t, f))
			skipUntilImplemented(t, f, err)
			if err != nil {
				t.Fatalf("DecodeConfig (%s): %v", f.encoder(), err)
			}

			want := wantColorModel(f)
			if config.ColorModel != want {
				t.Errorf("color model = %v, want %v (depth %d, yuv %s, alpha %s)",
					modelName(config.ColorModel), modelName(want), f.depth, f.yuv, f.alpha)
			}
		})
	}
}

func wantColorModel(f fixture) color.Model {
	switch {
	case f.hasAlpha():
		return color.NYCbCrAModel
	case f.mono():
		return color.GrayModel
	default:
		return color.YCbCrModel
	}
}

func modelName(m color.Model) string {
	switch m {
	case color.GrayModel:
		return "Gray"
	case color.YCbCrModel:
		return "YCbCr"
	case color.NYCbCrAModel:
		return "NYCbCrA"
	default:
		return "other"
	}
}

// TestDecodeMatchesReference decodes every fixture and compares the pixels
// against libavif's. AV1 decoding is normative, so the hashes must match
// exactly; a mismatch is a decoder bug, not a tolerance to widen.
func TestDecodeMatchesReference(t *testing.T) {
	for _, f := range loadFixtures(t) {
		t.Run(f.name, func(t *testing.T) {
			img, err := DecodeBytes(readFixture(t, f))
			skipUntilImplemented(t, f, err)
			if err != nil {
				t.Fatalf("Decode (%s): %v", f.encoder(), err)
			}

			bounds := img.Bounds()
			if bounds.Dx() != f.width || bounds.Dy() != f.height {
				t.Fatalf("size = %dx%d, reference is %dx%d",
					bounds.Dx(), bounds.Dy(), f.width, f.height)
			}
			if got := hashPixels(img, f.depth); got != f.hash {
				t.Errorf("pixels differ from reference (%s)\n got %s\nwant %s",
					f.encoder(), got, f.hash)
			}
		})
	}
}

func readFixture(t *testing.T, f fixture) []byte {
	t.Helper()
	data, err := os.ReadFile(f.path())
	if err != nil {
		t.Fatal(err)
	}
	return data
}
