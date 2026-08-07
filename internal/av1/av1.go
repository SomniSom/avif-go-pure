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

// SequenceHeader holds sequence_header_obu(), section 5.5.1, in the spec's own
// terms. Every field the frame header and the tile decoder refer back to is
// present, so nothing has to re-read the sequence header payload.
type SequenceHeader struct {
	Profile                   uint8
	StillPicture              bool
	ReducedStillPictureHeader bool

	TimingInfoPresent        bool
	NumUnitsInDisplayTick    uint32
	TimeScale                uint32
	EqualPictureInterval     bool
	NumTicksPerPictureMinus1 uint32

	DecoderModelInfoPresent           bool
	BufferDelayLengthMinus1           uint8
	NumUnitsInDecodingTick            uint32
	BufferRemovalTimeLengthMinus1     uint8
	FramePresentationTimeLengthMinus1 uint8

	InitialDisplayDelayPresent          bool
	OperatingPointsCntMinus1            uint8
	OperatingPointIdc                   [MAX_OPERATING_POINTS]uint16
	SeqLevelIdx                         [MAX_OPERATING_POINTS]uint8
	SeqTier                             [MAX_OPERATING_POINTS]uint8
	DecoderModelPresentForThisOp        [MAX_OPERATING_POINTS]bool
	DecoderBufferDelay                  [MAX_OPERATING_POINTS]uint32
	EncoderBufferDelay                  [MAX_OPERATING_POINTS]uint32
	LowDelayModeFlag                    [MAX_OPERATING_POINTS]bool
	InitialDisplayDelayPresentForThisOp [MAX_OPERATING_POINTS]bool
	InitialDisplayDelayMinus1           [MAX_OPERATING_POINTS]uint8
	// OperatingPoint is the index choose_operating_point() settled on, and
	// OperatingPointIdcChosen the OperatingPointIdc variable derived from it.
	OperatingPoint          int
	OperatingPointIdcChosen uint16

	FrameWidthBits  int
	FrameHeightBits int
	MaxFrameWidth   int
	MaxFrameHeight  int

	FrameIDNumbersPresent         bool
	DeltaFrameIDLengthMinus2      uint8
	AdditionalFrameIDLengthMinus1 uint8

	Use128x128Superblock  bool
	EnableFilterIntra     bool
	EnableIntraEdgeFilter bool

	EnableInterintraCompound   bool
	EnableMaskedCompound       bool
	EnableWarpedMotion         bool
	EnableDualFilter           bool
	EnableOrderHint            bool
	EnableJntComp              bool
	EnableRefFrameMvs          bool
	SeqForceScreenContentTools uint8
	SeqForceIntegerMv          uint8
	OrderHintBits              int

	EnableSuperres    bool
	EnableCdef        bool
	EnableRestoration bool

	BitDepth                int
	Monochrome              bool
	NumPlanes               int
	ColorDescriptionPresent bool
	ColorPrimaries          uint8
	TransferChar            uint8
	MatrixCoeffs            uint8
	FullRange               bool
	SubsamplingX            bool
	SubsamplingY            bool
	ChromaSamplePosition    uint8
	SeparateUVDeltaQ        bool

	FilmGrainParamsPresent bool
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

// ParseSequenceHeader finds the sequence header OBU in the configOBUs bytes of
// an AVIF av1C property and parses it. A full av1C payload is also accepted:
// its four byte configuration record starts with a set marker bit, which an OBU
// header can never have, so the two cannot be confused.
func ParseSequenceHeader(configOBUs []byte) (SequenceHeader, error) {
	if len(configOBUs) == 0 {
		return SequenceHeader{}, ErrNotEnoughData
	}
	if configOBUs[0]&0x80 != 0 {
		if len(configOBUs) < 4 {
			return SequenceHeader{}, ErrNotEnoughData
		}
		configOBUs = configOBUs[4:]
		if len(configOBUs) == 0 {
			return SequenceHeader{}, ErrNotEnoughData
		}
	}
	obus, err := SplitOBUs(configOBUs)
	if err != nil {
		return SequenceHeader{}, err
	}
	for _, obu := range obus {
		if obu.Type != OBUSequenceHeader {
			continue
		}
		seq, err := parseSequenceHeaderOBU(obu.Payload)
		if err != nil {
			return SequenceHeader{}, err
		}
		return *seq, nil
	}
	return SequenceHeader{}, ErrBitstream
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
