"""Regenerate the Go tables in this package from the AV1 specification text.

Run from anywhere:  python3 internal/av1/tables/gen/gen.py && gofmt -w internal/av1/tables

The specification prints these arrays as C literals inside ```c fences in
docs/spec/av1. Transcribing them by hand is not viable, so this script parses
the literals, checks that each one is rectangular, and emits Go array values.
The package tests re-parse the same literals and diff them element by element.
"""

import io
import os
import re


HERE = os.path.dirname(os.path.abspath(__file__))
SPEC = os.path.normpath(os.path.join(HERE, "../../../../docs/spec/av1"))
OUT = os.path.normpath(os.path.join(HERE, ".."))

FENCE = re.compile(r"^```c\s*$")


def code_blocks(path):
    out = []
    cur = None
    for line in open(path, encoding="utf-8"):
        s = line.rstrip("\n")
        if cur is None:
            if s.strip() == "```c":
                cur = []
        else:
            if s.strip() == "```":
                out.append("\n".join(cur))
                cur = None
            else:
                cur.append(s)
    if cur is not None:
        out.append("\n".join(cur))
    return out


def spec_text(name):
    return "\n".join(code_blocks(os.path.join(SPEC, name)))


def qm_text():
    a = code_blocks(os.path.join(SPEC, "09-5-quantizer-matrix-tables-part1.md"))
    b = code_blocks(os.path.join(SPEC, "09-5-quantizer-matrix-tables-part2.md"))
    return "\n".join(a[:-1]) + "\n" + a[-1] + b[0] + "\n" + "\n".join(b[1:])


def strip_comments(t):
    t = re.sub(r"/\*.*?\*/", " ", t, flags=re.S)
    t = re.sub(r"//[^\n]*", "", t)
    return t


def const_map():
    """Identifier -> integer, from the symbols table and the semantics enums."""
    m = {}

    def put(k, v):
        if k in m and m[k] != v:
            raise SystemExit("conflicting constant %s: %d vs %d" % (k, m[k], v))
        m[k] = v

    for line in open(os.path.join(SPEC, "01-scope-terms-symbols.md"), encoding="utf-8"):
        g = re.match(r"^\| `([A-Z][A-Z0-9_]*)` \| (-?\d+) \|", line)
        if g:
            put(g.group(1), int(g.group(2)))
    for f in ("06-semantics.md", "09-1-scan-and-conversion-tables.md"):
        for line in open(os.path.join(SPEC, f), encoding="utf-8"):
            g = re.match(r"^\| (\d+) \| ([A-Z][A-Z0-9_]*) \|\s*$", line)
            if g:
                put(g.group(2), int(g.group(1)))
    return m


DECL = re.compile(r"(?m)^([A-Za-z_]\w*)\s*((?:\[[^\]\n]*\]\s*)+)=")


def parse_named(text, name, consts):
    text = strip_comments(text)
    pat = re.compile(r"(?m)^" + re.escape(name) + r"\s*((?:\[[^\]\n]*\]\s*)+)=")
    hits = list(pat.finditer(text))
    if len(hits) != 1:
        raise SystemExit("%s: found %d declarations" % (name, len(hits)))
    i = hits[0].end()
    while text[i] in " \t\n":
        i += 1
    if text[i] != "{":
        raise SystemExit("%s: no literal" % name)
    v, _ = parse_braced(text, i, consts, name)
    return v


def parse_all(text, consts):
    """Yield (name, nested-list) for every top-level array literal in text."""
    text = strip_comments(text)
    out = []
    pos = 0
    while True:
        g = DECL.search(text, pos)
        if g is None:
            break
        # Full declarator: consume any further [..] groups.
        i = g.end()
        while i < len(text) and text[i] in " \t\n":
            i += 1
        if i >= len(text) or text[i] != "{":
            pos = g.end()
            continue
        val, j = parse_braced(text, i, consts, g.group(1))
        out.append((g.group(1), val))
        pos = j
    return out


IDENT = re.compile(r"[A-Za-z_]\w*")


