# AV1 Bitstream & Decoding Process Specification -- plain text index

Full text of the AV1 specification, converted to Markdown and split by section.

**Source:** <https://aomediacodec.github.io/av1-spec/> (single-page HTML, "Last modified: 2023-05-25"). This is the AOMedia working draft, which is the v1.0.0 spec plus published errata. The approved PDF is at <https://aomediacodec.github.io/av1-spec/av1-spec.pdf>.

**Conversion:** HTML -> Markdown with a purpose-built parser (Python stdlib `html.parser`). Syntax tables (`<table class="syntax">`) become fenced code blocks with the descriptor/type column right-padded to column 60. Indentation of the pseudo-code is preserved. Data tables become Markdown pipe tables. Large constant tables (CDFs, scan tables, quantizer matrices) were already C code blocks in the source and are reproduced verbatim.

## How to search

```sh
# find a syntax function definition (they open a fenced block)
rg -n '^\w+\(.*\) \{' docs/spec/av1/05-syntax-structures.md

# find a specific syntax structure
rg -n 'uncompressed_header|sequence_header_obu' docs/spec/av1/

# find where a syntax element's meaning is described
rg -n '^\*\*frame_width_bits_minus_1\*\*' docs/spec/av1/06-semantics.md

# find a decoding process by name (headings end in "process")
rg -n '^#+ .*[Pp]rocess$' docs/spec/av1/07-decoding-process.md

# find a constant table definition
rg -n '^\w+\[.*\] = \{' docs/spec/av1/

# jump to a numbered section
rg -n '^#+ 7\.11\.3 ' docs/spec/av1/
```

Headings carry their spec section number, e.g. `#### 5.11.4 Decode partition syntax`. Annex subsections are lettered, e.g. `### A.3 Levels`.

## Files

| File | Size | Contents |
|---|---|---|
| `00-front-matter.md` | 14 KB | Title page, abstract and full table of contents |
| `01-scope-terms-symbols.md` | 25 KB | Sections 1-3: Scope, Terms and definitions, Symbols and abbreviated terms |
| `04-conventions.md` | 16 KB | Section 4: operators, mathematical functions, pseudo-code conventions, descriptors f(n)/uvlc()/leb128()/su(n)/ns(n)/L(n)/S()/NS(n) |
| `05-syntax-structures.md` | 142 KB | Section 5: all bitstream syntax tables (OBU, sequence header, uncompressed header, tile group, decode_partition, decode_block, coeffs, ...) |
| `06-semantics.md` | 142 KB | Section 6: semantics of every syntax element, plus constant/enum tables |
| `07-decoding-process.md` | 269 KB | Section 7: decoding processes (MV prediction, intra/inter prediction, reconstruction, inverse transform, loop filter, CDEF, upscaling, loop restoration, film grain, reference update) |
| `08-parsing-process.md` | 42 KB | Section 8: symbol decoder, boolean decoding, CDF selection for every symbol |
| `09-1-scan-and-conversion-tables.md` | 53 KB | Sections 9.1-9.3: scan tables (Default_Scan_*, Mrow_Scan_*, Mcol_Scan_*) and conversion tables (Palette_Color_Hash_Multipliers, Sm_Weights_*, Wedge_Codebook, ...). Note: Dc_Qlookup, Ac_Qlookup and Div_Lut are in 07-decoding-process.md |
| `09-4-default-cdf-tables.md` | 167 KB | Section 9.4: all Default_*_Cdf initialisation tables |
| `09-5-quantizer-matrix-tables-part1.md` | 229 KB | Section 9.5: Qm_Offset and the Quantizer_Matrix table (part 1 of 2) |
| `09-5-quantizer-matrix-tables-part2.md` | 228 KB | Section 9.5: Qm_Offset and the Quantizer_Matrix table (part 2 of 2) |
| `annex-a-profiles-and-levels.md` | 13 KB | Annex A: profiles, levels, decoder conformance |
| `annex-b-length-delimited-bitstream.md` | 2 KB | Annex B: length delimited bitstream format |
| `annex-c-error-resilience.md` | 5 KB | Annex C: error resilience behavior (informative) |
| `annex-d-large-scale-tile.md` | 2 KB | Annex D: large scale tile use case (informative) |
| `annex-e-decoder-model.md` | 31 KB | Annex E: decoder model |
| `99-bibliography.md` | 1 KB | Bibliography |

## Section index

Every numbered heading in the specification and the file it lives in.

