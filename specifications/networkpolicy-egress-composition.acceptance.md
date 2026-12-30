# Acceptance — NetworkPolicy Egress Composition (#727)

Spec: `networkpolicy-egress-composition.md`. Test:
`tests/signals_helm_egress_test.go` (render assertions; skips when the `helm`
CLI is absent).

```yaml
- id: AC-NPE-01            # normal — every configured target port is permitted
  ref: [NPE-R001, B1, INV-NPE-01]
  given: target.port and an additional targets[].port on a different port
  when: the NetworkPolicy is rendered
  then: the egress rule lists both ports
  test: TestHelm_EgressCoversAllTargetPorts

- id: AC-NPE-02            # normal — operator-scoped extra egress is rendered
  ref: [NPE-R002, B2]
  given: a networkPolicy.extraEgress entry (cidr + TCP 443)
  when: the NetworkPolicy is rendered
  then: the entry appears verbatim as an egress rule
  test: TestHelm_EgressExtraEgressPassthrough

- id: AC-NPE-03            # boundary — default-deny preserved, no blanket egress
  ref: [NPE-R003, B3, INV-NPE-01]
  given: no extraEgress (default)
  when: the NetworkPolicy is rendered
  then: no 0.0.0.0/0 egress destination is present
  test: TestHelm_EgressNoBlanketInternetByDefault

- id: AC-NPE-04
  ref: [NPE-R001, B1, INV-NPE-01]
  given: single, list-only, mixed, disabled and absent targets with explicit and omitted ports
  when: the policy and ConfigMap are rendered
  then: only distinct active effective TCP ports appear, with no empty database rule
  test: TestHelm_EgressEffectivePorts

- id: AC-NPE-05
  ref: [NPE-R001, NPE-R003, HMT-R011]
  given: the documented restricted install with an enforcing CNI
  when: default ports are used for two PostgreSQL targets and MySQL
  then: all collect and the image matches the approved digest. Block a live unlisted port at an allowed address and a live database port at an unlisted address. Confirm both controls from another pod before and after each denial.
  test: helm-heterogeneous-runtime-test.sh
```
