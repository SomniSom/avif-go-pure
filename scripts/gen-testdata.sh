#!/usr/bin/env bash
# Generates the AVIF fixtures the decoder tests read, from the source images in
# testdata/images, at their original resolution. Three encoders are used because
# they disagree about box ordering, which optional properties they write, and
# the ftyp brand set, so a decoder that only ever sees one of them will not
# survive the others.
#
# The output is gitignored: the fixtures and their reference decodes run to tens
# of megabytes, which does not belong in the repository. Run this script once
# before running the tests. Without it the fixture tests skip.
#
# References are stored in testdata/refs.txt as a hash of the pixels avifdec
# produces. AV1 decoding is normative and bit-exact, so a matching hash is a
# complete check. See the "Reference hashing" section of README.md for the exact
# byte layout that is hashed.
#
# avifdec and magick are required. avifenc and ffmpeg are optional: the groups
# that need a missing tool are skipped with a message, so a machine with only
# some of the encoders still produces a usable manifest.
#
# Run from the repository root.
set -euo pipefail

src_dir=testdata/images
avif_dir=testdata/avif
refs=testdata/refs.txt
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT

for tool in avifdec magick; do
	command -v "$tool" >/dev/null || { echo "missing $tool, which is required" >&2; exit 1; }
done

have() { command -v "$1" >/dev/null; }

skipped=0
skip() {
	echo "SKIP: $*" >&2
	skipped=$((skipped + 1))
}

rm -rf "$avif_dir"
mkdir -p "$avif_dir"
: >"$refs"

# The images carrying the full encoder sweep. One is a portrait with skin tones
# and one is a landscape; the rest of the corpus only needs a single fixture
# each, since past this point the coverage is in the encoder settings.
sweep_images="Lena_512 pexels-steve-29626041"

# raw_hash writes the hash of $1 decoded to the flat sample layout described in
# README.md: unassociated (straight) alpha, no row padding, and for depth above
# 8 big endian 16 bit samples, which is the layout of Go's image.NRGBA and
# image.NRGBA64 Pix slices.
raw_hash() {
	local png=$1 depth=$2
	if [ "$depth" = 8 ]; then
		magick -quiet "$png" -depth 8 rgba:-
	else
		magick -quiet "$png" -endian MSB -depth 16 rgba:-
	fi | shasum -a 256 | cut -d' ' -f1
}

info_field() {
	printf '%s\n' "$1" | sed -n "s/^ \* $2 *: //p" | head -1
}

# reference decodes $1 with libavif and appends one manifest line describing it.
reference() {
	local avif=$1 name info depth format alpha yuv size hash ref
	name=$(basename "$avif")
	info=$(avifdec --info "$avif" 2>/dev/null)

	depth=$(info_field "$info" 'Bit Depth')
	format=$(info_field "$info" 'Format')
	alpha=$(info_field "$info" 'Alpha')
	yuv=${format#YUV}

	case "$alpha" in
	Absent) alpha=opaque ;;
	Premultiplied) alpha=premul ;;
	*) alpha=straight ;;
	esac

	# 10 and 12 bit fixtures are hashed at 16 bits rather than reduced to 8:
	# libavif's 16 to 8 reduction rounds, Go's color model truncates, and the
	# two disagree. Widening is exact in both, so the comparison stays honest.
	ref=$work/ref.png
	if [ "$depth" = 8 ]; then
		avifdec -d 8 "$avif" "$ref" >/dev/null
	else
		avifdec -d 16 "$avif" "$ref" >/dev/null
	fi

	size=$(magick identify -quiet -format '%wx%h' "$ref")
	hash=$(raw_hash "$ref" "$depth")

	printf '%s %s %s %s %s %s\n' "$name" "$size" "$depth" "$yuv" "$alpha" "$hash" >>"$refs"
	printf '%9s  %-11s %-3s %-4s %-8s %s\n' \
		"$(stat -f%z "$avif")" "$size" "$depth" "$yuv" "$alpha" "$name"
}