| Section | Title | File |
|---|---|---|
| 1 | Scope | `01-scope-terms-symbols.md` |
| 2 | Terms and definitions | `01-scope-terms-symbols.md` |
| 3 | Symbols and abbreviated terms | `01-scope-terms-symbols.md` |
| 4 | Conventions | `04-conventions.md` |
| 4.1 | General | `04-conventions.md` |
| 4.2 | Arithmetic operators | `04-conventions.md` |
| 4.3 | Logical operators | `04-conventions.md` |
| 4.4 | Relational operators | `04-conventions.md` |
| 4.5 | Bitwise operators | `04-conventions.md` |
| 4.6 | Assignment | `04-conventions.md` |
| 4.7 | Mathematical functions | `04-conventions.md` |
| 4.8 | Method of describing bitstream syntax | `04-conventions.md` |
| 4.9 | Functions | `04-conventions.md` |
| 4.10 | Descriptors | `04-conventions.md` |
| 4.10.1 | General | `04-conventions.md` |
| 4.10.2 | f(n) | `04-conventions.md` |
| 4.10.3 | uvlc() | `04-conventions.md` |
| 4.10.4 | le(n) | `04-conventions.md` |
| 4.10.5 | leb128() | `04-conventions.md` |
| 4.10.6 | su(n) | `04-conventions.md` |
| 4.10.7 | ns(n) | `04-conventions.md` |
| 4.10.8 | L(n) | `04-conventions.md` |
| 4.10.9 | S() | `04-conventions.md` |
| 4.10.10 | NS(n) | `04-conventions.md` |
| 5 | Syntax structures | `05-syntax-structures.md` |
| 5.1 | General | `05-syntax-structures.md` |
| 5.2 | Low overhead bitstream format | `05-syntax-structures.md` |
| 5.3 | OBU syntax | `05-syntax-structures.md` |
| 5.3.1 | General OBU syntax | `05-syntax-structures.md` |
| 5.3.2 | OBU header syntax | `05-syntax-structures.md` |
| 5.3.3 | OBU extension header syntax | `05-syntax-structures.md` |
| 5.3.4 | Trailing bits syntax | `05-syntax-structures.md` |
| 5.3.5 | Byte alignment syntax | `05-syntax-structures.md` |
| 5.4 | Reserved OBU syntax | `05-syntax-structures.md` |
| 5.5 | Sequence header OBU syntax | `05-syntax-structures.md` |
| 5.5.1 | General sequence header OBU syntax | `05-syntax-structures.md` |
| 5.5.2 | Color config syntax | `05-syntax-structures.md` |
| 5.5.3 | Timing info syntax | `05-syntax-structures.md` |
| 5.5.4 | Decoder model info syntax | `05-syntax-structures.md` |
| 5.5.5 | Operating parameters info syntax | `05-syntax-structures.md` |
| 5.6 | Temporal delimiter obu syntax | `05-syntax-structures.md` |
| 5.7 | Padding OBU syntax | `05-syntax-structures.md` |
| 5.8 | Metadata OBU syntax | `05-syntax-structures.md` |
| 5.8.1 | General metadata OBU syntax | `05-syntax-structures.md` |
| 5.8.2 | Metadata ITUT T35 syntax | `05-syntax-structures.md` |
| 5.8.3 | Metadata high dynamic range content light level syntax | `05-syntax-structures.md` |
| 5.8.4 | Metadata high dynamic range mastering display color volume syntax | `05-syntax-structures.md` |
| 5.8.5 | Metadata scalability syntax | `05-syntax-structures.md` |
| 5.8.6 | Scalability structure syntax | `05-syntax-structures.md` |
| 5.8.7 | Metadata timecode syntax | `05-syntax-structures.md` |
| 5.9 | Frame header OBU syntax | `05-syntax-structures.md` |
| 5.9.1 | General frame header OBU syntax | `05-syntax-structures.md` |
| 5.9.2 | Uncompressed header syntax | `05-syntax-structures.md` |
| 5.9.3 | Get relative distance function | `05-syntax-structures.md` |
| 5.9.4 | Reference frame marking function | `05-syntax-structures.md` |
| 5.9.5 | Frame size syntax | `05-syntax-structures.md` |
| 5.9.6 | Render size syntax | `05-syntax-structures.md` |
| 5.9.7 | Frame size with refs syntax | `05-syntax-structures.md` |
| 5.9.8 | Superres params syntax | `05-syntax-structures.md` |
| 5.9.9 | Compute image size function | `05-syntax-structures.md` |
| 5.9.10 | Interpolation filter syntax | `05-syntax-structures.md` |
| 5.9.11 | Loop filter params syntax | `05-syntax-structures.md` |
| 5.9.12 | Quantization params syntax | `05-syntax-structures.md` |
| 5.9.13 | Delta quantizer syntax | `05-syntax-structures.md` |
| 5.9.14 | Segmentation params syntax | `05-syntax-structures.md` |
| 5.9.15 | Tile info syntax | `05-syntax-structures.md` |
| 5.9.16 | Tile size calculation function | `05-syntax-structures.md` |
| 5.9.17 | Quantizer index delta parameters syntax | `05-syntax-structures.md` |
| 5.9.18 | Loop filter delta parameters syntax | `05-syntax-structures.md` |
| 5.9.19 | CDEF params syntax | `05-syntax-structures.md` |
| 5.9.20 | Loop restoration params syntax | `05-syntax-structures.md` |
| 5.9.21 | TX mode syntax | `05-syntax-structures.md` |
| 5.9.22 | Skip mode params syntax | `05-syntax-structures.md` |
| 5.9.23 | Frame reference mode syntax | `05-syntax-structures.md` |
| 5.9.24 | Global motion params syntax | `05-syntax-structures.md` |
| 5.9.25 | Global param syntax | `05-syntax-structures.md` |
| 5.9.26 | Decode signed subexp with ref syntax | `05-syntax-structures.md` |
| 5.9.27 | Decode unsigned subexp with ref syntax | `05-syntax-structures.md` |
| 5.9.28 | Decode subexp syntax | `05-syntax-structures.md` |
| 5.9.29 | Inverse recenter function | `05-syntax-structures.md` |
| 5.9.30 | Film grain params syntax | `05-syntax-structures.md` |
| 5.9.31 | Temporal point info syntax | `05-syntax-structures.md` |
| 5.10 | Frame OBU syntax | `05-syntax-structures.md` |
| 5.11 | Tile group OBU syntax | `05-syntax-structures.md` |
| 5.11.1 | General tile group OBU syntax | `05-syntax-structures.md` |
| 5.11.2 | Decode tile syntax | `05-syntax-structures.md` |
| 5.11.3 | Clear block decoded flags function | `05-syntax-structures.md` |
| 5.11.4 | Decode partition syntax | `05-syntax-structures.md` |
| 5.11.5 | Decode block syntax | `05-syntax-structures.md` |
| 5.11.6 | Mode info syntax | `05-syntax-structures.md` |
| 5.11.7 | Intra frame mode info syntax | `05-syntax-structures.md` |
| 5.11.8 | Intra segment ID syntax | `05-syntax-structures.md` |
| 5.11.9 | Read segment ID syntax | `05-syntax-structures.md` |
| 5.11.10 | Skip mode syntax | `05-syntax-structures.md` |
| 5.11.11 | Skip syntax | `05-syntax-structures.md` |
| 5.11.12 | Quantizer index delta syntax | `05-syntax-structures.md` |
| 5.11.13 | Loop filter delta syntax | `05-syntax-structures.md` |
| 5.11.14 | Segmentation feature active function | `05-syntax-structures.md` |
| 5.11.15 | TX size syntax | `05-syntax-structures.md` |
| 5.11.16 | Block TX size syntax | `05-syntax-structures.md` |
| 5.11.17 | Var TX size syntax | `05-syntax-structures.md` |
| 5.11.18 | Inter frame mode info syntax | `05-syntax-structures.md` |
| 5.11.19 | Inter segment ID syntax | `05-syntax-structures.md` |
| 5.11.20 | Is inter syntax | `05-syntax-structures.md` |
| 5.11.21 | Get segment ID function | `05-syntax-structures.md` |
| 5.11.22 | Intra block mode info syntax | `05-syntax-structures.md` |
| 5.11.23 | Inter block mode info syntax | `05-syntax-structures.md` |
| 5.11.24 | Filter intra mode info syntax | `05-syntax-structures.md` |
| 5.11.25 | Ref frames syntax | `05-syntax-structures.md` |
| 5.11.26 | Assign MV syntax | `05-syntax-structures.md` |
| 5.11.27 | Read motion mode syntax | `05-syntax-structures.md` |
| 5.11.28 | Read inter intra syntax | `05-syntax-structures.md` |
| 5.11.29 | Read compound type syntax | `05-syntax-structures.md` |
| 5.11.30 | Get mode function | `05-syntax-structures.md` |
| 5.11.31 | MV syntax | `05-syntax-structures.md` |
| 5.11.32 | MV component syntax | `05-syntax-structures.md` |
| 5.11.33 | Compute prediction syntax | `05-syntax-structures.md` |
| 5.11.34 | Residual syntax | `05-syntax-structures.md` |
| 5.11.35 | Transform block syntax | `05-syntax-structures.md` |
| 5.11.36 | Transform tree syntax | `05-syntax-structures.md` |
| 5.11.37 | Get TX size function | `05-syntax-structures.md` |
| 5.11.38 | Get plane residual size function | `05-syntax-structures.md` |
| 5.11.39 | Coefficients syntax | `05-syntax-structures.md` |
| 5.11.40 | Compute transform type function | `05-syntax-structures.md` |
| 5.11.41 | Get scan function | `05-syntax-structures.md` |
| 5.11.42 | Intra angle info luma syntax | `05-syntax-structures.md` |
| 5.11.43 | Intra angle info chroma syntax | `05-syntax-structures.md` |
| 5.11.44 | Is directional mode function | `05-syntax-structures.md` |
| 5.11.45 | Read CFL alphas syntax | `05-syntax-structures.md` |
| 5.11.46 | Palette mode info syntax | `05-syntax-structures.md` |
| 5.11.47 | Transform type syntax | `05-syntax-structures.md` |
| 5.11.48 | Get transform set function | `05-syntax-structures.md` |
| 5.11.49 | Palette tokens syntax | `05-syntax-structures.md` |
| 5.11.50 | Palette color context function | `05-syntax-structures.md` |
| 5.11.51 | Is inside function | `05-syntax-structures.md` |
| 5.11.52 | Is inside filter region function | `05-syntax-structures.md` |
| 5.11.53 | Clamp MV row function | `05-syntax-structures.md` |
| 5.11.54 | Clamp MV col function | `05-syntax-structures.md` |
| 5.11.55 | Clear CDEF function | `05-syntax-structures.md` |
| 5.11.56 | Read CDEF syntax | `05-syntax-structures.md` |
| 5.11.57 | Read loop restoration syntax | `05-syntax-structures.md` |
| 5.11.58 | Read loop restoration unit syntax | `05-syntax-structures.md` |
| 5.12 | Tile list OBU syntax | `05-syntax-structures.md` |
| 5.12.1 | General tile list OBU syntax | `05-syntax-structures.md` |
| 5.12.2 | Tile list entry syntax | `05-syntax-structures.md` |
| 6 | Syntax structures semantics | `06-semantics.md` |
| 6.1 | General | `06-semantics.md` |
| 6.2 | OBU semantics | `06-semantics.md` |
| 6.2.1 | General OBU semantics | `06-semantics.md` |
| 6.2.2 | OBU header semantics | `06-semantics.md` |
| 6.2.3 | OBU extension header semantics | `06-semantics.md` |
| 6.2.4 | Trailing bits semantics | `06-semantics.md` |
| 6.2.5 | Byte alignment semantics | `06-semantics.md` |
| 6.3 | Reserved OBU semantics | `06-semantics.md` |
| 6.4 | Sequence header OBU semantics | `06-semantics.md` |
| 6.4.1 | General sequence header OBU semantics | `06-semantics.md` |
| 6.4.2 | Color config semantics | `06-semantics.md` |
| 6.4.3 | Timing info semantics | `06-semantics.md` |
| 6.4.4 | Decoder model info semantics | `06-semantics.md` |
| 6.4.5 | Operating parameters info semantics | `06-semantics.md` |
| 6.5 | Temporal delimiter OBU semantics | `06-semantics.md` |
| 6.6 | Padding OBU semantics | `06-semantics.md` |
| 6.7 | Metadata OBU semantics | `06-semantics.md` |
| 6.7.1 | General metadata OBU semantics | `06-semantics.md` |
| 6.7.2 | Metadata ITUT T35 semantics | `06-semantics.md` |
| 6.7.3 | Metadata high dynamic range content light level semantics | `06-semantics.md` |
| 6.7.4 | Metadata high dynamic range mastering display color volume semantics | `06-semantics.md` |
| 6.7.5 | Metadata scalability semantics | `06-semantics.md` |
| 6.7.6 | Scalability structure semantics | `06-semantics.md` |
| 6.7.6.1 | General | `06-semantics.md` |
| 6.7.6.2 | L1T2 (Informative) | `06-semantics.md` |
| 6.7.6.3 | L1T3 (Informative) | `06-semantics.md` |
| 6.7.6.4 | L2T1 / L2T1h (Informative) | `06-semantics.md` |
| 6.7.6.5 | L2T2 / L2T2h (Informative) | `06-semantics.md` |
| 6.7.6.6 | L2T3 / L2T3h (Informative) | `06-semantics.md` |
| 6.7.6.7 | S2T1 / S2T1h (Informative) | `06-semantics.md` |
| 6.7.6.8 | S2T2 / S2T2h (Informative) | `06-semantics.md` |
| 6.7.6.9 | S2T3 / S2T3h (Informative) | `06-semantics.md` |
| 6.7.6.10 | L3T1 (Informative) | `06-semantics.md` |
| 6.7.6.11 | L3T2 (Informative) | `06-semantics.md` |
| 6.7.6.12 | L3T3 (Informative) | `06-semantics.md` |
| 6.7.6.13 | S3T1 (Informative) | `06-semantics.md` |
| 6.7.6.14 | S3T2 (Informative) | `06-semantics.md` |
| 6.7.6.15 | S3T3 (Informative) | `06-semantics.md` |
| 6.7.7 | Metadata timecode semantics | `06-semantics.md` |
| 6.8 | Frame header OBU semantics | `06-semantics.md` |
| 6.8.1 | General frame header OBU semantics | `06-semantics.md` |
| 6.8.2 | Uncompressed header semantics | `06-semantics.md` |
| 6.8.3 | Reference frame marking semantics | `06-semantics.md` |
| 6.8.4 | Frame size semantics | `06-semantics.md` |
| 6.8.5 | Render size semantics | `06-semantics.md` |
| 6.8.6 | Frame size with refs semantics | `06-semantics.md` |
| 6.8.7 | Superres params semantics | `06-semantics.md` |
| 6.8.8 | Compute image size semantics | `06-semantics.md` |
| 6.8.9 | Interpolation filter semantics | `06-semantics.md` |
| 6.8.10 | Loop filter semantics | `06-semantics.md` |
| 6.8.11 | Quantization params semantics | `06-semantics.md` |
| 6.8.12 | Delta quantizer semantics | `06-semantics.md` |
| 6.8.13 | Segmentation params semantics | `06-semantics.md` |
| 6.8.14 | Tile info semantics | `06-semantics.md` |
| 6.8.15 | Quantizer index delta parameters semantics | `06-semantics.md` |
| 6.8.16 | Loop filter delta parameters semantics | `06-semantics.md` |
| 6.8.17 | Global motion params semantics | `06-semantics.md` |
| 6.8.18 | Global param semantics | `06-semantics.md` |
| 6.8.19 | Decode subexp semantics | `06-semantics.md` |
| 6.8.20 | Film grain params semantics | `06-semantics.md` |
| 6.8.21 | TX mode semantics | `06-semantics.md` |
| 6.8.22 | Skip mode params semantics | `06-semantics.md` |
| 6.8.23 | Frame reference mode semantics | `06-semantics.md` |
| 6.8.24 | Temporal point info semantics | `06-semantics.md` |
| 6.9 | Frame OBU semantics | `06-semantics.md` |
| 6.10 | Tile group OBU semantics | `06-semantics.md` |
| 6.10.1 | General tile group OBU semantics | `06-semantics.md` |
| 6.10.2 | Decode tile semantics | `06-semantics.md` |
| 6.10.3 | Clear block decoded flags semantics | `06-semantics.md` |
| 6.10.4 | Decode partition semantics | `06-semantics.md` |
| 6.10.5 | Decode block semantics | `06-semantics.md` |
| 6.10.6 | Intra frame mode info semantics | `06-semantics.md` |
| 6.10.7 | Intra segment ID semantics | `06-semantics.md` |
| 6.10.8 | Read segment ID semantics | `06-semantics.md` |
| 6.10.9 | Inter segment ID semantics | `06-semantics.md` |
| 6.10.10 | Skip mode semantics | `06-semantics.md` |
| 6.10.11 | Skip semantics | `06-semantics.md` |
| 6.10.12 | Quantizer index delta semantics | `06-semantics.md` |
| 6.10.13 | Loop filter delta semantics | `06-semantics.md` |
| 6.10.14 | CDEF params semantics | `06-semantics.md` |
| 6.10.15 | Loop restoration params semantics | `06-semantics.md` |
| 6.10.16 | TX size semantics | `06-semantics.md` |
| 6.10.17 | Block TX size semantics | `06-semantics.md` |
| 6.10.18 | Var TX size semantics | `06-semantics.md` |
| 6.10.19 | Transform type semantics | `06-semantics.md` |
| 6.10.20 | Is inter semantics | `06-semantics.md` |
| 6.10.21 | Intra block mode info semantics | `06-semantics.md` |
| 6.10.22 | Inter block mode info semantics | `06-semantics.md` |
| 6.10.23 | Filter intra mode info semantics | `06-semantics.md` |
| 6.10.24 | Ref frames semantics | `06-semantics.md` |
| 6.10.25 | Assign mv semantics | `06-semantics.md` |
| 6.10.26 | Read motion mode semantics | `06-semantics.md` |
| 6.10.27 | Read inter intra semantics | `06-semantics.md` |
| 6.10.28 | Read compound type semantics | `06-semantics.md` |
| 6.10.29 | MV semantics | `06-semantics.md` |
| 6.10.30 | MV component semantics | `06-semantics.md` |
| 6.10.31 | Compute prediction semantics | `06-semantics.md` |
| 6.10.32 | Residual semantics | `06-semantics.md` |
| 6.10.33 | Transform block semantics | `06-semantics.md` |
| 6.10.34 | Coefficients semantics | `06-semantics.md` |
| 6.10.35 | Intra angle info semantics | `06-semantics.md` |
| 6.10.36 | Read CFL alphas semantics | `06-semantics.md` |
| 6.10.37 | Palette mode info semantics | `06-semantics.md` |
| 6.10.38 | Palette tokens semantics | `06-semantics.md` |
| 6.10.39 | Palette color context semantics | `06-semantics.md` |
| 6.10.40 | Read CDEF semantics | `06-semantics.md` |
| 6.10.41 | Read loop restoration unit semantics | `06-semantics.md` |
| 6.11 | Tile list OBU semantics | `06-semantics.md` |
| 6.11.1 | General tile list OBU semantics | `06-semantics.md` |
| 6.11.2 | Tile list entry semantics | `06-semantics.md` |
| 7 | Decoding process | `07-decoding-process.md` |
| 7.1 | Overview | `07-decoding-process.md` |
| 7.2 | General decoding process | `07-decoding-process.md` |
| 7.3 | Large scale tile decoding process | `07-decoding-process.md` |
| 7.3.1 | General | `07-decoding-process.md` |
| 7.3.2 | Decode camera tile process | `07-decoding-process.md` |
| 7.4 | Decode frame wrapup process | `07-decoding-process.md` |
| 7.5 | Ordering of OBUs | `07-decoding-process.md` |
| 7.6 | Random access decoding | `07-decoding-process.md` |
| 7.6.1 | General | `07-decoding-process.md` |
| 7.6.2 | Definitions | `07-decoding-process.md` |
| 7.6.3 | Conformance requirements | `07-decoding-process.md` |
| 7.6.4 | Encoder consequences | `07-decoding-process.md` |
| 7.6.5 | Decoder consequences | `07-decoding-process.md` |
| 7.7 | Frame end update CDF process | `07-decoding-process.md` |
| 7.8 | Set frame refs process | `07-decoding-process.md` |
| 7.9 | Motion field estimation process | `07-decoding-process.md` |
| 7.9.1 | General | `07-decoding-process.md` |
| 7.9.2 | Projection process | `07-decoding-process.md` |
| 7.9.3 | Get MV projection process | `07-decoding-process.md` |
| 7.9.4 | Get block position process | `07-decoding-process.md` |
| 7.10 | Motion vector prediction processes | `07-decoding-process.md` |
| 7.10.1 | General | `07-decoding-process.md` |
| 7.10.2 | Find MV stack process | `07-decoding-process.md` |
| 7.10.2.1 | Setup global MV process | `07-decoding-process.md` |
| 7.10.2.2 | Scan row process | `07-decoding-process.md` |
| 7.10.2.3 | Scan col process | `07-decoding-process.md` |
| 7.10.2.4 | Scan point process | `07-decoding-process.md` |
| 7.10.2.5 | Temporal scan process | `07-decoding-process.md` |
| 7.10.2.6 | Temporal sample process | `07-decoding-process.md` |
| 7.10.2.7 | Add reference motion vector process | `07-decoding-process.md` |
| 7.10.2.8 | Search stack process | `07-decoding-process.md` |
| 7.10.2.9 | Compound search stack process | `07-decoding-process.md` |
| 7.10.2.10 | Lower precision process | `07-decoding-process.md` |
| 7.10.2.11 | Sorting process | `07-decoding-process.md` |
| 7.10.2.12 | Extra search process | `07-decoding-process.md` |
| 7.10.2.13 | Add extra MV candidate process | `07-decoding-process.md` |
| 7.10.2.14 | Context and clamping process | `07-decoding-process.md` |
| 7.10.3 | Has overlappable candidates process | `07-decoding-process.md` |
| 7.10.4 | Find warp samples process | `07-decoding-process.md` |
| 7.10.4.1 | General | `07-decoding-process.md` |
| 7.10.4.2 | Add sample process | `07-decoding-process.md` |
| 7.11 | Prediction processes | `07-decoding-process.md` |
| 7.11.1 | General | `07-decoding-process.md` |
| 7.11.2 | Intra prediction process | `07-decoding-process.md` |
| 7.11.2.1 | General | `07-decoding-process.md` |
| 7.11.2.2 | Basic intra prediction process | `07-decoding-process.md` |
| 7.11.2.3 | Recursive intra prediction process | `07-decoding-process.md` |
| 7.11.2.4 | Directional intra prediction process | `07-decoding-process.md` |
| 7.11.2.5 | DC intra prediction process | `07-decoding-process.md` |
| 7.11.2.6 | Smooth intra prediction process | `07-decoding-process.md` |
| 7.11.2.7 | Filter corner process | `07-decoding-process.md` |
| 7.11.2.8 | Intra filter type process | `07-decoding-process.md` |
| 7.11.2.9 | Intra edge filter strength selection process | `07-decoding-process.md` |
| 7.11.2.10 | Intra edge upsample selection process | `07-decoding-process.md` |
| 7.11.2.11 | Intra edge upsample process | `07-decoding-process.md` |
| 7.11.2.12 | Intra edge filter process | `07-decoding-process.md` |
| 7.11.3 | Inter prediction process | `07-decoding-process.md` |
| 7.11.3.1 | General | `07-decoding-process.md` |
| 7.11.3.2 | Rounding variables derivation process | `07-decoding-process.md` |
| 7.11.3.3 | Motion vector scaling process | `07-decoding-process.md` |
| 7.11.3.4 | Block inter prediction process | `07-decoding-process.md` |
| 7.11.3.5 | Block warp process | `07-decoding-process.md` |
| 7.11.3.6 | Setup shear process | `07-decoding-process.md` |
| 7.11.3.7 | Resolve divisor process | `07-decoding-process.md` |
| 7.11.3.8 | Warp estimation process | `07-decoding-process.md` |
| 7.11.3.9 | Overlapped motion compensation process | `07-decoding-process.md` |
| 7.11.3.10 | Overlap blending process | `07-decoding-process.md` |
| 7.11.3.11 | Wedge mask process | `07-decoding-process.md` |
| 7.11.3.12 | Difference weight mask process | `07-decoding-process.md` |
| 7.11.3.13 | Intra mode variant mask process | `07-decoding-process.md` |
| 7.11.3.14 | Mask blend process | `07-decoding-process.md` |
| 7.11.3.15 | Distance weights process | `07-decoding-process.md` |
| 7.11.4 | Palette prediction process | `07-decoding-process.md` |
| 7.11.5 | Predict chroma from luma process | `07-decoding-process.md` |
| 7.12 | Reconstruction and dequantization | `07-decoding-process.md` |
| 7.12.1 | General | `07-decoding-process.md` |
| 7.12.2 | Dequantization functions | `07-decoding-process.md` |
| 7.12.3 | Reconstruct process | `07-decoding-process.md` |
| 7.13 | Inverse transform process | `07-decoding-process.md` |
| 7.13.1 | General | `07-decoding-process.md` |
| 7.13.2 | 1D transforms | `07-decoding-process.md` |
| 7.13.2.1 | Butterfly functions | `07-decoding-process.md` |
| 7.13.2.2 | Inverse DCT array permutation process | `07-decoding-process.md` |
| 7.13.2.3 | Inverse DCT process | `07-decoding-process.md` |
| 7.13.2.4 | Inverse ADST input array permutation process | `07-decoding-process.md` |
| 7.13.2.5 | Inverse ADST output array permutation process | `07-decoding-process.md` |
| 7.13.2.6 | Inverse ADST4 process | `07-decoding-process.md` |
| 7.13.2.7 | Inverse ADST8 process | `07-decoding-process.md` |
| 7.13.2.8 | Inverse ADST16 process | `07-decoding-process.md` |
| 7.13.2.9 | Inverse ADST process | `07-decoding-process.md` |
| 7.13.2.10 | Inverse Walsh-Hadamard transform process | `07-decoding-process.md` |
| 7.13.2.11 | Inverse identity transform 4 process | `07-decoding-process.md` |
| 7.13.2.12 | Inverse identity transform 8 process | `07-decoding-process.md` |
| 7.13.2.13 | Inverse identity transform 16 process | `07-decoding-process.md` |
| 7.13.2.14 | Inverse identity transform 32 process | `07-decoding-process.md` |
| 7.13.2.15 | Inverse identity transform process | `07-decoding-process.md` |
| 7.13.3 | 2D inverse transform process | `07-decoding-process.md` |
| 7.14 | Loop filter process | `07-decoding-process.md` |
| 7.14.1 | General | `07-decoding-process.md` |
| 7.14.2 | Edge loop filter process | `07-decoding-process.md` |
| 7.14.3 | Filter size process | `07-decoding-process.md` |
| 7.14.4 | Adaptive filter strength process | `07-decoding-process.md` |
| 7.14.5 | Adaptive filter strength selection process | `07-decoding-process.md` |
| 7.14.6 | Sample filtering process | `07-decoding-process.md` |
| 7.14.6.1 | General | `07-decoding-process.md` |
| 7.14.6.2 | Filter mask process | `07-decoding-process.md` |
| 7.14.6.3 | Narrow filter process | `07-decoding-process.md` |
| 7.14.6.4 | Wide filter process | `07-decoding-process.md` |
| 7.15 | CDEF process | `07-decoding-process.md` |
| 7.15.1 | CDEF block process | `07-decoding-process.md` |
| 7.15.2 | CDEF direction process | `07-decoding-process.md` |
| 7.15.3 | CDEF filter process | `07-decoding-process.md` |
| 7.16 | Upscaling process | `07-decoding-process.md` |
| 7.17 | Loop restoration process | `07-decoding-process.md` |
| 7.17.1 | Loop restore block process | `07-decoding-process.md` |
| 7.17.2 | Self guided filter process | `07-decoding-process.md` |
| 7.17.3 | Box filter process | `07-decoding-process.md` |
| 7.17.4 | Wiener filter process | `07-decoding-process.md` |
| 7.17.5 | Wiener coefficient process | `07-decoding-process.md` |
| 7.17.6 | Get source sample process | `07-decoding-process.md` |
| 7.18 | Output process | `07-decoding-process.md` |
| 7.18.1 | General | `07-decoding-process.md` |
| 7.18.2 | Intermediate output preparation process | `07-decoding-process.md` |
| 7.18.3 | Film grain synthesis process | `07-decoding-process.md` |
| 7.18.3.1 | General | `07-decoding-process.md` |
| 7.18.3.2 | Random number process | `07-decoding-process.md` |
| 7.18.3.3 | Generate grain process | `07-decoding-process.md` |
| 7.18.3.4 | Scaling lookup initialization process | `07-decoding-process.md` |
| 7.18.3.5 | Add noise synthesis process | `07-decoding-process.md` |
| 7.19 | Motion field motion vector storage process | `07-decoding-process.md` |
| 7.20 | Reference frame update process | `07-decoding-process.md` |
| 7.21 | Reference frame loading process | `07-decoding-process.md` |
| 8 | Parsing process | `08-parsing-process.md` |
| 8.1 | Parsing process for f(n) | `08-parsing-process.md` |
| 8.2 | Parsing process for symbol decoder | `08-parsing-process.md` |
| 8.2.1 | General | `08-parsing-process.md` |
| 8.2.2 | Initialization process for symbol decoder | `08-parsing-process.md` |
| 8.2.3 | Boolean decoding process | `08-parsing-process.md` |
| 8.2.4 | Exit process for symbol decoder | `08-parsing-process.md` |
| 8.2.5 | Parsing process for read_literal | `08-parsing-process.md` |
| 8.2.6 | Symbol decoding process | `08-parsing-process.md` |
| 8.3 | Parsing process for CDF encoded syntax elements | `08-parsing-process.md` |
| 8.3.1 | General | `08-parsing-process.md` |
| 8.3.2 | Cdf selection process | `08-parsing-process.md` |
| 9 | Additional tables | `08-parsing-process.md` |
| 9.1 | General | `09-1-scan-and-conversion-tables.md` |
| 9.2 | Scan tables | `09-1-scan-and-conversion-tables.md` |
| 9.3 | Conversion tables | `09-1-scan-and-conversion-tables.md` |
| 9.4 | Default CDF tables | `09-4-default-cdf-tables.md` |
| 9.5 | Quantizer matrix tables | `09-5-quantizer-matrix-tables-part1.md` |
| 9.5.1 | General | `09-5-quantizer-matrix-tables-part1.md` |
| 9.5.2 | Derivation process (Informative) | `09-5-quantizer-matrix-tables-part1.md` |
| 9.5.3 | Tables | `09-5-quantizer-matrix-tables-part1.md` |
| A | Annex A: Profiles and levels | `annex-a-profiles-and-levels.md` |
| A.1 | General | `annex-a-profiles-and-levels.md` |
| A.2 | Profiles | `annex-a-profiles-and-levels.md` |
| A.3 | Levels | `annex-a-profiles-and-levels.md` |
| A.4 | Decoder Conformance | `annex-a-profiles-and-levels.md` |
| B | Annex B: Length delimited bitstream format | `annex-b-length-delimited-bitstream.md` |
| C | Annex C: Error resilience behavior (informative) | `annex-c-error-resilience.md` |
| C.1 | General | `annex-c-error-resilience.md` |
| C.2 | Definition of processable frames | `annex-c-error-resilience.md` |
| C.3 | Recommendation for processable frames | `annex-c-error-resilience.md` |
| C.4 | Encoder consequences of processable frames | `annex-c-error-resilience.md` |
| C.5 | Decoder consequences of processable frames | `annex-c-error-resilience.md` |
| D | Annex D: Large scale tile use case (informative) | `annex-d-large-scale-tile.md` |
| E | Annex E: Decoder model | `annex-e-decoder-model.md` |
