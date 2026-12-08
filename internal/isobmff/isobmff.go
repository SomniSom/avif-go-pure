// Package isobmff reads and writes the ISO base media file format boxes that
// make up a HEIF file, which is the container AVIF stores its AV1 payload in.
//
// A file is a flat sequence of boxes, each with a 32-bit size, a four character
// type, and a body that is either payload bytes or more boxes. AVIF only needs
// a handful of them: ftyp for the brand, meta for the item metadata, and mdat
// for the coded payload the metadata points into.
package isobmff

import (
	"encoding/binary"
	"errors"
)

// Errors reported by the container parser.
var (
	ErrTruncated     = errors.New("isobmff: box extends past the end of the file")
	ErrBadBoxSize    = errors.New("isobmff: box size is smaller than its header")
	ErrMissingBox    = errors.New("isobmff: required box is missing")
	ErrUnsupported   = errors.New("isobmff: unsupported container feature")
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
	TypeIdat = BoxType{'i', 'd', 'a', 't'}
	TypeAuxC = BoxType{'a', 'u', 'x', 'C'}
	TypePasp = BoxType{'p', 'a', 's', 'p'}
	TypeClap = BoxType{'c', 'l', 'a', 'p'}
	TypeIrot = BoxType{'i', 'r', 'o', 't'}
	TypeImir = BoxType{'i', 'm', 'i', 'r'}
	TypeColr = BoxType{'c', 'o', 'l', 'r'}
	TypeUUID = BoxType{'u', 'u', 'i', 'd'}
	TypeAv01 = BoxType{'a', 'v', '0', '1'}
)

// The item reference types the decoder acts on.
var (
	TypeGrid = BoxType{'g', 'r', 'i', 'd'}

	RefAuxl = BoxType{'a', 'u', 'x', 'l'}
	RefDimg = BoxType{'d', 'i', 'm', 'g'}
)

// AlphaAuxType is the aux_type URN that marks an auxiliary item as the alpha
// plane of the item it is linked to.
const AlphaAuxType = "urn:mpeg:mpegB:cicp:systems:auxiliary:alpha"

func (t BoxType) String() string { return string(t[:]) }

// Box is one parsed box. Payload is the body with the size and type header
// stripped; for a container box it is the bytes its children were parsed from.
type Box struct {
	Type     BoxType
	Payload  []byte
	Children []Box
}

// Reference is one entry of the iref box: every item in To is linked to From
// by a relation of type Type.
type Reference struct {
	Type BoxType
	From uint32
	To   []uint32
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
	// ConfigOBUs is the part of AV1Config past the four byte configuration
	// record, holding whole OBUs.
	ConfigOBUs []byte

	// Color format, as declared by av1C. The bitstream repeats all of it, so
	// these only serve callers that must not parse the bitstream.
	Monochrome           bool
	SubsamplingX         bool
	SubsamplingY         bool
	ChromaSamplePosition uint8
	Profile              uint8

	// AuxType is the aux_type URN of an auxiliary item, empty otherwise.
	AuxType string

	// PixelAspect is the pasp property, zero when absent.
	PixelAspectH uint32
	PixelAspectV uint32
	// CleanAperture is the clap property in the order it is stored:
	// width numerator and denominator, height numerator and denominator,
	// horizontal offset numerator and denominator, vertical offset numerator
	// and denominator.
	CleanAperture    [8]uint32
	HasCleanAperture bool

	// Rotation is the irot angle in units of 90 degrees counter-clockwise.
	Rotation uint8
	// Mirror is the imir axis, 0 for a vertical and 1 for a horizontal flip.
	// It only applies when HasMirror is set.
	Mirror    uint8
	HasMirror bool

	// Color information from a colr box of either flavor. Only one of the two
	// can be present per item.
	HasNCLX        bool
	ColorPrimaries uint16
	TransferChar   uint16
	MatrixCoeffs   uint16
	FullRange      bool
	ICCProfile     []byte
}

// File is a parsed AVIF container.
type File struct {
	Brand            BoxType
	CompatibleBrands []BoxType
	Handler          BoxType
	Boxes            []Box
	Items            []Item
	References       []Reference
	PrimaryID        uint32
	AlphaID          uint32
	HasAlpha         bool
}

// maxBoxDepth bounds recursion into container boxes, so that a file claiming
// to nest boxes forever cannot exhaust the stack.
const maxBoxDepth = 16

func be16(b []byte) uint16 { return binary.BigEndian.Uint16(b) }
func be32(b []byte) uint32 { return binary.BigEndian.Uint32(b) }
func be64(b []byte) uint64 { return binary.BigEndian.Uint64(b) }