def evaluate(expr, consts, name):
    e = expr.strip()
    if not e:
        raise SystemExit("%s: empty element" % name)

    def sub(g):
        k = g.group(0)
        if k not in consts:
            raise SystemExit("%s: unknown constant %s" % (name, k))
        return str(consts[k])

    e = IDENT.sub(sub, e)
    if not re.fullmatch(r"[-+*/<>() \t\n0-9]+", e):
        raise SystemExit("%s: bad expression %r" % (name, expr))
    try:
        return [int(eval(e, {"__builtins__": {}}, {}))]
    except SyntaxError:
        pass
    # The spec text omits a comma in Split_Tx_Size; recover by splitting on
    # whitespace when the run of tokens is not a single expression.
    parts = [int(eval(p, {"__builtins__": {}}, {})) for p in e.split()]
    MISSING_COMMAS.append((name, expr.strip(), parts))
    return parts


MISSING_COMMAS = []


def parse_braced(text, i, consts, name):
    assert text[i] == "{"
    i += 1
    items = []
    buf = ""
    while True:
        if i >= len(text):
            raise SystemExit("%s: unterminated literal" % name)
        c = text[i]
        if c == "{":
            if buf.strip():
                raise SystemExit("%s: stray text %r before {" % (name, buf))
            buf = ""
            v, i = parse_braced(text, i, consts, name)
            items.append(v)
            continue
        if c in ",}":
            if buf.strip():
                items.extend(evaluate(buf, consts, name))
            buf = ""
            i += 1
            if c == "}":
                return items, i
            continue
        buf += c
        i += 1


def shape(v, name):
    if not isinstance(v, list):
        return ()
    subs = [shape(x, name) for x in v]
    if len(set(subs)) != 1:
        raise SystemExit("%s: ragged array, sub-shapes %s" % (name, sorted(set(subs))))
    return (len(v),) + subs[0]


def flatten(v):
    if isinstance(v, list):
        for x in v:
            yield from flatten(x)
    else:
        yield v


SCAN = [
    "Default_Scan_4x4", "Mcol_Scan_4x4", "Mrow_Scan_4x4",
    "Default_Scan_4x8", "Mcol_Scan_4x8", "Mrow_Scan_4x8",
    "Default_Scan_8x4", "Mcol_Scan_8x4", "Mrow_Scan_8x4",
    "Default_Scan_8x8", "Mcol_Scan_8x8", "Mrow_Scan_8x8",
    "Default_Scan_8x16", "Mcol_Scan_8x16", "Mrow_Scan_8x16",
    "Default_Scan_16x8", "Mcol_Scan_16x8", "Mrow_Scan_16x8",
    "Default_Scan_16x16", "Mcol_Scan_16x16", "Mrow_Scan_16x16",
    "Default_Scan_16x32", "Default_Scan_32x16", "Default_Scan_32x32",
    "Default_Scan_4x16", "Mcol_Scan_4x16", "Mrow_Scan_4x16",
    "Default_Scan_16x4", "Mcol_Scan_16x4", "Mrow_Scan_16x4",
    "Default_Scan_8x32", "Default_Scan_32x8",
]

CONV_91 = [
    "Mi_Width_Log2", "Mi_Height_Log2", "Num_4x4_Blocks_Wide",
    "Num_4x4_Blocks_High", "Size_Group", "Max_Tx_Size_Rect",
    "Partition_Subsize", "Split_Tx_Size", "Mode_To_Txfm",
    "Palette_Color_Context", "Palette_Color_Hash_Multipliers",
    "Sm_Weights_Tx_4x4", "Sm_Weights_Tx_8x8", "Sm_Weights_Tx_16x16",
    "Sm_Weights_Tx_32x32", "Sm_Weights_Tx_64x64",
    "Mode_To_Angle", "Dr_Intra_Derivative", "Intra_Filter_Taps",
    "Tx_Size_Sqr", "Tx_Size_Sqr_Up", "Tx_Width", "Tx_Height",
    "Tx_Width_Log2", "Tx_Height_Log2", "Adjusted_Tx_Size",
    "Gaussian_Sequence",
]

CONV_05 = [
    "Tx_Type_In_Set_Intra", "Tx_Type_In_Set_Inter",
    "Tx_Type_Intra_Inv_Set1", "Tx_Type_Intra_Inv_Set2",
    "Wiener_Taps_Mid", "Wiener_Taps_Min", "Wiener_Taps_Max", "Wiener_Taps_K",
    "Sgrproj_Xqd_Mid", "Sgrproj_Xqd_Min", "Sgrproj_Xqd_Max",
]

CONV_07 = ["Intra_Edge_Kernel", "Sgr_Params", "Cos128_Lookup"]

CONV_08 = ["Filter_Intra_Mode_To_Intra_Dir"]

QUANT_07 = ["Dc_Qlookup", "Ac_Qlookup"]

