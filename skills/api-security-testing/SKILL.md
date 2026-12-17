---
name: api-security-testing
description: Test REST, GraphQL, WebSocket, SOAP, and other authorized APIs for authentication, authorization, validation, business-flow, and configuration weaknesses.
---

# API Security Testing

Turn an API inventory into stateful, identity-aware security tests. Use `api-recon` first when endpoints, methods, parameters, or frontend-triggered calls are not yet mapped.

## Model the API

For each operation record:

- Protocol, host, version, method/operation, content type, and transport.
- Authentication mechanism, scopes, role/tenant, and session/token lifecycle.
- Object identifiers, readable/writable properties, state transitions, and side effects.
- Pagination, filtering, batching, upload, webhook/callback, and asynchronous behavior.
- Source of truth: observed traffic, published schema, client bundle, documentation, or inference.

Do not invent undocumented fields. Validate candidate operations with low-impact requests.

## Test Order

### 1. Inventory and Baseline

Identify active and legacy versions, documentation/schema endpoints, alternate hosts, GraphQL operations, and WebSocket handshakes. Capture one successful or expected-denial baseline per operation and identity.

For bounded discovery, use `katana` against an already authorized application or `kiterunner` in `brute` mode with `/opt/security-tools/wordlists/api.txt`. Kiterunner is an active, potentially noisy probe: set conservative concurrency, validate method safety, and do not use its runtime Assetnote download option. The runner replaces Kiterunner's hidden `x-forwarded-for: 127.0.0.1` default unless an explicit header is supplied; add trust-boundary headers only as a deliberate, recorded test. A discovered route is only a candidate until reproduced.

### 2. Authentication

Test missing, malformed, expired, revoked, wrong-audience, wrong-issuer, and cross-environment credentials only with supplied test material. Verify server behavior; token contents alone are not proof.

Use `jwt-tool` for offline token inspection and narrowly controlled JWT mutations when they answer a specific hypothesis. Never treat decoded claims as proof that the server accepts them, and do not use external JWKS/callback services that disclose target material. The runner rejects jwt_tool's proxy-bypass option; confirm acceptance with a matched baseline request through normal capture controls.

### 3. Authorization

- BOLA: replace one object identifier across controlled users/tenants.
- BFLA: invoke a privileged operation as a lower role.
- Property authorization: compare response fields and attempt one sensitive writable property.
- Batch/GraphQL aliases: ensure each object and operation is authorized independently.

Use a valid baseline plus a matched unauthorized control. Stop after minimum proof of another identity's data or action.

### 4. Validation and State

Test types, nullability, duplicate keys, unknown properties, content-type handling, method overrides, mass assignment, replay, idempotency, and invalid state transitions. Change one dimension at a time and verify persistent state through an independent read when safe.

### 5. Resource and Business-Flow Controls

Check documented limits using small stepped increases. Do not perform denial-of-service, unbounded queries, large uploads, expensive GraphQL nesting, broad batch requests, or cost-generating actions against production unless expressly authorized for a test window. A missing header is not proof of missing enforcement.

Test sensitive workflows for per-user limits, anti-automation, ordering, race/idempotency, and economic abuse with test accounts and reversible actions. Distinguish technical authorization from business-policy expectations.

For rate-limit trust boundaries, compare only a few controlled requests using path normalization or proxy-identity headers such as `X-Forwarded-For`. The finding is the proven bypass mechanism, not high-volume exhaustion. Never scale a bypass into load.

### 6. Protocol-Specific Checks

- REST: versioning, object/property authorization, content negotiation, method handling, caching.
- GraphQL: schema exposure according to policy, resolver authorization, aliases/batching, depth/complexity controls, field-level leakage.
- WebSocket: handshake authentication, origin enforcement, subscription/topic authorization, message-level validation, session revocation.
- SOAP: WSDL/service inventory, operation authorization, XML parser behavior, schema validation, SOAPAction routing, and response-field exposure. Do not assume generic XML acceptance is SOAP support.
- gRPC/gRPC-Web: reflection exposure, metadata authentication, message-field authorization, streaming limits. If tooling cannot exercise the protocol, state the limitation rather than simulating a result.
- Webhooks: destination validation, signing, replay protection, event authorization, and secret rotation.

### 7. Configuration and Downstream Trust

Evaluate CORS in browser context, TLS, verbose errors, cache behavior, debug/schema exposure, deprecated versions, and unsafe consumption of upstream API data. Do not report permissive-looking configuration without a demonstrated security consequence or a clearly violated requirement.

## Evidence Contract

Retain sanitized baseline/proof requests and responses, identity/role context, object ownership, expected versus actual result, and independent reproduction. Bind only traffic that was inspected and supports the conclusion.

Group endpoints under one root-cause finding when the same missing control and remediation apply; list affected operations as evidence. Record unverified schema or scanner results as facts.

Preserve a replayable request or workspace artifact for every confirmed issue and state whether it is safe to rerun or depends on one-shot state/nonces. This is the handoff to `retest-and-cleanup`.

## References

- OWASP API Security Top 10 2023: https://api-security.owasp.org/editions/2023/en/0x11-t10/
- OWASP WSTG API Testing: https://wstg.owasp.org/latest/16-API_Testing/
- OWASP ASVS: https://owasp.org/www-project-application-security-verification-standard/
