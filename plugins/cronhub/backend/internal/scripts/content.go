// Package scripts holds the pure rules of managed scripts (docs/architecture/managed-scripts.md section 6): content
// validation, the two-tier secret guard, the parameters contract and the unified diff. It touches no database and
// no HTTP, so every rule is unit-testable and the API layer only wires them.
package scripts

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	apierr "github.com/hieunyit/webkit/go/platform/errors"
)

const (
	// MaxContentBytes is the size ceiling of one script version (256 KiB), the same bound as the database CHECK.
	MaxContentBytes = 262144
	// MaxParameters is the size of the parameters contract of one version.
	MaxParameters = 32
)

// Interpreters is the closed set of interpreters; it grows only by migration (script_versions CHECK).
var Interpreters = []string{"bash", "sh", "python3"}

// ValidInterpreter reports whether name is one of Interpreters.
func ValidInterpreter(name string) bool {
	for _, i := range Interpreters {
		if i == name {
			return true
		}
	}
	return false
}

// ContentErrors validates the bytes of a script. The digest is of exactly what the author saw, so nothing is
// rewritten: a problem is a 422 field error. Valid UTF-8 without NUL, 1 byte to 256 KiB, LF line ends (CR LF is
// refused rather than silently converted).
func ContentErrors(content string) []apierr.FieldError {
	const pointer = "/content"
	switch {
	case content == "":
		return []apierr.FieldError{apierr.Field(pointer, apierr.FieldRequired, "Content is required")}
	case len(content) > MaxContentBytes:
		return []apierr.FieldError{apierr.Field(pointer, apierr.FieldTooLong, "Content must be at most 262144 bytes (256 KiB)")}
	case !utf8.ValidString(content):
		return []apierr.FieldError{apierr.Field(pointer, apierr.FieldInvalidFormat, "Content must be valid UTF-8")}
	case strings.ContainsRune(content, 0):
		return []apierr.FieldError{apierr.Field(pointer, apierr.FieldInvalidFormat, "Content must not contain NUL characters")}
	case strings.Contains(content, "\r\n"):
		return []apierr.FieldError{apierr.Field(pointer, apierr.FieldInvalidFormat, "Content must use LF line endings; CR LF is not accepted")}
	}
	if line, what := HiddenCharacter(content); line > 0 {
		return []apierr.FieldError{apierr.Field(pointer, apierr.FieldInvalidFormat, fmt.Sprintf("Line %d contains %s, which can hide code from a reviewer", line, what))}
	}
	return nil
}

// HiddenCharacter finds the first character that can make the text a reviewer reads differ from the text that runs
// (Trojan Source) or that renders as nothing. The refusal is by Unicode category, not a fixed list: every control
// (Cc: CR, ESC, DEL, C1) except TAB and LF, every format character (Cf: bidirectional controls, zero-width and
// invisible operators, tags U+E0001-E007F, BOM), line and paragraph separators (Zl, Zp), private use (Co),
// surrogates (Cs) and every unassigned code point, plus a set of characters that are not Cf but render blank or
// alter the previous one: U+034F, U+115F, U+1160, U+17B4, U+17B5, U+180B-180F, U+3164, U+FE00-FE0F, U+FFA0 and
// U+E0100-E01EF. Letters, marks (combining diacritics, Mn), digits, punctuation and symbols are accepted, and so is
// visible whitespace (Zs: U+00A0, U+2000-200A, U+3000), which an editor should render distinctly. It returns the
// 1-based line and a name, or 0.
func HiddenCharacter(content string) (int, string) {
	line := 1
	for _, r := range content {
		switch {
		case r == '\n':
			line++
		case r == '\t':
		case r == '\r':
			return line, "a carriage return"
		case unicode.Is(unicode.Cc, r):
			return line, "a control character"
		case unicode.Is(unicode.Zl, r) || unicode.Is(unicode.Zp, r):
			return line, "a Unicode line or paragraph separator"
		case unicode.Is(unicode.Cf, r), blankLooking(r):
			return line, "an invisible or bidirectional formatting character"
		case !unicode.IsGraphic(r):
			return line, "an unassigned, private-use or non-graphic character"
		}
	}
	return 0, ""
}

