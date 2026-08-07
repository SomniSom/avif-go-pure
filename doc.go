// Package avif is a pure Go AVIF decoder and encoder.
//
// AVIF is an AV1 still image wrapped in a HEIF/ISOBMFF container, so the work
// splits in two: the container is parsed and written by internal/isobmff, and
// the AV1 bitstream inside it is decoded and encoded by internal/av1.
//
// The package has the same shape as image/png and image/jpeg, so it drops into
// code that already speaks image.Image:
//
//	img, err := avif.Decode(r)
//	err = avif.Encode(w, img, &avif.Options{Quality: 60})
//
// Importing it registers AVIF with image.Decode and image.DecodeConfig, the way
// image/png and image/gif do.
//
// This is a work in progress. The codec is not implemented yet: every entry
// point reports [ErrUnimplemented].
package avif

import "image"

func init() {
	// An AVIF file is an ISOBMFF file whose ftyp box, at offset 4, carries the
	// avif brand. The first four bytes are that box's length, which varies.
	image.RegisterFormat("avif", "????ftypavif", Decode, DecodeConfig)
}
