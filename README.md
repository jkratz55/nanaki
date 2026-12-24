# Nanaki

Nanaki is a self-service portal, run by a platform team, where product teams
provision and operate their own Redis (Sentinel HA) and DragonflyDB instances on
Kubernetes. [PROJECT.md](PROJECT.md) is the original brief and [SPEC.md](SPEC.md)
is the full design; the code refers to its sections, as in `SPEC §8.7`.

**Status:** early implementation. Work packages WP-00 to WP-04, WP-10 to WP-18,
WP-20 to WP-23, WP-30 to WP-32, WP-40 to WP-44, WP-50 to WP-53, WP-60 to WP-64
and WP-70 to WP-73 of SPEC §21 are done: the foundations, the API contracts, and
a Controller that creates, upgrades, resizes, restarts, scales and deletes Redis
instances, with TLS and network policies, and grows their volumes. It also
rotates the passwords of Redis and Dragonfly instances and publishes them to
Azure Key Vault. The Portal has its database, background jobs, health checks,
sign-in and permission rules, and an API for teams, users, clusters and the
catalog, which can also be exported and imported from the command line. The
Agent finds the Redis and Dragonfly instances in its cluster, including releases
of the redis-ha chart that Nanaki did not create, and the Portal's API lists
them with their status. It also samples their metrics, which the Portal keeps
for a week and returns as time series. Instances can be created, changed and
deleted through the Portal's API: it writes their files to the fleet repository
through pull requests in Bitbucket, waits for an approval where the environment
demands one, and follows the change until it has arrived in the cluster. What
others change in that repository, it notices and adopts, and it can rebuild its
list of instances from there after its database was lost. Instances can be
restarted and emptied through the API, which the Agent does in the cluster, also
for releases that Nanaki did not create. In the same way it looks into them:
slow commands, latency, memory, clients, configuration, Sentinels, events and
logs. Whoever may do so can look at the password of an instance, and replace it
if Nanaki manages it. Dragonfly instances use a renewed certificate without a
restart. An event stream tells clients at once what has changed, every instance
has a timeline of what happened to it, and administrators can search the audit
log and see how much of the Dragonfly licence is in use. The web UI lists the
instances and shows how each of them is, how to connect to it and what happened
to it. Instances can be created, changed and deleted there, and changes
followed, approved and rejected. The web UI also restarts and empties instances,
replaces their passwords, draws charts of their metrics and shows what the
diagnostics have found. Owners manage their teams there, and administrators the
clusters, environments, catalog and users; they also see the audit log, the
state of the fleet repository and the use of the Dragonfly licence. The command
line client `nanaki` does what developers need for their instances: provision,
change, operate and look into them, reveal their passwords, and wait for the
result in scripts. Two Helm charts install all of it: see
[docs/install.md](docs/install.md), and [docs/runbooks.md](docs/runbooks.md) for
what can go wrong later. The Portal can send traces to an OpenTelemetry
collector, and [docs/release.md](docs/release.md) says what to try before a
release.

## Layout

| Path | Contents |
|---|---|
| `cmd/` | One `main` per binary: `portal`, `controller`, `agent`, and `cli` (built as `nanaki`) |
| `api/` | Kubernetes API types and the CRDs generated from them; the REST API contract in `openapi/` |
| `proto/` | The protocol between Agents and the Portal |
| `internal/` | Libraries shared by the binaries, and each binary's private code |
| `web/` | The Portal's web application (React, TypeScript, MUI) |
| `charts/` | Helm charts (so far only the CRD templates) |
| `tools/` | Developer tools: `filelint`, `lintcheck`, `crdwrap`, `vendor-chart` and `devsync` |
| `build/` | Dockerfiles |
| `deploy/` | Development services and their configuration, examples for Argo CD, and alerts for Prometheus |
| `test/` | Fixtures, and tests of several components together |

SPEC §4.1 shows the complete planned tree.

## Working on the code

You need Go 1.27.5, Node.js 26, Docker, Git and `make`. Other tools are installed into
`bin/tools` at pinned versions the first time they are needed.

```bash
make help      # list the targets
make generate  # after changing api/, proto/ or the SQL in internal/portal/db
make -j4 lint  # style, structure, import rules, protocol compatibility, alerts
make test      # unit and integration tests
make test-e2e  # everything together, in a cluster of its own
make vulncheck # known vulnerabilities in the dependencies
make build     # all four binaries, into bin/
make docker    # container images, for this machine
```

Tests that need a Kubernetes API server download one into `bin/envtest` the first
time they run. The tests under `internal/engine` start Redis and Dragonfly
containers, and those of the Portal start PostgreSQL, so Docker has to be running.

To run the Portal, start PostgreSQL and Keycloak first
([deploy/dev/README.md](deploy/dev/README.md)):

```bash
make dev-services
go run ./cmd/portal serve --config deploy/dev/portal.yaml
```

`make dev-up` instead of `make dev-services` also creates a Kubernetes cluster in
Docker, with the Controller and the Agent running in it.

Cost centers, teams, versions, clusters, environments and administrators can be
edited as a file (SPEC §13.1):

```bash
go run ./cmd/portal catalog export --config deploy/dev/portal.yaml --file catalog.yaml
go run ./cmd/portal catalog import --config deploy/dev/portal.yaml --file catalog.yaml
```

Two conventions surprise people, and `make lint` enforces both (SPEC §4.2):

- A type's methods live in the same file as the type, and tests for `worker.go`
  live only in `worker_test.go`, named after what they test
  (`TestWorker_RetriesOnConflict`).
- Logging goes through an injected `*zap.Logger` with typed fields. There is no
  global logger, and no other logging library may be imported.

## Continuous integration

No pipeline is defined yet. Whatever runs it needs only Go, Node.js, Docker, Git and `make`:

```bash
make verify-generate lint test build
```

Run that on every pull request. After a merge to `main`, also run the end-to-end tests, which
need `kubectl`, `openssl` and Google Chrome, and about an hour
([deploy/dev/README.md](deploy/dev/README.md#end-to-end-tests)):

```bash
make test-e2e test-ui-e2e
```
