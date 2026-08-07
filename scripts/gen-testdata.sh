#!/usr/bin/env bash
# Generates the AVIF fixtures the decoder tests read, from the source images in
# testdata/images. Three encoders are used because they disagree about box
# ordering, which optional properties they write, and the ftyp brand set, so a
# decoder that only ever sees one of them will not survive the others.
#
# Sources are downscaled first: the originals are multi-megapixel, and the full
# encoder matrix at that size would add tens of megabytes of fixtures to the
# repository for no extra coverage.
#
# References are stored in testdata/refs.txt as a hash of the pixels avifdec
# produces, not as PNGs, for the same reason. AV1 decoding is normative and
# bit-exact, so a matching hash is a complete check.
#
# Requires avifenc/avifdec (libavif), ffmpeg (SVT-AV1) and magick (libheif).
# Run from the repository root. Regenerate only when the matrix changes; the
# output is committed so that `go test` needs no external tools.
set -euo pipefail

src_dir=testdata/images
avif_dir=testdata/avif
refs=testdata/refs.txt
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

for tool in avifenc avifdec ffmpeg magick; do
	command -v "$tool" >/dev/null || { echo "missing $tool" >&2; exit 1; }
done

rm -rf "$avif_dir"
mkdir -p "$avif_dir"
: >"$refs"

# The images carrying the full encoder sweep. One is a portrait with skin tones
# and one is a landscape; the rest of the corpus only needs a single fixture
# each, since past this point the coverage is in the encoder settings.
sweep_images="Lena_512 pexels-steve-29626041"

# reference decodes $1 and appends its dimensions and pixel hash to the manifest.
reference() {
	local avif=$1 name size hash
	name=$(basename "$avif")
	avifdec "$avif" "$work/ref.png" >/dev/null
	size=$(magick identify -format '%wx%h' "$work/ref.png")
	# Hash the RGBA bytes rather than the PNG, so the manifest does not depend
	# on how the reference encoder happened to compress it.
	hash=$(magick "$work/ref.png" -depth 8 rgba:- | shasum -a 256 | cut -d' ' -f1)
	printf '%s %s %s\n' "$name" "$size" "$hash" >>"$refs"
	printf '%8s bytes  %s  %s\n' "$(stat -f%z "$avif")" "$size" "$name"
}

encode_all() {
	local src=$1 name=$2
	for q in 20 50 80 95; do
		for yuv in 420 422 444; do
			out="$avif_dir/${name}-avifenc-q${q}-${yuv}.avif"
			avifenc -q "$q" --yuv "$yuv" -s 8 "$src" "$out"
			reference "$out"
		done
	done

	# One file per alternate encoder is enough to cover their container quirks;
	# the sweep above already covers the bitstream side.
	out="$avif_dir/${name}-libheif-q50.avif"
	magick "$src" -quality 50 "$out"
	reference "$out"

	out="$avif_dir/${name}-svtav1-q50.avif"
	ffmpeg -y -loglevel error -i "$src" -c:v libsvtav1 -crf 32 -f avif "$out"
	reference "$out"
}

shopt -s nullglob
for src in "$src_dir"/*.png "$src_dir"/*.jpg; do
	name=$(basename "$src"); name=${name%.*}
	small="$work/$name.png"
	magick "$src" -resize 480x480 -strip "$small"

	case " $sweep_images " in
	*" $name "*)
		encode_all "$small" "$name"
		;;
	*)
		out="$avif_dir/${name}-avifenc-q50-420.avif"
		avifenc -q 50 --yuv 420 -s 8 "$small" "$out"
		reference "$out"
		;;
	esac
done

# Odd dimensions get their own fixtures: with 420 and 422 subsampling the chroma
# planes are half size and a lone right column or bottom row has no full pair of
# luma samples to average, which is where off-by-one plane handling shows up.
odd_src="$work/odd.png"
magick "$src_dir/Lena_512.png" -resize 480x480 -crop 321x241+0+0 +repage "$odd_src"
for yuv in 420 422 444; do
	out="$avif_dir/odd-321x241-avifenc-q50-${yuv}.avif"
	avifenc -q 50 --yuv "$yuv" -s 8 "$odd_src" "$out"
	reference "$out"
done

sort -o "$refs" "$refs"
echo
echo "wrote $(find "$avif_dir" -name '*.avif' | wc -l | tr -d ' ') fixtures"
du -sh "$avif_dir"
