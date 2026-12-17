---
name: server-side-attacks
description: Assess SSRF, XXE, file handling, traversal, unsafe deserialization, and related server-side trust-boundary failures with bounded proofs.
---

# Server-Side Attack Surfaces

Test features where the server fetches, parses, stores, resolves, or executes attacker-influenced data. These paths can cross network and execution boundaries, so use the smallest proof and explicit stop conditions.

## Route by Prerequisite

| Surface | Required observation before testing |
|---|---|
| SSRF | A server-side URL/resource fetch or callback feature |
| XXE | Server-side XML parsing with attacker-controlled document content |
| Traversal/LFI | A filename/path/template/archive member used by the server |
| Upload | A file accepted and subsequently stored, parsed, or served |
| Deserialization | Evidence of a concrete serialized format and server-side decoder |
| Request ambiguity | A proxy/backend chain and evidence that intermediaries parse requests differently |

Do not test a class solely because a technology might support it.

## SSRF

1. Establish a normal external-fetch baseline using an operator-controlled endpoint when available.
2. Determine scheme, host, port, redirect, DNS, and URL-parser behavior independently.
3. Use a non-sensitive controlled destination to prove server-side origin. Do not target cloud metadata, localhost administration, or unrelated internal systems unless explicitly authorized.
4. For blind behavior, require an authorized callback/log source attributable to a unique marker. Timeout alone is insufficient.
5. Test allowlist/redirect/parser bypasses only after confirming a fetch and keep every destination in scope.

## XML External Entity Processing

- Confirm XML is processed server-side and locate the parser entry point.
- Prefer a harmless local constant or authorized callback that proves entity resolution without extracting secrets.
- Distinguish external entity resolution, XInclude, schema fetching, and generic parser errors.
- Do not use expansion payloads that risk memory or CPU exhaustion.

## File, Path, and Archive Handling

- Normalize platform-specific separators, encoding layers, archive paths, and canonicalization order one dimension at a time.
- Prove traversal with a known non-sensitive file or an operator-created marker; do not read credentials merely because traversal is suspected.
- For uploads, separate validation, storage location, content sniffing, parser behavior, direct serving, and execution.
- Never upload a web shell by default. A benign marker rendered or served in an unsafe context is usually sufficient.
- Avoid archive bombs, symlink overwrites, or files that affect other users.

## Unsafe Deserialization

1. Identify the exact format, language/runtime, transport, signing/encryption, and likely classpath or gadget prerequisites.
2. Validate tamper handling before attempting a gadget.
3. Use `ysoserial --list` only to inspect available chains. Generate a payload only for a confirmed compatible target and write it to a workspace file, never stdout.
4. Command-execution payloads require explicit authorization. Prefer a harmless deterministic marker and avoid reverse shells, persistence, credential access, or destructive commands.
5. A server error after modified bytes is not proof of unsafe deserialization.

## Request Smuggling and Proxy Ambiguity

This can affect availability and other users. Test only when explicitly authorized, at low volume, and with isolated self-referential markers. Require evidence of divergent parsing or response queue behavior; do not infer a finding from unusual status codes alone. Stop on instability.

## Evidence and Reporting

Evidence must identify the feature, baseline, controlled probe, observed boundary crossing, negative control, and minimum demonstrated impact. Record external callbacks with unique identifiers and timestamps. Redact unrelated file or internal response content.

Scanner templates create candidates only. Reproduce the exact behavior before `report_finding`. If the prerequisite is missing or impact cannot be safely proven, record the limitation as a fact.

## References

- OWASP WSTG 4.2, input validation and server-side testing: https://owasp.org/www-project-web-security-testing-guide/v42/
- OWASP API Security Top 10 2023, SSRF and unsafe API consumption: https://api-security.owasp.org/editions/2023/en/0x11-t10/
- OWASP Deserialization Cheat Sheet: https://cheatsheetseries.owasp.org/cheatsheets/Deserialization_Cheat_Sheet.html