func blankLooking(r rune) bool {
	switch {
	case r == 0x034f, r == 0x115f, r == 0x1160, r == 0x17b4, r == 0x17b5, r == 0x2800, r == 0x3164, r == 0xffa0:
		return true
	case r >= 0x180b && r <= 0x180f, r >= 0xfe00 && r <= 0xfe0f, r >= 0xe0100 && r <= 0xe01ef:
		return true
	}
	return false
}

// TextError reports a hidden character of a short text field (a name, a description, a parameter value) as a
// field error at pointer, or nil.
func TextError(pointer, value string) *apierr.FieldError {
	if line, what := HiddenCharacter(value); line > 0 {
		fe := apierr.Field(pointer, apierr.FieldInvalidFormat, fmt.Sprintf("Line %d contains %s, which can hide text from a reader", line, what))
		return &fe
	}
	return nil
}

// Tier of a secret-guard finding.
const (
	TierBlocking = "blocking"
	TierWarning  = "warning"
)

// Finding is one secret-guard hit: the 1-based line and the kind of pattern. It never carries the matched text, so
// neither the problem body nor the audit entry can leak the value.
type Finding struct {
	Tier string
	Line int
	Kind string
}

type blockingRule struct {
	kind string
	re   *regexp.Regexp
	// check, when set, refines a regexp hit (a candidate token must look like one).
	check func(match string) bool
}

var (
	blockingRules = []blockingRule{
		{kind: "authorization_token", re: regexp.MustCompile(`(?i)\b(?:bearer|basic)\s+([A-Za-z0-9._~+/-]{16,}={0,2})`), check: looksLikeToken},
		{kind: "webkit_token", re: regexp.MustCompile(`\bwk(?:mt|en)_[A-Za-z0-9_-]{8,}`)},
		{kind: "private_key", re: regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY-----`)},
		{kind: "aws_access_key", re: regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`)},
	}
	// A name that ends in a secret word, assigned a value that is not just "==". PASSWORD=$(cat /etc/x) matches: in a
	// script it is mostly legitimate, which is why this tier is acknowledged rather than refused.
	warningRule = regexp.MustCompile(`(?i)\b[a-z0-9_]*(?:passw(?:or)?d|secret|api[_-]?key|token)\s*=\s*[^=\s]`)
)

// looksLikeToken keeps prose ("Basic configuration-management") out of the blocking tier: a token has a digit and a
// letter. match is the whole regexp match; the token is its last word.
func looksLikeToken(match string) bool {
	fields := strings.Fields(match)
	token := fields[len(fields)-1]
	var digit, letter bool
	for _, r := range token {
		switch {
		case r >= '0' && r <= '9':
			digit = true
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z':
			letter = true
		}
	}
	return digit && letter
}

// Scan runs both tiers over text, line by line. It reports every blocking finding first-line-first, then the
// warnings; a line is reported once per tier.
func Scan(text string) (blocking, warnings []Finding) {
	for n, line := range strings.Split(text, "\n") {
		hit := false
		for _, rule := range blockingRules {
			for _, m := range rule.re.FindAllString(line, -1) {
				if rule.check == nil || rule.check(m) {
					blocking = append(blocking, Finding{Tier: TierBlocking, Line: n + 1, Kind: rule.kind})
					hit = true
					break
				}
			}
			if hit {
				break
			}
		}
		if !hit && warningRule.MatchString(line) {
			warnings = append(warnings, Finding{Tier: TierWarning, Line: n + 1, Kind: "secret_assignment"})
		}
	}
	return blocking, warnings
}

// ContainsBlocking reports whether a short value (a parameter default, an enum value, a description) matches the
// blocking tier. Parameters are not for secrets (section 6.3).
func ContainsBlocking(value string) bool {
	blocking, _ := Scan(value)
	return len(blocking) > 0
}