# enc runs avifenc, and reports rather than aborts when the build refuses the
# flags, since flag support varies across libavif versions.
enc() {
	local out=$1
	shift
	if ! avifenc -s 8 "$@" "$out" >"$work/enc.log" 2>&1; then
		skip "avifenc rejected $(basename "$out"): $(tail -1 "$work/enc.log")"
		rm -f "$out"
		return 0
	fi
	reference "$out"
}

crop() {
	magick -quiet "$1" -crop "$2+$3+$4" +repage "$5"
}

echo "=== quality and subsampling sweep ==="

encode_all() {
	local src=$1 name=$2 q yuv out
	if have avifenc; then
		for q in 20 50 80 95; do
			for yuv in 420 422 444; do
				enc "$avif_dir/${name}-avifenc-q${q}-${yuv}.avif" -q "$q" --yuv "$yuv" "$src"
			done
		done
	fi

	# One file per alternate encoder is enough to cover their container quirks;
	# the sweep above already covers the bitstream side.
	out="$avif_dir/${name}-libheif-q50.avif"
	magick "$src" -quality 50 "$out"
	reference "$out"

	if have ffmpeg; then
		out="$avif_dir/${name}-svtav1-q50.avif"
		ffmpeg -y -loglevel error -i "$src" -c:v libsvtav1 -crf 32 -f avif "$out"
		reference "$out"
	else
		skip "ffmpeg is absent, no SVT-AV1 fixture for $name"
	fi
}

