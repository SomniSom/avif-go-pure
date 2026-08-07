package av1

import (
	"bufio"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/SeriousBug/avif-go-pure/internal/isobmff"
)

// fixtureDir is the AVIF corpus scripts/gen-testdata.sh produces. The files are
// gitignored, so the tests here skip when it has not been run.
const fixtureDir = "../../testdata/avif"

func fixturePaths(t *testing.T) []string {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join(fixtureDir, "*.avif"))
	if err != nil {
		t.Fatalf("glob fixtures: %v", err)
	}
	if len(paths) == 0 {
		t.Skip("no fixtures; run scripts/gen-testdata.sh")
	}
	sort.Strings(paths)
	return paths
}

// fixtureRef is one line of testdata/refs.txt, whose columns come from
// avifdec and so are ground truth this package had no hand in producing.
type fixtureRef struct {
	depth int
	yuv   string
}

func loadFixtureRefs(t *testing.T) map[string]fixtureRef {
	t.Helper()
	file, err := os.Open("../../testdata/refs.txt")
	if err != nil {
		t.Skipf("no reference manifest: %v", err)
	}
	defer file.Close()

	refs := map[string]fixtureRef{}
	scanner := bufio.NewScanner(file)
	for line := 1; scanner.Scan(); line++ {
		fields := strings.Fields(scanner.Text())
		if len(fields) == 0 {
			continue
		}
		if len(fields) != 6 {
			t.Fatalf("refs.txt:%d: want 6 fields, got %d", line, len(fields))
		}
		depth := 0
		switch fields[2] {
		case "8":
			depth = 8
		case "10":
			depth = 10
		case "12":
			depth = 12
		default:
			t.Fatalf("refs.txt:%d: bit depth %q", line, fields[2])
		}
		refs[fields[0]] = fixtureRef{depth, fields[3]}
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("read reference manifest: %v", err)
	}
	return refs
}

// yuvName renders the sequence header's color format the way refs.txt does.
func yuvName(seq *SequenceHeader) string {
	switch {
	case seq.Monochrome:
		return "400"
	case seq.SubsamplingX && seq.SubsamplingY:
		return "420"
	case seq.SubsamplingX:
		return "422"
	default:
		return "444"
	}
}

// fixtureEncoder reports which encoder wrote a fixture. The three make
// different header choices, so the report of a failure has to name one.
func fixtureEncoder(name string) string {
	switch {
	case strings.Contains(name, "-libheif-"):
		return "libheif"
	case strings.Contains(name, "-svtav1-"):
		return "svtav1"
	default:
		return "avifenc"
	}
}

// parsedItem is one image item's headers, from whichever of the two places the
// sequence header turned up in.
type parsedItem struct {
	seq   *SequenceHeader
	fh    *FrameHeader
	tiles []Tile
}

func parseItem(t *testing.T, name string, item *isobmff.Item) *parsedItem {
	t.Helper()
	var seq *SequenceHeader
	if len(item.ConfigOBUs) > 0 {
		s, err := ParseSequenceHeader(item.ConfigOBUs)
		if err != nil {
			t.Errorf("%s: sequence header from av1C: %v", name, err)
			return nil
		}
		seq = &s
	}
	seq, fh, tiles, err := ParseFrameOBUs(seq, item.Data)
	if err != nil {
		t.Errorf("%s: %v", name, err)
		return nil
	}
	return &parsedItem{seq, fh, tiles}
}

