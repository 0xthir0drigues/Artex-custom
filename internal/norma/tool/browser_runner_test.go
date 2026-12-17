package tool

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBrowserRunnerUsesScopedSessionOverUnixSocket(t *testing.T) {
	dir := t.TempDir()
	socket := filepath.Join(dir, "browser.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/v1/action" {
			http.NotFound(w, r)
			return
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Fatal(err)
		}
		session, _ := body["session"].(string)
		if session == "qa" || !strings.HasSuffix(session, "-qa") {
			t.Errorf("session was not scoped: %q", session)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"session":"internal","title":"fixture","elements":[]}`))
	})}
	go server.Serve(listener)
	t.Cleanup(func() {
		_ = server.Shutdown(context.Background())
		_ = listener.Close()
	})

	result, err := NewBrowserRunner(socket).Call(context.Background(), []byte(`{"action":"open","session":"qa","url":"https://example.test"}`), &ToolContext{
		WorkingDir:     filepath.Join(dir, "task"),
		AgentID:        "work#1",
		MaxOutputChars: 4096,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError || !strings.Contains(result.Flatten(), `"session":"qa"`) || !strings.Contains(result.Flatten(), `"title":"fixture"`) {
		t.Fatalf("unexpected browser result: error=%v content=%s", result.IsError, result.Flatten())
	}
}

func TestBrowserRunnerSavesScreenshotInsideTaskWorkspace(t *testing.T) {
	dir := t.TempDir()
	working := filepath.Join(dir, "task")
	if err := os.MkdirAll(working, 0o700); err != nil {
		t.Fatal(err)
	}
	socket := filepath.Join(dir, "browser.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	png := []byte("\x89PNG\r\n\x1a\nfixture")
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{
			"session":           "internal",
			"screenshot_base64": base64.StdEncoding.EncodeToString(png),
		})
	})}
	go server.Serve(listener)
	t.Cleanup(func() {
		_ = server.Shutdown(context.Background())
		_ = listener.Close()
	})

	result, err := NewBrowserRunner(socket).Call(context.Background(), []byte(`{"action":"screenshot","session":"qa","output_path":"evidence/page.png"}`), &ToolContext{WorkingDir: working})
	if err != nil {
		t.Fatal(err)
	}
	if result.IsError || !strings.Contains(result.Flatten(), `"screenshot_path":"evidence/page.png"`) {
		t.Fatalf("unexpected screenshot result: error=%v content=%s", result.IsError, result.Flatten())
	}
	got, err := os.ReadFile(filepath.Join(working, "evidence", "page.png"))
	if err != nil || string(got) != string(png) {
		t.Fatalf("screenshot not preserved: %q %v", got, err)
	}
}

func TestDefaultToolsAddsBrowserRunnerOnlyWhenConfigured(t *testing.T) {
	t.Setenv("ARTEX_TOOL_RUNNER_SOCKET", "")
	t.Setenv("ARTEX_BROWSER_RUNNER_SOCKET", "")
	for _, candidate := range DefaultTools() {
		if candidate.Name() == "BrowserRunner" {
			t.Fatal("browser runner present without socket configuration")
		}
	}
	t.Setenv("ARTEX_BROWSER_RUNNER_SOCKET", "/run/test-browser.sock")
	found := false
	for _, candidate := range DefaultTools() {
		found = found || candidate.Name() == "BrowserRunner"
	}
	if !found {
		t.Fatal("browser runner missing with socket configuration")
	}
}
