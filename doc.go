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
// Encoding is not implemented yet and reports [ErrUnimplemented].
//
// # Decoded types
//
// Decode returns whichever concrete type holds the decoded samples without a
// conversion, so an eight bit file never leaves the YUV domain:
//
//	8 bit, color, opaque                *image.YCbCr
//	8 bit, color, straight alpha        *image.NYCbCrA
//	8 bit, monochrome, opaque           *image.Gray
//	8 bit, premultiplied alpha          *image.NRGBA
//	8 bit, monochrome with alpha        *image.NRGBA
//	10 or 12 bit, monochrome, opaque    *image.Gray16
//	10 or 12 bit, anything else         *image.NRGBA64
//
// DecodeConfig reports the matching color model for the same file without
// touching the bitstream.
//
// Above eight bits there is no image type in the standard library that can hold
// subsampled YCbCr, so those files are converted to straight alpha RGB at 16
// bits per channel. Samples are widened from the coded depth by scaling to
// 0..65535, which is exact: for 10 and 12 bits it is the same number as filling
// the low bits by replication.
//
// Premultiplied alpha is also converted, because undoing the multiplication is
// defined on RGB and cannot be expressed on YCbCr planes.
//
// # Color conversion
//
// AV1 decoding is normative and stops at the YUV samples. Turning those into
// RGB is not part of the bitstream specification, so this package follows
// libavif: BT.601 style coefficients selected by the file's matrix_coefficients
// and full_range_flag, applied in 32 bit floating point, with bilinear chroma
// upsampling. That matches what avifdec writes, sample for sample.
//
// Go's own color.YCbCr conversion is a fixed point approximation of the same
// formulas and differs from it by up to one in eight bit output, so drawing an
// *image.YCbCr returned here into an RGBA image does not reproduce libavif's
// pixels exactly. The YUV samples themselves are exact either way.
package avif

import "image"

func init() {
	// An AVIF file is an ISOBMFF file whose ftyp box, at offset 4, carries the
	// avif brand. The first four bytes are that box's length, which varies.
	image.RegisterFormat("avif", "????ftypavif", Decode, DecodeConfig)
}
