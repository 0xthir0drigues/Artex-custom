---
name: cloud-container-assessment
description: Assess authorized cloud, container, and Kubernetes identities, exposed control planes, storage, workloads, and trust boundaries without broadening tenancy scope.
---

# Cloud, Container, and Kubernetes Assessment

Model identity and tenancy before testing. A public hostname, cloud IP, registry reference, account identifier, cluster name, or discovered credential does not authorize the surrounding provider account or other tenants.

## Preconditions

- Record authorized providers, accounts/subscriptions/projects, regions, clusters, registries, namespaces, workloads, and test identities.
- Determine whether the view is unauthenticated external, workload-local, or credentialed control-plane review.
- Establish allowed read/write actions and cost/resource limits.
- Do not install or invoke provider tooling unless its exact version and source are reviewed; if required tooling is absent, use documented HTTPS APIs or record the limitation.

## Identity-First Model

For each credential or execution context establish, with a harmless identity call when available:

- Principal identity and credential type.
- Tenant/account/project and region.
- Effective roles/policies and session conditions.
- Resource boundary and whether credentials are temporary.

Never enumerate another tenant or use discovered credentials outside their original authorized context.

## External Cloud Surface

- Map public endpoints, object storage, registries, serverless/API gateways, management interfaces, DNS, certificates, and origin exposure.
- Validate anonymous storage access by listing or reading a single harmless known object when possible. Do not recursively download buckets.
- Distinguish public-by-design content from unintended exposure using task context and sensitivity.
- Treat takeover indicators, dangling DNS, or cloud-provider error strings as candidates until safe ownership verification is possible.

## Credentialed Control Plane

Prefer read-only enumeration:

- IAM roles, trust policies, service accounts, keys, and permission boundaries.
- Public exposure, security groups/firewalls, storage policies, snapshots, secrets configuration, logging, and encryption posture.
- Privilege-escalation paths only when every action/resource in the chain is authorized. Policy simulation or static reasoning is not proof of exploitability; label it inferred unless safely validated.

Do not create users/keys, attach policies, modify networking, start resources, access secret values, or generate cost without explicit authorization and rollback.

## Container and Registry Testing

- Identify image references, tags/digests, registry authentication, exposed APIs, runtime identity, mounts, capabilities, namespaces, and socket access.
- A package or image CVE is not a confirmed target vulnerability without reachability/context or an authoritative remediation requirement.
- Do not run untrusted images or target-provided scripts. Inspect metadata and files in isolation.
- Docker/container runtime sockets are high-impact control-plane interfaces; use a non-mutating info request unless stronger testing is explicitly authorized.

## Kubernetes

- Identify API endpoint, authentication principal, namespace, and effective permissions.
- Prefer `SelfSubjectAccessReview`/equivalent permission inspection and read-only resource metadata.
- Check anonymous exposure, RBAC, service-account token handling, secrets access boundaries, admission/security policy, workload privileges, host mounts, host networking, and exposed dashboards.
- Do not create pods, exec into workloads, mount host paths, access secret values, or alter RBAC merely to prove a path unless explicitly authorized. Static permission chains remain inferred.

## Metadata and Workload Identity

Metadata endpoints and workload credentials are sensitive and may enable control-plane access. Test them only from an authorized workload or through an already confirmed in-scope SSRF path. Begin with non-secret identity metadata; do not retrieve tokens unless necessary and explicitly permitted.

## Evidence and Exit

Evidence must name provider/account/cluster/namespace, principal, exact read/action, resource identifier, expected boundary, and observed response. Redact tokens, keys, secret values, customer data, and signed URLs.

Report verified unauthorized access or dangerous effective permission; record theoretical IAM chains, package matches, and inaccessible surfaces as facts with prerequisites. Confirm that no test resources or policy changes remain.

## References

- OWASP Kubernetes Top Ten: https://owasp.org/www-project-kubernetes-top-ten/
- Kubernetes security concepts: https://kubernetes.io/docs/concepts/security/
- MITRE ATT&CK Cloud and Containers matrices: https://attack.mitre.org/
- NIST SP 800-190, Application Container Security Guide: https://csrc.nist.gov/pubs/sp/800/190/final
