package tables

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// specDir is where the extracted specification text lives relative to this
// package. The spec-diff tests skip if it has been removed.
const specDir = "../../../docs/spec/av1"

func TestAgainstSpec(t *testing.T) {
	if _, err := os.Stat(specDir); err != nil {
		t.Skip("specification text not available:", err)
	}
	consts := specConstants(t)
	texts := map[string]string{}
	for _, tab := range specTables {
		key := strings.Join(tab.src, "+")
		if _, ok := texts[key]; !ok {
			texts[key] = specText(t, tab.src)
		}
		want := parseNamed(t, texts[key], tab.name, consts)
		got := flatten(reflect.ValueOf(tab.val).Elem())
		if len(got) != len(want) {
			t.Errorf("%s: have %d elements, spec has %d", tab.name, len(got), len(want))
			continue
		}
		for i := range got {
			if got[i] != want[i] {
				t.Errorf("%s: element %d is %d, spec has %d", tab.name, i, got[i], want[i])
				break
			}
		}
	}
	t.Logf("compared %d arrays against the specification text", len(specTables))
}

func TestCdfInvariants(t *testing.T) {
	n := 0
	for _, tab := range specTables {
		if !strings.HasSuffix(tab.name, "_Cdf") {
			continue
		}
		n++
		forEachRow(reflect.ValueOf(tab.val).Elem(), func(idx string, row []int64) {
			if len(row) < 3 {
				t.Errorf("%s%s: row of length %d cannot hold a 2-symbol cdf", tab.name, idx, len(row))
				return
			}
			if row[len(row)-1] != 0 {
				t.Errorf("%s%s: adaptation counter is %d, want 0", tab.name, idx, row[len(row)-1])
			}
			if row[len(row)-2] != 32768 {
				t.Errorf("%s%s: cdf terminator is %d, want 32768", tab.name, idx, row[len(row)-2])
			}
			if row[0] <= 0 {
				t.Errorf("%s%s: first symbol has zero probability (cdf[0] = %d)", tab.name, idx, row[0])
			}
			for i := 0; i+1 < len(row)-1; i++ {
				if row[i] >= row[i+1] {
					t.Errorf("%s%s: cdf is not strictly increasing at %d (%d >= %d)", tab.name, idx, i, row[i], row[i+1])
					return
				}
			}
		})
	}
	if n == 0 {
		t.Fatal("no cdf tables found")
	}
	t.Logf("checked %d cdf tables", n)
}

// cdfArity pins the innermost length of a sample of CDFs against the symbol
// count the specification gives them, so a systematic off-by-one in the
// transcription cannot pass unnoticed.
var cdfArity = map[string]int{
	"Default_Intra_Frame_Y_Mode_Cdf":      13 + 1, // INTRA_MODES
	"Default_Y_Mode_Cdf":                  13 + 1, // INTRA_MODES
	"Default_Uv_Mode_Cfl_Not_Allowed_Cdf": 13 + 1, // UV_INTRA_MODES_CFL_NOT_ALLOWED
	"Default_Uv_Mode_Cfl_Allowed_Cdf":     14 + 1, // UV_INTRA_MODES_CFL_ALLOWED
	"Default_Angle_Delta_Cdf":             7 + 1,  // 2 * MAX_ANGLE_DELTA + 1
	"Default_Partition_W8_Cdf":            4 + 1,  // no PARTITION_*_4 at 8x8
	"Default_Partition_W16_Cdf":           10 + 1, // PARTITION_TYPES with extensions
	"Default_Partition_W128_Cdf":          8 + 1,  // no PARTITION_VERT_4 at 128x128
	"Default_Filter_Intra_Mode_Cdf":       5 + 1,  // INTRA_FILTER_MODES
	"Default_Mv_Joint_Cdf":                4 + 1,  // MV_JOINTS
	"Default_Mv_Class_Cdf":                11 + 1, // MV_CLASSES
	"Default_Cfl_Alpha_Cdf":               16 + 1, // CFL_ALPHABET_SIZE
	"Default_Coeff_Base_Cdf":              4 + 1,  // levels 0..3
	"Default_Coeff_Base_Eob_Cdf":          3 + 1,  // levels 1..3
	"Default_Coeff_Br_Cdf":                4 + 1,  // BR_CDF_SIZE
	"Default_Dc_Sign_Cdf":                 2 + 1,
	"Default_Txb_Skip_Cdf":                2 + 1,
	"Default_Delta_Q_Cdf":                 4 + 1, // DELTA_Q_SMALL + 1
	"Default_Restoration_Type_Cdf":        3 + 1, // RESTORE_SWITCHABLE alternatives
}

