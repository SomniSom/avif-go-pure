package av1

// OBUType identifies what an open bitstream unit carries.
type OBUType uint8

// The OBU types defined by the AV1 specification. A still image only uses
// OBUSequenceHeader, OBUFrame (or the header/tile group pair), and the metadata
// and temporal delimiter units.
const (
	OBUSequenceHeader    OBUType = 1
	OBUTemporalDelim     OBUType = 2
	OBUFrameHeader       OBUType = 3
	OBUTileGroup         OBUType = 4
	OBUMetadata          OBUType = 5
	OBUFrame             OBUType = 6
	OBURedundantFrameHdr OBUType = 7
	OBUTileList          OBUType = 8
	OBUPadding           OBUType = 15
)

// OBU is one open bitstream unit, with its header stripped.
type OBU struct {
	Type         OBUType
	TemporalID   uint8
	SpatialID    uint8
	Payload      []byte
	HasSizeField bool
}

// SplitOBUs walks an OBU stream and returns the units in order, sections 5.3.1
// to 5.3.3. Units whose contents this package does not parse (temporal
// delimiters, metadata, padding and reserved types) are returned with their
// payload intact for the caller to skip.
func SplitOBUs(data []byte) ([]OBU, error) {
	if len(data) == 0 {
		return nil, ErrNotEnoughData
	}
	var obus []OBU
	pos := 0
	for pos < len(data) {
		r := newBitReader(data[pos:])

		// 5.3.2.
		if r.f(1) != 0 {
			return nil, ErrBitstream
		}
		obuType := OBUType(r.f(4))
		obuExtensionFlag := r.f(1)
		obuHasSizeField := r.f(1)
		r.f(1) // obu_reserved_1bit
		var temporalID, spatialID uint8
		if obuExtensionFlag == 1 {
			// 5.3.3.
			temporalID = uint8(r.f(3))
			spatialID = uint8(r.f(2))
			r.f(3) // extension_header_reserved_3bits
		}
		if r.err != nil {
			return nil, r.err
		}

		var obuSize uint64
		if obuHasSizeField == 1 {
			obuSize = r.leb128()
			if r.err != nil {
				return nil, r.err
			}
		} else {
			// 5.3.1: an OBU without a size field runs to the end of the data
			// it was handed, less its own header.
			obuSize = uint64(len(data)-pos) - 1 - uint64(obuExtensionFlag)
		}

		headerBytes := r.position() / 8
		start := pos + headerBytes
		if obuSize > uint64(len(data)-start) {
			return nil, ErrNotEnoughData
		}
		end := start + int(obuSize)

		obus = append(obus, OBU{
			Type:         obuType,
			TemporalID:   temporalID,
			SpatialID:    spatialID,
			Payload:      data[start:end],
			HasSizeField: obuHasSizeField == 1,
		})
		pos = end
	}
	return obus, nil
}

// AppendOBU writes one OBU, with a size field, onto dst.
func AppendOBU(dst []byte, obu OBU) ([]byte, error) {
	if obu.Type > 15 {
		return nil, ErrBitstream
	}
	if obu.TemporalID > 7 || obu.SpatialID > 3 {
		return nil, ErrBitstream
	}
	extension := obu.TemporalID != 0 || obu.SpatialID != 0

	header := byte(obu.Type) << 3
	if extension {
		header |= 1 << 2
	}
	header |= 1 << 1 // obu_has_size_field
	dst = append(dst, header)
	if extension {
		dst = append(dst, obu.TemporalID<<5|obu.SpatialID<<3)
	}
	dst = appendLeb128(dst, uint64(len(obu.Payload)))
	return append(dst, obu.Payload...), nil
}
