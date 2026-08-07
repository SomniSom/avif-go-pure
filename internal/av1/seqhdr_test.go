package av1

import (
	"strings"
	"testing"
)

// bitsOf renders v as n bits, high order first, for building syntax by hand.
func bitsOf(v uint32, n int) string {
	var sb strings.Builder
	for i := n - 1; i >= 0; i-- {
		if v>>uint(i)&1 != 0 {
			sb.WriteByte('1')
		} else {
			sb.WriteByte('0')
		}
	}
	return sb.String()
}

// reducedStillPictureHeader builds the sequence_header_obu() an AVIF encoder
// writes for a plain 8 bit 4:2:0 still image.
func reducedStillPictureHeader(width, height int) string {
	return strings.Join([]string{
		bitsOf(0, 3), // seq_profile
		"1",          // still_picture
		"1",          // reduced_still_picture_header
		bitsOf(0, 5), // seq_level_idx[0]
		bitsOf(15, 4),
		bitsOf(15, 4),
		bitsOf(uint32(width-1), 16),
		bitsOf(uint32(height-1), 16),
		"0",           // use_128x128_superblock
		"1",           // enable_filter_intra
		"1",           // enable_intra_edge_filter
		"0",           // enable_superres
		"1",           // enable_cdef
		"0",           // enable_restoration
		"0",           // high_bitdepth
		"0",           // mono_chrome
		"1",           // color_description_present_flag
		bitsOf(1, 8),  // color_primaries CP_BT_709
		bitsOf(13, 8), // transfer_characteristics TC_SRGB
		bitsOf(1, 8),  // matrix_coefficients, not MC_IDENTITY
		"0",           // color_range
		bitsOf(0, 2),  // chroma_sample_position
		"0",           // separate_uv_delta_q
		"0",           // film_grain_params_present
	}, "")
}

func TestParseSequenceHeaderReducedStillPicture(t *testing.T) {
	seq, err := ParseSequenceHeaderOBU(bitPattern(reducedStillPictureHeader(900, 600)))
	if err != nil {
		t.Fatalf("ParseSequenceHeaderOBU: %v", err)
	}
	if !seq.StillPicture || !seq.ReducedStillPictureHeader {
		t.Errorf("still_picture = %v, reduced = %v, want both set", seq.StillPicture, seq.ReducedStillPictureHeader)
	}
	if seq.MaxFrameWidth != 900 || seq.MaxFrameHeight != 600 {
		t.Errorf("max frame size = %dx%d, want 900x600", seq.MaxFrameWidth, seq.MaxFrameHeight)
	}
	if seq.BitDepth != 8 || seq.Monochrome || seq.NumPlanes != 3 {
		t.Errorf("depth %d, mono %v, planes %d", seq.BitDepth, seq.Monochrome, seq.NumPlanes)
	}
	if !seq.SubsamplingX || !seq.SubsamplingY {
		t.Errorf("subsampling = %v/%v, want 4:2:0", seq.SubsamplingX, seq.SubsamplingY)
	}
	// The reduced header forces every inter tool off and both seq_force values
	// to their SELECT constants.
	if seq.EnableOrderHint || seq.OrderHintBits != 0 || seq.EnableWarpedMotion {
		t.Errorf("inter tools leaked into a reduced still picture header")
	}
	if seq.SeqForceScreenContentTools != SELECT_SCREEN_CONTENT_TOOLS ||
		seq.SeqForceIntegerMv != SELECT_INTEGER_MV {
		t.Errorf("seq_force = %d/%d, want the SELECT constants",
			seq.SeqForceScreenContentTools, seq.SeqForceIntegerMv)
	}
	if seq.FrameIDNumbersPresent || seq.FilmGrainParamsPresent {
		t.Errorf("frame ids or film grain signalled")
	}
}

func TestColorConfigIdentityMatrix(t *testing.T) {
	// BT.709 primaries with sRGB transfer and the identity matrix is the one
	// case where color_range and the subsampling are implied rather than read.
	hdr := strings.Join([]string{
		bitsOf(1, 3), // seq_profile 1, which allows 4:4:4
		"1", "1",
		bitsOf(0, 5),
		bitsOf(15, 4), bitsOf(15, 4),
		bitsOf(63, 16), bitsOf(63, 16),
		"0", "0", "0",
		"0", "0", "0",
		"0",           // high_bitdepth
		"1",           // color_description_present_flag
		bitsOf(1, 8),  // CP_BT_709
		bitsOf(13, 8), // TC_SRGB
		bitsOf(0, 8),  // MC_IDENTITY
		"0",           // separate_uv_delta_q
		"0",           // film_grain_params_present
	}, "")
	seq, err := ParseSequenceHeaderOBU(bitPattern(hdr))
	if err != nil {
		t.Fatalf("ParseSequenceHeaderOBU: %v", err)
	}
	if !seq.FullRange {
		t.Errorf("color_range = %v, want full", seq.FullRange)
	}
	if seq.SubsamplingX || seq.SubsamplingY {
		t.Errorf("subsampling = %v/%v, want 4:4:4", seq.SubsamplingX, seq.SubsamplingY)
	}
}

