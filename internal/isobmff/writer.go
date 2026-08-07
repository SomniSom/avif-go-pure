package isobmff

// Writer builds an AVIF container around already coded AV1 payloads.
//
// The item metadata has to name the byte offsets of each payload inside mdat,
// which are only known once the meta box that precedes it has its final size,
// so the writer lays the boxes out first and patches the offsets afterwards.
type Writer struct {
	brand BoxType
	items []Item
}

// NewWriter returns a Writer that emits files with the avif brand.
func NewWriter() *Writer {
	return &Writer{brand: BoxType{'a', 'v', 'i', 'f'}}
}

// AddItem appends a coded payload and its properties, returning the item ID it
// was given.
func (w *Writer) AddItem(item Item) uint32 {
	id := uint32(len(w.items) + 1)
	item.ID = id
	w.items = append(w.items, item)
	return id
}

// Bytes serializes the file, with primary as the picture item and alpha, when
// non-zero, as its auxiliary alpha plane.
func (w *Writer) Bytes(primary, alpha uint32) ([]byte, error) {
	return nil, ErrUnimplemented
}
