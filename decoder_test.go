package avif

import (
	"bytes"
	"errors"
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
