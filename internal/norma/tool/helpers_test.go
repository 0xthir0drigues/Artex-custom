package tool

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolvePathAllowsDedicatedRunnerWorkspace(t *testing.T) {
	working := t.TempDir()
	shared := t.TempDir()
	t.Setenv("ARTEX_TOOL_RUNNER_SHARED_WORKSPACE", shared)

	target := filepath.Join(shared, "scripts", "probe.py")
	got, err := resolvePath(&ToolContext{WorkingDir: working}, target)
	if err != nil || got != target {
		t.Fatalf("resolve shared path = %q, %v; want %q", got, err, target)
	}
}

func TestResolvePathRunnerWorkspaceDoesNotBroadenOtherPaths(t *testing.T) {
	working := t.TempDir()
	shared := t.TempDir()
	outside := t.TempDir()
	t.Setenv("ARTEX_TOOL_RUNNER_SHARED_WORKSPACE", shared)

	if _, err := resolvePath(&ToolContext{WorkingDir: working}, filepath.Join(outside, "secret")); err == nil {
		t.Fatal("path outside working and runner workspaces was allowed")
	}
}

func TestResolvePathRejectsSymlinkInsideRunnerWorkspace(t *testing.T) {
	working := t.TempDir()
	shared := t.TempDir()
	outside := t.TempDir()
	t.Setenv("ARTEX_TOOL_RUNNER_SHARED_WORKSPACE", shared)
	if err := os.Symlink(outside, filepath.Join(shared, "escape")); err != nil {
		t.Fatal(err)
	}

	if _, err := resolvePath(&ToolContext{WorkingDir: working}, filepath.Join(shared, "escape", "secret")); err == nil {
		t.Fatal("symlink escape inside runner workspace was allowed")
	}
}
