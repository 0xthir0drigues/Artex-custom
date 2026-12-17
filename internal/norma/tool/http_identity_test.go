package tool

import (
	"regexp"
	"strings"
	"testing"
)

func TestBrowserLikeUserAgentDoesNotExposeImplementationIdentity(t *testing.T) {
	lower := strings.ToLower(browserLikeUserAgent)
	for _, forbidden := range []string{"artex", "norma", "headless", "playwright"} {
		if strings.Contains(lower, forbidden) {
			t.Fatalf("user agent exposes %q: %s", forbidden, browserLikeUserAgent)
		}
	}
	if !regexp.MustCompile(`^Mozilla/5\.0 .* Chrome/[0-9]+\.0\.0\.0 Safari/537\.36$`).MatchString(browserLikeUserAgent) {
		t.Fatalf("not a conventional desktop Chrome user agent: %s", browserLikeUserAgent)
	}
}
