// Package isobmff reads and writes the ISO base media file format boxes that
// make up a HEIF file, which is the container AVIF stores its AV1 payload in.
//
// A file is a flat sequence of boxes, each with a 32-bit size, a four character
// type, and a body that is either payload bytes or more boxes. AVIF only needs
// a handful of them: ftyp for the brand, meta for the item metadata, and mdat
// for the coded payload the metadata points into.
package isobmff

import "errors"

// Errors reported by the container parser.
var (
	ErrTruncated     = errors.New("isobmff: box extends past the end of the file")
	ErrBadBoxSize    = errors.New("isobmff: box size is smaller than its header")
	ErrMissingBox    = errors.New("isobmff: required box is missing")
	ErrUnimplemented = errors.New("isobmff: not implemented")
)

// BoxType is a four character box identifier, stored big-endian in the file.
type BoxType [4]byte

// The box types an AVIF file is built from.
var (
	TypeFtyp = BoxType{'f', 't', 'y', 'p'}
	TypeMeta = BoxType{'m', 'e', 't', 'a'}
	TypeHdlr = BoxType{'h', 'd', 'l', 'r'}
	TypePitm = BoxType{'p', 'i', 't', 'm'}
	TypeIloc = BoxType{'i', 'l', 'o', 'c'}
	TypeIinf = BoxType{'i', 'i', 'n', 'f'}
	TypeInfe = BoxType{'i', 'n', 'f', 'e'}
	TypeIprp = BoxType{'i', 'p', 'r', 'p'}
	TypeIpco = BoxType{'i', 'p', 'c', 'o'}
	TypeIpma = BoxType{'i', 'p', 'm', 'a'}
	TypeIref = BoxType{'i', 'r', 'e', 'f'}
	TypeIspe = BoxType{'i', 's', 'p', 'e'}
	TypePixi = BoxType{'p', 'i', 'x', 'i'}
	TypeAv1C = BoxType{'a', 'v', '1', 'C'}
	TypeMdat = BoxType{'m', 'd', 'a', 't'}
)

func (t BoxType) String() string { return string(t[:]) }

// Box is one parsed box. Payload is the body with the size and type header
// stripped; for a container box it is the bytes its children were parsed from.
type Box struct {
	Type     BoxType
	Payload  []byte
	Children []Box
}

// Item is one entry of the meta box: a coded payload plus the properties that
// describe it. The primary item holds the picture, and an auxiliary item may
// hold its alpha plane.
type Item struct {
	ID       uint32
	Type     BoxType
	Data     []byte
	Width    int
	Height   int
	BitDepth int
	// AV1Config is the raw av1C box payload, which carries the AV1 sequence
	// header the decoder needs before the first frame.
	AV1Config []byte
}

// File is a parsed AVIF container.
type File struct {
	Brand     BoxType
	Boxes     []Box
	Items     []Item
	PrimaryID uint32
	AlphaID   uint32
	HasAlpha  bool
}

// Parse reads the box structure of an AVIF file and resolves its items.
func Parse(data []byte) (*File, error) {
	if len(data) < 8 {
		return nil, ErrTruncated
	}
	return nil, ErrUnimplemented
}

// PrimaryItem returns the item holding the picture.
func (f *File) PrimaryItem() (*Item, error) {
	return nil, ErrUnimplemented
}

// AlphaItem returns the auxiliary item holding the alpha plane, if there is
// one.
func (f *File) AlphaItem() (*Item, error) {
	return nil, ErrUnimplemented
}
