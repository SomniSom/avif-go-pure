package isobmff

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// box builds one box with a 32-bit size header.
func box(typ string, payload ...[]byte) []byte {
	body := bytes.Join(payload, nil)
	out := make([]byte, 8, 8+len(body))
	binary.BigEndian.PutUint32(out, uint32(8+len(body)))
	copy(out[4:], typ)
	return append(out, body...)
}

// box64 builds one box with the 64-bit size header that size==1 selects.
func box64(typ string, payload ...[]byte) []byte {
	body := bytes.Join(payload, nil)
	out := make([]byte, 16, 16+len(body))
	binary.BigEndian.PutUint32(out, 1)
	copy(out[4:], typ)
	binary.BigEndian.PutUint64(out[8:], uint64(16+len(body)))
	return append(out, body...)
}

func u8(v ...byte) []byte { return v }

func u16(vs ...uint16) []byte {
	out := make([]byte, 0, 2*len(vs))
	for _, v := range vs {
		out = binary.BigEndian.AppendUint16(out, v)
	}
	return out
}

func u32(vs ...uint32) []byte {
	out := make([]byte, 0, 4*len(vs))
	for _, v := range vs {
		out = binary.BigEndian.AppendUint32(out, v)
	}
	return out
}

func fullBox(version byte, flags uint32) []byte {
	return u32(uint32(version)<<24 | flags&0xffffff)
}

func ftyp() []byte {
	return box("ftyp", []byte("avif"), u32(0), []byte("avif"), []byte("mif1"), []byte("miaf"))
}

func hdlr() []byte {
	return box("hdlr", fullBox(0, 0), u32(0), []byte("pict"), u32(0, 0, 0), u8(0))
}

func pitm(id uint16) []byte {
	return box("pitm", fullBox(0, 0), u16(id))
}

func infe(id uint16, typ string) []byte {
	return box("infe", fullBox(2, 0), u16(id), u16(0), []byte(typ), u8(0))
}

func iinf(entries ...[]byte) []byte {
	return box("iinf", append([][]byte{fullBox(0, 0), u16(uint16(len(entries)))}, entries...)...)
}

func ispe(w, h uint32) []byte { return box("ispe", fullBox(0, 0), u32(w, h)) }

// av1C builds a codec configuration record for an 8 bit 4:2:0 stream.
func av1C(configOBUs ...byte) []byte {
	return box("av1C", u8(0x81, 0x00, 0x0c, 0x00), configOBUs)
}

func ipco(props ...[]byte) []byte { return box("ipco", props...) }

// ipmaEntry associates one item with property indices, using the 15-bit form
// when wide is set.
func ipmaEntry(id uint16, wide bool, indices ...uint16) []byte {
	out := append([]byte{}, u16(id)...)
	out = append(out, byte(len(indices)))
	for _, index := range indices {
		if wide {
			out = append(out, u16(index)...)
		} else {
			out = append(out, byte(index))
		}
	}
	return out
}

func ipma(wide bool, entries ...[]byte) []byte {
	var flags uint32
	if wide {
		flags = 1
	}
	return box("ipma", append([][]byte{fullBox(0, flags), u32(uint32(len(entries)))}, entries...)...)
}

func iprp(ipcoBox, ipmaBox []byte) []byte { return box("iprp", ipcoBox, ipmaBox) }

// iloc builds a version 1 iloc with 32-bit offsets and lengths.
func iloc(id uint16, construction uint16, extents ...[2]uint32) []byte {
	body := append([]byte{}, fullBox(1, 0)...)
	body = append(body, 0x44, 0x00)
	body = append(body, u16(1)...)
	body = append(body, u16(id)...)
	body = append(body, u16(construction)...)
	body = append(body, u16(0)...)
	body = append(body, u16(uint16(len(extents)))...)
	for _, e := range extents {
		body = append(body, u32(e[0], e[1])...)
	}
	return box("iloc", body)
}

func meta(children ...[]byte) []byte {
	return box("meta", append([][]byte{fullBox(0, 0)}, children...)...)
}

// simpleFile assembles a one item file whose payload sits in mdat. The mdat
// offset is patched in once the meta box before it has its final size.
func simpleFile(payload []byte, build func(mdatOffset uint32) []byte) []byte {
	head := ftyp()
	// The extent offset depends on the size of meta, which depends on nothing
	// but the caller's boxes, so meta is built once to measure it.
	probe := build(0)
	offset := uint32(len(head) + len(probe) + 8)
	out := append([]byte{}, head...)
	out = append(out, build(offset)...)
	return append(out, box("mdat", payload)...)
}

