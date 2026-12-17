package report

import (
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"artex.local/artex/db"
)

func TestFindingsCSVNeutralizesFormulas(t *testing.T) {
	out := string(FindingsCSV([]*db.DBFinding{{
		ID:        1,
		Name:      "=cmd|'/c calc'!A0",
		Severity:  "info",
		Status:    "pending",
		Summary:   "+SUM(A1)",
		CreatedAt: time.Date(2026, time.December, 10, 12, 0, 0, 0, time.UTC),
	}}))
	if strings.Contains(out, "\n=cmd") || strings.Contains(out, ",=cmd") || strings.Contains(out, ",+SUM") {
		t.Fatalf("formula not neutralized:\n%s", out)
	}
}

func TestInformationalFindingSortAndSummary(t *testing.T) {
	now := time.Date(2026, time.December, 10, 12, 0, 0, 0, time.UTC)
	items := []*db.DBFinding{
		{Name: "Unknown", Severity: "unexpected", CreatedAt: now.Add(4 * time.Minute)},
		{Name: "Info", Severity: db.SeverityInformational, CreatedAt: now.Add(3 * time.Minute)},
		{Name: "Low", Severity: db.SeverityLow, CreatedAt: now.Add(2 * time.Minute)},
		{Name: "Critical", Severity: db.SeverityCritical, CreatedAt: now},
	}

	sortFindingsForExport(items)
	want := []string{"Critical", "Low", "Info", "Unknown"}
	for i, name := range want {
		if items[i].Name != name {
			t.Fatalf("severity sort[%d]=%q, want %q", i, items[i].Name, name)
		}
	}

	report := FindingsMarkdown(items, now)
	if !strings.Contains(report, "| Informational | 1 |") {
		t.Fatalf("informational summary missing from report:\n%s", report)
	}
	if strings.Index(report, "[INFORMATIONAL] Info") > strings.Index(report, "[UNEXPECTED] Unknown") {
		t.Fatalf("informational finding should sort before unknown severities:\n%s", report)
	}
}

func TestFindingFilenameLongUnicode(t *testing.T) {
	f := &db.DBFinding{ID: 42, Name: strings.Repeat("é", 100), Severity: "high"}
	name := FindingFilename(f)
	if !utf8.ValidString(name) || len(name) > 123 || !strings.HasSuffix(name, "__42.md") {
		t.Errorf("invalid export filename %q", name)
	}
}

func TestEvidenceZipMarkdownFences(t *testing.T) {
	inner := strings.Repeat("`", 4)
	text := "example\n" + inner + "\nend"
	f := &db.DBFinding{Evidence: text}
	want := inner + "`\n" + text + "\n" + inner + "`"
	for _, rendered := range []string{FindingsMarkdown([]*db.DBFinding{f}, time.Time{}), SingleFindingMarkdown(f, time.Time{})} {
		if !strings.Contains(rendered, want) {
			t.Errorf("missing complete fenced evidence in %q", rendered)
		}
	}
}
