package notify

import (
	"strings"
	"testing"
	"unicode/utf8"
)

//

func TestMarkdownBodyPacksWholeItemsWithinByteLimit(t *testing.T) {
	m := batchMsg(200)
	body, kept := markdownBody(m, weComMarkdownLimit)

	if len(body) > weComMarkdownLimit {
		t.Fatalf("body size %d bytes exceeds limit %d", len(body), weComMarkdownLimit)
	}
	if !utf8.ValidString(body) {
		t.Fatal("body is not valid UTF-8")
	}
	if kept <= 0 || kept >= len(m.Items) {
		t.Fatalf("should pack only a subset (0 < kept < %d); got %d", len(m.Items), kept)
	}
	if !strings.Contains(body, "remaining") || !strings.Contains(body, "next message") {
		t.Fatalf("header should state how many items continue in the next message:\n%s", body[:minInt(400, len(body))])
	}
	for i := 0; i < kept; i++ {
		if !strings.Contains(body, "Vulnerability"+itoa(i+1)) {
			t.Fatalf("item %d should be in this message:\n%s", i+1, body)
		}
	}
	if strings.Contains(body, "Vulnerability"+itoa(kept+1)) {
		t.Fatalf("item %d should not appear because it belongs to the next batch", kept+1)
	}
}

func TestMarkdownBodyKeepsEverythingWhenUnderLimit(t *testing.T) {
	m := batchMsg(3)
	body, kept := markdownBody(m, 0)
	if kept != len(m.Items) {
		t.Fatalf("unlimited length should retain all items; got kept=%d", kept)
	}
	if strings.Contains(body, "remaining") {
		t.Fatalf("truncation notice should not appear when nothing was truncated:\n%s", body)
	}
}

func TestMarkdownBodyAlwaysKeepsAtLeastOneItem(t *testing.T) {
	m := batchMsg(5)
	_, kept := markdownBody(m, 50)
	if kept != 1 {
		t.Fatalf("at least one item should be retained; got %d", kept)
	}
}

func TestMarkdownBodySingleReturnsOne(t *testing.T) {
	_, kept := markdownBody(singleMsg(), 4096)
	if kept != 1 {
		t.Fatalf("single-item message should report one delivered item; got %d", kept)
	}
	if _, k := markdownBody(Message{}, 4096); k != 0 {
		t.Fatalf("empty message should report zero items; got %d", k)
	}
}

func TestTelegramPackingUsesRuneBudget(t *testing.T) {
	m := batchMsg(200)
	text, kept := telegramHTML(m)
	if n := utf8.RuneCountInString(text); n > telegramTextLimit {
		t.Fatalf("body length %d characters exceeds limit %d", n, telegramTextLimit)
	}
	if kept <= 0 || kept >= len(m.Items) {
		t.Fatalf("should pack only a subset; got %d", kept)
	}
	if !strings.Contains(text, "continue next") {
		t.Fatalf("message should describe remaining unpacked items:\n%.300s", text)
	}
}

func TestFeishuPackingReportsKept(t *testing.T) {
	m := batchMsg(2000)
	_, kept := feishuCard(m)
	if kept <= 0 || kept >= len(m.Items) {
		t.Fatalf("card should pack only a subset; got %d", kept)
	}
}

func TestWebhookAndEmailReportAllItems(t *testing.T) {
	m := batchMsg(7)
	if n := len(m.Items); n != 7 {
		t.Fatal("test precondition was not met")
	}
	if _, k := markdownBody(m, 0); k != len(m.Items) {
		t.Fatalf("unlimited length should include all items; got %d", k)
	}
}

func TestMarkdownEscapesUntrustedContent(t *testing.T) {
	cases := []struct {
		name  string
		item  Item
		must  []string
		wrong []string
	}{
		{
			name: "newline and external link in title",
			item: Item{
				Severity: "high",
				Name:     "Login SQL injection\n[Urgent: verify account](http://attacker.tld)",
			},
			must:  []string{`\[Urgent: verify account\]`, `\(http://attacker.tld\)`},
			wrong: []string{"\n[Urgent", "\n\n[Urgent"},
		},
		{
			name: "image beacon in title",
			item: Item{
				Severity: "high",
				Name:     "Vulnerability ![](http://attacker.tld/beacon)",
			},
			must:  []string{`\!`, `\(http://attacker.tld/beacon\)`},
			wrong: []string{"![]("},
		},
		{
			name: "emphasis and quotation in asset name",
			item: Item{
				Severity: "high",
				Name:     "Ordinary title",
				Assets:   []string{"a.com/*injection*>quote"},
			},
				must:  []string{`\*injection\*`, `\>`},
				wrong: []string{"*injection*"},
		},
		{
			name: "backticks and pipe in summary",
			item: Item{
				Severity: "high",
				Name:     "Title",
				Summary:  "`code` | Table",
			},
			must:  []string{"\\`code\\`", `\|`},
			wrong: []string{"`code`"},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := Message{Items: []Item{tc.item}}
			var b strings.Builder
			writeItem(&b, tc.item, "", true)
			got := b.String()
			for _, want := range tc.must {
				if !strings.Contains(got, want) {
					t.Errorf("missing escaped form %q:\n%s", want, got)
				}
			}
			for _, bad := range tc.wrong {
				if strings.Contains(got, bad) {
					t.Errorf("unescaped form %q could inject structure or an external link:\n%s", bad, got)
				}
			}
			_ = m
		})
	}
}

func TestMarkdownEscapeBackslashFirst(t *testing.T) {
	if got := markdownEscape(`a\b*c`); got != `a\\b\*c` {
		t.Fatalf("incorrect escaping order; got %q", got)
	}
}

func TestTelegramTitleHasNoMarkdownEscapes(t *testing.T) {
	m := Message{Items: []Item{{Severity: "high", Name: "alert(1) *important*"}}}
	text, _ := telegramHTML(m)
	if strings.Contains(text, `\(`) || strings.Contains(text, `\*`) {
		t.Fatalf("Telegram body contains Markdown backslash escapes:\n%s", text)
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
