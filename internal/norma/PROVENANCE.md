# Embedded Norma source

This directory contains the production packages required by Artex from
`github.com/Autumn-27/norma` version `v0.4.3`. The source is embedded so normal
Artex dependency resolution does not download code from that GitHub account.

The exact module archive was obtained as inert data from the official Go module
proxy and checked against the public Go checksum database before inspection:

- Module: `github.com/Autumn-27/norma v0.4.3`
- Go module sum: `h1:DnmOhJPL6OZSMnCVYO5Ujh4yVINuDarEickVi9jx1hI=`
- Go module file sum: `h1:BudWrf7iHl96FgHqFr/HwN3mKYmGjJDt+xL2ZHXfFZw=`
- Downloaded ZIP SHA-256: `fd6e096f5ee5399b51d26fb6c3b7a43c04b5dd43bb1807dc1fe676d63e24f720`
- Downloaded `.mod` SHA-256: `3721aa4d823d97a3d07f791eb445b43afdc3e72b0dfff4a858065ad46daa318b`

The embedded copy excludes the upstream command, examples, tests, README, and
module metadata. Internal imports were rewritten to the local Artex module.

Security changes made during embedding:

- Removed automatic global installation of `@vscode/ripgrep` through npm.
  Search now uses an existing `rg` binary or the pure-Go fallback.
- Removed the option to disable TLS certificate validation.
- Removed the network client's silent direct-connection fallback, so a configured
  proxy cannot be bypassed after a proxy error.
- Removed Windows process, PowerShell, launcher, and PTY compatibility. Embedded
  process management now targets Linux explicitly.

Static inspection found no `init` functions, cgo, `unsafe`, `go:generate`, plugin
loading, encoded payloads, embedded executables, or package-import side effects.
The library intentionally contains permission-gated shell, PTY, MCP subprocess,
filesystem, and network tools; those are explicit Artex capabilities rather than
automatic dependency-install behavior.

The upstream module archive did not contain a license file. This provenance note
does not make a licensing determination.