shopt -s nullglob
for src in "$src_dir"/*.png "$src_dir"/*.jpg; do
	name=$(basename "$src"); name=${name%.*}

	case " $sweep_images " in
	*" $name "*)
		encode_all "$src" "$name"
		;;
	*)
		if have avifenc; then
			enc "$avif_dir/${name}-avifenc-q50-420.avif" -q 50 --yuv 420 "$src"
		fi
		;;
	esac
done

if ! have avifenc; then
	skip "avifenc is absent, only the libheif and SVT-AV1 fixtures were written"
	sort -o "$refs" "$refs"
	exit 0
fi

lena=$src_dir/Lena_512.png
photo=$src_dir/pexels-steve-29626041.jpg
photo_name=pexels-steve-29626041

echo
echo "=== odd dimensions ==="

# Odd dimensions get their own fixtures: with 420 and 422 subsampling the chroma
# planes are half size and a lone right column or bottom row has no full pair of
# luma samples to average, which is where off-by-one plane handling shows up.
# Both an odd width and an odd height are covered, together and separately.
for size in 899x899 899x900 900x899; do
	odd_src=$work/odd-$size.png
	crop "$lena" "$size" 0 0 "$odd_src"
	for yuv in 420 422 444; do
		enc "$avif_dir/odd-${size}-avifenc-q50-${yuv}.avif" -q 50 --yuv "$yuv" "$odd_src"
	done
done

echo
echo "=== small and degenerate sizes ==="

# Cropped, never scaled, so the content stays photographic. These sit on and
# around the 64 pixel superblock grid, where partition and edge handling breaks
# far more cheaply than on a full photo.
for size in 1x1 1x17 17x1 2x2 3x3 64x64 65x65 127x127 128x128 129x129; do
	small_src=$work/size-$size.png
	crop "$lena" "$size" 200 200 "$small_src"
	for yuv in 420 444; do
		enc "$avif_dir/size-${size}-avifenc-q50-${yuv}.avif" -q 50 --yuv "$yuv" "$small_src"
	done
done

echo
echo "=== alpha ==="

# A real alpha channel, so the alpha auxiliary item and its auxl reference get
# exercised against an encoder that actually writes them. The gradient runs
# corner to corner, so every alpha value appears and a decoder that drops the
# plane, premultiplies when it should not, or transposes it cannot match.
alpha_src=$work/alpha-256.png
crop "$lena" 256x256 300 300 "$work/alpha-opaque.png"
magick "$work/alpha-opaque.png" \
	\( +clone -alpha extract -sparse-color Barycentric '0,0 white 255,255 black' \) \
	-alpha off -compose CopyOpacity -composite "$alpha_src"

enc "$avif_dir/alpha-avifenc-q50-420.avif" -q 50 --yuv 420 "$alpha_src"
enc "$avif_dir/alpha-avifenc-q50-444.avif" -q 50 --yuv 444 "$alpha_src"
enc "$avif_dir/alpha-avifenc-q50-420-premul.avif" -q 50 --yuv 420 --premultiply "$alpha_src"
enc "$avif_dir/alpha-avifenc-q50-420-qalpha100.avif" -q 50 --qalpha 100 --yuv 420 "$alpha_src"
enc "$avif_dir/alpha-avifenc-lossless.avif" --lossless "$alpha_src"

out=$avif_dir/alpha-libheif-q50.avif
magick "$alpha_src" -quality 50 "$out"
reference "$out"

echo
echo "=== monochrome ==="

mono_src=$work/mono-256.png
crop "$lena" 256x256 300 300 "$mono_src"
enc "$avif_dir/mono-avifenc-q50-400.avif" -q 50 --yuv 400 "$mono_src"
enc "$avif_dir/mono-avifenc-q95-400.avif" -q 95 --yuv 400 "$mono_src"
enc "$avif_dir/mono-avifenc-d10-400.avif" -d 10 -q 60 --yuv 400 "$mono_src"
enc "$avif_dir/Lena_512-avifenc-q50-400.avif" -q 50 --yuv 400 "$lena"

echo
echo "=== bit depth ==="

depth_src=$work/depth-256.png
crop "$lena" 256x256 400 150 "$depth_src"
for d in 10 12; do
	for yuv in 420 444; do
		enc "$avif_dir/depth-avifenc-d${d}-${yuv}.avif" -d "$d" -q 60 --yuv "$yuv" "$depth_src"
	done
		enc "$avif_dir/${photo_name}-avifenc-d${d}-420.avif" -d "$d" -q 60 --yuv 420 "$photo"
done

echo
echo "=== lossless ==="

# Lossless is the strongest fixture available: the reference decode is the
# source PNG itself, so the recorded hash is independent of libavif's
# reconstruction and a mismatch cannot be blamed on the reference tool.
for size in 256x256 65x65; do
	lossless_src=$work/lossless-$size.png
	crop "$lena" "$size" 200 200 "$lossless_src"
	enc "$avif_dir/lossless-${size}-avifenc.avif" --lossless "$lossless_src"

	got=$(raw_hash "$lossless_src" 8)
	want=$(awk -v n="lossless-${size}-avifenc.avif" '$1 == n {print $6}' "$refs")
	if [ -n "$want" ] && [ "$got" != "$want" ]; then
		echo "lossless-$size did not round trip; the reference is not exact" >&2
		exit 1
	fi
done

echo
echo "=== tiling ==="

# Multiple tile columns and rows. A decoder that only ever handles a single tile
# passes every other fixture and fails here.
enc "$avif_dir/${photo_name}-avifenc-q50-420-tiled.avif" \
	-q 50 --yuv 420 --tilecolslog2 2 --tilerowslog2 2 "$photo"
enc "$avif_dir/${photo_name}-avifenc-q50-420-autotile.avif" \
	-q 50 --yuv 420 --autotiling "$photo"

echo
echo "=== grid ==="

# A grid image is several coded items stitched by a dimg reference rather than
# one AV1 frame. Rejecting it is a legitimate decoder choice for now, so the
# name carries "grid-" and the tests treat ErrUnsupported on it as a skip.
enc "$avif_dir/grid-2x2-avifenc-q50-420.avif" --grid 2x2 -q 50 --yuv 420 "$lena"

sort -o "$refs" "$refs"
echo
echo "wrote $(find "$avif_dir" -name '*.avif' | wc -l | tr -d ' ') fixtures, $skipped skipped"
du -sh "$avif_dir"
