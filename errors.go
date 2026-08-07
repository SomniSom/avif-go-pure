package avif

import (
	"errors"

	"github.com/SeriousBug/avif-go-pure/internal/av1"
	"github.com/SeriousBug/avif-go-pure/internal/isobmff"
)

// Sentinel errors for use with errors.Is.
var (
	ErrInvalidParam  = errors.New("avif: invalid parameter")
	ErrNotEnoughData = errors.New("avif: not enough data")
	ErrBitstream     = errors.New("avif: bitstream error")
	ErrUnsupported   = errors.New("avif: unsupported feature")
	// ErrUnimplemented reports that the requested operation is not written yet.
	ErrUnimplemented = errors.New("avif: not implemented")
)

// translate maps the internal packages' sentinels onto this package's, so that
// callers only ever match against the exported ones.
func translate(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, isobmff.ErrUnimplemented), errors.Is(err, av1.ErrUnimplemented):
		return ErrUnimplemented
	case errors.Is(err, isobmff.ErrTruncated), errors.Is(err, av1.ErrNotEnoughData):
		return ErrNotEnoughData
	case errors.Is(err, isobmff.ErrUnsupported), errors.Is(err, av1.ErrUnsupported):
		return ErrUnsupported
	case errors.Is(err, isobmff.ErrBadBoxSize), errors.Is(err, isobmff.ErrMissingBox),
		errors.Is(err, av1.ErrBitstream):
		return ErrBitstream
	default:
		return err
	}
}
