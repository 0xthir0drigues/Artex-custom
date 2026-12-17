package tool

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"artex.local/artex/internal/norma/permission"
)

func TestSearXNGProviderPreservesArbitraryQueryAndNormalizesResults(t *testing.T) {
	t.Parallel()

	const query = `site:corp.example ("admin portal" OR "vpn") -staging inurl:login`
	requestSeen := make(chan url.Values, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s, want POST", r.Method)
		}
		if got := r.URL.Path; got != "/search" {
			t.Errorf("path = %q, want /search", got)
		}
		if err := r.ParseForm(); err != nil {
			t.Errorf("ParseForm: %v", err)
			http.Error(w, "invalid form", http.StatusBadRequest)
			return
		}
		requestSeen <- r.PostForm
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"results": [
				{"url":"https://corp.example/login#fragment","title":"<b>Admin</b> portal","content":"<p>Primary&nbsp;result</p>","engine":"google","engines":["google","bing","google"],"score":9.25},
				{"url":"https://corp.example/login#other","title":"duplicate","content":"duplicate"},
				{"url":"javascript:alert(1)","title":"unsafe","content":"unsafe"},
				{"url":"https://user:pass@corp.example/private","title":"credentials","content":"unsafe"},
				{"url":"https://docs.example/path","title":"Docs","content":"Useful docs","engine":"duckduckgo","score":3.5}
			]
		}`))
	}))
	defer server.Close()

	provider, err := newSearchProvider(WebSearchConfig{Backend: "searxng", SearXNGURL: server.URL})
	if err != nil {
		t.Fatalf("newSearchProvider: %v", err)
	}
	results, err := provider.Search(context.Background(), query, 20)
	if err != nil {
		t.Fatalf("Search: %v", err)
	}

	form := <-requestSeen
	if got := form.Get("q"); got != query {
		t.Fatalf("query was rewritten: got %q, want %q", got, query)
	}
	if got := form.Get("format"); got != "json" {
		t.Fatalf("format = %q, want json", got)
	}
	if len(form) != 2 {
		t.Fatalf("unexpected restrictions added to SearXNG request: %#v", form)
	}
	for _, restricted := range []string{"categories", "engines", "language", "safesearch", "time_range"} {
		if _, exists := form[restricted]; exists {
			t.Fatalf("Artex imposed %s=%q", restricted, form.Get(restricted))
		}
	}

	if len(results) != 2 {
		t.Fatalf("len(results) = %d, want 2: %#v", len(results), results)
	}
	if results[0].URL != "https://corp.example/login" || results[0].Title != "Admin portal" {
		t.Fatalf("first result not normalized: %#v", results[0])
	}
	if strings.Contains(results[0].Description, "<") || !strings.Contains(results[0].Description, "Primary") {
		t.Fatalf("description was not converted to safe plain text: %q", results[0].Description)
	}
	if got := strings.Join(results[0].Sources, ","); got != "google,bing" {
		t.Fatalf("sources = %q, want google,bing", got)
	}
	if results[0].Score != 9.25 || results[0].Position != 1 || results[1].Position != 2 {
		t.Fatalf("ranking metadata was not preserved: %#v", results)
	}
}

func TestSearXNGProviderHonorsResultLimitAfterRejectingUnsafeURLs(t *testing.T) {
	t.Parallel()

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[
			{"url":"file:///etc/passwd","title":"reject"},
			{"url":"https://one.example/","title":"one"},
			{"url":"https://two.example/","title":"two"}
		]}`))
	}))
	defer server.Close()

	results, err := WebSearchProbe(context.Background(), WebSearchConfig{
		Backend: "searxng", SearXNGURL: server.URL,
	}, "anything", 1)
	if err != nil {
		t.Fatalf("WebSearchProbe: %v", err)
	}
	if len(results) != 1 || results[0].URL != "https://one.example/" {
		t.Fatalf("limit was applied before validation: %#v", results)
	}
}

func TestSearXNGProviderRejectsInvalidEndpointAndBoundsErrors(t *testing.T) {
	t.Parallel()

	for _, endpoint := range []string{
		"ftp://searxng.example",
		"https://user:pass@searxng.example",
		"https://searxng.example?token=secret",
		"https://searxng.example/#fragment",
	} {
		if _, err := newSearchProvider(WebSearchConfig{Backend: "searxng", SearXNGURL: endpoint}); err == nil {
			t.Fatalf("endpoint %q unexpectedly accepted", endpoint)
		}
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(strings.Repeat("rate limited ", 1000)))
	}))
	defer server.Close()
	_, err := WebSearchProbe(context.Background(), WebSearchConfig{
		Backend: "searxng", SearXNGURL: server.URL + "/search",
	}, "query", 5)
	if err == nil || !strings.Contains(err.Error(), "HTTP 429") {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(err.Error()) > 500 {
		t.Fatalf("upstream error was not bounded: %d bytes", len(err.Error()))
	}
}

func TestSearXNGToolIsAutonomousReadOnlyAndReturnsProvenance(t *testing.T) {
	t.Parallel()

	const query = `"unrestricted search" site:example.org`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		if r.PostForm.Get("q") != query {
			t.Errorf("query = %q", r.PostForm.Get("q"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"url":"https://example.org/result","title":"Result","content":"Snippet","engines":["brave","bing"],"score":1.5}]}`))
	}))
	defer server.Close()

	webSearch, err := NewWebSearch(WebSearchConfig{Backend: "searxng", SearXNGURL: server.URL})
	if err != nil {
		t.Fatalf("NewWebSearch: %v", err)
	}
	input := json.RawMessage(`{"query":"\"unrestricted search\" site:example.org","limit":5}`)
	if !webSearch.IsReadOnly(input) || !webSearch.IsConcurrencySafe(input) {
		t.Fatal("web_search must remain read-only and concurrency-safe")
	}
	decision := webSearch.CheckPermissions(context.Background(), input, permission.Context{Mode: permission.ModeAuto})
	if decision.Behavior != permission.Allow {
		t.Fatalf("permission = %q, want allow", decision.Behavior)
	}
	result, err := webSearch.Call(context.Background(), input, nil)
	if err != nil || result.IsError {
		t.Fatalf("Call error=%v result=%#v", err, result)
	}
	text := result.Flatten()
	var output struct {
		Backend string `json:"backend"`
		Query   string `json:"query"`
	}
	if err := json.Unmarshal([]byte(text), &output); err != nil {
		t.Fatalf("unmarshal output: %v", err)
	}
	if output.Backend != "searxng" || output.Query != query {
		t.Fatalf("tool output changed backend/query: %#v", output)
	}
	for _, want := range []string{`"sources":`, `"brave"`, `"bing"`} {
		if !strings.Contains(text, want) {
			t.Fatalf("tool output missing %q: %s", want, text)
		}
	}
}
