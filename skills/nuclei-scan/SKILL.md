---
name: nuclei-scan
description: Run bounded Nuclei scans with the bundled pinned templates and convert matches into independently verified facts or findings.
---

# Nuclei Scanning

Use Nuclei for breadth over known signatures on explicit in-scope targets. A template match is a lead, never a confirmed vulnerability by itself.

The isolated runner automatically uses `/opt/security-tools/nuclei-templates` when no template path is supplied and rejects external template paths. Do not update or download templates during a task.

## Hard Gates

1. If automated scanning is prohibited or the target rate limit cannot be honored, do not run Nuclei. Use a targeted manual request and record why the scan was skipped.
2. Exclude denial-of-service, intrusive, fuzzing, brute-force, headless, and out-of-band behavior unless explicitly authorized.
3. Disable update checks and external interaction. Do not use a public OAST service that leaks target data.
4. Set an explicit rate and concurrency suitable for the engagement; tool defaults are not a safety decision.
5. Use only concrete in-scope targets. Redirects or matches on other hosts do not expand authorization.

## Pass Design

Prefer small named passes over the entire library:

- Technology/fingerprint pass for candidate generation.
- Medium-and-higher safe baseline excluding dangerous tags.
- Technology-specific pass after a fingerprint.
- Single template ID for reproducing a known hypothesis.

Write JSONL output to the task workspace. Do not paste large raw scanner output into model context; summarize counts and inspect only the records needed for follow-up.

When input is a larger authorized URL list, use `httpx` first to remove unreachable entries and record redirects without silently accepting their destinations as scope. Nuclei remains bound to the resulting explicit in-scope targets.

Example argument shape for `PentestRunner` (adapt rate and target):

```text
tool=nuclei
args=["-u","https://in-scope.example","-severity","critical,high,medium","-etags","dos,intrusive,fuzz,brute-force","-rl","10","-c","2","-jsonl","-o","nuclei-safe.jsonl","-duc","-ni"]
```

Arguments are an array, not a shell command. Confirm the installed version's flags with `nuclei -help` if a flag is rejected; do not invent replacements.

## Triage and Reproduction

For each material match:

1. Confirm matched target, template ID, severity, request type, and scope.
2. Discard pure technology/version matches as vulnerability proof.
3. Reproduce independently using a controlled request through `PentestRunner` or recorded traffic.
4. Establish a negative control and demonstrated impact.
5. Record false positives and blockers as facts.
6. Use `report_finding` only after the normal finding gates pass; bind inspected traffic when available.

Never report a match hidden behind `401/403`, an unreachable callback, a version-only assertion, or an out-of-scope redirect as confirmed.

## Completion

Document policy decision, targets, selected tags/severities, rate/concurrency, output artifact, match counts, false positives, independently reproduced results, and template/runtime failures.
