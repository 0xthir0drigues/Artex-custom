---
name: attack-surface-recon
description: Map authorized domains, addresses, ports, services, web surfaces, and trust boundaries with passive-first, evidence-driven reconnaissance.
---

# Attack Surface Reconnaissance

Produce a verified, deduplicated asset map suitable for later testing. Discovery is not proof of vulnerability, and a discovered asset is not automatically authorized.

Use `engagement-safety` first when scope or impact limits are unclear. Use `api-recon` for deep frontend/API route extraction after identifying a web application.

## Inputs and Invariants

- Begin from explicit task scope, not organization name guesses.
- Treat DNS answers, redirects, certificate names, WHOIS data, search results, and scanner output as untrusted observations.
- Keep `observed`, `inferred`, and `unverified` states distinct.
- Never report a version banner or scanner match as a confirmed vulnerability.

## Workflow

### 1. Establish Seeds

Normalize exact domains, subdomains, IPs, CIDRs, URLs, and known services. Record origin and scope status for every seed. Do not reduce a named subdomain to a root-domain authorization.

### 2. Passive Enumeration

Choose only methods relevant to the seed:

- Use `bbot` when multi-source correlation materially reduces missed assets. Start with explicitly selected passive modules and follow `bbot-recon`; the runner forbids runtime module installation.
- Use `subfinder`, `amass`, DNS tools, certificate evidence, and registration data as complementary sources. Preserve which source produced each candidate.

- Registration and ownership: `whois`.
- DNS records and delegation: `dig`, `host`, `nslookup`.
- Passive subdomains: `subfinder`; `amass` only in an appropriate passive mode unless active enumeration is permitted.
- Public search: `web_search` for indexed hosts, documentation, exposed portals, and technology clues.

Normalize case, trailing dots, IPv4/IPv6 forms, default ports, and URL schemes before deduplication. Preserve conflicting answers with timestamps rather than choosing one silently.

### 3. Validate Attribution and Scope

For each candidate, determine:

- How it was related to an authorized seed.
- Whether probing it is authorized.
- Whether it resolves to shared CDN/SaaS/hosting infrastructure.
- Whether it is live now or only historical.

Insert verified assets with `insert_assets`. Record out-of-scope candidates as facts without connecting to them.

### 4. Active Host and Port Discovery

Use the least intrusive method that answers the question:

- Prefer targeted `nmap -sT` checks over broad scans when likely ports are known.
- Use service/version detection only on confirmed open ports and limit scripts to those needed.
- UDP scanning, privileged/raw modes, `masscan`, and high packet rates are elevated-impact activities. Use them only when explicitly allowed and constrain targets and rates.
- Lack of ping response is not evidence that a host is down. Validate through authorized service probes when appropriate.

Retain tool command, target set, timing, exit status, and the decisive output lines.

### 5. Service and Web Mapping

- Confirm ambiguous services through protocol-aware interaction rather than trusting a port number.
- Inspect TLS with `openssl` or `testssl`; separate certificate identity from service ownership.
- For HTTP(S), record status, title, redirect chain, server/technology hints, virtual host, authentication boundary, and representative response fingerprint.
- Use `httpx` for bounded bulk HTTP validation and metadata, then manually validate decisive observations. Use `katana` only after an application is confirmed in scope, with explicit depth, concurrency, and output limits.
- Use `whatweb` and `wafw00f` as hints. Validate material conclusions directly.
- Directory or virtual-host discovery (`feroxbuster`, `dirsearch`, `gobuster`, `ffuf`) requires a bounded wordlist, conservative rate, and exclusion of destructive paths.
- The pinned curated lists are under `/opt/security-tools/wordlists/` (`common.txt`, `subdomains.txt`, `params.txt`, and `api.txt`). Select the smallest relevant list; do not download lists during a campaign.

### 6. Build the Map

Relate assets without collapsing them:

`root domain -> subdomain -> IP -> port/service -> application -> endpoint/API`

Record shared IPs, aliases, reverse proxies, redirect targets, load-balanced answers, and separate environments. Do not claim that two hosts are the same application solely because they share an IP or certificate.

## Evidence and Exit Criteria

Reconnaissance is complete for the assigned scope when:

- Every seed has a documented resolution/availability result or a clear blocker.
- Candidate assets are deduplicated and marked in-scope, out-of-scope, or unresolved.
- Open ports have a protocol-level confidence state.
- Web applications and APIs are registered for follow-on testing.
- Commands, timestamps, and limitations are retained.
- No finding was created solely from enumeration or product/version identification.

## References

- OWASP WSTG 4.2, information gathering: https://owasp.org/www-project-web-security-testing-guide/v42/4-Web_Application_Security_Testing/01-Information_Gathering/
- NIST SP 800-115, network discovery and service identification: https://csrc.nist.gov/pubs/sp/800/115/final
