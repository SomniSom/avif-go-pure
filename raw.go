package avif

import (
	"image"
	"io"

	"github.com/SomniSom/avif-go-pure/internal/av1"
)

// Plane is one component plane of a decoded picture. Samples are uint16 at the
// coded bit depth, exactly as the AV1 decoder produced them: no chroma
// upsampling and no colour conversion has happened yet.
type Plane struct {
	Pix    []uint16
	Stride int
	Width  int
	Height int
}

// RawImage is a decoded picture that has not left the YUV domain. Reading the
// planes costs nothing beyond the decode itself; converting to RGB is the
// caller's choice and can be limited to what is actually drawn.
type RawImage struct {
	Planes       []Plane
	Width        int
	Height       int
	SubX, SubY   int
	BitDepth     int
	FullRange    bool
	MatrixCoeffs uint16
	// Alpha is the auxiliary alpha plane at the colour picture's size, nil when
	// the file carries none. Premultiplied reports that the colour samples were
	// already multiplied by it.
	Alpha         *Plane
	Premultiplied bool
}

// DecodeRaw reads an AVIF image without the YUV to RGB conversion.
func DecodeRaw(r io.Reader) (*RawImage, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return DecodeRawBytes(data)
}

// DecodeRawBytes is DecodeRaw on a buffer the caller already holds.
func DecodeRawBytes(data []byte) (*RawImage, error) {
	d, err := decodeAVIF(data)
	if err != nil {
		return nil, err
	}
	return d.toRaw(), nil
}

func (d *decodedImage) toRaw() *RawImage {
	c := d.color
	r := &RawImage{
		Width: c.Width, Height: c.Height,
		SubX: c.SubX, SubY: c.SubY,
		BitDepth:  c.BitDepth,
		FullRange: d.fullRange, MatrixCoeffs: d.matrix,
		Premultiplied: d.premultiplied,
	}
	r.Planes = make([]Plane, len(c.Planes))
	for i := range c.Planes {
		p := c.Planes[i]
		r.Planes[i] = Plane{Pix: p.Pixels, Stride: p.Stride, Width: p.Width, Height: p.Height}
	}
	if d.alpha != nil {
		a := d.alpha.Planes[0]
		r.Alpha = &Plane{Pix: a.Pixels, Stride: a.Stride, Width: a.Width, Height: a.Height}
	}
	return r
}

// ToImage converts the planes to the concrete image type the package documents
// for this file. It is the same conversion Decode performs, so callers that do
// not need RGB can simply never call it.
func (r *RawImage) ToImage() image.Image {
	d := &decodedImage{
		premultiplied: r.Premultiplied,
		fullRange:     r.FullRange,
		matrix:        r.MatrixCoeffs,
		depth:         r.BitDepth,
	}
	c := &av1.Image{
		Width: r.Width, Height: r.Height, BitDepth: r.BitDepth,
		SubX: r.SubX, SubY: r.SubY, NumPlanes: len(r.Planes),
		FullRange: r.FullRange, MatrixCoeffs: uint8(r.MatrixCoeffs),
	}
	for _, p := range r.Planes {
		c.Planes = append(c.Planes, av1.Plane{Pixels: p.Pix, Stride: p.Stride, Width: p.Width, Height: p.Height})
	}
	d.color = c
	if r.Alpha != nil {
		a := *r.Alpha
		d.alpha = &av1.Image{
			Width: r.Width, Height: r.Height, BitDepth: r.BitDepth,
			NumPlanes: 1,
			Planes:    []av1.Plane{{Pixels: a.Pix, Stride: a.Stride, Width: a.Width, Height: a.Height}},
		}
	}
	return d.toImage()
}
