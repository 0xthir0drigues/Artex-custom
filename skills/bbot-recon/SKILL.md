---
name: bbot-recon
description: Orchestrate authorized attack-surface reconnaissance with BBOT while preserving scope, evidence provenance, and the runner's pinned dependency boundary.
---

# BBOT Reconnaissance

Use BBOT when several reconnaissance sources must be correlated around explicit domain, IP, or URL seeds. Use `attack-surface-recon` for the broader evidence model and scope decisions. BBOT output is discovery evidence, not vulnerability proof.

## Runner Contract

- Invoke BBOT through `PentestRunner` with `tool=bbot`; do not install BBOT or modules during a task.
- The image contains BBOT 3.1.0 with hashed Python dependencies. The runner adds `--no-deps` and rejects dependency-install flags.
- A module that reports a missing dependency is unavailable in this image. Record the limitation and use another installed tool; do not bypass the guard with `pip3`, shell commands, or a downloaded module.
- Keep output in the task workspace. Prefer JSON output for correlation and retain the scan command, preset/modules, seeds, start time, and failures.

## Safe Progression

1. Normalize exact authorized seeds. Never use an organization name alone as scope.
2. List modules for the installed version, select explicit passive modules, and use a conservative target boundary. BBOT 3.1.0 does not ship a generic preset named `passive`; do not invent one.
3. Review discovered domains, addresses, and redirect destinations before any active pass. Discovery does not expand authorization.
4. Enable active web/DNS modules only when the engagement permits their traffic and the module's behavior is understood.
5. Validate useful candidates with the dedicated installed tool: `httpx` for HTTP reachability, `katana` for bounded crawling, DNS tools for records, and `nmap` for approved service checks.
6. Deduplicate and label every result as observed, inferred, out-of-scope, or unresolved before adding assets.

Use explicit module names or a known preset rather than a broad opaque scan. Check `bbot --help` or `bbot --list-modules` through the runner when selecting flags for the installed version.

## Evidence Gate

Preserve source module, raw value, parent seed, timestamp, scope decision, and validation result. Do not create a finding from a BBOT event, technology match, DNS record, or speculative relationship alone.
