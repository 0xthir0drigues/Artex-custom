package agent

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	actool "artex.local/artex/internal/norma/tool"
)

var internalIdentityPattern = regexp.MustCompile(`(?i)(^|[^a-z0-9])(artex|norma)([^a-z0-9]|$)`)

func TestCodeOwnedModelContextDoesNotRevealPlatformIdentity(t *testing.T) {
	t.Setenv("ARTEX_TOOL_RUNNER_SHARED_WORKSPACE", "/workspace/shared")
	contexts := map[string]string{
		"planner prompt":       plannerDefaultTmpl,
		"worker prompt":        workerDefaultTmpl,
		"main-agent prompt":    mainAgentDefaultTmpl,
		"untrusted boundary":   untrustedContentSpec(),
		"worker runtime tail":  workerSystem("http://capture-proxy:8788", "/workspace/private/ca.pem", "/workspace/runtime-data", "/workspace/runtime-data/tasks/8/i1005"),
		"planner runtime tail": plannerSystem("goal", "/workspace/runtime-data", "/workspace/runtime-data/tasks/8"),
	}
	for _, candidate := range append(actool.DefaultTools(), actool.NewPentestRunner("/run/tool-runner/runner.sock"), actool.NewBrowserRunner("/run/browser-runner/runner.sock")) {
		contexts["tool "+candidate.Name()] = candidate.Description() + "\n" + candidate.Prompt()
	}
	for name, text := range contexts {
		assertNoInternalIdentity(t, name, text)
	}

	err := filepath.WalkDir("../skills", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".md") {
			return nil
		}
		content, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		assertNoInternalIdentity(t, path, string(content))
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func assertNoInternalIdentity(t *testing.T, source, text string) {
	t.Helper()
	if match := internalIdentityPattern.FindString(text); match != "" {
		t.Fatalf("%s exposes an internal identity token %q", source, match)
	}
}
