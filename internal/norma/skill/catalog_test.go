package skill

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// TestShippedSkillMetadata prevents malformed SKILL.md frontmatter from silently
// degrading to a directory-name fallback with an empty discovery description.
func TestShippedSkillMetadata(t *testing.T) {
	_, current, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("resolve test source path")
	}
	root := filepath.Clean(filepath.Join(filepath.Dir(current), "..", "..", "..", "skills"))
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		path := filepath.Join(root, entry.Name(), "SKILL.md")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Errorf("%s: %v", path, err)
			continue
		}
		if !strings.HasPrefix(string(data), "---\n") {
			t.Errorf("%s: missing YAML frontmatter", path)
			continue
		}
		sk := parse(string(data))
		if sk.Name != entry.Name() {
			t.Errorf("%s: name=%q, want directory name %q", path, sk.Name, entry.Name())
		}
		if strings.TrimSpace(sk.Description) == "" {
			t.Errorf("%s: empty description", path)
		}
		if strings.TrimSpace(sk.Instructions) == "" {
			t.Errorf("%s: empty instructions", path)
		}
		if entry.Name() == "scopesentry" && (len(sk.MCPs) != 1 || sk.MCPs[0] != "scopesentry") {
			t.Errorf("%s: mcps=%v, want [scopesentry]", path, sk.MCPs)
		}
	}
}
