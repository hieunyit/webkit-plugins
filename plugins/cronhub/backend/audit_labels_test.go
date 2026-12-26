package backend

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every audit action needs distinct, human-readable vi and en labels (docs/ai/backend/audit.md), not the raw op code.
func TestAuditActionsHaveVietnameseAndEnglishLabels(t *testing.T) {
	for _, a := range (&Plugin{}).AuditActions() {
		vi, en := a.Label["vi"], a.Label["en"]
		if vi == "" || en == "" {
			t.Errorf("%s: missing vi/en label (%q, %q)", a.Code, vi, en)
		}
		if vi == en || vi == a.Code || en == a.Code {
			t.Errorf("%s: labels must be translated, got vi=%q en=%q", a.Code, vi, en)
		}
	}
}

// Every audit action the code writes is registered with AuditActions (labels and field list reach Webkit): a literal
// "cronhub.machine_*" in a note or an entry, the self-approval and download constants, and the op loops.
func TestEveryWrittenAuditActionIsRegistered(t *testing.T) {
	registered := map[string]bool{}
	for _, a := range (&Plugin{}).AuditActions() {
		registered[a.Code] = true
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	literal := regexp.MustCompile(`(?:auditNote\{|Action:\s*)"(cronhub\.[a-z_]+)"`)
	machine := regexp.MustCompile(`"(cronhub\.machine_[a-z_]+)"`)
	seen := map[string]bool{auditSelfApprove: true, downloadLogAction: true}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, re := range []*regexp.Regexp{literal, machine} {
			for _, m := range re.FindAllStringSubmatch(string(src), -1) {
				if !strings.HasSuffix(m[1], "_") { // a prefix joined with an op, covered by the op loops
					seen[m[1]] = true
				}
			}
		}
	}
	if len(seen) < 8 {
		t.Fatalf("only %d audit actions found in the source; the scan is broken", len(seen))
	}
	for a := range seen {
		if !registered[a] {
			t.Errorf("audit action %s is written but not registered in AuditActions()", a)
		}
	}
}
