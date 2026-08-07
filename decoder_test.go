package avif

import (
	"bytes"
	"errors"
	"image/color"
	"os"
	"testing"
)

func TestDecodeReportsUnimplemented(t *testing.T) {
	fixtures := loadFixtures(t)
	data, err := os.ReadFile(fixtures[0].path())
	if err != nil {
		t.Fatal(err)
	}

	if _, err := Decode(bytes.NewReader(data)); !errors.Is(err, ErrUnimplemented) {
		t.Fatalf("Decode returned %v, expected ErrUnimplemented", err)
	}
}

// TestDecodeConfigRejectsBadContainer checks that a file that never reaches an
// item reports a container error rather than the bitstream stub's.
func TestDecodeConfigRejectsBadContainer(t *testing.T) {
	file := []byte("\x00\x00\x00\x10ftypavif\x00\x00\x00\x00")

	if _, err := DecodeConfig(bytes.NewReader(file)); !errors.Is(err, ErrBitstream) {
		t.Fatalf("DecodeConfig returned %v, expected ErrBitstream", err)
	}
}

func TestDecodeConfigColorModel(t *testing.T) {
	for _, f := range loadFixtures(t)[:1] {
		data, err := os.ReadFile(f.path())
		if err != nil {
			t.Fatal(err)
		}
		config, err := DecodeConfigBytes(data)
		if err != nil {
			t.Fatal(err)
		}
		if config.ColorModel != color.YCbCrModel {
			t.Errorf("color model = %v, want YCbCr", config.ColorModel)
		}
	}
}
