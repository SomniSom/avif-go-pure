# avif-go

Pure Go AVIF decoder and encoder. No cgo, no external dependencies.

    go get github.com/SeriousBug/avif-go-pure

Decoding works. Encoding is not written yet and returns `ErrUnimplemented`.

AVIF is an AV1 still image in a HEIF/ISOBMFF container, so the work splits in
two. `internal/isobmff` reads and writes the container boxes, and `internal/av1`
handles the AV1 bitstream inside it.

## Library API

```go
import "github.com/SeriousBug/avif-go-pure"
```

`Decode`, `DecodeConfig` and `Encode` have the same signatures as the ones in
`image/png` and `image/jpeg`:

```go
img, err := avif.Decode(r)
err = avif.Encode(w, img, &avif.Options{Quality: 60})
```

A nil `*Options` uses the defaults. `Quality` runs 1..100, `Effort` runs 0..9
and trades encode time for file size, and `Lossless` reproduces the input
exactly.

`DecodeBytes`, `DecodeConfigBytes` and `EncodeBytes` are the same operations on
byte slices, for callers that already hold the whole file in memory.

`Decode` returns whichever type holds the decoded samples without a conversion,
so an eight bit file never leaves the YUV domain:

| Input | Returned |
| --- | --- |
| 8 bit, color, opaque | `*image.YCbCr` |
| 8 bit, color, straight alpha | `*image.NYCbCrA` |
| 8 bit, monochrome, opaque | `*image.Gray` |
| 8 bit, premultiplied alpha, monochrome with alpha, or identity matrix | `*image.NRGBA` |
| 10 or 12 bit, monochrome, opaque | `*image.Gray16` |
| 10 or 12 bit, anything else | `*image.NRGBA64` |

Above eight bits nothing in the standard library holds subsampled YCbCr, so
those files are converted to straight alpha RGB at 16 bits per channel.

Turning YUV into RGB is not part of the AV1 specification. Where a conversion is
forced, this package matches libavif: coefficients selected by
`matrix_coefficients` and `full_range_flag`, applied in 32 bit floating point,
with bilinear chroma upsampling. Go's own `color.YCbCr` conversion is a fixed
point approximation of the same formulas and differs by up to one in eight bit
output.

### image.Decode

Importing the package registers AVIF with `image.Decode` and
`image.DecodeConfig`, the way `image/png` does:

```go
_, format, err := image.Decode(r)
```

Keep only one AVIF package in your binary. `image.RegisterFormat` has no way to
unregister, and every AVIF package claims the same magic bytes, so with two of
them linked in it is import order that decides which one `image.Decode` uses.

## Tests

The decoder is checked against libavif. `scripts/gen-testdata.sh` encodes the
images in `testdata/images` with `avifenc`, libheif and SVT-AV1, then records
what `avifdec` decodes each file to. AV1 decoding is normative, so the hashes
must match exactly.

```sh
./scripts/gen-testdata.sh   # needs avifdec and magick; avifenc and ffmpeg optional
go test ./...
```

The fixtures are gitignored. Without them the comparison tests skip, so `go
test` on a clean checkout needs none of those tools. `avifdec` and `magick` are
required by the script; when `avifenc` or `ffmpeg` is missing, the groups that
need it are skipped with a message and the rest of the manifest is still
written.

### Fixture matrix

| Group | Covers |
| --- | --- |
| quality and subsampling sweep | quality 20/50/80/95 across 420/422/444, on two full resolution photos, plus one libheif and one SVT-AV1 file each |
| remaining source images | one 420 file each |
| odd dimensions | 899x899, 899x900 and 900x899 across 420/422/444, where a lone right column or bottom row has no full pair of luma samples |
| small and degenerate sizes | 1x1, 1x17, 17x1, 2x2, 3x3, 64x64, 65x65, 127x127, 128x128, 129x129 in 420 and 444, cropped rather than scaled, sitting on and around the 64 pixel superblock grid |
| alpha | straight, premultiplied, lossless alpha (`--qalpha 100`), fully lossless, and a libheif file, all from a source with a corner to corner alpha gradient |
| monochrome | 400 at two qualities, at 10 bit, and at full resolution |
| bit depth | 10 and 12 bit in 420 and 444, on a crop and on a full resolution photo |
| lossless | 256x256 and 65x65, where the reference decode is the source PNG itself |
| tiling | four tile columns by four tile rows, and `--autotiling`, on a 2560x1440 photo |
| grid | one 2x2 grid image, named `grid-…`, which the tests skip when the decoder reports `ErrUnsupported` |

### Reference manifest

`testdata/refs.txt` has one whitespace separated line per fixture:

```
name WxH depth yuv alpha hash
```

`depth` is 8, 10 or 12, `yuv` is 400, 420, 422 or 444, and `alpha` is `opaque`,
`straight` or `premul`. All of them are read back out of the encoded file with
`avifdec --info` rather than assumed from the encoder flags. The tests assert on
every column, so a decoder that reports the right size but the wrong color model
still fails.

### Reference hashing

The hash covers the decoded samples in a flat layout: rows top to bottom, RGBA
per pixel, unassociated (straight) alpha, and no row padding. That is exactly
Go's `image.NRGBA.Pix`.

The samples in it are libavif's RGB, not the decoded YUV, and the conversion
between the two is not normative. `referenceHash` in `decode_fixtures_test.go`
therefore converts the decoded image the way libavif does rather than going
through `draw.Draw` and Go's `color.YCbCr`, which is a different approximation
of the same formulas.

8 bit fixtures are hashed at 8 bits. 10 and 12 bit fixtures are hashed at 16
bits instead, as big endian samples, matching `image.NRGBA64.Pix`. Reducing them
to 8 bits would not be comparable: libavif rounds when it narrows and Go's color
model truncates, so the two disagree on any value that is not a multiple of the
scale factor. Widening has no such ambiguity. Filling the low bits by
replication, `v16 = v<<(16-d) | v>>(2*d-16)`, is the same number as
`round(v * 65535 / (1<<d - 1))` for both 10 and 12 bits, and it is what libavif
and Go's `color.RGBA64` conversions both produce. A decoder returning a 10 or 12
bit image has to widen its samples that way.

## License

MIT, see [LICENSE](LICENSE).
