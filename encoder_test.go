package avif

import (
	"errors"
	"image"
	"io"
	"testing"
)

func TestEncodeRejectsOutOfRangeOptions(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))

	for _, opts := range []*Options{{Quality: 101}, {Quality: -1}, {Effort: 10}, {Effort: -1}} {
		if err := Encode(io.Discard, img, opts); !errors.Is(err, ErrInvalidParam) {
			t.Fatalf("Encode with %+v returned %v, expected ErrInvalidParam", opts, err)
		}
	}
}

func TestEncodeReportsUnimplemented(t *testing.T) {
	img := image.NewNRGBA(image.Rect(0, 0, 4, 4))

	if err := Encode(io.Discard, img, nil); !errors.Is(err, ErrUnimplemented) {
		t.Fatalf("Encode returned %v, expected ErrUnimplemented", err)
	}
}
