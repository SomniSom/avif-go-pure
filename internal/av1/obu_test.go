package av1

import (
	"bytes"
	"errors"
	"testing"
)

func TestSplitOBUs(t *testing.T) {
	// A temporal delimiter with an empty payload, then a two byte sequence
	// header, then a padding OBU.
	data := []byte{
		0x12, 0x00,
		0x0a, 0x02, 0xaa, 0xbb,
		0x7a, 0x01, 0x00,
	}
	obus, err := SplitOBUs(data)
	if err != nil {
		t.Fatalf("SplitOBUs: %v", err)
	}
	want := []OBU{
		{Type: OBUTemporalDelim, Payload: []byte{}, HasSizeField: true},
		{Type: OBUSequenceHeader, Payload: []byte{0xaa, 0xbb}, HasSizeField: true},
		{Type: OBUPadding, Payload: []byte{0x00}, HasSizeField: true},
	}
	if len(obus) != len(want) {
		t.Fatalf("got %d OBUs, want %d", len(obus), len(want))
	}
	for i, w := range want {
		got := obus[i]
		if got.Type != w.Type || !bytes.Equal(got.Payload, w.Payload) || got.HasSizeField != w.HasSizeField {
			t.Errorf("OBU %d = %+v, want %+v", i, got, w)
		}
	}
}

func TestSplitOBUsExtensionHeader(t *testing.T) {
	// obu_extension_flag set, temporal_id 3 and spatial_id 1.
	data := []byte{0x0e, 0x68, 0x01, 0xff}
	obus, err := SplitOBUs(data)
	if err != nil {
		t.Fatalf("SplitOBUs: %v", err)
	}
	if len(obus) != 1 {
		t.Fatalf("got %d OBUs, want 1", len(obus))
	}
	if obus[0].TemporalID != 3 || obus[0].SpatialID != 1 {
		t.Errorf("ids = %d/%d, want 3/1", obus[0].TemporalID, obus[0].SpatialID)
	}
	if !bytes.Equal(obus[0].Payload, []byte{0xff}) {
		t.Errorf("payload = % x, want ff", obus[0].Payload)
	}
}

func TestSplitOBUsWithoutSizeField(t *testing.T) {
	// obu_has_size_field clear, so the unit runs to the end of the data.
	data := []byte{0x08, 0x11, 0x22, 0x33}
	obus, err := SplitOBUs(data)
	if err != nil {
		t.Fatalf("SplitOBUs: %v", err)
	}
	if len(obus) != 1 || obus[0].HasSizeField {
		t.Fatalf("got %+v, want one OBU without a size field", obus)
	}
	if !bytes.Equal(obus[0].Payload, []byte{0x11, 0x22, 0x33}) {
		t.Errorf("payload = % x, want 112233", obus[0].Payload)
	}
}

func TestSplitOBUsInvalid(t *testing.T) {
	tests := []struct {
		name string
		in   []byte
		want error
	}{
		{"empty", nil, ErrNotEnoughData},
		{"forbidden bit set", []byte{0x8a, 0x00}, ErrBitstream},
		{"size past the end", []byte{0x0a, 0x10, 0x00}, ErrNotEnoughData},
		{"truncated extension header", []byte{0x0e}, ErrNotEnoughData},
		{"missing size field", []byte{0x0a}, ErrNotEnoughData},
	}
	for _, tt := range tests {
		if _, err := SplitOBUs(tt.in); !errors.Is(err, tt.want) {
			t.Errorf("%s: err = %v, want %v", tt.name, err, tt.want)
		}
	}
}

func TestAppendOBURoundTrip(t *testing.T) {
	in := []OBU{
		{Type: OBUSequenceHeader, Payload: []byte{0x01, 0x02, 0x03}},
		{Type: OBUFrame, Payload: bytes.Repeat([]byte{0x5a}, 300)},
		{Type: OBUMetadata, TemporalID: 2, SpatialID: 3, Payload: []byte{0x00}},
	}
	var stream []byte
	for _, obu := range in {
		var err error
		stream, err = AppendOBU(stream, obu)
		if err != nil {
			t.Fatalf("AppendOBU: %v", err)
		}
	}
	out, err := SplitOBUs(stream)
	if err != nil {
		t.Fatalf("SplitOBUs: %v", err)
	}
	if len(out) != len(in) {
		t.Fatalf("got %d OBUs, want %d", len(out), len(in))
	}
	for i, w := range in {
		got := out[i]
		if got.Type != w.Type || got.TemporalID != w.TemporalID ||
			got.SpatialID != w.SpatialID || !bytes.Equal(got.Payload, w.Payload) {
			t.Errorf("OBU %d round tripped to %+v", i, got)
		}
	}
}

func TestAppendOBUInvalid(t *testing.T) {
	if _, err := AppendOBU(nil, OBU{Type: 16}); !errors.Is(err, ErrBitstream) {
		t.Errorf("AppendOBU with an out of range type: %v", err)
	}
	if _, err := AppendOBU(nil, OBU{Type: OBUFrame, SpatialID: 4}); !errors.Is(err, ErrBitstream) {
		t.Errorf("AppendOBU with an out of range spatial id: %v", err)
	}
}

func FuzzSplitOBUs(f *testing.F) {
	f.Add([]byte{0x12, 0x00})
	f.Add([]byte{0x0a, 0x02, 0xaa, 0xbb})
	f.Add([]byte{0x0e, 0x68, 0x01, 0xff})
	f.Add([]byte{0x08, 0x11, 0x22, 0x33})
	f.Fuzz(func(t *testing.T, data []byte) {
		obus, err := SplitOBUs(data)
		if err != nil {
			return
		}
		for _, obu := range obus {
			// Every payload has to be a window into the input, since the
			// caller may hold on to it.
			if len(obu.Payload) > len(data) {
				t.Fatalf("payload of %d bytes from %d bytes of input", len(obu.Payload), len(data))
			}
		}
	})
}
