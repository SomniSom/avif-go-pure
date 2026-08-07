package avif

import (
	"bytes"
	"errors"
	"testing"
)

func TestDecodeReportsUnimplemented(t *testing.T) {
	// A minimal ftyp box with the avif brand, enough to get past the length
	// check and into the container parser.
	file := []byte("\x00\x00\x00\x10ftypavif\x00\x00\x00\x00")

	if _, err := Decode(bytes.NewReader(file)); !errors.Is(err, ErrUnimplemented) {
		t.Fatalf("Decode returned %v, expected ErrUnimplemented", err)
	}
	if _, err := DecodeConfig(bytes.NewReader(file)); !errors.Is(err, ErrUnimplemented) {
		t.Fatalf("DecodeConfig returned %v, expected ErrUnimplemented", err)
	}
}
