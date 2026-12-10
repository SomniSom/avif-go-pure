package avif

import (
	"errors"
	"fmt"
	"strings"

	"github.com/SomniSom/avif-go-pure/internal/av1"
	"github.com/SomniSom/avif-go-pure/internal/isobmff"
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
		// The detail says which AV1 tool is missing ("intra block copy",
		// "inter frame"), and it is the only thing a caller can act on. The
		// sentinel stays matchable with errors.Is.
		return fmt.Errorf("%w: %s", ErrUnsupported, unsupportedDetail(err))
	case errors.Is(err, isobmff.ErrBadBoxSize), errors.Is(err, isobmff.ErrMissingBox),
		errors.Is(err, av1.ErrBitstream):
		return ErrBitstream
	default:
		return err
	}
}

// unsupportedDetail strips the package prefixes from an internal unsupported
// error, leaving the reason itself.
func unsupportedDetail(err error) string {
	msg := err.Error()
	msg = strings.TrimPrefix(msg, "av1: unsupported feature: ")
	msg = strings.TrimPrefix(msg, "isobmff: unsupported container feature: ")
	if msg == "" {
		return "unsupported AV1 tool"
	}
	return msg
}
