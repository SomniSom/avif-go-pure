package av1

// Color primaries, transfer characteristics and matrix coefficients that
// color_config() special cases, section 6.4.2.
const (
	CP_BT_709            = 1
	CP_UNSPECIFIED       = 2
	TC_UNSPECIFIED       = 2
	TC_SRGB              = 13
	MC_IDENTITY          = 0
	MC_UNSPECIFIED       = 2
	CSP_UNKNOWN          = 0
	CSP_VERTICAL         = 1
	CSP_COLOCATED        = 2
	MAX_OPERATING_POINTS = 32
)

// parseSequenceHeaderOBU reads sequence_header_obu(), section 5.5.1, from a
// bare OBU payload.
func parseSequenceHeaderOBU(payload []byte) (*SequenceHeader, error) {
	r := newBitReader(payload)
	seq := &SequenceHeader{}

	seq.Profile = uint8(r.f(3))
	seq.StillPicture = r.f(1) != 0
	seq.ReducedStillPictureHeader = r.f(1) != 0
	if seq.ReducedStillPictureHeader {
		seq.TimingInfoPresent = false
		seq.DecoderModelInfoPresent = false
		seq.InitialDisplayDelayPresent = false
		seq.OperatingPointsCntMinus1 = 0
		seq.OperatingPointIdc[0] = 0
		seq.SeqLevelIdx[0] = uint8(r.f(5))
		seq.SeqTier[0] = 0
		seq.DecoderModelPresentForThisOp[0] = false
		seq.InitialDisplayDelayPresentForThisOp[0] = false
	} else {
		seq.TimingInfoPresent = r.f(1) != 0
		if seq.TimingInfoPresent {
			parseTimingInfo(r, seq)
			seq.DecoderModelInfoPresent = r.f(1) != 0
			if seq.DecoderModelInfoPresent {
				parseDecoderModelInfo(r, seq)
			}
		} else {
			seq.DecoderModelInfoPresent = false
		}
		seq.InitialDisplayDelayPresent = r.f(1) != 0
		seq.OperatingPointsCntMinus1 = uint8(r.f(5))
		for i := 0; i <= int(seq.OperatingPointsCntMinus1); i++ {
			seq.OperatingPointIdc[i] = uint16(r.f(12))
			seq.SeqLevelIdx[i] = uint8(r.f(5))
			if seq.SeqLevelIdx[i] > 7 {
				seq.SeqTier[i] = uint8(r.f(1))
			} else {
				seq.SeqTier[i] = 0
			}
			if seq.DecoderModelInfoPresent {
				seq.DecoderModelPresentForThisOp[i] = r.f(1) != 0
				if seq.DecoderModelPresentForThisOp[i] {
					parseOperatingParametersInfo(r, seq, i)
				}
			} else {
				seq.DecoderModelPresentForThisOp[i] = false
			}
			if seq.InitialDisplayDelayPresent {
				seq.InitialDisplayDelayPresentForThisOp[i] = r.f(1) != 0
				if seq.InitialDisplayDelayPresentForThisOp[i] {
					seq.InitialDisplayDelayMinus1[i] = uint8(r.f(4))
				}
			}
			if r.err != nil {
				return nil, r.err
			}
		}
	}

	// choose_operating_point() is decoder policy; a still image has one
	// operating point and the highest quality choice is the first.
	seq.OperatingPoint = 0
	seq.OperatingPointIdcChosen = seq.OperatingPointIdc[seq.OperatingPoint]

	frameWidthBitsMinus1 := int(r.f(4))
	frameHeightBitsMinus1 := int(r.f(4))
	seq.FrameWidthBits = frameWidthBitsMinus1 + 1
	seq.FrameHeightBits = frameHeightBitsMinus1 + 1
	seq.MaxFrameWidth = int(r.f(seq.FrameWidthBits)) + 1
	seq.MaxFrameHeight = int(r.f(seq.FrameHeightBits)) + 1

	if seq.ReducedStillPictureHeader {
		seq.FrameIDNumbersPresent = false
	} else {
		seq.FrameIDNumbersPresent = r.f(1) != 0
	}
	if seq.FrameIDNumbersPresent {
		seq.DeltaFrameIDLengthMinus2 = uint8(r.f(4))
		seq.AdditionalFrameIDLengthMinus1 = uint8(r.f(3))
	}

	seq.Use128x128Superblock = r.f(1) != 0
	seq.EnableFilterIntra = r.f(1) != 0
	seq.EnableIntraEdgeFilter = r.f(1) != 0

	if seq.ReducedStillPictureHeader {
		seq.EnableInterintraCompound = false
		seq.EnableMaskedCompound = false
		seq.EnableWarpedMotion = false
		seq.EnableDualFilter = false
		seq.EnableOrderHint = false
		seq.EnableJntComp = false
		seq.EnableRefFrameMvs = false
		seq.SeqForceScreenContentTools = SELECT_SCREEN_CONTENT_TOOLS
		seq.SeqForceIntegerMv = SELECT_INTEGER_MV
		seq.OrderHintBits = 0
	} else {
		seq.EnableInterintraCompound = r.f(1) != 0
		seq.EnableMaskedCompound = r.f(1) != 0
		seq.EnableWarpedMotion = r.f(1) != 0
		seq.EnableDualFilter = r.f(1) != 0
		seq.EnableOrderHint = r.f(1) != 0
		if seq.EnableOrderHint {
			seq.EnableJntComp = r.f(1) != 0
			seq.EnableRefFrameMvs = r.f(1) != 0
		} else {
			seq.EnableJntComp = false
			seq.EnableRefFrameMvs = false
		}
		seqChooseScreenContentTools := r.f(1) != 0
		if seqChooseScreenContentTools {
			seq.SeqForceScreenContentTools = SELECT_SCREEN_CONTENT_TOOLS
		} else {
			seq.SeqForceScreenContentTools = uint8(r.f(1))
		}
		if seq.SeqForceScreenContentTools > 0 {
			seqChooseIntegerMv := r.f(1) != 0
			if seqChooseIntegerMv {
				seq.SeqForceIntegerMv = SELECT_INTEGER_MV
			} else {
				seq.SeqForceIntegerMv = uint8(r.f(1))
			}
		} else {
			seq.SeqForceIntegerMv = SELECT_INTEGER_MV
		}
		if seq.EnableOrderHint {
			seq.OrderHintBits = int(r.f(3)) + 1
		} else {
			seq.OrderHintBits = 0
		}
	}

	seq.EnableSuperres = r.f(1) != 0
	seq.EnableCdef = r.f(1) != 0
	seq.EnableRestoration = r.f(1) != 0
	if err := parseColorConfig(r, seq); err != nil {
		return nil, err
	}
	seq.FilmGrainParamsPresent = r.f(1) != 0

	if r.err != nil {
		return nil, r.err
	}
	return seq, nil
}

