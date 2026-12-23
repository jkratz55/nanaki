# Development

| Command | Starts | Needs |
|---|---|---|
| `make dev-services` | what the Portal itself needs: PostgreSQL and Keycloak | Docker |
| `make dev-up` | the same, and a [cluster](#cluster) in which instances can run | Docker, `kubectl`, `git`, `openssl` |

After either, run the Portal:

```bash
go run ./cmd/portal serve --config deploy/dev/portal.yaml
```

and the web application's development server, which passes requests on to it (run
`npm --prefix web ci` first, once):

```bash
npm --prefix web run dev
```

Then open <http://localhost:5173>. Without that server, sign in through the Portal itself:

```bash
NANAKI_HTTP__PUBLICURL=http://localhost:8080 go run ./cmd/portal serve --config deploy/dev/portal.yaml
```

Then open <http://localhost:8080/auth/login?returnTo=/api/v1/me>, which ends at what the
Portal knows about you.

## Services

`make dev-services-down` stops the services and keeps the database.
`docker compose -f deploy/dev/compose.yaml down --volumes` also deletes the database.

| Service | Address | Sign in with |
|---|---|---|
| PostgreSQL | `localhost:15432`, database `nanaki` | `nanaki` / `nanaki` |
| Keycloak | <http://localhost:18080/realms/nanaki> | see below |
| Keycloak's admin console | <http://localhost:18080/admin> | `admin` / `admin` |

Users of the realm `nanaki`, which [nanaki-realm.json](keycloak/nanaki-realm.json) defines:

| User | Password | Role in the Portal |
|---|---|---|
| `admin@example.com` | `admin` | platform admin (`auth.bootstrapAdmins` in [portal.yaml](portal.yaml)) |
| `dev@example.com` | `dev` | regular user |

The realm is imported when the Keycloak container is created. After changing the file, run
`make dev-services-down dev-services`; changes made in the admin console are lost then.

These credentials are public. The services listen on `127.0.0.1` only; do not expose them.

## Cluster

`make dev-up` creates the [kind](https://kind.sigs.k8s.io) cluster `nanaki-dev` with
cert-manager, the Dragonfly operator, and the chart `nanaki-cluster` with Nanaki's Controller and
Agent ([values](cluster/nanaki-cluster.yaml)). The first time
takes a few minutes. Run it again to deploy a changed Controller or Agent, or after a
change to the files in [cluster](cluster).

The Portal's catalog gets a cluster and an environment called `dev`, and the team
`payments`, which `dev@example.com` owns ([catalog.yaml](cluster/catalog.yaml)).

Instead of Bitbucket there is the bare Git repository `.dev/fleet.git`, and instead of
Argo CD a small program that applies what is in it. Keep it running next to the Portal:

```bash
go run ./tools/devsync
```

Pull requests are merged at once unless the environment's `mergePolicy` is `approval`.
Then `admin@example.com` approves in Nanaki, or on the Git host, for which there is this
stand-in without sign-in (the other actions are `needs-work`, `merge` and `decline`):

```bash
curl http://localhost:8080/dev/pull-requests
```

```bash
curl -X POST 'http://localhost:8080/dev/pull-requests/1/approve?user=admin@example.com'
```

Everything in `.dev/fleet.git` can be changed by hand as well: clone it, edit a file, and
push. The Portal notices within `gitops.pollInterval` (30 seconds). To have it read all
files again:

```bash
go run ./cmd/portal reindex --config deploy/dev/portal.yaml
```

Your own kubeconfig is neither used nor changed. To look into the cluster:

```bash
KUBECONFIG=.dev/kubeconfig kubectl get pods --all-namespaces
```

`make dev-down` deletes the cluster and all instances in it, and stops the services. It
keeps the database and `.dev/fleet.git`, so the next `make dev-up` and `devsync` bring the
instances back, but without their data.

## Command line client

With the Portal running, sign in as one of the users above:

```bash
go run ./cmd/cli login --server http://localhost:8080 --context dev
```

It stores its settings in `~/.config/nanaki`, or below `$XDG_CONFIG_HOME` if that is set.

## Browser tests

With the cluster, the Portal and `devsync` running, this goes through the administration in
the web application. It also provisions an instance there, looks into it, empties and
restarts it, changes it with an approval and deletes it again:

```bash
npm --prefix web run test:e2e
```

It needs Google Chrome and takes about ten minutes. Meanwhile it changes the environment's
`mergePolicy`, and restores it at the end. Each run leaves behind an inactive team, because
teams cannot be deleted.

## End-to-end tests

```bash
make test-e2e
```

```bash
make test-ui-e2e
```

The first tests everything together, with real instances, and takes about half an hour. The second
runs the browser tests from above. Both have a stack of their own, which they start themselves:
the cluster `nanaki-e2e`, other containers and ports, and the directory `.e2e`. So they do not
disturb what you have running here, but need memory of their own: about 3 GB at rest, and more
while the tests have instances running.

The stack stays for the next run. To look into it, or to delete it with everything in it:

```bash
KUBECONFIG=.e2e/kubeconfig kubectl get pods --all-namespaces
```

```bash
make e2e-down
```

If a test fails, `.e2e/logs` has the logs of the Portals and the state of the instance.
