package avif

import (
	"errors"
	"os"
	"testing"
)

// skipUntilImplemented skips the calling test while the decoder is still a
// stub, so the fixture tests activate on their own as soon as decoding works.
func skipUntilImplemented(t *testing.T, err error) {
	t.Helper()
	if errors.Is(err, ErrUnimplemented) {
		t.Skip("decoder is not implemented yet")
	}
}

// TestDecodeConfigMatchesReference checks the dimensions read from the ispe
// property against the ones libavif reported, without touching the bitstream.
func TestDecodeConfigMatchesReference(t *testing.T) {
	for _, f := range loadFixtures(t) {
		t.Run(f.name, func(t *testing.T) {
			data, err := os.ReadFile(f.path())
			if err != nil {
				t.Fatal(err)
			}

			config, err := DecodeConfigBytes(data)
			skipUntilImplemented(t, err)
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

// TestDecodeMatchesReference decodes every fixture and compares the pixels
// against libavif's. AV1 decoding is normative, so the hashes must match
// exactly; a mismatch is a decoder bug, not a tolerance to widen.
func TestDecodeMatchesReference(t *testing.T) {
	for _, f := range loadFixtures(t) {
		t.Run(f.name, func(t *testing.T) {
			data, err := os.ReadFile(f.path())
			if err != nil {
				t.Fatal(err)
			}

			img, err := DecodeBytes(data)
			skipUntilImplemented(t, err)
			if err != nil {
				t.Fatalf("Decode (%s): %v", f.encoder(), err)
			}

			bounds := img.Bounds()
			if bounds.Dx() != f.width || bounds.Dy() != f.height {
				t.Fatalf("size = %dx%d, reference is %dx%d",
					bounds.Dx(), bounds.Dy(), f.width, f.height)
			}
			if got := hashPixels(img); got != f.hash {
				t.Errorf("pixels differ from reference (%s)\n got %s\nwant %s",
					f.encoder(), got, f.hash)
			}
		})
	}
}
