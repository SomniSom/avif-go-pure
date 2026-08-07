// Package av1 decodes and encodes the AV1 bitstream that an AVIF file carries
// as its payload.
//
// AV1 data is a sequence of open bitstream units (OBUs). A still image needs
// two of them: a sequence header describing the frame size and color format,
// and a key frame holding the coded picture.
package av1

import "errors"

// Errors reported by the bitstream layer.
var (
	ErrBitstream     = errors.New("av1: bitstream error")
	ErrNotEnoughData = errors.New("av1: not enough data")
	ErrUnsupported   = errors.New("av1: unsupported feature")
	ErrUnimplemented = errors.New("av1: not implemented")
)

// SequenceHeader is the subset of the AV1 sequence header an AVIF decoder
// needs: the frame geometry and the color format the planes come back in.
type SequenceHeader struct {
	Profile        uint8
	MaxFrameWidth  int
	MaxFrameHeight int
	BitDepth       int
	Monochrome     bool
	SubsamplingX   bool
	SubsamplingY   bool
	ColorPrimaries uint8
	TransferChar   uint8
	MatrixCoeffs   uint8
	FullRange      bool
}

// Frame is one decoded picture, as planes in the sequence header's color
// format. Stride is in bytes, and for a 10 or 12 bit sequence each sample takes
// two bytes.
type Frame struct {
	Width   int
	Height  int
	Y       []byte
	Cb      []byte
	Cr      []byte
	YStride int
	CStride int
}

// Config configures [Encode].
type Config struct {
	Width      int
	Height     int
	BitDepth   int
	Monochrome bool
	// Quantizer is the base q index in 0..255. Lower is better looking and
	// larger.
	Quantizer int
	// Lossless reproduces the input exactly, overriding Quantizer.
	Lossless bool
}

// ParseSequenceHeader reads a sequence header OBU payload, which an AVIF file
// stores in its av1C property.
func ParseSequenceHeader(payload []byte) (SequenceHeader, error) {
	if len(payload) == 0 {
		return SequenceHeader{}, ErrNotEnoughData
	}
	return SequenceHeader{}, ErrUnimplemented
}

// DecodeFrame decodes the first key frame in an OBU stream, using seq for the
// parameters the frame header refers back to.
func DecodeFrame(seq *SequenceHeader, data []byte) (*Frame, error) {
	if seq == nil {
		return nil, ErrBitstream
	}
	return nil, ErrUnimplemented
}

// Encode codes a single key frame, returning the OBU stream and the sequence
// header payload to store in the av1C property.
func Encode(frame *Frame, cfg *Config) (obus []byte, av1c []byte, err error) {
	if frame == nil || cfg == nil {
		return nil, nil, ErrBitstream
	}
	return nil, nil, ErrUnimplemented
}