QM = ["Qm_Offset", "Quantizer_Matrix"]

SOURCES = {
    "09-1-scan-and-conversion-tables.md": SCAN + CONV_91,
    "05-syntax-structures.md": CONV_05,
    "07-decoding-process.md": CONV_07 + QUANT_07,
    "08-parsing-process.md": CONV_08,
    "@qm": QM,
}

# Element type per generated array. Everything not listed is int32.
ELEM = dict(
    [(n, "uint16") for n in SCAN]
    + [("Gaussian_Sequence", "int16"), ("Quantizer_Matrix", "uint8")]
)

# Which generated file each array lands in.
FILES = {
    "scan.go": SCAN,
    "conversion.go": CONV_91 + CONV_05 + CONV_07 + CONV_08,
    "quant.go": QUANT_07 + ["Qm_Offset"],
    "qm.go": ["Quantizer_Matrix"],
}



SRC_OF = {}
for f, names in SOURCES.items():
    for n in names:
        SRC_OF[n] = f

consts = const_map()
texts = {f: (qm_text() if f == "@qm" else spec_text(f)) for f in SOURCES}

data = {}
shapes = {}
for n, f in SRC_OF.items():
    v = parse_named(texts[f], n, consts)
    data[n] = v
    shapes[n] = shape(v, n)


def elem(n):
    return ELEM.get(n, "int32")


def go_type(n):
    return "".join("[%d]" % d for d in shapes[n]) + elem(n)


def emit(buf, v, depth, width):
    pad = "\t" * depth
    if isinstance(v[0], list):
        for x in v:
            buf.write(pad + "{\n")
            emit(buf, x, depth + 1, width)
            buf.write(pad + "},\n")
        return
    line = pad
    first = True
    for x in v:
        s = "%d," % x
        if not first and len(line) + 1 + len(s) > width:
            buf.write(line + "\n")
            line = pad
            first = True
        line += (" " if not first else "") + s
        first = False
    if line.strip():
        buf.write(line + "\n")


HEADER = """// Code generated from the AV1 specification text in docs/spec/av1. DO NOT EDIT.

package tables

"""


def write_file(fname, names, note=""):
    buf = io.StringIO()
    buf.write(HEADER)
    if note:
        buf.write(note + "\n")
    for n in names:
        buf.write("var %s = %s{\n" % (n, go_type(n)))
        emit(buf, data[n], 1, 100)
        buf.write("}\n\n")
    path = os.path.join(OUT, fname)
    open(path, "w").write(buf.getvalue())
    return path


os.makedirs(OUT, exist_ok=True)

CDF_NAMES = [n for n, _ in parse_all(texts.setdefault("09-4-default-cdf-tables.md", spec_text("09-4-default-cdf-tables.md")), consts)]
for n in CDF_NAMES:
    v = parse_named(texts["09-4-default-cdf-tables.md"], n, consts)
    data[n] = v
    shapes[n] = shape(v, n)
    ELEM[n] = "uint16"
    SRC_OF[n] = "09-4-default-cdf-tables.md"

paths = []
paths.append(write_file("cdf.go", CDF_NAMES))
for fname, names in FILES.items():
    paths.append(write_file(fname, names))

# Test registry.
allnames = CDF_NAMES + FILES["scan.go"] + FILES["conversion.go"] + FILES["quant.go"] + FILES["qm.go"]
reg = io.StringIO()
reg.write("// Code generated from the AV1 specification text in docs/spec/av1. DO NOT EDIT.\n\npackage tables\n\n")
reg.write("// specTables lists every table together with the spec markdown file its\n")
reg.write("// literal was transcribed from, so the tests can re-parse and diff it.\n")
reg.write("var specTables = []struct {\n\tname string\n\tsrc  []string\n\tval  any\n}{\n")
QMFILES = ["09-5-quantizer-matrix-tables-part1.md", "09-5-quantizer-matrix-tables-part2.md"]
for n in allnames:
    f = SRC_OF[n]
    src = QMFILES if f == "@qm" else [f]
    reg.write("\t{\"%s\", []string{%s}, &%s},\n" % (n, ", ".join('"%s"' % x for x in src), n))
reg.write("}\n")
open(os.path.join(OUT, "registry_test.go"), "w").write(reg.getvalue())

print("wrote", len(allnames), "arrays")
for n in allnames:
    print("  %-42s %s" % (n, go_type(n)))