// cursor reads big-endian fields out of a box payload. Once a read runs past
// the end the error sticks, so a caller can read a whole box and check once.
type cursor struct {
	b   []byte
	off int
	err error
}

func (c *cursor) fail() {
	if c.err == nil {
		c.err = ErrTruncated
	}
}

func (c *cursor) remaining() int {
	if c.err != nil || c.off > len(c.b) {
		return 0
	}
	return len(c.b) - c.off
}

func (c *cursor) take(n int) []byte {
	if c.err != nil || n < 0 || n > len(c.b)-c.off {
		c.fail()
		return nil
	}
	out := c.b[c.off : c.off+n]
	c.off += n
	return out
}

func (c *cursor) u8() uint8 {
	b := c.take(1)
	if b == nil {
		return 0
	}
	return b[0]
}

func (c *cursor) u16() uint16 {
	b := c.take(2)
	if b == nil {
		return 0
	}
	return be16(b)
}

func (c *cursor) u32() uint32 {
	b := c.take(4)
	if b == nil {
		return 0
	}
	return be32(b)
}

// uint reads a big-endian integer of n bytes, where n is one of the 0, 4 or 8
// widths iloc encodes its offsets with. A width of zero reads nothing and the
// field is defined to be zero.
func (c *cursor) uint(n int) uint64 {
	switch n {
	case 0:
		return 0
	case 4:
		return uint64(c.u32())
	case 8:
		b := c.take(8)
		if b == nil {
			return 0
		}
		return be64(b)
	default:
		if c.err == nil {
			c.err = ErrBadBoxSize
		}
		return 0
	}
}

func (c *cursor) boxType() BoxType {
	var t BoxType
	if b := c.take(4); b != nil {
		copy(t[:], b)
	}
	return t
}

// fullBox reads the version and flags every FullBox starts with.
func (c *cursor) fullBox() (version uint8, flags uint32) {
	v := c.u32()
	return uint8(v >> 24), v & 0xffffff
}

// cstring reads a null terminated string. A run to the end of the payload
// without a terminator is accepted, since encoders have written those.
func (c *cursor) cstring() string {
	if c.err != nil {
		return ""
	}
	for i := c.off; i < len(c.b); i++ {
		if c.b[i] == 0 {
			s := string(c.b[c.off:i])
			c.off = i + 1
			return s
		}
	}
	s := string(c.b[c.off:])
	c.off = len(c.b)
	return s
}

// walkBoxes calls fn for every box laid out end to end in data. A box of type
// uuid is skipped rather than reported, since its type is really the 16 byte
// user type that follows the header.
func walkBoxes(data []byte, fn func(t BoxType, payload []byte) error) error {
	for off := 0; off < len(data); {
		if len(data)-off < 8 {
			return ErrTruncated
		}
		size := uint64(be32(data[off:]))
		var t BoxType
		copy(t[:], data[off+4:off+8])
		header := 8
		switch size {
		case 1:
			if len(data)-off < 16 {
				return ErrTruncated
			}
			size = be64(data[off+8:])
			header = 16
		case 0:
			size = uint64(len(data) - off)
		}
		if size < uint64(header) {
			return ErrBadBoxSize
		}
		if size > uint64(len(data)-off) {
			return ErrTruncated
		}
		if t != TypeUUID {
			if err := fn(t, data[off+header:off+int(size)]); err != nil {
				return err
			}
		}
		off += int(size)
	}
	return nil
}

// containerBody reports the part of a container box's payload that holds its
// children, since several of them prefix the child list with fields of their
// own. The second result is false for a box that is not a container.
func containerBody(t BoxType, payload []byte) ([]byte, bool) {
	switch t {
	case TypeMeta, TypeIref:
		if len(payload) < 4 {
			return nil, false
		}
		return payload[4:], true
	case TypeIinf:
		if len(payload) < 4 {
			return nil, false
		}
		skip := 4 + 2
		if payload[0] != 0 {
			skip = 4 + 4
		}
		if len(payload) < skip {
			return nil, false
		}
		return payload[skip:], true
	case TypeIprp, TypeIpco:
		return payload, true
	default:
		return nil, false
	}
}