func TestCdfArity(t *testing.T) {
	byName := map[string]any{}
	for _, tab := range specTables {
		byName[tab.name] = tab.val
	}
	for name, want := range cdfArity {
		v, ok := byName[name]
		if !ok {
			t.Errorf("%s: not present", name)
			continue
		}
		typ := reflect.TypeOf(v).Elem()
		for typ.Elem().Kind() == reflect.Array {
			typ = typ.Elem()
		}
		if typ.Len() != want {
			t.Errorf("%s: innermost length %d, want %d", name, typ.Len(), want)
		}
	}
}

func TestScanPermutations(t *testing.T) {
	n := 0
	for _, tab := range specTables {
		if !strings.Contains(tab.name, "_Scan_") {
			continue
		}
		n++
		v := flatten(reflect.ValueOf(tab.val).Elem())
		seen := make([]bool, len(v))
		for i, x := range v {
			if x < 0 || int(x) >= len(v) {
				t.Errorf("%s: position %d holds %d, outside 0..%d", tab.name, i, x, len(v)-1)
				break
			}
			if seen[x] {
				t.Errorf("%s: position %d repeats coefficient %d", tab.name, i, x)
				break
			}
			seen[x] = true
		}
	}
	if n != 32 {
		t.Errorf("found %d scan tables, want 32", n)
	}
}

func flatten(v reflect.Value) []int64 {
	var out []int64
	var walk func(reflect.Value)
	walk = func(v reflect.Value) {
		if v.Kind() == reflect.Array {
			for i := 0; i < v.Len(); i++ {
				walk(v.Index(i))
			}
			return
		}
		switch v.Kind() {
		case reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			out = append(out, int64(v.Uint()))
		default:
			out = append(out, v.Int())
		}
	}
	walk(v)
	return out
}

// forEachRow calls fn for every innermost array of v, passing the index path as
// a bracketed string for error messages.
func forEachRow(v reflect.Value, fn func(idx string, row []int64)) {
	if v.Type().Elem().Kind() == reflect.Array {
		for i := 0; i < v.Len(); i++ {
			forEachRow(v.Index(i), func(idx string, row []int64) {
				fn("["+strconv.Itoa(i)+"]"+idx, row)
			})
		}
		return
	}
	fn("", flatten(v))
}

// --- specification text parsing ---

func specText(t *testing.T, files []string) string {
	blocks := make([][]string, len(files))
	for i, f := range files {
		blocks[i] = codeBlocks(t, filepath.Join(specDir, f))
	}
	if len(blocks) == 1 {
		return strings.Join(blocks[0], "\n")
	}
	// The quantizer matrix literal is split mid-array across two files, so the
	// last block of one file joins directly onto the first block of the next.
	joined := blocks[0]
	for _, b := range blocks[1:] {
		if len(joined) == 0 || len(b) == 0 {
			t.Fatalf("empty code block list while joining %v", files)
		}
		joined = append(append(joined[:len(joined)-1:len(joined)-1], joined[len(joined)-1]+b[0]), b[1:]...)
	}
	return strings.Join(joined, "\n")
}

func codeBlocks(t *testing.T, path string) []string {
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	var cur []string
	in := false
	for _, line := range strings.Split(string(data), "\n") {
		switch {
		case !in && strings.TrimSpace(line) == "```c":
			in = true
			cur = nil
		case in && strings.TrimSpace(line) == "```":
			in = false
			out = append(out, strings.Join(cur, "\n"))
		case in:
			cur = append(cur, line)
		}
	}
	if in {
		out = append(out, strings.Join(cur, "\n"))
	}
	return out
}