func TestFixtureSequenceHeaders(t *testing.T) {
	refs := loadFixtureRefs(t)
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
			item, err := file.PrimaryItem()
			if err != nil {
				// Derived items such as a grid have no bitstream of their own.
				t.Skipf("primary item: %v", err)
			}
			got := parseItem(t, name, item)
			if got == nil {
				return
			}
			seq := got.seq

			// The ispe property and the av1C configuration record describe the
			// same image from outside the bitstream, so they are an
			// independent check on the sequence header.
			if seq.MaxFrameWidth != item.Width || seq.MaxFrameHeight != item.Height {
				t.Errorf("%s: max frame size %dx%d, ispe says %dx%d",
					fixtureEncoder(name), seq.MaxFrameWidth, seq.MaxFrameHeight,
					item.Width, item.Height)
			}
			ref, ok := refs[name]
			if !ok {
				t.Fatalf("no line in refs.txt")
			}
			if seq.BitDepth != ref.depth {
				t.Errorf("bit depth %d, avifdec says %d", seq.BitDepth, ref.depth)
			}
			if got := yuvName(seq); got != ref.yuv {
				t.Errorf("color format %s, avifdec says %s", got, ref.yuv)
			}

			// av1C repeats the same facts inside the container, so it catches
			// a bitstream that disagrees with what the file advertises.
			if item.BitDepth != 0 && seq.BitDepth != item.BitDepth {
				t.Errorf("bit depth %d, av1C says %d", seq.BitDepth, item.BitDepth)
			}
			if seq.Monochrome != item.Monochrome {
				t.Errorf("monochrome %v, av1C says %v", seq.Monochrome, item.Monochrome)
			}
			if seq.SubsamplingX != item.SubsamplingX || seq.SubsamplingY != item.SubsamplingY {
				t.Errorf("subsampling %v/%v, av1C says %v/%v",
					seq.SubsamplingX, seq.SubsamplingY, item.SubsamplingX, item.SubsamplingY)
			}
			if seq.Profile != item.Profile {
				t.Errorf("seq_profile %d, av1C says %d", seq.Profile, item.Profile)
			}
			if !seq.Monochrome && seq.SubsamplingX && seq.SubsamplingY &&
				seq.ChromaSamplePosition != item.ChromaSamplePosition {
				t.Errorf("chroma_sample_position %d, av1C says %d",
					seq.ChromaSamplePosition, item.ChromaSamplePosition)
			}

			// A profile constrains the color format it may carry, annex A.2.
			switch seq.Profile {
			case 0:
				if !seq.Monochrome && !(seq.SubsamplingX && seq.SubsamplingY) {
					t.Errorf("profile 0 with subsampling %v/%v", seq.SubsamplingX, seq.SubsamplingY)
				}
			case 1:
				if seq.Monochrome || seq.SubsamplingX || seq.SubsamplingY {
					t.Errorf("profile 1 must be 4:4:4 color")
				}
			case 2:
				if seq.BitDepth != 12 && !(seq.SubsamplingX && !seq.SubsamplingY) {
					t.Errorf("profile 2 below 12 bit must be 4:2:2")
				}
			default:
				t.Errorf("seq_profile %d is not defined", seq.Profile)
			}
		})
	}
}

