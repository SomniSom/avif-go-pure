package avif

import (
	"image"
	"image/color"
	"io"

	"github.com/SomniSom/avif-go-pure/internal/av1"
	"github.com/SomniSom/avif-go-pure/internal/isobmff"
)

// Decode reads an AVIF image from r.
//
// See the package documentation for the concrete type each kind of input
// decodes to.
func Decode(r io.Reader) (image.Image, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return DecodeBytes(data)
}

// DecodeBytes decodes an AVIF image already held in memory.
func DecodeBytes(data []byte) (image.Image, error) {
	d, err := decodeAVIF(data)
	if err != nil {
		return nil, err
	}
	return d.toImage(), nil
}

// decodedImage is one decoded AVIF file: the color image, the alpha auxiliary
// image when the file carries one, and the color signalling needed to leave the
// YUV domain.
type decodedImage struct {
	color *av1.Image
	// alpha is the auxiliary item's luma plane, at the color image's size.
	alpha         *av1.Image
	premultiplied bool
	fullRange     bool
	matrix        uint16
	depth         int
}

func decodeAVIF(data []byte) (*decodedImage, error) {
	file, err := isobmff.Parse(data)
	if err != nil {
		return nil, translate(err)
	}
	item, err := file.PrimaryItem()
	if err != nil {
		return nil, translate(err)
	}
	colorImage, err := decodePrimary(file, item)
	if err != nil {
		return nil, translate(err)
	}

	d := &decodedImage{
		color:     colorImage,
		fullRange: colorImage.FullRange,
		matrix:    uint16(colorImage.MatrixCoeffs),
		depth:     colorImage.BitDepth,
	}
	// A colr box overrides what the bitstream says, since it is the property a
	// container level consumer reads.
	if item.HasNCLX {
		d.fullRange = item.FullRange
		d.matrix = item.MatrixCoeffs
	}

	alphaItem, err := file.AlphaItem()
	if err != nil {
		return nil, translate(err)
	}
	if alphaItem != nil {
		alphaImage, err := decodePrimary(file, alphaItem)
		if err != nil {
			return nil, translate(err)
		}
		if alphaImage.Width < colorImage.Width || alphaImage.Height < colorImage.Height {
			return nil, ErrBitstream
		}
		d.alpha = alphaImage
		d.premultiplied = isPremultiplied(file, item.ID, alphaItem.ID)
	}
	return d, nil
}

// decodeItem runs one coded item through the AV1 decoder.
func decodeItem(item *isobmff.Item) (*av1.Image, error) {
	var seq *av1.SequenceHeader
	// avifenc, libheif and SVT-AV1 all leave the av1C configOBUs empty and put
	// the sequence header OBU at the head of the item payload, so the property
	// is only a source for the files that do carry it.
	if len(item.ConfigOBUs) > 0 {
		parsed, err := av1.ParseSequenceHeader(item.ConfigOBUs)
		if err != nil {
			return nil, err
		}
		seq = &parsed
	}
	seq, fh, tiles, err := av1.ParseFrameOBUs(seq, item.Data)
	if err != nil {
		return nil, err
	}
	return av1.DecodeImage(seq, fh, tiles, item.Width, item.Height)
}

// isPremultiplied reports whether the file carries a prem item reference tying
// the alpha item to the color item, which marks the color samples as already
// multiplied by alpha.
func isPremultiplied(file *isobmff.File, colorID, alphaID uint32) bool {
	for _, ref := range file.References {
		if ref.Type.String() != "prem" {
			continue
		}
		if ref.From != colorID && ref.From != alphaID {
			continue
		}
		for _, to := range ref.To {
			if to == colorID || to == alphaID {
				return true
			}
		}
	}
	return false
}

// DecodeConfig reads the dimensions and color model of an AVIF image without
// decoding the AV1 bitstream.
func DecodeConfig(r io.Reader) (image.Config, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return image.Config{}, err
	}
	return DecodeConfigBytes(data)
}

// DecodeConfigBytes reports the dimensions and color model of an AVIF image
// already held in memory.
//
// The dimensions come from the item's ispe property, so the AV1 bitstream is
// never touched.
func DecodeConfigBytes(data []byte) (image.Config, error) {
	file, err := isobmff.Parse(data)
	if err != nil {
		return image.Config{}, translate(err)
	}
	item, err := file.PrimaryItem()
	if err != nil {
		return image.Config{}, translate(err)
	}
	premultiplied := false
	if file.HasAlpha {
		premultiplied = isPremultiplied(file, item.ID, file.AlphaID)
	}
	depth := item.BitDepth
	if depth == 0 {
		depth = 8
	}
	return image.Config{
		ColorModel: colorModel(depth, item.Monochrome, file.HasAlpha, premultiplied, configMatrix(item)),
		Width:      item.Width,
		Height:     item.Height,
	}, nil
}

