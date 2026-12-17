package agent

import (
	"log"
	"path/filepath"

	"artex.local/artex/internal/norma/agentcore"
	"artex.local/artex/internal/norma/noaadapter"
)

// noaWarn returns a diagnostics sink tagging non-fatal noa messages with the
// session, routed through the package logger (agents have no per-instance one).
func noaWarn(session string) func(string) {
	return func(msg string) { log.Printf("[noa] %s: %s", session, msg) }
}

// noa is the model-driven context-compression mechanism introduced by norma
// v0.4.0. It is an experimental feature controlled by a system setting. It is
// mutually exclusive with built-in compaction: noaadapter.Enable is the single
// entry point that installs the compactor, compression tool, and three persistent
// prompt segments. If it is not called, built-in compaction continues normally.
// Each agent receives a noaEnabledFn resolver that is read once per run, so a
// setting change affects later runs without requiring the agent to be rebuilt.

// enableNoa adds noa to opts when the resolver reports that it is enabled.
// archiveRoot is the base directory for persisted source text. All agents store
// archives under <workDir>/noa rather than scattering them across task or intent
// directories. sessionID names a globally unique archive subdirectory.
//
// Because noa is experimental, setup failures must not interrupt the actual
// task. Errors are sent to onWarn and execution falls back to built-in compaction.
// On success, opts.Compaction is cleared to avoid agentcore warning about two
// context managers being configured at the same time.
func enableNoa(opts *agentcore.Options, enabled func() bool, archiveRoot, sessionID string, onWarn func(string)) {
	if enabled == nil || !enabled() {
		return
	}
	if opts.OnWarn == nil {
		opts.OnWarn = onWarn
	}
	if err := noaadapter.Enable(opts, noaadapter.Options{
		ArchiveBaseDir: filepath.Join(archiveRoot, "noa"),
		SessionID:      sessionID,
		OnWarn:         onWarn,
	}); err != nil {
		if onWarn != nil {
			onWarn("failed to enable noa compression; falling back to built-in compaction: " + err.Error())
		}
		return
	}
	// Compactor supersedes Compaction; clear the latter explicitly.
	opts.Compaction = nil
}
