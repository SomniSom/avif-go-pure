# avif-go

Pure Go AVIF decoder and encoder. No cgo, no external dependencies.

    go get github.com/SeriousBug/avif-go

Work in progress. The package layout and API are in place, but the codec is not
written yet: every entry point returns `ErrUnimplemented`.

AVIF is an AV1 still image in a HEIF/ISOBMFF container, so the work splits in
two. `internal/isobmff` reads and writes the container boxes, and `internal/av1`
handles the AV1 bitstream inside it.

## Library API

```go
import "github.com/SeriousBug/avif-go"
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
images in `testdata/images` with `avifenc`, libheif and SVT-AV1 across a range
of quality levels and chroma subsamplings, then records the dimensions and a
hash of the pixels `avifdec` decodes them to. AV1 decoding is normative, so the
hashes must match exactly.

```sh
./scripts/gen-testdata.sh   # needs avifenc/avifdec, ffmpeg and magick
go test ./...
```

The fixtures are gitignored. Without them the comparison tests skip, so `go
test` on a clean checkout needs none of those tools.

## License

MIT, see [LICENSE](LICENSE).
