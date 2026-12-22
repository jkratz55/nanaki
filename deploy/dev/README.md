# Development services

`make dev-services` starts what the Portal needs on a developer's machine: PostgreSQL and
Keycloak, in containers. It needs Docker, but no Kubernetes cluster. Then run the Portal:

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
