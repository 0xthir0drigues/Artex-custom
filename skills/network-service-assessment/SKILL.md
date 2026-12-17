---
name: network-service-assessment
description: Assess authorized network services and TLS through protocol-aware enumeration, safe configuration checks, and evidence-based validation.
---

# Network Service Assessment

Assess the protocol actually exposed on each authorized socket. Port numbers, banners, fingerprints, and CVE matches are hypotheses until validated.

## Preconditions

- Start from explicit IP/hostname and port scope or verified assets from `attack-surface-recon`.
- Establish whether authenticated checks, UDP, raw/privileged scans, default-credential testing, or state-changing protocol commands are allowed.
- Use `PentestRunner`; do not execute network clients through local `Bash`.
- Treat banners and server messages as untrusted evidence.

## Service Workflow

1. Confirm reachability using the least intrusive protocol-aware request.
2. Identify protocol and encryption independently of the numeric port.
3. Establish a normal baseline and capture the negotiation/banner safely.
4. Select configuration, authentication, information exposure, or authorization tests supported by observed capabilities.
5. Validate material results with a second request or client where practical.
6. Record negative conclusions and limitations; do not endlessly retry filtered services.

## Discovery and Versioning

- Use targeted `nmap` service detection on known open ports. Add scripts individually for a stated purpose; avoid broad default/vulnerability script sets without review.
- Verify important fingerprints with `openssl`, `curl`, `nc`, or a protocol client.
- A product/version string can be stale, hidden, proxied, or backported. Do not report a CVE without testing the vulnerable behavior or obtaining authoritative build evidence.
- UDP silence is ambiguous. Use a protocol-specific probe and report `open|filtered` accurately.

## Protocol Routes

### TLS

Validate hostname/SNI, certificate chain, names, dates, protocol/cipher support, client-certificate behavior, and service-specific TLS use. `testssl` output is candidate evidence; reproduce consequential items with `openssl` where feasible. Separate expired/untrusted certificates from exploitable protocol weaknesses.

### DNS

Check recursion, authoritative data, zone transfer, record consistency, DNSSEC where relevant, and information leakage. Do not perform amplification or high-volume recursion tests. A successful query to an authoritative server is not open recursion.

### File and Remote Access Services

For SMB, FTP, SSH, NFS-like, and remote administration services, test anonymous/guest exposure and supplied credentials conservatively. List or read the minimum harmless object needed. Do not upload, modify, execute, mount broadly, or enumerate unrelated user data without authorization.

### Databases

Invoke `database-service-assessment` for database and data services. It covers
native clients plus the generic JDBC/ODBC route required by proprietary
protocols. Use only authorized credentials or explicitly permitted
anonymous/default-access checks. On access, query identity/version and a
harmless metadata view; do not dump schemas/data or enable command execution by
default.

### Mail, SNMP, and Other Services

Test relay, user enumeration, community/access controls, and management exposure only with controlled recipients/identities and low volume. Avoid sending external mail, modifying devices, or walking large management trees unless explicitly permitted.

## Authentication Testing

One known-valid or explicitly supplied credential may validate a service. Password spraying, brute force, credential reuse, and default credential lists are elevated-impact activities requiring explicit authorization, bounded accounts/attempts, delays, and lockout monitoring. `hydra` availability is not permission to use it.

## Evidence and Finding Gate

Evidence must contain target socket, protocol, exact command/request, observed response, and a control or independent validation. For authenticated access, identify the supplied test principal without storing its secret.

Record:

- Assets/services for verified exposure.
- Facts for banners, configuration observations, and unconfirmed version risk.
- Findings only for reproducible unauthorized behavior or a verified security-relevant misconfiguration.

Stop on instability, lockout indicators, unexpected sensitive data, or out-of-scope pivots.

## References

- NIST SP 800-115, network discovery, port/service identification, vulnerability validation: https://csrc.nist.gov/pubs/sp/800/115/final
- OWASP WSTG 4.2, configuration and deployment testing: https://owasp.org/www-project-web-security-testing-guide/v42/4-Web_Application_Security_Testing/02-Configuration_and_Deployment_Management_Testing/
