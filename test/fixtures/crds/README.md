# Upstream CRDs

Unmodified copies of CRDs that Nanaki writes resources for but does not own.
Tests install them in an API server to check that what Nanaki produces is
accepted (SPEC §5.2). Both projects are licensed under Apache-2.0.

| File | Source | SHA-256 |
|---|---|---|
| `certificates.cert-manager.io.yaml` | cert-manager v1.22.0, `deploy/crds/cert-manager.io_certificates.yaml` | `c437e5e36ecb6d324ed24460dc404621078cf64271df168eb0379dd2d6a8874c` |
| `dragonflies.dragonflydb.io.yaml` | dragonfly-operator v1.9.0, `config/crd/bases/dragonflydb.io_dragonflies.yaml` | `80a961c0777c8af17ed6937f68aa73aca94c3c8d8848442a1bd349657aae4bb9` |

To update one, replace the file with the new release's version, correct this
table and run the tests of `internal/foreignapi`.