// 5.5.3.
func parseTimingInfo(r *bitReader, seq *SequenceHeader) {
	seq.NumUnitsInDisplayTick = r.f(32)
	seq.TimeScale = r.f(32)
	seq.EqualPictureInterval = r.f(1) != 0
	if seq.EqualPictureInterval {
		seq.NumTicksPerPictureMinus1 = r.uvlc()
	}
}

// 5.5.4.
func parseDecoderModelInfo(r *bitReader, seq *SequenceHeader) {
	seq.BufferDelayLengthMinus1 = uint8(r.f(5))
	seq.NumUnitsInDecodingTick = r.f(32)
	seq.BufferRemovalTimeLengthMinus1 = uint8(r.f(5))
	seq.FramePresentationTimeLengthMinus1 = uint8(r.f(5))
}

// 5.5.5.
func parseOperatingParametersInfo(r *bitReader, seq *SequenceHeader, op int) {
	n := int(seq.BufferDelayLengthMinus1) + 1
	seq.DecoderBufferDelay[op] = r.f(n)
	seq.EncoderBufferDelay[op] = r.f(n)
	seq.LowDelayModeFlag[op] = r.f(1) != 0
}

// 5.5.2.
func parseColorConfig(r *bitReader, seq *SequenceHeader) error {
	highBitdepth := r.f(1) != 0
	switch {
	case seq.Profile == 2 && highBitdepth:
		if r.f(1) != 0 { // twelve_bit
			seq.BitDepth = 12
		} else {
			seq.BitDepth = 10
		}
	case seq.Profile <= 2:
		if highBitdepth {
			seq.BitDepth = 10
		} else {
			seq.BitDepth = 8
		}
	default:
		// seq_profile is three bits wide but only 0..2 are defined.
		return ErrUnsupported
	}

	if seq.Profile == 1 {
		seq.Monochrome = false
	} else {
		seq.Monochrome = r.f(1) != 0
	}
	if seq.Monochrome {
		seq.NumPlanes = 1
	} else {
		seq.NumPlanes = 3
	}

	seq.ColorDescriptionPresent = r.f(1) != 0
	if seq.ColorDescriptionPresent {
		seq.ColorPrimaries = uint8(r.f(8))
		seq.TransferChar = uint8(r.f(8))
		seq.MatrixCoeffs = uint8(r.f(8))
	} else {
		seq.ColorPrimaries = CP_UNSPECIFIED
		seq.TransferChar = TC_UNSPECIFIED
		seq.MatrixCoeffs = MC_UNSPECIFIED
	}

	switch {
	case seq.Monochrome:
		seq.FullRange = r.f(1) != 0
		seq.SubsamplingX = true
		seq.SubsamplingY = true
		seq.ChromaSamplePosition = CSP_UNKNOWN
		seq.SeparateUVDeltaQ = false
		return r.err
	case seq.ColorPrimaries == CP_BT_709 && seq.TransferChar == TC_SRGB &&
		seq.MatrixCoeffs == MC_IDENTITY:
		seq.FullRange = true
		seq.SubsamplingX = false
		seq.SubsamplingY = false
	default:
		seq.FullRange = r.f(1) != 0
		switch seq.Profile {
		case 0:
			seq.SubsamplingX = true
			seq.SubsamplingY = true
		case 1:
			seq.SubsamplingX = false
			seq.SubsamplingY = false
		default:
			if seq.BitDepth == 12 {
				seq.SubsamplingX = r.f(1) != 0
				if seq.SubsamplingX {
					seq.SubsamplingY = r.f(1) != 0
				} else {
					seq.SubsamplingY = false
				}
			} else {
				seq.SubsamplingX = true
				seq.SubsamplingY = false
			}
		}
		if seq.SubsamplingX && seq.SubsamplingY {
			seq.ChromaSamplePosition = uint8(r.f(2))
		}
	}
	seq.SeparateUVDeltaQ = r.f(1) != 0
	return r.err
}

// ParseSequenceHeaderOBU reads a bare sequence header OBU payload, without the
// OBU header that would precede it in a bitstream.
func ParseSequenceHeaderOBU(payload []byte) (*SequenceHeader, error) {
	if len(payload) == 0 {
		return nil, ErrNotEnoughData
	}
	return parseSequenceHeaderOBU(payload)
}