func TestColorConfigMonochrome(t *testing.T) {
	hdr := strings.Join([]string{
		bitsOf(0, 3), "1", "1",
		bitsOf(0, 5),
		bitsOf(15, 4), bitsOf(15, 4),
		bitsOf(63, 16), bitsOf(63, 16),
		"0", "0", "0",
		"0", "0", "0",
		"1", // high_bitdepth, so 10 bit
		"1", // mono_chrome
		"0", // color_description_present_flag
		"0", // color_range
		"0", // film_grain_params_present
	}, "")
	seq, err := ParseSequenceHeaderOBU(bitPattern(hdr))
	if err != nil {
		t.Fatalf("ParseSequenceHeaderOBU: %v", err)
	}
	if seq.BitDepth != 10 || !seq.Monochrome || seq.NumPlanes != 1 {
		t.Errorf("depth %d, mono %v, planes %d, want 10 bit monochrome",
			seq.BitDepth, seq.Monochrome, seq.NumPlanes)
	}
	// Monochrome forces the subsampling flags on and skips
	// chroma_sample_position and separate_uv_delta_q entirely.
	if !seq.SubsamplingX || !seq.SubsamplingY || seq.SeparateUVDeltaQ {
		t.Errorf("monochrome derived subsampling %v/%v, separate_uv_delta_q %v",
			seq.SubsamplingX, seq.SubsamplingY, seq.SeparateUVDeltaQ)
	}
	if seq.ColorPrimaries != CP_UNSPECIFIED || seq.MatrixCoeffs != MC_UNSPECIFIED {
		t.Errorf("absent color description did not default to unspecified")
	}
}

func TestParseSequenceHeaderFromConfigOBUs(t *testing.T) {
	payload := bitPattern(reducedStillPictureHeader(64, 64))
	stream, err := AppendOBU(nil, OBU{Type: OBUSequenceHeader, Payload: payload})
	if err != nil {
		t.Fatalf("AppendOBU: %v", err)
	}
	seq, err := ParseSequenceHeader(stream)
	if err != nil {
		t.Fatalf("ParseSequenceHeader over configOBUs: %v", err)
	}
	if seq.MaxFrameWidth != 64 {
		t.Errorf("max_frame_width = %d, want 64", seq.MaxFrameWidth)
	}

	// The same bytes behind an av1C configuration record, which decoders that
	// hand over the whole box payload produce.
	record := append([]byte{0x81, 0x00, 0x0c, 0x00}, stream...)
	seq, err = ParseSequenceHeader(record)
	if err != nil {
		t.Fatalf("ParseSequenceHeader over an av1C payload: %v", err)
	}
	if seq.MaxFrameWidth != 64 {
		t.Errorf("max_frame_width = %d, want 64", seq.MaxFrameWidth)
	}
}

func TestParseSequenceHeaderTruncated(t *testing.T) {
	full := bitPattern(reducedStillPictureHeader(900, 600))
	for n := 0; n < len(full); n++ {
		if _, err := ParseSequenceHeaderOBU(full[:n]); err == nil {
			t.Errorf("%d byte prefix parsed without error", n)
		}
	}
}

func FuzzParseSequenceHeader(f *testing.F) {
	f.Add(bitPattern(reducedStillPictureHeader(900, 600)))
	f.Add(bitPattern(reducedStillPictureHeader(1, 1)))
	stream, _ := AppendOBU(nil, OBU{
		Type:    OBUSequenceHeader,
		Payload: bitPattern(reducedStillPictureHeader(64, 64)),
	})
	f.Add(stream)
	f.Fuzz(func(t *testing.T, data []byte) {
		if seq, err := ParseSequenceHeader(data); err == nil {
			// A header that parsed has to describe a frame a decoder can
			// allocate for.
			if seq.MaxFrameWidth < 1 || seq.MaxFrameHeight < 1 {
				t.Fatalf("accepted a %dx%d frame", seq.MaxFrameWidth, seq.MaxFrameHeight)
			}
			if seq.BitDepth != 8 && seq.BitDepth != 10 && seq.BitDepth != 12 {
				t.Fatalf("accepted a bit depth of %d", seq.BitDepth)
			}
		}
		if seq, err := ParseSequenceHeaderOBU(data); err == nil {
			// Whatever the sequence header says, a frame header parsed against
			// it must not panic either.
			ParseFrameOBUs(seq, data)
		}
	})
}
