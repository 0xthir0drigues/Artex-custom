package notify

import (
	"strings"
	"unicode/utf8"
)

const ellipsis = "…"

//
//
func TruncateBytes(s string, max int) string {
	if max <= 0 || len(s) <= max {
		return s
	}
	budget := max - len(ellipsis)
	suffix := ellipsis
	if budget < 0 {
		budget = max
		suffix = ""
	}
	cut := budget
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + suffix
}

func OneLine(s string, max int) string {
	s = strings.Join(strings.Fields(s), " ")
	return TruncateRunes(s, max)
}

//
func TruncateRunes(s string, max int) string {
	if max <= 0 {
		return s
	}
	runes := []rune(s)
	if len(runes) <= max {
		return s
	}
	if max <= 1 {
		return string(runes[:max])
	}
	return string(runes[:max-1]) + ellipsis
}

//
//
func TruncateHTML(s string, max int) string {
	if max <= 0 || len([]rune(s)) <= max {
		return s
	}
	trimCut := func(limit int) string {
		if limit <= 0 {
			return ""
		}
		cut := TruncateRunes(s, limit)
		if lt := strings.LastIndex(cut, "<"); lt >= 0 && !strings.Contains(cut[lt:], ">") {
			cut = cut[:lt]
		}
		if amp := strings.LastIndex(cut, "&"); amp >= 0 && !strings.Contains(cut[amp:], ";") {
			cut = cut[:amp]
		}
		return cut
	}
	limit := max
	for range 3 {
		cut := trimCut(limit)
		closing := htmlClosingTags(cut)
		need := len([]rune(cut)) + len([]rune(closing))
		if need <= max {
			return cut + closing
		}
		limit = max - len([]rune(closing))
		if limit <= 0 {
			return ""
		}
	}
	cut := trimCut(limit)
	return cut + htmlClosingTags(cut)
}

func htmlClosingTags(s string) string {
	var stack []string
	for i := 0; i < len(s); i++ {
		if s[i] != '<' {
			continue
		}
		end := strings.IndexByte(s[i+1:], '>')
		if end < 0 {
			break
		}
		inner := strings.TrimSpace(s[i+1 : i+1+end])
		i += end + 1
		if inner == "" || strings.HasSuffix(inner, "/") {
			continue
		}
		isClose := strings.HasPrefix(inner, "/")
		if isClose {
			inner = strings.TrimSpace(inner[1:])
		}
		tag := inner
		if sp := strings.IndexAny(tag, " \t\r\n"); sp >= 0 {
			tag = tag[:sp]
		}
		if tag == "" {
			continue
		}
		if isClose {
			for j := len(stack) - 1; j >= 0; j-- {
				if stack[j] == tag {
					stack = stack[:j]
					break
				}
			}
		} else {
			stack = append(stack, tag)
		}
	}
	if len(stack) == 0 {
		return ""
	}
	var b strings.Builder
	for j := len(stack) - 1; j >= 0; j-- {
		b.WriteString("</")
		b.WriteString(stack[j])
		b.WriteByte('>')
	}
	return b.String()
}

//
//
//
func packItemCount(items []Item, maxSize, reserve int, footer string, size func(string) int, render func(Item, int) string) int {
	if maxSize <= 0 {
		return len(items)
	}
	budget := maxSize - reserve - size(footer)
	if budget < 0 {
		budget = 0
	}
	used := 0
	for i, it := range items {
		used += size(render(it, i))
		if used > budget && i > 0 {
			return i
		}
	}
	return len(items)
}

func byteSize(s string) int { return len(s) }
func runeSize(s string) int { return utf8.RuneCountInString(s) }

func assetLine(assets []string, limit int) string {
	if len(assets) == 0 {
		return ""
	}
	if limit <= 0 || len(assets) <= limit {
		return strings.Join(assets, "、")
	}
	return strings.Join(assets[:limit], "、") + " etc. " + itoa(len(assets)) + " items"
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
