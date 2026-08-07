package avif

import (
	"image"
	"io"

	"github.com/SeriousBug/avif-go-pure/internal/av1"
	"github.com/SeriousBug/avif-go-pure/internal/isobmff"
)

// DefaultQuality is the quality [Options] uses when Quality is zero.
const DefaultQuality = 60

// Options configures [Encode]. A nil *Options, or a zero field, means the
// default.
type Options struct {
	// Quality is the quality target in 1..100. Higher is better looking and
	// larger. Zero means [DefaultQuality]. Ignored when Lossless is set.
	Quality int
	// Effort trades encode time for file size, in 0..9. Higher is slower and
	// smaller.
	Effort int
	// Lossless reproduces the input exactly.
	Lossless bool
	// EXIF, if non-nil, is embedded as a raw EXIF metadata item.
	EXIF []byte
}

func (o *Options) quality() int {
	if o.Quality == 0 {
		return DefaultQuality
	}
	return o.Quality
}

// Encode writes m to w as an AVIF image. A nil *Options uses the defaults.
func Encode(w io.Writer, m image.Image, o *Options) error {
	data, err := EncodeBytes(m, o)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

// EncodeBytes encodes m as an AVIF image and returns the bytes. A nil *Options
// uses the defaults.
func EncodeBytes(m image.Image, o *Options) ([]byte, error) {
	var opts Options
	if o != nil {
		opts = *o
	}
	if q := opts.quality(); q < 1 || q > 100 {
		return nil, ErrInvalidParam
	}
	if opts.Effort < 0 || opts.Effort > 9 {
		return nil, ErrInvalidParam
	}
	if m == nil {
		return nil, ErrInvalidParam
	}

	bounds := m.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return nil, ErrInvalidParam
	}

	frame := &av1.Frame{Width: bounds.Dx(), Height: bounds.Dy()}
	obus, av1c, err := av1.Encode(frame, &av1.Config{
		Width:     bounds.Dx(),
		Height:    bounds.Dy(),
		BitDepth:  8,
		Quantizer: qualityToQuantizer(opts.quality()),
		Lossless:  opts.Lossless,
	})
	if err != nil {
		return nil, translate(err)
	}

	writer := isobmff.NewWriter()
	primary := writer.AddItem(isobmff.Item{
		Type:      isobmff.TypeAv1C,
		Data:      obus,
		Width:     bounds.Dx(),
		Height:    bounds.Dy(),
		BitDepth:  8,
		AV1Config: av1c,
	})
	data, err := writer.Bytes(primary, 0)
	if err != nil {
		return nil, translate(err)
	}
	return data, nil
}

// qualityToQuantizer maps the 1..100 quality scale, where higher is better,
// onto AV1's 0..255 base q index, where lower is better.
func qualityToQuantizer(quality int) int {
	return (100 - quality) * 255 / 100
}
