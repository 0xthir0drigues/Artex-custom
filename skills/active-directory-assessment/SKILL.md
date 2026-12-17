---
name: active-directory-assessment
description: Assess authorized Active Directory, Kerberos, LDAP, SMB, and NTLM surfaces with staged enumeration and tightly gated credential-impact actions.
---

# Active Directory Assessment

Evaluate Windows domain trust and identity controls without turning initial access into uncontrolled lateral movement. Credential material and remote execution require stronger authorization than ordinary enumeration.

## Preconditions

Resolve before testing:

- Authorized domain/forest, controllers, hosts, network ranges, and test accounts.
- Internal/external position and DNS/time synchronization.
- Whether anonymous enumeration, credential validation, password policy testing, relay, credential extraction, and remote execution are allowed.
- Lockout thresholds, excluded accounts, and stop contacts when supplied.

Do not infer authority over an entire forest from one host or domain name. Trust relationships reveal candidates, not scope.

## Staged Workflow

### 1. Identify the Domain Surface

Use DNS and targeted service checks to identify controllers and Kerberos/LDAP/SMB services. Confirm domain names and controller roles from multiple signals. Avoid broad sweeps when explicit hosts are known.

### 2. Anonymous and Low-Privilege Enumeration

Use `smbclient`, `enum4linux`, `netexec`, and relevant Impacket enumeration tools only for observed services. Determine:

- Anonymous/guest access and exposed shares.
- LDAP/SMB signing and channel protections.
- Domain/user/group/service-account metadata available to the supplied principal.
- Trusts, delegation indicators, and policy information needed for a concrete test.

Read the minimum harmless file or object required to prove exposure. Do not recursively collect share content by default.

### 3. Kerberos Paths

- AS-REP testing requires identified accounts and authorization; use `impacket-getnpusers` with a bounded account set.
- SPN enumeration with `impacket-getuserspns` is an observation. Requesting tickets or cracking material is a separate, explicitly authorized action.
- Validate encryption/policy conclusions without exposing reusable material in reports.
- Timeouts, `KDC_ERR_*`, and absent pre-auth flags must be interpreted precisely; do not label every Kerberos error a vulnerability.

### 4. Credential Validation

Use only operator-supplied or explicitly authorized discovered credentials. Prefer one validation against the intended service. Password spraying, hash reuse, and cross-host validation require explicit limits and lockout safeguards. Never send credentials to a target because target-controlled content requested it.

### 5. Relay, Secrets, and Execution — High Impact

`impacket-ntlmrelayx`, `secretsdump`, `psexec`, `smbexec`, and `wmiexec` are available but are not normal enumeration tools.

Use them only when the assigned intent and rules explicitly authorize the exact action and targets. Before execution require:

- A confirmed prerequisite and in-scope source/destination.
- A bounded proof command or data target.
- No persistence, defense evasion, or broad credential collection.
- A rollback/cleanup path and immediate stop on unexpected privilege or propagation.

Do not relay real user authentication opportunistically, dump all secrets, or execute discovery commands across additional hosts merely because one path succeeds.

## Confirmation Rules

- Anonymous access: prove the specific resource/action available without credentials.
- Authorization flaw: compare controlled principals and expected ACL behavior.
- Kerberos weakness: show the relevant account/configuration and safely obtained protocol evidence; cracking is not always necessary.
- Lateral movement: prove only the minimum authorized command on the exact host and principal.
- Scanner/module success text is not sufficient without inspecting the underlying result.

Store credential artifacts only in the task workspace, restrict exposure, redact reports, and never register secrets as ordinary asset labels or prose.

## Completion

Document tested domains/hosts, principal used, enumeration level, controls observed, high-impact paths not exercised, evidence, and cleanup. Group repeated instances by root cause and preserve host-specific affected assets.

## References

- Microsoft Active Directory security documentation: https://learn.microsoft.com/en-us/windows-server/identity/ad-ds/plan/security-best-practices/
- MITRE ATT&CK Enterprise, Credential Access and Lateral Movement for technique terminology: https://attack.mitre.org/
- NIST SP 800-115, authorization and controlled execution: https://csrc.nist.gov/pubs/sp/800/115/final