// colorModel is the single place that decides what Decode returns, so that
// DecodeConfig cannot drift away from it.
func colorModel(depth int, mono, hasAlpha, premultiplied bool, matrix uint16) color.Model {
	switch {
	// An identity matrix codes G, B and R in the three planes, which no YCbCr
	// image type can carry without lying about what the samples mean.
	case matrix == mcIdentity && !mono:
		if depth > 8 {
			return color.NRGBA64Model
		}
		return color.NRGBAModel
	case depth > 8 && mono && !hasAlpha:
		return color.Gray16Model
	case depth > 8:
		return color.NRGBA64Model
	case hasAlpha && (premultiplied || mono):
		return color.NRGBAModel
	case hasAlpha:
		return color.NYCbCrAModel
	case mono:
		return color.GrayModel
	}
	return color.YCbCrModel
}

// configMatrix is the matrix_coefficients DecodeConfig has to work from. MIAF
// section 7.3.6.4 makes a missing colour property mean BT.601, which is what
// the bitstream then has to repeat.
func configMatrix(item *isobmff.Item) uint16 {
	if item.HasNCLX {
		return item.MatrixCoeffs
	}
	return mcBT601
}

func (d *decodedImage) mono() bool { return d.color.NumPlanes < 3 }

func (d *decodedImage) toImage() image.Image {
	c := d.color
	rect := image.Rect(0, 0, c.Width, c.Height)
	switch colorModel(d.depth, d.mono(), d.alpha != nil, d.premultiplied, d.matrix) {
	case color.Gray16Model:
		return &image.Gray16{Pix: d.grayPix(16), Stride: c.Width * 2, Rect: rect}
	case color.NRGBA64Model:
		return &image.NRGBA64{Pix: d.rgbaPix(16), Stride: c.Width * 8, Rect: rect}
	case color.NRGBAModel:
		return &image.NRGBA{Pix: d.rgbaPix(8), Stride: c.Width * 4, Rect: rect}
	case color.GrayModel:
		return &image.Gray{Pix: d.grayPix(8), Stride: c.Width, Rect: rect}
	case color.NYCbCrAModel:
		return &image.NYCbCrA{YCbCr: *d.ycbcr(), A: narrow(d.alpha.Planes[0], c.Width, c.Height), AStride: c.Width}
	}
	return d.ycbcr()
}

func (d *decodedImage) ycbcr() *image.YCbCr {
	c := d.color
	ratio := image.YCbCrSubsampleRatio444
	switch {
	case c.SubX == 1 && c.SubY == 1:
		ratio = image.YCbCrSubsampleRatio420
	case c.SubX == 1 && c.SubY == 0:
		ratio = image.YCbCrSubsampleRatio422
	}
	cw := (c.Width + c.SubX) >> uint(c.SubX)
	ch := (c.Height + c.SubY) >> uint(c.SubY)
	return &image.YCbCr{
		Y:              narrow(c.Planes[0], c.Width, c.Height),
		Cb:             narrow(c.Planes[1], cw, ch),
		Cr:             narrow(c.Planes[2], cw, ch),
		YStride:        c.Width,
		CStride:        cw,
		SubsampleRatio: ratio,
		Rect:           image.Rect(0, 0, c.Width, c.Height),
	}
}

// narrow copies a plane's low eight bits into a tightly packed byte slice.
func narrow(p av1.Plane, w, h int) []uint8 {
	out := make([]uint8, w*h)
	for y := 0; y < h && y < p.Height; y++ {
		row := p.Pixels[y*p.Stride:]
		dst := out[y*w:]
		n := w
		if n > p.Width {
			n = p.Width
		}
		for x := 0; x < n; x++ {
			dst[x] = uint8(row[x])
		}
	}
	return out
}

// grayPix renders a monochrome image at the requested output depth.
func (d *decodedImage) grayPix(rgbDepth int) []uint8 {
	c := d.color
	conv := newYUVToRGB(d.depth, d.fullRange, d.matrix, rgbDepth)
	if rgbDepth == 8 && d.depth == 8 {
		return narrow(c.Planes[0], c.Width, c.Height)
	}
	out := make([]uint8, c.Width*c.Height*2)
	p := c.Planes[0]
	for y := 0; y < c.Height; y++ {
		for x := 0; x < c.Width; x++ {
			v := conv.store(conv.tabY[clampIndex(p, x, y, len(conv.tabY))])
			i := (y*c.Width + x) * 2
			out[i] = uint8(v >> 8)
			out[i+1] = uint8(v)
		}
	}
	return out
}

