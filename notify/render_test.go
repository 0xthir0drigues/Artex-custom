package notify

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTruncateBytesKeepsValidUTF8(t *testing.T) {
	inputs := []string{
		"localized test content",
		"mixed content example",
		"interleaved content",
		"🔴🟠🟡🔵",
		strings.Repeat("Vulnerability", 100),
	}
	for _, in := range inputs {
		for max := 1; max <= len(in)+2; max++ {
			got := TruncateBytes(in, max)
			if !utf8.ValidString(got) {
				t.Fatalf("input %q max=%d: output is invalid UTF-8 %q", in, max, got)
			}
			if len(got) > max {
				t.Fatalf("input %q max=%d: result exceeds limit at %d bytes", in, max, len(got))
			}
			if len(in) <= max && got != in {
				t.Fatalf("input %q max=%d: content changed despite fitting the limit: %q", in, max, got)
			}
		}
	}
}

func TestTruncateBytesZeroMeansUnlimited(t *testing.T) {
	long := strings.Repeat("x", 10000)
	if got := TruncateBytes(long, 0); got != long {
		t.Fatal("max=0 should mean unlimited")
	}
	if got := TruncateBytes(long, -5); got != long {
		t.Fatal("max<0 should mean unlimited")
	}
}

func TestTruncateBytesEllipsisBudget(t *testing.T) {
	got := TruncateBytes("abcdefgh", 1)
	if len(got) > 1 {
		t.Fatalf("max=1 result %q exceeds limit with length %d", got, len(got))
	}
	if got := TruncateBytes("abcdefgh", 5); !strings.HasSuffix(got, ellipsis) {
		t.Fatalf("expected an ellipsis; got %q", got)
	}
}

func TestTruncateRunesCountsCharactersNotBytes(t *testing.T) {
	s := "áéíóúçñøåß"
	got := TruncateRunes(s, 5)
	if n := utf8.RuneCountInString(got); n != 5 {
		t.Fatalf("expected 5 characters; got %d (%q)", n, got)
	}
	if utf8.RuneCountInString(TruncateBytes(s, 5)) >= 5 {
		t.Fatal("byte and character limits should not produce the same character count")
	}
}

func TestOneLineCollapsesWhitespace(t *testing.T) {
	got := OneLine("First line\n\nSecond line\twith tabs   and spaces", 0)
	if strings.ContainsAny(got, "\n\t") {
		t.Fatalf("all whitespace should collapse; got %q", got)
	}
	if strings.Contains(got, "  ") {
		t.Fatalf("consecutive spaces should not remain; got %q", got)
	}
	got = OneLine("abcdefghij", 4)
	if n := utf8.RuneCountInString(got); n != 4 {
		t.Fatalf("expected 4 characters; got %d (%q)", n, got)
	}
}

func TestTruncateHTMLNeverCutsTagInHalf(t *testing.T) {
	s := `<b>Title</b>BodyBodyBody<a href="https://example.com/very/long/path">View details</a>`
	for max := 1; max <= utf8.RuneCountInString(s)+2; max++ {
		got := TruncateHTML(s, max)
		if n := utf8.RuneCountInString(got); max > 0 && n > max {
			t.Fatalf("max=%d: result exceeds limit at %d characters", max, n)
		}
		if lt := strings.LastIndex(got, "<"); lt >= 0 && !strings.Contains(got[lt:], ">") {
			t.Fatalf("max=%d: trailing tag was cut off: %q", max, got)
		}
	}
}

func TestAssetLineOmitsExcess(t *testing.T) {
	if got := assetLine(nil, 3); got != "" {
		t.Fatalf("no assets should return an empty string; got %q", got)
	}
	if got := assetLine([]string{"a", "b"}, 3); got != "a、b" {
		t.Fatalf("all assets should be listed when under the limit; got %q", got)
	}
	got := assetLine([]string{"a", "b", "c", "d", "e"}, 2)
	if !strings.Contains(got, "etc. 5 items") {
		t.Fatalf("total count of 5 should be shown; got %q", got)
	}
}

func TestSeverityAndStatusLabels(t *testing.T) {
	if AtLeast("", "low") {
		t.Fatal("empty severity has rank zero and should be blocked by any threshold")
	}
	if !AtLeast("critical", "") {
		t.Fatal("empty threshold should allow the item")
	}
	if !AtLeast("informational", "informational") || !AtLeast("low", "informational") {
		t.Fatal("informational threshold should allow informational and higher severities")
	}
	if AtLeast("informational", "low") {
		t.Fatal("informational severity must not pass the low threshold")
	}
	if !ValidMinSeverity("informational") {
		t.Fatal("informational should be accepted as a notification threshold")
	}
	if got := SeverityLabel("informational"); got != "🟢 Informational" {
		t.Fatalf("unexpected informational label %q", got)
	}
	if got := htmlSeverityColor("informational"); got != "#16a34a" {
		t.Fatalf("unexpected informational color %q", got)
	}
	if got := StatusLabel("fixed"); got != "Resolved" {
		t.Fatalf("unexpected status mapping; got %q", got)
	}
	if got := StatusLabel("weird_status"); got != "weird_status" {
		t.Fatalf("unknown status should be returned unchanged; got %q", got)
	}
}

func TestTruncateHTMLNeverCutsEntity(t *testing.T) {
	s := "aaaa&amp;bbbb&lt;cccc&quot;dddd"
	for max := 1; max <= utf8.RuneCountInString(s)+2; max++ {
		got := TruncateHTML(s, max)
		if amp := strings.LastIndex(got, "&"); amp >= 0 && !strings.Contains(got[amp:], ";") {
			t.Fatalf("max=%d: trailing entity fragment remains %q", max, got[amp:])
		}
		if strings.Contains(got, "&amp\x00") {
			t.Fatalf("max=%d: malformed entity appeared", max)
		}
	}
}
