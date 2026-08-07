package av1

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/SeriousBug/avif-go-pure/internal/isobmff"
)

// av1Items returns every item of a fixture that carries an AV1 bitstream of its
// own, so that a file with an alpha auxiliary item or a grid of tiles
// contributes all of them.
func av1Items(t *testing.T, path string) []*isobmff.Item {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	file, err := isobmff.Parse(data)
	if err != nil {
		t.Fatalf("container: %v", err)
	}
	var out []*isobmff.Item
	for i := range file.Items {
		item := &file.Items[i]
		if item.Type.String() == "av01" && len(item.Data) > 0 {
			out = append(out, item)
		}
	}
	return out
}

// TestDecodeTilesFixtures decodes every tile of every fixture. A tile whose
// symbol decoder reaches exit_symbol without a trailing bit error has consumed
// exactly its own byte range, which a desynchronised syntax walk cannot do: a
// single wrong CDF selection corrupts the arithmetic decoder immediately.
func TestDecodeTilesFixtures(t *testing.T) {
	for _, path := range fixturePaths(t) {
		name := filepath.Base(path)
		t.Run(name, func(t *testing.T) {
			items := av1Items(t, path)
			if len(items) == 0 {
				t.Skip("no coded items")
			}
			for _, item := range items {
				got := parseItem(t, name, item)
				if got == nil {
					return
				}
				bufs, db, cd, lr, err := DecodeTiles(got.seq, got.fh, got.tiles)
				if err != nil {
					t.Fatalf("item %d: decode tiles: %v", item.ID, err)
				}
				if len(bufs.Planes) != got.seq.NumPlanes {
					t.Fatalf("item %d: %d planes, want %d", item.ID, len(bufs.Planes), got.seq.NumPlanes)
				}
				if bufs.FrameWidth != got.fh.FrameWidth || bufs.FrameHeight != got.fh.FrameHeight {
					t.Fatalf("item %d: frame size %dx%d, header says %dx%d", item.ID,
						bufs.FrameWidth, bufs.FrameHeight, got.fh.FrameWidth, got.fh.FrameHeight)
				}
				if db.MiRows != got.fh.MiRows || db.MiCols != got.fh.MiCols {
					t.Fatalf("item %d: deblock grid %dx%d, want %dx%d", item.ID,
						db.MiRows, db.MiCols, got.fh.MiRows, got.fh.MiCols)
				}
				if cd.CdefStride <= 0 || len(cd.CdefIdx) == 0 {
					t.Fatalf("item %d: cdef grid not populated", item.ID)
				}
				if len(lr) != got.seq.NumPlanes {
					t.Fatalf("item %d: %d lr planes, want %d", item.ID, len(lr), got.seq.NumPlanes)
				}
			}
		})
	}
}

// FuzzDecodeTiles drives arbitrary bytes through the tile decoder behind a
// header taken from a real fixture, checking only that nothing panics.
func FuzzDecodeTiles(f *testing.F) {
	paths, err := filepath.Glob(filepath.Join(fixtureDir, "*.avif"))
	if err != nil || len(paths) == 0 {
		f.Skip("no fixtures; run scripts/gen-testdata.sh")
	}

	var seq SequenceHeader
	var fh *FrameHeader
	var tile Tile
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		file, err := isobmff.Parse(data)
		if err != nil {
			continue
		}
		for i := range file.Items {
			item := &file.Items[i]
			if item.Type.String() != "av01" || len(item.Data) == 0 {
				continue
			}
			var s *SequenceHeader
			if len(item.ConfigOBUs) > 0 {
				parsed, err := ParseSequenceHeader(item.ConfigOBUs)
				if err != nil {
					continue
				}
				s = &parsed
			}
			parsedSeq, h, tl, err := ParseFrameOBUs(s, item.Data)
			if err != nil || len(tl) != 1 || parsedSeq == nil {
				continue
			}
			// The smallest frame keeps each execution cheap, which matters far
			// more than coverage of a large one: the syntax walk is the same.
			if fh == nil || h.MiCols*h.MiRows < fh.MiCols*fh.MiRows {
				seq, fh, tile = *parsedSeq, h, tl[0]
			}
			break
		}
	}
	if fh == nil {
		f.Skip("no single tile fixture")
	}
	f.Add(tile.Data)
	f.Add([]byte{})
	f.Add([]byte{0x00})
	f.Add([]byte{0xff, 0xff, 0xff, 0xff})

	f.Fuzz(func(t *testing.T, data []byte) {
		local := []Tile{tile}
		local[0].Data = data
		s := seq
		h := *fh
		_, _, _, _, _ = DecodeTiles(&s, &h, local)
	})
}
