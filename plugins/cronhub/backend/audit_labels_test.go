package backend

import "testing"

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
