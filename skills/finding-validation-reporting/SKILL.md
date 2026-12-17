---
name: finding-validation-reporting
description: Validate candidate vulnerabilities, distinguish facts from findings, preserve exact evidence, assign severity, and produce reproducible platform reports.
---

# Finding Validation and Reporting

Keep the receipts. A candidate, scanner match, version/CVE association, unusual response, source-code sink, or target claim is not a confirmed vulnerability until the relevant behavior is reproduced with evidence.

## Route the Observation

| Observation | Destination |
|---|---|
| New host, service, endpoint, parameter, credential reference | `insert_assets` |
| Recon result, negative result, hypothesis, fingerprint, blocked path | `record_fact` |
| Reproducible vulnerability or verified security-relevant observation | `report_finding` |

Use `informational` only for a verified security observation with evidence when exploitability or direct impact was not demonstrated. Ordinary banners, public metadata, scanner matches, and unverified suspicions remain facts/assets.

## Confirmation Gates

A candidate must pass all applicable gates:

1. **Authorized:** target, identity, action, and impact fall inside scope and constraints.
2. **Reachable:** the tested production path or deployed configuration is actually reachable.
3. **Controlled:** attacker-influenced input or identity reaches the relevant security decision/sink.
4. **Behavioral:** the security boundary was crossed or a required control was observably absent.
5. **Reproducible:** matched controls and a second run/path rule out transient, cache, WAF, or measurement artifacts.
6. **Impactful or security-relevant:** evidence supports the stated consequence; severity does not exceed the demonstrated context.

When a gate cannot be satisfied, record a fact with the hypothesis, evidence, counterevidence, and blocker. Do not force a finding to complete a goal.

## Evidence Package

Keep evidence minimal, exact, and attributable:

- Target asset and identity/role used.
- Preconditions and baseline.
- Exact request, command, or action.
- Decisive response/output lines and observed state.
- Negative control or independent verification.
- Timestamp and tool/job/traffic identifiers when available.
- Counterevidence and limitations.

Do not fabricate or guess traffic IDs, requests, responses, CVEs, versions, quotes, or output. Redact secrets and unrelated personal/customer data without removing the bytes needed to understand the proof.

## HTTP Traffic Binding

1. Use `traffic_search` only to locate candidates.
2. Inspect the exact request and response with `traffic_get`; retrieve large bodies with `traffic_blob` when required.
3. Confirm that each exchange belongs to this vulnerability. Host and timestamp alone are not sufficient.
4. Bind real IDs in reproduction order with roles:
   - `baseline`: expected normal behavior.
   - `proof`: exchange demonstrating the issue.
   - `verification`: independent reproduction/control.
   - `supporting`: relevant context that is not the primary proof.
5. Use the standalone `finding_id` for `bind_finding_traffic` and `get_finding_traffic`. Preserve the separate exploration `finding_node_id` expected by `update_finding_report`.
6. Re-read `get_finding_traffic` and pass the returned `evidence_version` when updating the report. On conflict, refetch and regenerate; do not guess a version.

Traffic is optional for TCP/non-HTTP findings or when no capture exists. Preserve command output and explain the absence. Never reprobe solely to manufacture a binding.

## Severity

Base severity on demonstrated impact in the assessed environment, including confidentiality, integrity, availability, required privileges/user interaction, scope/tenant crossing, exploit reliability, and compensating controls.

- `critical`: demonstrated systemic compromise or equivalent exceptional impact with realistic prerequisites.
- `high`: demonstrated major compromise of sensitive data, privileged capability, or critical control.
- `medium`: demonstrated meaningful but constrained impact.
- `low`: demonstrated limited impact or strongly constrained exploitation.
- `informational`: verified security-relevant condition without demonstrated exploitability/direct impact.

Do not raise severity because a generic worst case is theoretically imaginable. CVSS may support communication but does not replace the observed business context.

## Report Structure

Write one root-cause report when affected instances share the same control failure and remediation; enumerate affected assets/operations. Separate findings when prerequisites, impact, ownership, or remediation differ.

Include:

1. Summary and affected assets.
2. Preconditions and authorization context.
3. Reproduction steps.
4. Expected versus actual behavior.
5. Evidence/PoC.
6. Demonstrated impact and severity rationale.
7. Root cause when supported.
8. Remediation and a safe retest plan.
9. Limitations/counterevidence.

For informational findings, describe the verified observation and relevance without claiming exploitation.

## Completion

- Finding was checked against existing records for duplication.
- Every claim is traceable to evidence actually observed.
- Evidence identifiers and finding/node identifiers are not confused.
- A report exists, or the evidence clearly states why only a fact was recorded.
- Goal proof uses an actual fact/finding that satisfies the goal, not the agent's own assertion.

## References

- OWASP WSTG 4.2, reporting guidance: https://owasp.org/www-project-web-security-testing-guide/v42/5-Reporting/
- NIST SP 800-115, analysis, mitigation, and reporting: https://csrc.nist.gov/pubs/sp/800/115/final
- FIRST CVSS: https://www.first.org/cvss/