var (
	blockComment = regexp.MustCompile(`(?s)/\*.*?\*/`)
	lineComment  = regexp.MustCompile(`//[^\n]*`)
	symbolRow    = regexp.MustCompile("^\\| `([A-Z][A-Z0-9_]*)` \\| (-?[0-9]+) \\|")
	enumRow      = regexp.MustCompile(`^\| ([0-9]+) \| ([A-Z][A-Z0-9_]*) \|\s*$`)
)

func specConstants(t *testing.T) map[string]int64 {
	m := map[string]int64{}
	put := func(k string, v int64) {
		if old, ok := m[k]; ok && old != v {
			t.Fatalf("constant %s defined as both %d and %d", k, old, v)
		}
		m[k] = v
	}
	scan := func(file string, re *regexp.Regexp, nameGroup, valGroup int) {
		data, err := os.ReadFile(filepath.Join(specDir, file))
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(data), "\n") {
			g := re.FindStringSubmatch(line)
			if g == nil {
				continue
			}
			v, err := strconv.ParseInt(g[valGroup], 10, 64)
			if err != nil {
				t.Fatal(err)
			}
			put(g[nameGroup], v)
		}
	}
	scan("01-scope-terms-symbols.md", symbolRow, 1, 2)
	scan("06-semantics.md", enumRow, 2, 1)
	scan("09-1-scan-and-conversion-tables.md", enumRow, 2, 1)
	return m
}

// parseNamed finds the single declaration of name in text and returns its
// literal flattened in declaration order.
func parseNamed(t *testing.T, text, name string, consts map[string]int64) []int64 {
	text = lineComment.ReplaceAllString(blockComment.ReplaceAllString(text, " "), "")
	re := regexp.MustCompile(`(?m)^` + regexp.QuoteMeta(name) + `\s*(?:\[[^\]\n]*\]\s*)+=`)
	hits := re.FindAllStringIndex(text, -1)
	if len(hits) != 1 {
		t.Fatalf("%s: found %d declarations in the spec text", name, len(hits))
	}
	i := hits[0][1]
	for i < len(text) && (text[i] == ' ' || text[i] == '\t' || text[i] == '\n') {
		i++
	}
	if i >= len(text) || text[i] != '{' {
		t.Fatalf("%s: declaration is not followed by a literal", name)
	}
	var out []int64
	p := &literalParser{t: t, text: text, consts: consts, name: name}
	p.parse(i, &out)
	return out
}

type literalParser struct {
	t      *testing.T
	text   string
	consts map[string]int64
	name   string
}

func (p *literalParser) parse(i int, out *[]int64) int {
	i++ // consume '{'
	start := i
	for {
		if i >= len(p.text) {
			p.t.Fatalf("%s: unterminated literal", p.name)
		}
		switch p.text[i] {
		case '{':
			p.flush(p.text[start:i], out)
			i = p.parse(i, out)
			start = i
		case ',':
			p.flush(p.text[start:i], out)
			i++
			start = i
		case '}':
			p.flush(p.text[start:i], out)
			return i + 1
		default:
			i++
		}
	}
}

var atomRe = regexp.MustCompile(`-?[0-9]+|[A-Za-z_]\w*|\*`)

// flush appends the values in one comma-separated element run. The run is
// normally a single atom; the specification also writes products (128 * 128),
// and omits one comma in Split_Tx_Size, which shows up as two adjacent atoms.
func (p *literalParser) flush(s string, out *[]int64) {
	if strings.TrimSpace(s) == "" {
		return
	}
	toks := atomRe.FindAllString(s, -1)
	if strings.Join(toks, "") != strings.Join(strings.Fields(strings.ReplaceAll(s, "*", " * ")), "") {
		p.t.Fatalf("%s: unparsable element %q", p.name, s)
	}
	for i := 0; i < len(toks); {
		v := p.atom(toks[i])
		i++
		for i+1 < len(toks) && toks[i] == "*" {
			v *= p.atom(toks[i+1])
			i += 2
		}
		*out = append(*out, v)
	}
}

func (p *literalParser) atom(s string) int64 {
	if v, err := strconv.ParseInt(s, 10, 64); err == nil {
		return v
	}
	v, ok := p.consts[s]
	if !ok {
		p.t.Fatalf("%s: unknown constant %s", p.name, s)
	}
	return v
}
