package av1

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/SeriousBug/avif-go-pure/internal/isobmff"
)

// postFiltersAreNoOps reports whether deblocking, CDEF, super-resolution and
// loop restoration all leave the frame untouched. Only then is the output of
// DecodeTiles, which runs none of them, the final decoded image.
func postFiltersAreNoOps(seq *SequenceHeader, fh *FrameHeader) bool {
	if fh.LoopFilterLevel[0] != 0 || fh.LoopFilterLevel[1] != 0 {
		return false
	}
	if fh.UsesLr || fh.UseSuperres {
		return false
	}
	if seq.EnableCdef && !fh.CodedLossless && !fh.AllowIntrabc {
		for i := 0; i < 1<<fh.CdefBits; i++ {
			if fh.CdefYPriStrength[i] != 0 || fh.CdefYSecStrength[i] != 0 ||
				fh.CdefUVPriStrength[i] != 0 || fh.CdefUVSecStrength[i] != 0 {
				return false
			}
		}
	}
	return true
}

// y4mFrame is one decoded frame read back from avifdec.
type y4mFrame struct {
	width, height int
	bytesPerPixel int
	planes        [][]byte
	planeW        []int
	planeH        []int
}

// parseY4M reads the single frame of a y4m file, splitting it into planes. Only
// the colour space and dimension tags the AVIF corpus produces are handled.
func parseY4M(data []byte) (*y4mFrame, error) {
	nl := bytes.IndexByte(data, '\n')
	if nl < 0 {
		return nil, fmt.Errorf("y4m: no header")
	}
	header := string(data[:nl])
	rest := data[nl+1:]
	if !bytes.HasPrefix(rest, []byte("FRAME")) {
		return nil, fmt.Errorf("y4m: no frame")
	}
	nl = bytes.IndexByte(rest, '\n')
	if nl < 0 {
		return nil, fmt.Errorf("y4m: unterminated frame header")
	}
	body := rest[nl+1:]

	f := &y4mFrame{bytesPerPixel: 1}
	subX, subY, numPlanes := 1, 1, 3
	for _, tag := range strings.Fields(header) {
		if tag == "" {
			continue
		}
		value := tag[1:]
		var err error
		switch tag[0] {
		case 'W':
			f.width, err = strconv.Atoi(value)
		case 'H':
			f.height, err = strconv.Atoi(value)
		case 'C':
			if strings.HasSuffix(value, "alpha") {
				return nil, fmt.Errorf("y4m: alpha plane not handled")
			}
			// A bit depth above 8 is tagged with a trailing "p<depth>", which
			// has to be told apart from the "p" inside names like 420jpeg.
			if i := strings.LastIndexByte(value, 'p'); i >= 0 && i+1 < len(value) {
				if depth, derr := strconv.Atoi(value[i+1:]); derr == nil {
					if depth > 8 {
						f.bytesPerPixel = 2
					}
					value = value[:i]
				}
			}
			switch value {
			case "420", "420jpeg", "420mpeg2", "420paldv":
				subX, subY = 1, 1
			case "422":
				subX, subY = 1, 0
			case "444":
				subX, subY = 0, 0
			case "mono":
				numPlanes = 1
			default:
				return nil, fmt.Errorf("y4m: colour space %q", value)
			}
		}
		if err != nil {
			return nil, err
		}
	}

	off := 0
	for p := 0; p < numPlanes; p++ {
		sx, sy := 0, 0
		if p > 0 {
			sx, sy = subX, subY
		}
		w := (f.width + sx) >> sx
		h := (f.height + sy) >> sy
		n := w * h * f.bytesPerPixel
		if off+n > len(body) {
			return nil, fmt.Errorf("y4m: truncated plane %d", p)
		}
		f.planes = append(f.planes, body[off:off+n])
		f.planeW = append(f.planeW, w)
		f.planeH = append(f.planeH, h)
		off += n
	}
	return f, nil
}

func (f *y4mFrame) sample(plane, x, y int) int {
	i := (y*f.planeW[plane] + x) * f.bytesPerPixel
	if f.bytesPerPixel == 1 {
		return int(f.planes[plane][i])
	}
	return int(binary.LittleEndian.Uint16(f.planes[plane][i:]))
}

// TestDecodeTilesMatchesReference compares the reconstructed planes against
// avifdec, which decodes with libavif and dav1d. The comparison is exact, so it
// is restricted to the fixtures whose post-filters are all disabled: for those
// the output of DecodeTiles is the whole decoding process.
func TestDecodeTilesMatchesReference(t *testing.T) {
	avifdec, err := exec.LookPath("avifdec")
	if err != nil {
		t.Skip("avifdec not installed")
	}
	compared := 0
	for _, path := range fixturePaths(t) {
		name := filepath.Base(path)
		t.Run(name, func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read: %v", err)
			}
			file, err := isobmff.Parse(data)
			if err != nil {
				t.Fatalf("container: %v", err)
			}
			if file.HasAlpha {
				t.Skip("y4m carries an alpha plane this test does not split")
			}
			item, err := file.PrimaryItem()
			if err != nil {
				t.Skipf("primary item: %v", err)
			}
			got := parseItem(t, name, item)
			if got == nil {
				return
			}
			if !postFiltersAreNoOps(got.seq, got.fh) {
				t.Skip("post-filters active")
			}

			out := filepath.Join(t.TempDir(), "ref.y4m")
			if err := exec.Command(avifdec, path, out).Run(); err != nil {
				t.Fatalf("avifdec: %v", err)
			}
			raw, err := os.ReadFile(out)
			if err != nil {
				t.Fatalf("read reference: %v", err)
			}
			ref, err := parseY4M(raw)
			if err != nil {
				t.Skipf("reference: %v", err)
			}

			bufs, _, _, _, err := DecodeTiles(got.seq, got.fh, got.tiles)
			if err != nil {
				t.Fatalf("decode tiles: %v", err)
			}
			if ref.width != got.fh.FrameWidth || ref.height != got.fh.FrameHeight {
				t.Fatalf("reference is %dx%d, frame header says %dx%d",
					ref.width, ref.height, got.fh.FrameWidth, got.fh.FrameHeight)
			}
			if len(ref.planes) != len(bufs.Planes) {
				t.Fatalf("reference has %d planes, decoded %d", len(ref.planes), len(bufs.Planes))
			}
			for p := range ref.planes {
				pl := &bufs.Planes[p]
				for y := 0; y < ref.planeH[p]; y++ {
					for x := 0; x < ref.planeW[p]; x++ {
						want := ref.sample(p, x, y)
						if have := int(pl.Sample(x, y)); have != want {
							t.Fatalf("plane %d (%d,%d): got %d, want %d", p, x, y, have, want)
						}
					}
				}
			}
			compared++
		})
	}
	if compared == 0 {
		t.Error("no fixture was compared against the reference decoder")
	}
}
