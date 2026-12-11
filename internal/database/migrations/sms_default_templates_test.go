package migrations

import (
	"strings"
	"testing"
	"unicode/utf8"
)

// The EO plan and closure SMS must fit in 160 characters and carry the reference and the action.
func TestEOSMSTemplatesFitOneMessage(t *testing.T) {
	ref := "EO-DIR-2026-00013-A12" // longer than any real reference
	n := 0
	for _, tpl := range defaultSMSTemplates {
		if tpl.ModuleType != "eo" {
			continue
		}
		n++
		if tpl.Variables != `["reference"]` {
			t.Errorf("%s: variables %s, want [\"reference\"]", tpl.Code, tpl.Variables)
		}
		for _, c := range []struct{ lang, body, action string }{
			{"en", tpl.BodyEN, "Action required:"},
			{"ar", tpl.BodyAR, "الإجراء المطلوب:"},
		} {
			msg := strings.ReplaceAll(c.body, "{{reference}}", ref)
			if got := utf8.RuneCountInString(msg); got > 160 {
				t.Errorf("%s %s: %d characters, want at most 160", tpl.Code, c.lang, got)
			}
			if !strings.Contains(msg, ref) || !strings.Contains(msg, c.action) {
				t.Errorf("%s %s: %q needs the reference and the action required", tpl.Code, c.lang, msg)
			}
		}
	}
	if n != 7 {
		t.Errorf("found %d EO SMS templates, want 7", n)
	}
}