func TestFixtureFrameHeaders(t *testing.T) {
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
			items := []*isobmff.Item{}
			item, err := file.PrimaryItem()
			if err != nil {
				t.Skipf("primary item: %v", err)
			}
			items = append(items, item)
			if alpha, err := file.AlphaItem(); err == nil && alpha != nil {
				items = append(items, alpha)
			}

			for _, item := range items {
				got := parseItem(t, name, item)
				if got == nil {
					continue
				}
				seq, fh, tiles := got.seq, got.fh, got.tiles

				// An AVIF still image is a shown key frame, so the reference
				// machinery is bypassed and the frame fills the sequence.
				if fh.FrameType != KEY_FRAME || !fh.ShowFrame || !fh.FrameIsIntra {
					t.Errorf("frame_type %d, show_frame %v, FrameIsIntra %v",
						fh.FrameType, fh.ShowFrame, fh.FrameIsIntra)
				}
				if fh.PrimaryRefFrame != PRIMARY_REF_NONE {
					t.Errorf("primary_ref_frame = %d, want PRIMARY_REF_NONE", fh.PrimaryRefFrame)
				}
				if fh.UpscaledWidth != seq.MaxFrameWidth || fh.FrameHeight != seq.MaxFrameHeight {
					t.Errorf("frame %dx%d does not fill the sequence %dx%d",
						fh.UpscaledWidth, fh.FrameHeight, seq.MaxFrameWidth, seq.MaxFrameHeight)
				}
				if fh.RenderWidth != seq.MaxFrameWidth || fh.RenderHeight != seq.MaxFrameHeight {
					t.Errorf("render size %dx%d, want %dx%d", fh.RenderWidth, fh.RenderHeight,
						seq.MaxFrameWidth, seq.MaxFrameHeight)
				}

				// 5.9.9.
				if want := 2 * ((fh.FrameWidth + 7) >> 3); fh.MiCols != want {
					t.Errorf("MiCols = %d, want %d", fh.MiCols, want)
				}
				if want := 2 * ((fh.FrameHeight + 7) >> 3); fh.MiRows != want {
					t.Errorf("MiRows = %d, want %d", fh.MiRows, want)
				}

				checkTiling(t, fh, tiles)

				// Lossless is derived, not signalled, so it has to agree with
				// the quantizer that produced it.
				if fh.CodedLossless && fh.BaseQIdx != 0 {
					t.Errorf("CodedLossless with base_q_idx %d", fh.BaseQIdx)
				}
				if fh.CodedLossless && fh.TxMode != ONLY_4X4 {
					t.Errorf("CodedLossless with TxMode %d", fh.TxMode)
				}
				if fh.CodedLossless && (fh.LoopFilterLevel[0] != 0 || fh.LoopFilterLevel[1] != 0) {
					t.Errorf("CodedLossless with loop filter levels %v", fh.LoopFilterLevel[:2])
				}
				if fh.CodedLossless && fh.CdefBits != 0 {
					t.Errorf("CodedLossless with cdef_bits %d", fh.CdefBits)
				}
				if fh.AllLossless && fh.UsesLr {
					t.Errorf("AllLossless with loop restoration")
				}
				if fh.UsesLr {
					for plane := 0; plane < seq.NumPlanes; plane++ {
						if size := fh.LoopRestorationSize[plane]; size < 32 || size > RESTORATION_TILESIZE_MAX {
							t.Errorf("LoopRestorationSize[%d] = %d", plane, size)
						}
					}
				}
			}
		})
	}
}

func checkTiling(t *testing.T, fh *FrameHeader, tiles []Tile) {
	t.Helper()
	if fh.TileCols < 1 || fh.TileRows < 1 {
		t.Fatalf("tiling is %dx%d", fh.TileCols, fh.TileRows)
	}
	if len(fh.MiColStarts) != fh.TileCols+1 || len(fh.MiRowStarts) != fh.TileRows+1 {
		t.Fatalf("%d col starts and %d row starts for a %dx%d tiling",
			len(fh.MiColStarts), len(fh.MiRowStarts), fh.TileCols, fh.TileRows)
	}
	if fh.MiColStarts[0] != 0 || fh.MiColStarts[fh.TileCols] != fh.MiCols {
		t.Errorf("column starts %v do not span 0..%d", fh.MiColStarts, fh.MiCols)
	}
	if fh.MiRowStarts[0] != 0 || fh.MiRowStarts[fh.TileRows] != fh.MiRows {
		t.Errorf("row starts %v do not span 0..%d", fh.MiRowStarts, fh.MiRows)
	}
	for i := 1; i <= fh.TileCols; i++ {
		if fh.MiColStarts[i] <= fh.MiColStarts[i-1] {
			t.Errorf("column starts %v are not increasing", fh.MiColStarts)
			break
		}
	}
	for i := 1; i <= fh.TileRows; i++ {
		if fh.MiRowStarts[i] <= fh.MiRowStarts[i-1] {
			t.Errorf("row starts %v are not increasing", fh.MiRowStarts)
			break
		}
	}

	if len(tiles) != fh.TileCols*fh.TileRows {
		t.Fatalf("got %d tiles for a %dx%d tiling", len(tiles), fh.TileCols, fh.TileRows)
	}
	for i, tile := range tiles {
		if tile.Row != i/fh.TileCols || tile.Col != i%fh.TileCols {
			t.Errorf("tile %d is at row %d col %d", i, tile.Row, tile.Col)
		}
		if tile.MiRowStart != fh.MiRowStarts[tile.Row] || tile.MiRowEnd != fh.MiRowStarts[tile.Row+1] {
			t.Errorf("tile %d covers rows %d..%d", i, tile.MiRowStart, tile.MiRowEnd)
		}
		if tile.MiColStart != fh.MiColStarts[tile.Col] || tile.MiColEnd != fh.MiColStarts[tile.Col+1] {
			t.Errorf("tile %d covers columns %d..%d", i, tile.MiColStart, tile.MiColEnd)
		}
		if len(tile.Data) == 0 {
			t.Errorf("tile %d has no data", i)
		}
	}
}

