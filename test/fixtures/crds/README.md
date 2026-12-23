# Upstream CRDs

Unmodified copies of CRDs that Nanaki writes resources for but does not own.
Tests install them in an API server to check that what Nanaki produces is
accepted (SPEC §5.2). All projects are licensed under Apache-2.0.

| File | Source | SHA-256 |
|---|---|---|
| `certificates.cert-manager.io.yaml` | cert-manager v1.22.0, `deploy/crds/cert-manager.io_certificates.yaml` | `c437e5e36ecb6d324ed24460dc404621078cf64271df168eb0379dd2d6a8874c` |
| `dragonflies.dragonflydb.io.yaml` | dragonfly-operator v1.9.0, `config/crd/bases/dragonflydb.io_dragonflies.yaml` | `80a961c0777c8af17ed6937f68aa73aca94c3c8d8848442a1bd349657aae4bb9` |
| `grpcroutes.gateway.networking.k8s.io.yaml` | Gateway API v1.7.1, `config/crd/standard/gateway.networking.k8s.io_grpcroutes.yaml` | `f29a23e28dd6b7979d9f623d92a0df34ca57df05ab7975d6cd6cd5192647e267` |
| `httproutes.gateway.networking.k8s.io.yaml` | Gateway API v1.7.1, `config/crd/standard/gateway.networking.k8s.io_httproutes.yaml` | `2aea983654494e1e83a61c8550dfe73d8c02c8e30d4a263f31ba2005f2d9c50f` |
| `servicemonitors.monitoring.coreos.com.yaml` | prometheus-operator v0.96.0, `example/prometheus-operator-crd/monitoring.coreos.com_servicemonitors.yaml` | `df0799848d7fcb2beb7c58fbb9443f532a472f55ea12935344c5af8737a3ca75` |

To update one, replace the file with the new release's version, correct this
table and run the tests of `internal/foreignapi`. The last three are for the Helm charts,
which `test/integration` checks.
