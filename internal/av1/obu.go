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

// SplitOBUs walks an OBU stream and returns the units in order.
func SplitOBUs(data []byte) ([]OBU, error) {
	if len(data) == 0 {
		return nil, ErrNotEnoughData
	}
	return nil, ErrUnimplemented
}

// AppendOBU writes one OBU, with a size field, onto dst.
func AppendOBU(dst []byte, obu OBU) ([]byte, error) {
	return nil, ErrUnimplemented
}