// TestFixtureEncoderCoverage keeps the corpus honest: the header variations
// that matter here only appear if all three encoders are present.
func TestFixtureEncoderCoverage(t *testing.T) {
	seen := map[string]bool{}
	reduced := map[string]bool{}
	for _, path := range fixturePaths(t) {
		name := filepath.Base(path)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read %s: %v", name, err)
		}
		file, err := isobmff.Parse(data)
		if err != nil {
			continue
		}
		item, err := file.PrimaryItem()
		if err != nil {
			continue
		}
		got := parseItem(t, name, item)
		if got == nil {
			continue
		}
		enc := fixtureEncoder(name)
		seen[enc] = true
		if got.seq.ReducedStillPictureHeader {
			reduced[enc] = true
		}
	}
	for _, enc := range []string{"avifenc", "libheif", "svtav1"} {
		if !seen[enc] {
			t.Errorf("no %s fixture parsed", enc)
		}
	}
	// svtav1 writes the full operating point loop rather than the reduced
	// header, which is the only fixture coverage that path gets.
	if reduced["svtav1"] {
		t.Errorf("svtav1 fixture used the reduced still picture header, " +
			"so the operating point loop is no longer covered")
	}
	if !reduced["avifenc"] || !reduced["libheif"] {
		t.Errorf("avifenc and libheif are expected to write reduced still picture headers")
	}
}

func TestParseUncompressedHeaderRejectsNilSequence(t *testing.T) {
	if _, _, err := ParseUncompressedHeader(nil, []byte{0}); err == nil {
		t.Errorf("a nil sequence header was accepted")
	}
}

func TestGetQIndex(t *testing.T) {
	fh := &FrameHeader{BaseQIdx: 100}
	if got := fh.GetQIndex(true, 0, 0); got != 100 {
		t.Errorf("get_qindex without segmentation = %d, want 100", got)
	}

	fh.SegmentationEnabled = true
	fh.FeatureEnabled[1][SEG_LVL_ALT_Q] = true
	fh.FeatureData[1][SEG_LVL_ALT_Q] = -40
	if got := fh.GetQIndex(true, 1, 0); got != 60 {
		t.Errorf("get_qindex with an alt q of -40 = %d, want 60", got)
	}
	// The result is clipped to a valid quantizer index.
	fh.FeatureData[1][SEG_LVL_ALT_Q] = -200
	if got := fh.GetQIndex(true, 1, 0); got != 0 {
		t.Errorf("get_qindex clipped low = %d, want 0", got)
	}
	fh.FeatureData[1][SEG_LVL_ALT_Q] = 200
	if got := fh.GetQIndex(true, 1, 0); got != 255 {
		t.Errorf("get_qindex clipped high = %d, want 255", got)
	}

	// With delta q coding the block's own CurrentQIndex takes over, unless the
	// caller is asking for the frame level answer.
	fh.DeltaQPresent = true
	fh.FeatureData[1][SEG_LVL_ALT_Q] = 10
	if got := fh.GetQIndex(false, 1, 70); got != 80 {
		t.Errorf("get_qindex with delta q = %d, want 80", got)
	}
	if got := fh.GetQIndex(true, 1, 70); got != 110 {
		t.Errorf("get_qindex ignoring delta q = %d, want 110", got)
	}
	if got := fh.GetQIndex(false, 0, 70); got != 70 {
		t.Errorf("get_qindex for a segment without alt q = %d, want 70", got)
	}
}

func TestInverseRecenter(t *testing.T) {
	// Section 5.9.29 maps a recentred value back around a reference.
	for _, tt := range []struct{ r, v, want int }{
		{5, 0, 5},
		{5, 1, 5 - 1},
		{5, 2, 5 + 1},
		{5, 11, 11},
		{0, 3, 3},
	} {
		if got := inverseRecenter(tt.r, tt.v); got != tt.want {
			t.Errorf("inverseRecenter(%d, %d) = %d, want %d", tt.r, tt.v, got, tt.want)
		}
	}
}
