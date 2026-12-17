---
name: web-auth-authorization
description: Test web authentication, session management, account recovery, and object/function authorization using controlled identity comparisons.
---

# Web Authentication and Authorization

Determine whether identities are established, maintained, recovered, and authorized correctly. Prefer controlled comparisons over large payload sets.

## Preconditions

- Confirm the exact application and roles/accounts supplied for testing.
- Reuse operator-provided sessions securely; do not invent, guess, or obtain credentials from unrelated systems.
- Tests requiring two users, multiple roles, MFA devices, email/SMS access, or administrator functions are blocked unless those prerequisites exist.
- Password spraying, credential stuffing, lockout testing, and attempts against real third-party identity providers require explicit authorization and strict limits.

## Build an Identity Matrix

Record each available principal without exposing secrets:

| Principal | Authentication state | Role/tenant | Expected access |
|---|---|---|---|
| Anonymous | none | none | public only |
| User A | authenticated | role/tenant A | own objects |
| User B | authenticated | role/tenant B | own objects |
| Privileged | authenticated | elevated role | documented administrative functions |

Keep browser sessions isolated. Verify which cookie/token actually controls identity; UI visibility alone is not authorization evidence.

## Authentication Tests

Select relevant paths:

1. Enumerate login, logout, registration, invitation, recovery, MFA, SSO callback, refresh, and device/session management flows.
2. Compare success and failure responses without generating excessive attempts. Look for account enumeration only when a stable, repeatable difference exists.
3. Verify recovery tokens for entropy indicators, expiration, single use, account binding, and invalidation after use. Do not consume a real user's token without authorization.
4. Test MFA state transitions and recovery paths; never treat the presence of an MFA screen as proof of enforcement.
5. For federated authentication, validate state/nonce, redirect URI binding, issuer/audience, and account-linking behavior using only the authorized client and identity provider.

## Session Tests

- Compare identifiers before and after authentication and privilege changes for fixation.
- Verify logout and password-reset invalidation using the same session in a controlled replay.
- Check cookie scope and security attributes, but classify missing attributes according to demonstrated exposure and context.
- Test refresh/access token separation, expiration, revocation, audience, issuer, and tenant binding.
- Do not decode a JWT and assume its claims are trusted; verify server behavior with a safely modified token only when token-tampering tests are authorized.

## Authorization Tests

Use a baseline request known to succeed, then change **one authorization dimension at a time**:

1. Object: replace an object identifier with one belonging to another supplied test account.
2. Function: invoke the same endpoint using a lower-privileged account.
3. Property: request or modify sensitive fields not exposed to that role.
4. Tenant: replay across supplied tenant contexts.
5. State: repeat access after logout, role removal, invitation expiry, or object deletion when safe.

Test read and write separately. A hidden button is not protection; a `403` on one method does not prove another method or alternate endpoint is protected.

## Confirmation Rules

A confirmed authorization finding requires:

- A valid baseline showing expected ownership/role behavior.
- A controlled cross-identity or cross-role request.
- A response or state observation proving unauthorized read/action.
- Reproduction that rules out caching, stale UI, public data, or intended sharing.

Do not over-collect another user's data. Stop after the minimum record or non-sensitive marker proves impact. Record suspected issues as inferred facts if the identity matrix is incomplete.

## Completion

Document flows tested, identity matrix, negative controls, confirmed boundaries, blocked tests, and session cleanup. Record each distinct root cause once; do not create separate findings for every affected object unless remediation differs.

## References

- OWASP WSTG 4.2, identity/authentication/authorization/session testing: https://owasp.org/www-project-web-security-testing-guide/v42/
- OWASP ASVS, authentication, session management, and access control requirements: https://owasp.org/www-project-application-security-verification-standard/
- OWASP API Security Top 10 2023, API1/API2/API3/API5: https://api-security.owasp.org/editions/2023/en/0x11-t10/