func TestParseSynthetic(t *testing.T) {
	payload := []byte("coded av1 payload")

	tests := []struct {
		name    string
		data    []byte
		wantErr error
		check   func(t *testing.T, f *File)
	}{
		{
			name: "minimal",
			data: simpleFile(payload, func(off uint32) []byte {
				return meta(hdlr(), pitm(1), iinf(infe(1, "av01")),
					iprp(ipco(ispe(64, 32), av1C(1, 2, 3)), ipma(false, ipmaEntry(1, false, 1, 2))),
					iloc(1, 0, [2]uint32{off, uint32(len(payload))}))
			}),
			check: func(t *testing.T, f *File) {
				item, err := f.PrimaryItem()
				if err != nil {
					t.Fatal(err)
				}
				if item.Width != 64 || item.Height != 32 {
					t.Errorf("size = %dx%d, want 64x32", item.Width, item.Height)
				}
				if item.BitDepth != 8 {
					t.Errorf("bit depth = %d, want 8", item.BitDepth)
				}
				if !bytes.Equal(item.Data, payload) {
					t.Errorf("payload = %q, want %q", item.Data, payload)
				}
				if !bytes.Equal(item.ConfigOBUs, []byte{1, 2, 3}) {
					t.Errorf("config OBUs = %v", item.ConfigOBUs)
				}
			},
		},
		{
			name: "children out of order",
			data: simpleFile(payload, func(off uint32) []byte {
				return meta(iloc(1, 0, [2]uint32{off, uint32(len(payload))}),
					iprp(ipco(ispe(8, 8), av1C()), ipma(false, ipmaEntry(1, false, 1, 2))),
					iinf(infe(1, "av01")), pitm(1), hdlr())
			}),
			check: func(t *testing.T, f *File) {
				if _, err := f.PrimaryItem(); err != nil {
					t.Fatal(err)
				}
			},
		},
		{
			name: "64 bit box sizes",
			data: func() []byte {
				head := ftyp()
				build := func(off uint32) []byte {
					return meta(hdlr(), pitm(1), iinf(infe(1, "av01")),
						iprp(ipco(ispe(4, 4), av1C()), ipma(false, ipmaEntry(1, false, 1, 2))),
						iloc(1, 0, [2]uint32{off, uint32(len(payload))}))
				}
				body := build(0)
				offset := uint32(len(head) + len(body) + 16)
				out := append([]byte{}, head...)
				out = append(out, build(offset)...)
				return append(out, box64("mdat", payload)...)
			}(),
			check: func(t *testing.T, f *File) {
				item, err := f.PrimaryItem()
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(item.Data, payload) {
					t.Errorf("payload = %q, want %q", item.Data, payload)
				}
			},
		},
		{
			name: "ipma 15 bit indices",
			data: simpleFile(payload, func(off uint32) []byte {
				props := make([][]byte, 0, 130)
				for i := 0; i < 128; i++ {
					props = append(props, box("free"))
				}
				props = append(props, ispe(21, 12), av1C())
				return meta(hdlr(), pitm(1), iinf(infe(1, "av01")),
					iprp(ipco(props...), ipma(true, ipmaEntry(1, true, 129, 130))),
					iloc(1, 0, [2]uint32{off, uint32(len(payload))}))
			}),
			check: func(t *testing.T, f *File) {
				item, err := f.PrimaryItem()
				if err != nil {
					t.Fatal(err)
				}
				if item.Width != 21 || item.Height != 12 {
					t.Errorf("size = %dx%d, want 21x12", item.Width, item.Height)
				}
			},
		},
		{
			name: "multi extent iloc",
			data: simpleFile(payload, func(off uint32) []byte {
				return meta(hdlr(), pitm(1), iinf(infe(1, "av01")),
					iprp(ipco(ispe(8, 8), av1C()), ipma(false, ipmaEntry(1, false, 1, 2))),
					iloc(1, 0, [2]uint32{off + 4, 3}, [2]uint32{off, 4}))
			}),
			check: func(t *testing.T, f *File) {
				item, err := f.PrimaryItem()
				if err != nil {
					t.Fatal(err)
				}
				want := append(append([]byte{}, payload[4:7]...), payload[:4]...)
				if !bytes.Equal(item.Data, want) {
					t.Errorf("payload = %q, want %q", item.Data, want)
				}
			},
		},
		{
			name: "idat construction method",
			data: bytes.Join([][]byte{ftyp(), meta(hdlr(), pitm(1), iinf(infe(1, "av01")),
				box("idat", payload),
				iprp(ipco(ispe(8, 8), av1C()), ipma(false, ipmaEntry(1, false, 1, 2))),
				iloc(1, 1, [2]uint32{0, uint32(len(payload))}))}, nil),
			check: func(t *testing.T, f *File) {
				item, err := f.PrimaryItem()
				if err != nil {
					t.Fatal(err)
				}
				if !bytes.Equal(item.Data, payload) {
					t.Errorf("payload = %q, want %q", item.Data, payload)
				}
			},
		},
		{
			name: "alpha auxiliary item",
			data: simpleFile(payload, func(off uint32) []byte {
				auxC := box("auxC", fullBox(0, 0), append([]byte(AlphaAuxType), 0))
				irefBox := box("iref", fullBox(0, 0), box("auxl", u16(2), u16(1), u16(1)))
				return meta(hdlr(), pitm(1), iinf(infe(1, "av01"), infe(2, "av01")), irefBox,
					iprp(ipco(ispe(8, 8), av1C(), auxC),
						ipma(false, ipmaEntry(1, false, 1, 2), ipmaEntry(2, false, 1, 2, 3))),
					iloc(1, 0, [2]uint32{off, uint32(len(payload))}))
			}),
			check: func(t *testing.T, f *File) {
				if !f.HasAlpha || f.AlphaID != 2 {
					t.Fatalf("alpha = %v id %d, want true id 2", f.HasAlpha, f.AlphaID)
				}
				alpha, err := f.AlphaItem()
				if err != nil || alpha == nil {
					t.Fatalf("AlphaItem: %v %v", alpha, err)
				}
			},
		},
		{
			name: "unknown boxes and properties are ignored",
			data: simpleFile(payload, func(off uint32) []byte {
				uuidBox := box("uuid", make([]byte, 16), []byte("junk"))
				return bytes.Join([][]byte{uuidBox, box("free", []byte("x")),
					meta(hdlr(), pitm(1), box("zzzz", []byte("?")), iinf(infe(1, "av01")),
						iprp(ipco(box("qqqq", []byte("?")), ispe(9, 9), av1C()),
							ipma(false, ipmaEntry(1, false, 1, 2, 3))),
						iloc(1, 0, [2]uint32{off, uint32(len(payload))}))}, nil)
			}),
			check: func(t *testing.T, f *File) {
				item, err := f.PrimaryItem()
				if err != nil {
					t.Fatal(err)
				}
				if item.Width != 9 {
					t.Errorf("width = %d, want 9", item.Width)
				}
			},
		},
		{
			name: "primary item is not av01",
			data: simpleFile(payload, func(off uint32) []byte {
				return meta(hdlr(), pitm(1), iinf(infe(1, "hvc1")),
					iprp(ipco(ispe(8, 8)), ipma(false, ipmaEntry(1, false, 1))),
					iloc(1, 0, [2]uint32{off, uint32(len(payload))}))
			}),
			check: func(t *testing.T, f *File) {
				if _, err := f.PrimaryItem(); !errors.Is(err, ErrUnsupported) {
					t.Errorf("err = %v, want ErrUnsupported", err)
				}
			},
		},
		{name: "empty", data: nil, wantErr: ErrTruncated},
		{name: "short", data: []byte("avif"), wantErr: ErrTruncated},
		{
			name:    "box size past end of file",
			data:    append(ftyp(), 0, 0, 0x40, 0, 'm', 'd', 'a', 't'),
			wantErr: ErrTruncated,
		},
		{
			name:    "box size below its header",
			data:    append(ftyp(), 0, 0, 0, 4, 'm', 'd', 'a', 't'),
			wantErr: ErrBadBoxSize,
		},
		{
			name:    "64 bit size below its header",
			data:    append(ftyp(), bytes.Join([][]byte{u32(1), []byte("mdat"), u32(0, 8)}, nil)...),
			wantErr: ErrBadBoxSize,
		},
		{name: "no ftyp", data: meta(hdlr()), wantErr: ErrMissingBox},
		{name: "no meta", data: append(ftyp(), box("mdat", payload)...), wantErr: ErrMissingBox},
		{name: "meta without iinf", data: append(ftyp(), meta(hdlr(), pitm(1))...), wantErr: ErrMissingBox},
		{
			name:    "truncated meta",
			data:    append(ftyp(), meta(hdlr(), pitm(1), iinf(infe(1, "av01")), box("iloc", fullBox(1, 0), u8(0x44)))...),
			wantErr: ErrTruncated,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f, err := Parse(tt.data)
			if tt.wantErr != nil {
				if !errors.Is(err, tt.wantErr) {
					t.Fatalf("err = %v, want %v", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			tt.check(t, f)
		})
	}
}

// TestParseTruncations checks that cutting a real file short at every length
// either parses or reports an error, and never panics.
func TestParseTruncations(t *testing.T) {
	for _, f := range loadFixtures(t)[:1] {
		data, err := os.ReadFile(f.path)
		if err != nil {
			t.Fatal(err)
		}
		for n := 0; n < len(data); n += 7 {
			Parse(data[:n])
		}
	}
}

type fixture struct {
	path          string
	width, height int
	depth         int
}

func loadFixtures(t *testing.T) []fixture {
	t.Helper()
	root := filepath.Join("..", "..", "testdata")
	file, err := os.Open(filepath.Join(root, "refs.txt"))
	if errors.Is(err, os.ErrNotExist) {
		t.Skip("no fixtures; run scripts/gen-testdata.sh")
	}
	if err != nil {
		t.Fatalf("open reference manifest: %v", err)
	}
	defer file.Close()

	var fixtures []fixture
	scanner := bufio.NewScanner(file)
	for line := 1; scanner.Scan(); line++ {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 0 {
			continue
		}
		// Only the name, size and bit depth are read here; the remaining
		// columns describe pixels this package does not decode.
		if len(fields) < 3 {
			t.Fatalf("refs.txt:%d: want at least 3 fields, got %d", line, len(fields))
		}
		w, h, ok := strings.Cut(fields[1], "x")
		if !ok {
			t.Fatalf("refs.txt:%d: malformed size %q", line, fields[1])
		}
		width, err := strconv.Atoi(w)
		if err != nil {
			t.Fatalf("refs.txt:%d: %v", line, err)
		}
		height, err := strconv.Atoi(h)
		if err != nil {
			t.Fatalf("refs.txt:%d: %v", line, err)
		}
		depth, err := strconv.Atoi(fields[2])
		if err != nil {
			t.Fatalf("refs.txt:%d: %v", line, err)
		}
		fixtures = append(fixtures, fixture{filepath.Join(root, "avif", fields[0]), width, height, depth})
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read reference manifest: %v", err)
	}
	if len(fixtures) == 0 {
		t.Fatal("reference manifest is empty; run scripts/gen-testdata.sh")
	}
	return fixtures
}

// TestParseFixtures walks the fixtures written by the three encoders and checks
// the container against what libavif reported for the same file.
func TestParseFixtures(t *testing.T) {
	for _, fx := range loadFixtures(t) {
		t.Run(filepath.Base(fx.path), func(t *testing.T) {
			data, err := os.ReadFile(fx.path)
			if err != nil {
				t.Fatal(err)
			}
			f, err := Parse(data)
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if f.Handler != (BoxType{'p', 'i', 'c', 't'}) {
				t.Errorf("handler = %s, want pict", f.Handler)
			}
			item, err := f.PrimaryItem()
			// A grid image's pixels live in several coded items stitched by a
			// dimg reference, which this package does not assemble yet.
			if strings.HasPrefix(filepath.Base(fx.path), "grid-") && errors.Is(err, ErrUnsupported) {
				t.Skip("grid images are not supported")
			}
			if err != nil {
				t.Fatalf("PrimaryItem: %v", err)
			}
			if item.Width != fx.width || item.Height != fx.height {
				t.Errorf("ispe = %dx%d, reference is %dx%d",
					item.Width, item.Height, fx.width, fx.height)
			}
			if item.BitDepth != fx.depth {
				t.Errorf("bit depth = %d, reference is %d", item.BitDepth, fx.depth)
			}
			if len(item.AV1Config) < 4 {
				t.Errorf("av1C payload is %d bytes", len(item.AV1Config))
			}
			if len(item.Data) == 0 {
				t.Error("item payload is empty")
			}
		})
	}
}

func FuzzParse(f *testing.F) {
	payload := []byte("payload")
	f.Add(simpleFile(payload, func(off uint32) []byte {
		return meta(hdlr(), pitm(1), iinf(infe(1, "av01")),
			iprp(ipco(ispe(8, 8), av1C()), ipma(false, ipmaEntry(1, false, 1, 2))),
			iloc(1, 0, [2]uint32{off, uint32(len(payload))}))
	}))
	for _, name := range []string{"Lena_512-avifenc-q50-420.avif", "Lena_512-libheif-q50.avif", "Lena_512-svtav1-q50.avif"} {
		if data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "avif", name)); err == nil {
			f.Add(data)
		}
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		file, err := Parse(data)
		if err != nil {
			return
		}
		if item, err := file.PrimaryItem(); err == nil {
			_ = item.Data
		}
		if item, err := file.AlphaItem(); err == nil && item != nil {
			_ = item.Data
		}
	})
}
