// Package scripts holds the pure rules of managed scripts (docs/architecture/managed-scripts.md section 6): content
// validation, the two-tier secret guard, the parameters contract and the unified diff. It touches no database and
// no HTTP, so every rule is unit-testable and the API layer only wires them.
package scripts

import (
	"fmt"
	"regexp"
	"strings"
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
	if line, what := hiddenCharacter(content); line > 0 {
		return []apierr.FieldError{apierr.Field(pointer, apierr.FieldInvalidFormat, fmt.Sprintf("Line %d contains %s, which can hide code from a reviewer", line, what))}
	}
	return nil
}

// hiddenCharacter finds the first character that can make the code a reviewer reads differ from the code that runs
// (Trojan Source): a lone CR (rewinds the line on a terminal), C0 controls other than TAB and LF (ESC and ANSI
// sequences), DEL, C1 controls, bidirectional controls (U+061C, U+202A-202E, U+2066-2069), line and paragraph
// separators (U+2028, U+2029), the BOM and zero-width space family (U+FEFF, U+200B-U+200F, U+2060-U+2064), the soft
// hyphen (U+00AD), the Mongolian vowel separator (U+180E) and the interlinear annotation marks (U+FFF9-U+FFFB).
// It returns the 1-based line and a name, or 0.
func hiddenCharacter(content string) (int, string) {
	line := 1
	for _, r := range content {
		switch {
		case r == '\n':
			line++
		case r == '\t':
		case r == '\r':
			return line, "a carriage return"
		case r < 0x20 || r == 0x7f:
			return line, "a control character"
		case r >= 0x80 && r <= 0x9f:
			return line, "a control character"
		case r == 0x061c, r >= 0x202a && r <= 0x202e, r >= 0x2066 && r <= 0x2069:
			return line, "a bidirectional control character"
		case r == 0x2028 || r == 0x2029:
			return line, "a Unicode line or paragraph separator"
		case r == 0xfeff, r >= 0x200b && r <= 0x200f, r >= 0x2060 && r <= 0x2064, r == 0x00ad, r == 0x180e, r >= 0xfff9 && r <= 0xfffb:
			return line, "an invisible formatting character"
		}
	}
	return 0, ""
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
