# Nanaki

Nanaki is a self-service portal, run by a platform team, where product teams
provision and operate their own Redis (Sentinel HA) and DragonflyDB instances on
Kubernetes. [PROJECT.md](PROJECT.md) is the original brief and [SPEC.md](SPEC.md)
is the full design; the code refers to its sections, as in `SPEC §8.7`.

**Status:** early implementation. Work packages WP-00 to WP-04, WP-10 to WP-16 and
WP-18 of SPEC §21 are done: the foundations, the API contracts, and a Controller
that creates, upgrades, resizes, restarts, scales and deletes Redis instances, with
TLS and network policies, and grows their volumes. It also rotates the passwords of
Redis and Dragonfly instances. It cannot yet publish passwords to Azure Key Vault.
The other three binaries only answer `--version`.

## Layout

| Path | Contents |
|---|---|
| `cmd/` | One `main` per binary: `portal`, `controller`, `agent`, and `cli` (built as `nanaki`) |
| `api/` | Kubernetes API types and the CRDs generated from them; the REST API contract in `openapi/` |
| `proto/` | The protocol between Agents and the Portal |
| `internal/` | Libraries shared by the binaries, and each binary's private code |
| `web/` | The Portal's web application (so far only the generated API client) |
| `charts/` | Helm charts (so far only the CRD templates) |
| `tools/` | Developer tools: `filelint`, `lintcheck`, `crdwrap` and `vendor-chart` |
| `build/` | Dockerfiles |
| `test/` | Fixtures and end-to-end suites |

SPEC §4.1 shows the complete planned tree.

## Working on the code

You need Go 1.27.5, Node.js 26, Docker and `make`. Other tools are installed into
`bin/tools` at pinned versions the first time they are needed.

```bash
make help      # list the targets
make generate  # after changing api/ or proto/
make -j4 lint  # style, structure, import rules, protocol compatibility
make test      # unit and integration tests
make build     # all four binaries, into bin/
make docker    # container images
```

Tests that need a Kubernetes API server download one into `bin/envtest` the first
time they run. The tests under `internal/engine` start Redis and Dragonfly
containers, so Docker has to be running.

Two conventions surprise people, and `make lint` enforces both (SPEC §4.2):

- A type's methods live in the same file as the type, and tests for `worker.go`
  live only in `worker_test.go`, named after what they test
  (`TestWorker_RetriesOnConflict`).
- Logging goes through an injected `*zap.Logger` with typed fields. There is no
  global logger, and no other logging library may be imported.

## Continuous integration

No pipeline is defined yet. Whatever runs it needs only Go, Node.js, Docker and `make`:

```bash
make verify-generate lint test build
```

Run that on every pull request. End-to-end suites join it later (SPEC §4.6).