func clampIndex(p av1.Plane, x, y, n int) int {
	if x >= p.Width {
		x = p.Width - 1
	}
	if y >= p.Height {
		y = p.Height - 1
	}
	if x < 0 || y < 0 {
		return 0
	}
	v := int(p.Pixels[y*p.Stride+x])
	if v >= n {
		v = n - 1
	}
	return v
}

// rgbaPix renders the image as straight alpha RGBA at the requested depth, in
// the layout of image.NRGBA and image.NRGBA64.
func (d *decodedImage) rgbaPix(rgbDepth int) []uint8 {
	c := d.color
	conv := newYUVToRGB(d.depth, d.fullRange, d.matrix, rgbDepth)
	bytesPerChannel := 1
	if rgbDepth > 8 {
		bytesPerChannel = 2
	}
	out := make([]uint8, c.Width*c.Height*4*bytesPerChannel)

	coded := (1 << uint(d.depth)) - 1
	alphaScale := float32(coded)
	hasColor := c.NumPlanes >= 3
	var u, v av1.Plane
	if hasColor {
		u, v = c.Planes[1], c.Planes[2]
	}
	y0 := c.Planes[0]

	i := 0
	for y := 0; y < c.Height; y++ {
		dy := chromaOffset(y, c.Height, c.SubY)
		for x := 0; x < c.Width; x++ {
			Y := conv.tabY[clampIndex(y0, x, y, len(conv.tabY))]
			var cb, cr float32
			if hasColor {
				ux, uy := x>>uint(c.SubX), y>>uint(c.SubY)
				if c.SubX == 0 && c.SubY == 0 {
					cb = conv.tabUV[clampIndex(u, ux, uy, len(conv.tabUV))]
					cr = conv.tabUV[clampIndex(v, ux, uy, len(conv.tabUV))]
				} else {
					dx := chromaOffset(x, c.Width, c.SubX)
					cb = bilinear(
						conv.tabUV[clampIndex(u, ux, uy, len(conv.tabUV))],
						conv.tabUV[clampIndex(u, ux+dx, uy, len(conv.tabUV))],
						conv.tabUV[clampIndex(u, ux, uy+dy, len(conv.tabUV))],
						conv.tabUV[clampIndex(u, ux+dx, uy+dy, len(conv.tabUV))])
					cr = bilinear(
						conv.tabUV[clampIndex(v, ux, uy, len(conv.tabUV))],
						conv.tabUV[clampIndex(v, ux+dx, uy, len(conv.tabUV))],
						conv.tabUV[clampIndex(v, ux, uy+dy, len(conv.tabUV))],
						conv.tabUV[clampIndex(v, ux+dx, uy+dy, len(conv.tabUV))])
				}
			}
			var r, g, b float32
			if hasColor {
				r, g, b = conv.rgb(Y, cb, cr)
			} else {
				r, g, b = Y, Y, Y
			}
			r, g, b = clamp01(r), clamp01(g), clamp01(b)

			alpha := uint16(coded)
			if d.alpha != nil {
				ap := d.alpha.Planes[0]
				raw := uint16(clampIndex(ap, x, y, coded+1))
				alpha = raw
				if d.premultiplied {
					a := clamp01(float32(raw) / alphaScale)
					if a == 0 {
						r, g, b = 0, 0, 0
					} else if a < 1 {
						r, g, b = min1(r/a), min1(g/a), min1(b/a)
					}
				}
			}
			put(out[i:], conv.store(r), bytesPerChannel)
			put(out[i+bytesPerChannel:], conv.store(g), bytesPerChannel)
			put(out[i+2*bytesPerChannel:], conv.store(b), bytesPerChannel)
			put(out[i+3*bytesPerChannel:], scaleAlpha(alpha, d.depth, rgbDepth), bytesPerChannel)
			i += 4 * bytesPerChannel
		}
	}
	return out
}

func put(dst []uint8, v uint16, bytesPerChannel int) {
	if bytesPerChannel == 1 {
		dst[0] = uint8(v)
		return
	}
	dst[0] = uint8(v >> 8)
	dst[1] = uint8(v)
}

func clamp01(v float32) float32 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

func min1(v float32) float32 {
	if v > 1 {
		return 1
	}
	return v
}
