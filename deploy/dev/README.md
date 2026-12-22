# Development

| Command | Starts | Needs |
|---|---|---|
| `make dev-services` | what the Portal itself needs: PostgreSQL and Keycloak | Docker |
| `make dev-up` | the same, and a [cluster](#cluster) in which instances can run | Docker, `kubectl`, `git`, `openssl` |

After either, run the Portal:

```bash
go run ./cmd/portal serve --config deploy/dev/portal.yaml
```

The configuration expects the web application's development server on port 5173. Without
it, sign in through the Portal itself:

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
cert-manager, the Dragonfly operator, and Nanaki's Controller and Agent. The first time
takes a few minutes. Run it again to deploy a changed Controller or Agent, or after a
change to the files in [cluster](cluster).

The Portal's catalog gets a cluster and an environment called `dev`, and the team
`payments`, which `dev@example.com` owns ([catalog.yaml](cluster/catalog.yaml)).

Instead of Bitbucket there is the bare Git repository `.dev/fleet.git`, and instead of
Argo CD a small program that applies what is in it. Keep it running next to the Portal:

```bash
go run ./tools/devsync
```

Your own kubeconfig is neither used nor changed. To look into the cluster:

```bash
KUBECONFIG=.dev/kubeconfig kubectl get pods --all-namespaces
```

`make dev-down` deletes the cluster and all instances in it, and stops the services. It
keeps the database and `.dev/fleet.git`, so the next `make dev-up` and `devsync` bring the
instances back, but without their data.
