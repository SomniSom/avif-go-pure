package avif

import (
	"image"
	"image/color"
	"io"

	"github.com/SeriousBug/avif-go/internal/av1"
	"github.com/SeriousBug/avif-go/internal/isobmff"
)

// Decode reads an AVIF image from r.
//
// The returned concrete type is whatever avoids a conversion: *image.YCbCr for
// subsampled input, *image.NYCbCrA when an alpha auxiliary image is present.
func Decode(r io.Reader) (image.Image, error) {
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	return DecodeBytes(data)
}

// DecodeBytes decodes an AVIF image already held in memory.
func DecodeBytes(data []byte) (image.Image, error) {
	file, err := isobmff.Parse(data)
	if err != nil {
		return nil, translate(err)
	}
	item, err := file.PrimaryItem()
	if err != nil {
		return nil, translate(err)
	}
	seq, err := av1.ParseSequenceHeader(item.AV1Config)
	if err != nil {
		return nil, translate(err)
	}
	if _, err := av1.DecodeFrame(&seq, item.Data); err != nil {
		return nil, translate(err)
	}
	return nil, ErrUnimplemented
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
	return image.Config{
		ColorModel: configColorModel(item, file.HasAlpha),
		Width:      item.Width,
		Height:     item.Height,
	}, nil
}

func configColorModel(item *isobmff.Item, hasAlpha bool) color.Model {
	switch {
	case item.Monochrome && !hasAlpha:
		return color.GrayModel
	case hasAlpha:
		return color.NYCbCrAModel
	default:
		return color.YCbCrModel
	}
}