func parseBoxes(data []byte, depth int) ([]Box, error) {
	var boxes []Box
	err := walkBoxes(data, func(t BoxType, payload []byte) error {
		box := Box{Type: t, Payload: payload}
		if body, ok := containerBody(t, payload); ok && depth < maxBoxDepth {
			children, err := parseBoxes(body, depth+1)
			if err != nil {
				return err
			}
			box.Children = children
		}
		boxes = append(boxes, box)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return boxes, nil
}

func findBox(boxes []Box, t BoxType) *Box {
	for i := range boxes {
		if boxes[i].Type == t {
			return &boxes[i]
		}
	}
	return nil
}

// property is one entry of the ipco box, addressed by its one based position.
type property struct {
	typ  BoxType
	data []byte
}

// extent is one run of bytes an item's payload is assembled from.
type extent struct {
	offset uint64
	length uint64
}

type itemLocation struct {
	construction uint8
	extents      []extent
}

// Parse reads the box structure of an AVIF file and resolves its items.
func Parse(data []byte) (*File, error) {
	if len(data) < 8 {
		return nil, ErrTruncated
	}
	boxes, err := parseBoxes(data, 0)
	if err != nil {
		return nil, err
	}
	f := &File{Boxes: boxes}

	ftyp := findBox(boxes, TypeFtyp)
	if ftyp == nil {
		return nil, ErrMissingBox
	}
	if err := f.parseFtyp(ftyp.Payload); err != nil {
		return nil, err
	}
	meta := findBox(boxes, TypeMeta)
	if meta == nil {
		return nil, ErrMissingBox
	}
	if err := f.parseMeta(data, meta.Children); err != nil {
		return nil, err
	}
	return f, nil
}

func (f *File) parseFtyp(payload []byte) error {
	c := cursor{b: payload}
	f.Brand = c.boxType()
	c.u32()
	for c.remaining() >= 4 {
		f.CompatibleBrands = append(f.CompatibleBrands, c.boxType())
	}
	return c.err
}

// parseMeta resolves the item metadata. The three encoders in the test corpus
// order the children of meta differently, so every child is collected before
// anything that depends on another child is worked out.
func (f *File) parseMeta(file []byte, children []Box) error {
	var (
		locations map[uint32]itemLocation
		idat      []byte
		props     []property
		assoc     map[uint32][]uint16
		types     = map[uint32]BoxType{}
		haveItems bool
		err       error
	)

	for i := range children {
		child := &children[i]
		switch child.Type {
		case TypeHdlr:
			c := cursor{b: child.Payload}
			c.fullBox()
			c.u32()
			f.Handler = c.boxType()
		case TypePitm:
			c := cursor{b: child.Payload}
			version, _ := c.fullBox()
			if version == 0 {
				f.PrimaryID = uint32(c.u16())
			} else {
				f.PrimaryID = c.u32()
			}
			if c.err != nil {
				return c.err
			}
		case TypeIinf:
			if err = parseIinf(child, types); err != nil {
				return err
			}
			haveItems = true
		case TypeIloc:
			if locations, err = parseIloc(child.Payload); err != nil {
				return err
			}
		case TypeIdat:
			idat = child.Payload
		case TypeIref:
			if err = f.parseIref(child); err != nil {
				return err
			}
		case TypeIprp:
			if ipco := findBox(child.Children, TypeIpco); ipco != nil {
				for _, p := range ipco.Children {
					props = append(props, property{p.Type, p.Payload})
				}
			}
			for _, sub := range child.Children {
				if sub.Type != TypeIpma {
					continue
				}
				if assoc, err = parseIpma(sub.Payload, assoc); err != nil {
					return err
				}
			}
		}
	}

	if !haveItems {
		return ErrMissingBox
	}

	ids := make([]uint32, 0, len(types))
	for id := range types {
		ids = append(ids, id)
	}
	sortIDs(ids)

	for _, id := range ids {
		item := Item{ID: id, Type: types[id]}
		for _, index := range assoc[id] {
			if index == 0 || int(index) > len(props) {
				continue
			}
			p := props[index-1]
			applyProperty(&item, p)
		}
		if loc, ok := locations[id]; ok {
			item.Data = resolveExtents(file, idat, loc)
		}
		f.Items = append(f.Items, item)
	}

	f.resolveAlpha()
	return nil
}

// sortIDs orders item IDs ascending. The list is short enough that an
// insertion sort beats pulling in the sort package's machinery.
func sortIDs(ids []uint32) {
	for i := 1; i < len(ids); i++ {
		for j := i; j > 0 && ids[j-1] > ids[j]; j-- {
			ids[j-1], ids[j] = ids[j], ids[j-1]
		}
	}
}

func parseIinf(iinf *Box, types map[uint32]BoxType) error {
	for _, infe := range iinf.Children {
		if infe.Type != TypeInfe {
			continue
		}
		c := cursor{b: infe.Payload}
		version, _ := c.fullBox()
		var id uint32
		var itemType BoxType
		switch {
		case version < 2:
			id = uint32(c.u16())
			c.u16()
		case version == 2:
			id = uint32(c.u16())
			c.u16()
			itemType = c.boxType()
		default:
			id = c.u32()
			c.u16()
			itemType = c.boxType()
		}
		if c.err != nil {
			return c.err
		}
		types[id] = itemType
	}
	return nil
}

func parseIloc(payload []byte) (map[uint32]itemLocation, error) {
	c := cursor{b: payload}
	version, _ := c.fullBox()
	sizes := c.u8()
	offsetSize, lengthSize := int(sizes>>4), int(sizes&0xf)
	sizes = c.u8()
	baseOffsetSize, indexSize := int(sizes>>4), int(sizes&0xf)
	if version < 1 {
		indexSize = 0
	}

	var count uint32
	if version < 2 {
		count = uint32(c.u16())
	} else {
		count = c.u32()
	}
	if c.err != nil {
		return nil, c.err
	}

	locations := make(map[uint32]itemLocation)
	for i := uint32(0); i < count && c.err == nil; i++ {
		var id uint32
		if version < 2 {
			id = uint32(c.u16())
		} else {
			id = c.u32()
		}
		var construction uint8
		if version == 1 || version == 2 {
			construction = uint8(c.u16() & 0xf)
		}
		c.u16()
		base := c.uint(baseOffsetSize)
		extentCount := int(c.u16())
		loc := itemLocation{construction: construction}
		for e := 0; e < extentCount && c.err == nil; e++ {
			c.uint(indexSize)
			offset := c.uint(offsetSize)
			length := c.uint(lengthSize)
			loc.extents = append(loc.extents, extent{base + offset, length})
		}
		locations[id] = loc
	}
	if c.err != nil {
		return nil, c.err
	}
	return locations, nil
}

func parseIpma(payload []byte, assoc map[uint32][]uint16) (map[uint32][]uint16, error) {
	if assoc == nil {
		assoc = make(map[uint32][]uint16)
	}
	c := cursor{b: payload}
	version, flags := c.fullBox()
	wide := flags&1 != 0
	count := c.u32()
	if c.err != nil {
		return nil, c.err
	}
	for i := uint32(0); i < count && c.err == nil; i++ {
		var id uint32
		if version == 0 {
			id = uint32(c.u16())
		} else {
			id = c.u32()
		}
		n := int(c.u8())
		for a := 0; a < n && c.err == nil; a++ {
			var index uint16
			if wide {
				index = c.u16() & 0x7fff
			} else {
				index = uint16(c.u8() & 0x7f)
			}
			assoc[id] = append(assoc[id], index)
		}
	}
	if c.err != nil {
		return nil, c.err
	}
	return assoc, nil
}

func (f *File) parseIref(iref *Box) error {
	if len(iref.Payload) < 4 {
		return ErrTruncated
	}
	version := iref.Payload[0]
	for _, ref := range iref.Children {
		c := cursor{b: ref.Payload}
		var from uint32
		if version == 0 {
			from = uint32(c.u16())
		} else {
			from = c.u32()
		}
		count := int(c.u16())
		r := Reference{Type: ref.Type, From: from}
		for i := 0; i < count && c.err == nil; i++ {
			if version == 0 {
				r.To = append(r.To, uint32(c.u16()))
			} else {
				r.To = append(r.To, c.u32())
			}
		}
		if c.err != nil {
			return c.err
		}
		f.References = append(f.References, r)
	}
	return nil
}

// resolveExtents slices an item's payload out of the file. A single extent is
// returned as a view into the file; only an item split across several has to be
// copied to make it contiguous.
func resolveExtents(file, idat []byte, loc itemLocation) []byte {
	var source []byte
	switch loc.construction {
	case 0:
		source = file
	case 1:
		source = idat
	default:
		// Construction from another item is not used by any AVIF encoder.
		return nil
	}

	slices := make([][]byte, 0, len(loc.extents))
	total := 0
	for _, e := range loc.extents {
		length := e.length
		if length == 0 {
			// A zero length extent runs to the end of the source.
			if e.offset > uint64(len(source)) {
				return nil
			}
			length = uint64(len(source)) - e.offset
		}
		if e.offset > uint64(len(source)) || length > uint64(len(source))-e.offset {
			return nil
		}
		s := source[e.offset : e.offset+length]
		slices = append(slices, s)
		total += len(s)
	}
	switch len(slices) {
	case 0:
		return nil
	case 1:
		return slices[0]
	}
	out := make([]byte, 0, total)
	for _, s := range slices {
		out = append(out, s...)
	}
	return out
}

func applyProperty(item *Item, p property) {
	c := cursor{b: p.data}
	switch p.typ {
	case TypeIspe:
		c.fullBox()
		width := c.u32()
		height := c.u32()
		if c.err == nil {
			item.Width, item.Height = int(width), int(height)
		}
	case TypePixi:
		c.fullBox()
		channels := int(c.u8())
		var depth uint8
		for i := 0; i < channels && c.err == nil; i++ {
			if d := c.u8(); i == 0 {
				depth = d
			}
		}
		if c.err == nil {
			item.BitDepth = int(depth)
		}
	case TypeAv1C:
		applyAV1C(item, p.data)
	case TypeAuxC:
		c.fullBox()
		item.AuxType = c.cstring()
	case TypePasp:
		h, v := c.u32(), c.u32()
		if c.err == nil {
			item.PixelAspectH, item.PixelAspectV = h, v
		}
	case TypeClap:
		var values [8]uint32
		for i := range values {
			values[i] = c.u32()
		}
		if c.err == nil {
			item.CleanAperture, item.HasCleanAperture = values, true
		}
	case TypeIrot:
		if v := c.u8(); c.err == nil {
			item.Rotation = v & 3
		}
	case TypeImir:
		if v := c.u8(); c.err == nil {
			item.Mirror, item.HasMirror = v&1, true
		}
	case TypeColr:
		applyColr(item, p.data)
	}
}

// applyAV1C reads the AV1 codec configuration record. The bitstream repeats
// all of it, so a malformed record is left for the bitstream layer to reject
// rather than failing the parse here.
func applyAV1C(item *Item, payload []byte) {
	item.AV1Config = payload
	if len(payload) < 4 {
		return
	}
	item.ConfigOBUs = payload[4:]
	item.Profile = (payload[1] >> 5) & 7
	highBitdepth := payload[2]&0x40 != 0
	twelveBit := payload[2]&0x20 != 0
	item.Monochrome = payload[2]&0x10 != 0
	item.SubsamplingX = payload[2]&0x08 != 0
	item.SubsamplingY = payload[2]&0x04 != 0
	item.ChromaSamplePosition = payload[2] & 3
	if item.BitDepth == 0 {
		switch {
		case twelveBit:
			item.BitDepth = 12
		case highBitdepth:
			item.BitDepth = 10
		default:
			item.BitDepth = 8
		}
	}
}

func applyColr(item *Item, payload []byte) {
	c := cursor{b: payload}
	switch c.boxType() {
	case BoxType{'n', 'c', 'l', 'x'}:
		primaries, transfer, matrix := c.u16(), c.u16(), c.u16()
		full := c.u8()
		if c.err != nil {
			return
		}
		item.HasNCLX = true
		item.ColorPrimaries, item.TransferChar, item.MatrixCoeffs = primaries, transfer, matrix
		item.FullRange = full&0x80 != 0
	case BoxType{'r', 'I', 'C', 'C'}, BoxType{'p', 'r', 'o', 'f'}:
		item.ICCProfile = c.take(c.remaining())
	}
}

func (f *File) resolveAlpha() {
	for _, ref := range f.References {
		if ref.Type != RefAuxl {
			continue
		}
		if !containsID(ref.To, f.PrimaryID) {
			continue
		}
		item := f.item(ref.From)
		if item == nil || item.AuxType != AlphaAuxType {
			continue
		}
		f.AlphaID, f.HasAlpha = item.ID, true
		return
	}
}

func containsID(ids []uint32, id uint32) bool {
	for _, v := range ids {
		if v == id {
			return true
		}
	}
	return false
}

func (f *File) item(id uint32) *Item {
	for i := range f.Items {
		if f.Items[i].ID == id {
			return &f.Items[i]
		}
	}
	return nil
}

// PrimaryItem returns the item holding the picture.
func (f *File) PrimaryItem() (*Item, error) {
	item := f.item(f.PrimaryID)
	if item == nil {
		return nil, ErrMissingBox
	}
	if item.Type == TypeGrid {
		// A grid image keeps its pixels in the tiles the dimg reference names;
		// the item itself only holds the row and column counts.
		if item.Width <= 0 || item.Height <= 0 {
			return nil, ErrMissingBox
		}
		return item, nil
	}
	if item.Type != TypeAv01 {
		return nil, ErrUnsupported
	}
	if item.Width <= 0 || item.Height <= 0 {
		return nil, ErrMissingBox
	}
	return item, nil
}

// AlphaItem returns the auxiliary item holding the alpha plane, or nil when the
// file has none.
func (f *File) AlphaItem() (*Item, error) {
	if !f.HasAlpha {
		return nil, nil
	}
	item := f.item(f.AlphaID)
	if item == nil {
		return nil, ErrMissingBox
	}
	return item, nil
}
