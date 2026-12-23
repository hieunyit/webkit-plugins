package scripts

import (
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

func TestContentErrors(t *testing.T) {
	for name, tc := range map[string]struct {
		content string
		bad     bool
	}{
		"ok":       {"#!/bin/sh\necho hi\n", false},
		"empty":    {"", true},
		"crlf":     {"echo hi\r\n", true},
		"lone cr":  {"echo hi\r", true},
		"tab":      {"if x; then\n\techo\nfi\n", false},
		"unicode":  {"echo \u00e9\u4e2d\n", false},
		"esc":      {"echo \x1b[2K\n", true},
		"bell":     {"echo \x07\n", true},
		"del":      {"echo \x7f\n", true},
		"c1":       {"echo \u0085\n", true},
		"bidi rlo": {"echo \u202eok\n", true},
		"bidi lri": {"echo \u2066ok\u2069\n", true},
		"alm":      {"echo \u061c\n", true},
		"ls":       {"echo \u2028\n", true},
		"ps":       {"echo \u2029\n", true},
		"bom":      {"echo ok\n\ufeff", true},
		"zwsp":     {"echo \u200bok\n", true},
		"wj":       {"echo \u2060ok\n", true},
		"shy":      {"echo \u00adok\n", true},
		"nul":      {"echo\x00hi\n", true},
		"not utf8": {"echo \xff\n", true},
		"max":      {strings.Repeat("a", MaxContentBytes), false},
		"too big":  {strings.Repeat("a", MaxContentBytes+1), true},
	} {
		if got := len(ContentErrors(tc.content)) > 0; got != tc.bad {
			t.Errorf("%s: refused=%v want %v", name, got, tc.bad)
		}
	}
}

func TestScanTiers(t *testing.T) {
	blockingCases := map[string]string{
		"bearer":  "curl -H 'Authorization: Bearer abcdef0123456789abcdef' x",
		"basic":   "Authorization: Basic dXNlcjpwYXNzd29yZDEyMw==",
		"wkmt":    "export T=wkmt_AbCdEf0123456789",
		"wken":    "T=wken_AbCdEf0123456789",
		"pem":     "-----BEGIN OPENSSH PRIVATE KEY-----",
		"pem rsa": "-----BEGIN RSA PRIVATE KEY-----",
		"aws":     "AWS_KEY=AKIAIOSFODNN7EXAMPLE",
	}
	for name, line := range blockingCases {
		b, _ := Scan("echo ok\n" + line + "\n")
		if len(b) != 1 || b[0].Line != 2 {
			t.Errorf("%s: blocking = %+v", name, b)
		}
	}
	for name, line := range map[string]string{
		"variable bearer": `curl -H "Authorization: Bearer $TOKEN" x`,
		"prose basic":     "# Basic configuration-management of the host",
		"short pem":       "# PRIVATE KEY files live in /etc/ssl",
		"password file":   "PASSWORD_FILE=/etc/x",
		"compare":         `[ "$password" == x ]`,
	} {
		b, w := Scan(line + "\n")
		if len(b) != 0 || len(w) != 0 {
			t.Errorf("%s: unexpected findings %+v %+v", name, b, w)
		}
	}
	for name, line := range map[string]string{
		"assign cat": "PASSWORD=$(cat /etc/x)",
		"literal":    "db_password = hunter2",
		"flag":       "mysql --password=x",
		"api key":    "API_KEY=abc",
		"token":      "export TOKEN=abc",
	} {
		b, w := Scan("a\n\n" + line + "\n")
		if len(b) != 0 || len(w) != 1 || w[0].Line != 3 {
			t.Errorf("%s: findings %+v %+v", name, b, w)
		}
	}
	// A finding never carries the matched text.
	b, _ := Scan("T=wkmt_AbCdEf0123456789")
	if fmt.Sprintf("%+v", b) != "[{Tier:blocking Line:1 Kind:webkit_token}]" {
		t.Fatalf("finding shape %+v", b)
	}
}

func ip(n int64) *int64 { return &n }

func TestNormalizeParameters(t *testing.T) {
	good := []Param{
		{Name: "mode", Type: TypeEnum, Values: []string{"a", "b"}, Default: "a", Manual: true},
		{Name: "count", Type: TypeInteger, Min: ip(1), Max: ip(10), Default: float64(3)},
		{Name: "flag", Type: TypeBoolean, Default: true},
		{Name: "label", Type: TypeString, Pattern: `[a-z]+`, Default: "abc"},
	}
	out, errs := Normalize(good)
	if len(errs) != 0 {
		t.Fatalf("%+v", errs)
	}
	if out[3].MaxLength == nil || *out[3].MaxLength != 1024 {
		t.Fatal("string max_length default not applied")
	}
	pointers := func(in []Param) []string {
		_, errs := Normalize(in)
		var p []string
		for _, e := range errs {
			p = append(p, e.Pointer)
		}
		return p
	}
	big := 2000
	for name, tc := range map[string]struct {
		in   []Param
		want string
	}{
		"name":          {[]Param{{Name: "Bad", Type: TypeBoolean}}, "/parameters/0/name"},
		"duplicate":     {[]Param{{Name: "a", Type: TypeBoolean}, {Name: "a", Type: TypeBoolean}}, "/parameters/1/name"},
		"type":          {[]Param{{Name: "a", Type: "float"}}, "/parameters/0/type"},
		"enum empty":    {[]Param{{Name: "a", Type: TypeEnum}}, "/parameters/0/values"},
		"enum long":     {[]Param{{Name: "a", Type: TypeEnum, Values: []string{strings.Repeat("x", 129)}}}, "/parameters/0/values/0"},
		"enum dup":      {[]Param{{Name: "a", Type: TypeEnum, Values: []string{"x", "x"}}}, "/parameters/0/values/1"},
		"int no bounds": {[]Param{{Name: "a", Type: TypeInteger}}, "/parameters/0/min"},
		"int inverted":  {[]Param{{Name: "a", Type: TypeInteger, Min: ip(5), Max: ip(1)}}, "/parameters/0/min"},
		"bad pattern":   {[]Param{{Name: "a", Type: TypeString, Pattern: `(`}}, "/parameters/0/pattern"},
		"max_length":    {[]Param{{Name: "a", Type: TypeString, MaxLength: &big}}, "/parameters/0/max_length"},
		"stray field":   {[]Param{{Name: "a", Type: TypeBoolean, Pattern: "x"}}, "/parameters/0/pattern"},
		"default range": {[]Param{{Name: "a", Type: TypeInteger, Min: ip(1), Max: ip(3), Default: float64(9)}}, "/parameters/0/default"},
		"default enum":  {[]Param{{Name: "a", Type: TypeEnum, Values: []string{"x"}, Default: "y"}}, "/parameters/0/default"},
		"default type":  {[]Param{{Name: "a", Type: TypeBoolean, Default: "yes"}}, "/parameters/0/default"},
		"secret":        {[]Param{{Name: "a", Type: TypeString, Default: "wkmt_AbCdEf0123456789"}}, "/parameters/0/default"},
		"secret desc":   {[]Param{{Name: "a", Type: TypeString, Description: "AKIAIOSFODNN7EXAMPLE"}}, "/parameters/0/description"},
	} {
		if got := pointers(tc.in); len(got) == 0 || got[0] != tc.want {
			t.Errorf("%s: pointers %v want %s", name, got, tc.want)
		}
	}
	many := make([]Param, MaxParameters+1)
	for i := range many {
		many[i] = Param{Name: fmt.Sprintf("p%d", i), Type: TypeBoolean}
	}
	if got := pointers(many); len(got) != 1 || got[0] != "/parameters" {
		t.Errorf("too many: %v", got)
	}
	if _, errs := Normalize(many[:MaxParameters]); len(errs) != 0 {
		t.Errorf("32 entries refused: %+v", errs)
	}
}

func TestRootSafeSet(t *testing.T) {
	p := Param{Name: "a", Type: TypeString, Manual: true, Pattern: `.*`}
	for v, ok := range map[string]bool{"release-1.2": true, "host:80/x@y+z": true, "a b": false, "a;b": false, "$(x)": false, "a`b": false, "a|b": false, "a\"b": false, "": false, strings.Repeat("a", 257): false} {
		if got := ValidateValue(p, v, true) == nil; got != ok {
			t.Errorf("root value %q accepted=%v want %v", v, got, ok)
		}
	}
	// A permissive pattern does not widen the safe set, and the safe set does not widen a strict pattern.
	if ValidateValue(p, "a b", false) != nil {
		t.Error("non-root permissive pattern should accept")
	}
	strict := Param{Name: "a", Type: TypeString, Pattern: `[a-z]+`}
	if ValidateValue(strict, "ab1", true) == nil {
		t.Error("pattern must still apply for root")
	}
	if errs := RootErrors([]Param{{Name: "a", Type: TypeString, Manual: true, Default: "a b"}}); len(errs) != 1 || errs[0].Pointer != "/parameters/0/default" {
		t.Errorf("RootErrors = %+v", errs)
	}
	if errs := RootErrors([]Param{{Name: "a", Type: TypeString, Default: "a b"}}); len(errs) != 0 {
		t.Errorf("non-manual default is not restricted: %+v", errs)
	}
}

// apply reconstructs b from a and a unified diff produced by Unified.
func apply(t *testing.T, a, diff string) string {
	t.Helper()
	var al []string
	if a != "" {
		al = strings.Split(strings.TrimSuffix(a, "\n"), "\n")
	}
	var out []string
	pos := 0
	noEOL := false
	lines := strings.Split(strings.TrimSuffix(diff, "\n"), "\n")
	for i := 2; i < len(lines); i++ {
		l := lines[i]
		if strings.HasPrefix(l, "@@") {
			var as, ac, bs, bc int
			switch {
			case sscan(l, "@@ -%d,%d +%d,%d @@", &as, &ac, &bs, &bc):
			case sscan(l, "@@ -%d,%d +%d @@", &as, &ac, &bs):
			case sscan(l, "@@ -%d +%d,%d @@", &as, &bs, &bc):
				ac = 1
			case sscan(l, "@@ -%d +%d @@", &as, &bs):
				ac = 1
			default:
				t.Fatalf("hunk header %q", l)
			}
			start := as - 1
			if ac == 0 {
				start = as
			}
			out = append(out, al[pos:start]...)
			pos = start
			continue
		}
		switch l[0] {
		case ' ':
			out = append(out, l[1:])
			pos++
		case '-':
			pos++
		case '+':
			out = append(out, l[1:])
		case '\\':
			// The marker follows a line of one side; it only matters for a '+' or context line (side b).
			if strings.HasPrefix(lines[i-1], "-") {
				continue
			}
			noEOL = true
		}
	}
	out = append(out, al[pos:]...)
	res := strings.Join(out, "\n")
	if len(out) == 0 || noEOL {
		return res
	}
	return res + "\n"
}

func sscan(s, format string, args ...any) bool {
	n, err := fmt.Sscanf(s, format, args...)
	return err == nil && n == len(args)
}

func TestUnifiedDiff(t *testing.T) {
	got := Unified("v1", "v2", "a\nb\nc\nd\ne\nf\ng\nh\n", "a\nb\nc\nD\ne\nf\ng\nh\n")
	want := "--- v1\n+++ v2\n@@ -1,7 +1,7 @@\n a\n b\n c\n-d\n+D\n e\n f\n g\n"
	if got.Unified != want || got.Additions != 1 || got.Deletions != 1 {
		t.Fatalf("diff:\n%s\n%+v", got.Unified, got)
	}
	if d := Unified("v1", "v1", "x\n", "x\n"); d.Unified != "" {
		t.Fatalf("identical content has a diff: %q", d.Unified)
	}
	// A missing final newline is a difference and is marked.
	d := Unified("v1", "v2", "x\n", "x")
	if !strings.Contains(d.Unified, "-x\n+x\n\\ No newline at end of file\n") {
		t.Fatalf("no-EOL diff:\n%s", d.Unified)
	}
}

func TestUnifiedDiffRoundTrips(t *testing.T) {
	rnd := rand.New(rand.NewSource(7))
	gen := func(n int, eol bool) string {
		var sb strings.Builder
		for i := 0; i < n; i++ {
			fmt.Fprintf(&sb, "line %d", rnd.Intn(12))
			if i < n-1 || eol {
				sb.WriteByte('\n')
			}
		}
		return sb.String()
	}
	for i := 0; i < 400; i++ {
		a, b := gen(rnd.Intn(30), rnd.Intn(2) == 0), gen(rnd.Intn(30), rnd.Intn(2) == 0)
		if a == b {
			continue
		}
		d := Unified("a", "b", a, b)
		if got := apply(t, a, d.Unified); got != b {
			t.Fatalf("round trip %d failed\na=%q\nb=%q\ngot=%q\ndiff:\n%s", i, a, b, got, d.Unified)
		}
	}
}

func TestUnifiedDiffIsBounded(t *testing.T) {
	// Two unrelated maximum-size files take the replace-all path instead of a quadratic search.
	var a, b strings.Builder
	for a.Len() < MaxContentBytes-8 {
		fmt.Fprintf(&a, "a%d\n", a.Len())
	}
	for b.Len() < MaxContentBytes-8 {
		fmt.Fprintf(&b, "b%d\n", b.Len())
	}
	d := Unified("v1", "v2", a.String(), b.String())
	if d.Additions == 0 || d.Deletions == 0 {
		t.Fatalf("%+v", d)
	}
	if got := apply(t, a.String(), d.Unified); got != b.String() {
		t.Fatal("bounded diff does not reconstruct the target")
	}
}

func TestHiddenCharacterNamesTheLine(t *testing.T) {
	errs := ContentErrors("a\nb\nc\u202e\n")
	if len(errs) != 1 || errs[0].Pointer != "/content" || !strings.Contains(errs[0].Message, "Line 3") {
		t.Fatalf("%+v", errs)
	}
}

func TestSecretInPattern(t *testing.T) {
	_, errs := Normalize([]Param{{Name: "a", Type: TypeString, Pattern: "wkmt_AbCdEf0123456789"}})
	if len(errs) != 1 || errs[0].Pointer != "/parameters/0/pattern" || errs[0].Code != "script_contains_secret" {
		t.Fatalf("%+v", errs)
	}
}

func TestUnifiedDiffBeyondTheCapStillReconstructs(t *testing.T) {
	// More than maxEditDistance differing lines in the middle: the fallback block must still be a correct diff.
	var a, b strings.Builder
	for i := 0; i < 1500; i++ {
		fmt.Fprintf(&a, "keep %d\nold %d\n", i, i)
		fmt.Fprintf(&b, "keep %d\nnew %d\n", i, i)
	}
	d := Unified("a", "b", a.String(), b.String())
	if got := apply(t, a.String(), d.Unified); got != b.String() {
		t.Fatal("fallback diff does not reconstruct the target")
	}
}

func TestHiddenCharacterCategories(t *testing.T) {
	hidden := []rune{
		0x3164, 0x115f, 0x1160, 0xffa0, // blank-looking Hangul fillers
		0xe0001, 0xe0020, 0xe007f, // tags
		0x180b, 0x180c, 0x180d, 0x180e, 0x180f, // Mongolian selectors and separator
		0xfe00, 0xfe0f, 0xe0100, 0xe01ef, // variation selectors
		0x034f, 0x17b4, 0x17b5, // combining grapheme joiner, Khmer inherent vowels
		0x2800,                           // Braille pattern blank
		0x1d173, 0x1d17a, 0x206a, 0x206f, // musical and deprecated format controls
		0x2065, 0x0378, 0xfdd0, // unassigned
		0xe000, 0xf8ff, // private use
		0x200b, 0x200e, 0x202a, 0x202e, 0x2066, 0x2069, 0x061c, 0xfeff, 0x00ad, 0x2060, // format
		0x2028, 0x2029, 0x0085, 0x007f, 0x0007, 0x001b, '\r',
	}
	for _, r := range hidden {
		if line, _ := HiddenCharacter("a\nb " + string(r) + "\n"); line != 2 {
			t.Errorf("U+%04X not refused (line %d)", r, line)
		}
		if len(ContentErrors("echo "+string(r)+"\n")) == 0 {
			t.Errorf("U+%04X accepted in content", r)
		}
	}
	for name, text := range map[string]string{
		"tab":                "\tx\n",
		"vietnamese":         "Tiếng Việt, đặc biệt\n",
		"decomposed":         "ế ă ớ\n",
		"nbsp":               "a b",
		"ideographic space":  "a　b",
		"hair space":         "a b",
		"cjk and symbols":    "中文 € → \U0001f600",
		"combining on latin": "ñ",
	} {
		if line, what := HiddenCharacter(text); line != 0 {
			t.Errorf("%s refused: line %d %s", name, line, what)
		}
	}
}

func TestTextErrorPointsAtTheField(t *testing.T) {
	if fe := TextError("/name", "ok"); fe != nil {
		t.Fatal(fe)
	}
	if fe := TextError("/name", "a‮b"); fe == nil || fe.Pointer != "/name" {
		t.Fatalf("%+v", fe)
	}
	for field, p := range map[string]Param{
		"description": {Name: "a", Type: TypeString, Description: "x​"},
		"default":     {Name: "a", Type: TypeString, Default: "xㅤ"},
		"pattern":     {Name: "a", Type: TypeString, Pattern: "a᠋"},
		"values/0":    {Name: "a", Type: TypeEnum, Values: []string{"a⁦"}},
	} {
		_, errs := Normalize([]Param{p})
		if len(errs) != 1 || errs[0].Pointer != "/parameters/0/"+field {
			t.Errorf("%s: %+v", field, errs)
		}
	}
}
