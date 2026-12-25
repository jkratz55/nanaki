# Installing Nanaki

Nanaki has two parts. The **Portal** runs once, in any Kubernetes cluster. The chart
**nanaki-cluster**, with the Controller and the Agent, runs in every cluster with Redis and
Dragonfly instances. Agents connect to the Portal, never the other way round.

Do it in this order:

1. [Images and charts](#1-images-and-charts)
2. [Keycloak](#2-keycloak)
3. [Bitbucket](#3-bitbucket)
4. [PostgreSQL](#4-postgresql)
5. [The Portal](#5-the-portal)
6. [The first steps in the Portal](#6-the-first-steps-in-the-portal)
7. [Each cluster](#7-each-cluster)
8. [The command line](#8-the-command-line)

[Upgrades](#upgrades) and [uninstalling](#uninstalling) are at the end. What to try before you give a new
version to others is in the [release checklist](release.md). What can go wrong later is in
the [runbooks](runbooks.md). To try Nanaki on one machine, see
[deploy/dev](../deploy/dev/README.md) instead.

## 1. Images and charts

Build them with a version, and push them to a registry that your clusters can reach. Images and
charts of one release belong together.

```bash
make publish-images package-charts VERSION=v1.0.0 IMAGE_REPOSITORY=registry.example.com/nanaki
helm push bin/charts/nanaki-portal-1.0.0.tgz oci://registry.example.com/charts
helm push bin/charts/nanaki-cluster-1.0.0.tgz oci://registry.example.com/charts
```

`publish-images` builds each image for amd64 and arm64 and pushes it at once. If Docker says that it does
not support several platforms, create a builder that does: `docker buildx create --use`. For nodes of
only one kind, `PLATFORMS=linux/amd64` is faster.

On GitHub, pushing the tag `v1.0.0` does all of this (`.github/workflows/release.yaml`), with the registry
`ghcr.io`.

The charts use the image with their own version unless a value says otherwise. They need
Kubernetes 1.30 or later.

## 2. Keycloak

Create two clients in the realm of your users. Groups and roles are not used: Nanaki has its own
teams.

| | `nanaki-portal` | `nanaki-cli` |
|---|---|---|
| Client authentication | on (confidential) | off (public) |
| Flows | standard flow only | OAuth 2.0 device authorization grant only |
| Valid redirect URIs | `https://nanaki.example.com/auth/callback` | none |
| Valid post logout redirect URIs | `https://nanaki.example.com/signed-out` | none |
| PKCE method | S256 | |
| Mapper | | *Audience*: included client audience `nanaki-portal`, added to the access token |
| Default scopes | `email`, `profile` | `email`, `profile` |

- E-mail addresses have to be marked as **verified**. Nobody can sign in with another one: people are added
  to teams by their address, so it must be certain whose it is.
- The *client session idle* time of `nanaki-cli` decides after how long a pause somebody has to sign in
  again on the command line.

## 3. Bitbucket

Nanaki writes one file for each instance to the **fleet repository** and merges its own pull
requests. Create a repository **only for Nanaki**, with a first commit, for example with a README, so that
it has a default branch. Every replica of the Portal keeps a clone with the whole history, so in a
repository that others fill as well, starting takes longer and `workDir.sizeLimit` may have to be raised.

1. Create a licensed **service user**, such as `svc-nanaki`, with a real e-mail address and *write*
   permission for the repository.
2. Create a **personal** HTTP access token for this user with *repository write*. Tokens of a project
   or a repository do not work, because such a token cannot approve or merge as a user.
3. **Branch permissions** for the default branch: only the service user and your platform team may
   merge and push. Whoever else could do that could change production without the approval that the
   Portal asks for. Let only the service user push to `nanaki/*`.
4. Do **not** require a minimum number of approvals, and do not use a merge queue: the Portal decides
   when a change may be merged. Other checks, such as builds, are fine.
5. Recommended: a **webhook** to `https://nanaki.example.com/webhooks/bitbucket` with a secret, for the
   events *repository push*, and *pull request* merged, declined, deleted, source branch updated,
   approved, unapproved and needs work. Without it, the Portal looks every 30 seconds.
6. Ask your Bitbucket administrator to exempt the service user from rate limits, or leave
   `config.gitops.bitbucket.requestsPerSecond` at 4.

## 4. PostgreSQL

Version 15 or later, with the extension `citext` available. The Portal creates its tables itself.

- The address has to lead to the server itself or to a pooler in *session* mode. Nanaki needs `LISTEN`
  and advisory locks, which PgBouncer in transaction mode does not support.
- [deploy/postgres/cluster.example.yaml](../deploy/postgres/cluster.example.yaml) is an example for
  CloudNativePG with three instances and backups.
- 200 instances need about 1 GB for a week of metrics.

Losing the database is not a disaster, because the fleet repository says which instances there are.
But the [catalog](runbooks.md#the-database-is-lost), the audit log and the history of changes are only
in the database, so make backups.

## 5. The Portal

Create the namespace and the Secrets. The names and keys are up to you: the values below name them.

```bash
kubectl create namespace nanaki
kubectl create secret generic nanaki-oidc --namespace nanaki --from-literal=clientSecret=...
kubectl create secret generic nanaki-bitbucket --namespace nanaki \
  --from-literal=token=... --from-literal=webhookSecret=...
# Not needed with CloudNativePG, which creates a Secret of its own.
kubectl create secret generic nanaki-db --namespace nanaki \
  --from-literal=url='postgres://nanaki:...@db.example.com:5432/nanaki?sslmode=verify-full'
```

`portal-values.yaml`:

```yaml
image: {repository: registry.example.com/nanaki-portal}
config: # everything that SPEC §13.2 lists can be set here, except secrets
  http:
    publicUrl: https://nanaki.example.com
    trustedProxyCidrs: [10.244.0.0/16] # your gateway's pods, but no users: see below
  auth:
    oidc: {issuerUrl: https://keycloak.example.com/realms/platform}
    bootstrapAdmins: [you@example.com]
  gitops:
    bitbucket:
      baseUrl: https://bitbucket.example.com
      projectKey: OPS
      repositorySlug: fleet
      username: svc-nanaki
    author: {email: svc-nanaki@example.com} # the address of the service user
secrets:
  database: {name: nanaki-db, key: url} # with CloudNativePG: {name: nanaki-db-app, key: uri}
  oidcClientSecret: {name: nanaki-oidc}
  bitbucketToken: {name: nanaki-bitbucket}
  bitbucketWebhookSecret: {name: nanaki-bitbucket, key: webhookSecret}
gateway:
  parentRefs: [{name: public, namespace: gateways}]
  grpc: {hostname: nanaki-agents.example.com}
networkPolicy:
  enabled: true
  gateway: [{namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: gateways}}}] # its namespace
catalogExport: {enabled: true}
```

```bash
helm upgrade --install nanaki oci://registry.example.com/charts/nanaki-portal --version 1.0.0 \
  --namespace nanaki --values portal-values.yaml
kubectl rollout status --namespace nanaki deployment nanaki
```

Many storage classes create a volume only when a pod needs it, which for the catalog export is in the
following night. Until then `helm --wait` would wait and Argo CD shows *Progressing*. To make the first
backup, and with it the volume, at once:

```bash
kubectl create job --namespace nanaki --from=cronjob/nanaki-catalog-export first-export
```

`helm show values` lists all values. The chart refuses values that it does not know, and secrets in
`config`.

**Internal certificate authorities.** If Keycloak or Bitbucket have a certificate from your own CA, put
its certificate into a ConfigMap and name that in `extraCa.configMapName`.

**`trustedProxyCidrs`** matters. Without it, the Portal takes the gateway for the client of every
request: all users together may then sign in only ten times a minute, and the audit log shows the
address of the gateway.

On the other hand, whoever has one of these addresses is believed whatever address they claim to have, in
the audit log and for the rate limits. So:

- Take the smallest range that contains the gateway's pods, usually the one for the pods of the cluster.
  It must **not contain users**. A whole private network such as `10.0.0.0/8` is wrong: offices and VPNs have
  such addresses too.
- Other pods of the cluster are in this range as well. `networkPolicy` lets only the gateway connect to the
  Portal, and Prometheus to its metrics (`networkPolicy.monitoringNamespaces`). If the gateway is not a pod of this
  cluster, use an `ipBlock` with its addresses.

**Traces** are optional. With the address of an OpenTelemetry collector, the Portal sends it a span for
every request to the API with its database queries, and one for every call to Bitbucket:

```yaml
extraEnv:
  - {name: OTEL_EXPORTER_OTLP_ENDPOINT, value: "http://collector.monitoring:4318"} # OTLP over HTTP
  - {name: OTEL_TRACES_SAMPLER, value: parentbased_traceidratio}
  - {name: OTEL_TRACES_SAMPLER_ARG, value: "0.1"} # one in ten
```

### Exposing the Portal

It needs two host names with TLS certificates: one for people, and one for Agents, which speak gRPC.
Agents keep a connection open for as long as they run, and browsers one for live updates. The gateway
must not cut either of them off:

| Connection | Sign of life | What the gateway must allow |
|---|---|---|
| Agents (gRPC, service `nanaki.agent.v1.AgentHub`) | every 15 seconds | no limit for the whole request, and more than a minute of silence |
| Live updates (`/api/v1/events`) | every 20 seconds | the same |

The chart asks for this in its `HTTPRoute`. The Gateway API has no such setting for a `GRPCRoute`. With Envoy
Gateway none is needed: it does limit requests to 15 seconds, but begins to count only when the client
has finished sending, which an Agent never does. If your gateway counts in another way, it has a
policy of its own to change that, which you can add under `extraObjects`.

If Agents come and go in the Portal in a steady rhythm, such a limit is almost always the reason.

- **Ingress** instead of the Gateway API: set `gateway.enabled: false` and `ingress.enabled: true`. Your
  controller probably needs annotations for gRPC and for the two time limits.
- **No gateway that can carry gRPC**: set `grpc.tls.secretName` to a certificate for the host of the
  Agents, and `service.grpc.type: LoadBalancer`. The Portal then encrypts these connections itself.

## 6. The first steps in the Portal

Sign in as one of `bootstrapAdmins`. Under *Administration*:

1. Create the **cost centers** that instances can be charged to.
2. Look through the **versions** and the **settings allowed**. Both have sensible contents already.
3. Create **teams**, and add their owners by e-mail. They need not have signed in before.

If you have a file from `portal catalog export`, import it instead: see
[the runbook](runbooks.md#the-database-is-lost).

## 7. Each cluster

### What has to be there

1. **cert-manager** with a `ClusterIssuer` that signs with your own CA, if instances should offer TLS. Public
   authorities such as Let's Encrypt do not issue certificates for names inside of a cluster.
2. The **Dragonfly operator**, version 1.8 or later, if there should be Dragonfly instances.
3. A network plugin that enforces **NetworkPolicies**. Without one, every pod in the cluster can reach
   the unprotected ports of the instances.
4. A **storage class** with `allowVolumeExpansion: true`. Otherwise the memory of an instance cannot grow
   beyond what its volume holds.
5. At least as many nodes as an instance has pods, because each pod gets a node of its own.
6. **Argo CD**, which deploys the fleet repository: see [deploy/argocd](../deploy/argocd/README.md). Do
   not skip the project that limits what the repository may contain. **Remove instances in the Portal**, not
   by deleting something in Argo CD.

### Azure Key Vault

Only if passwords should be published there. For each cluster:

1. Create a user-assigned managed identity with a federated credential: the issuer is the OIDC issuer
   URL of the cluster, the subject `system:serviceaccount:nanaki-system:nanaki-controller`, the audience
   `api://AzureADTokenExchange`.
2. Give it the role **Key Vault Secrets Officer** for the vault, which has to use the Azure RBAC
   permission model.
3. Set `controller.azureWorkloadIdentity.clientId` below to the client ID of the identity.
4. Give every environment a vault of its own, or at least a prefix that does not begin like that of another
   one. The Portal refuses anything else, because instances of the same name would have the same secret.

### The chart

1. In the Portal, create the **cluster** and then a **token** for its Agent. The token is shown only once,
   together with the command that stores it:

   ```bash
   kubectl create namespace nanaki-system
   kubectl -n nanaki-system create secret generic nanaki-agent-token --from-literal=token=nnk_...
   ```

2. Install the chart, by hand or
   [with Argo CD](../deploy/argocd/nanaki-cluster.application.example.yaml):

   ```yaml
   # cluster-values.yaml
   controller:
     image: {repository: registry.example.com/nanaki-controller}
   agent:
     image: {repository: registry.example.com/nanaki-agent}
     clusterName: prod-eastus2 # the identifier of the cluster in the Portal
     portal: {address: "nanaki-agents.example.com:443"}
   ```

   ```bash
   helm upgrade --install nanaki-cluster oci://registry.example.com/charts/nanaki-cluster --version 1.0.0 \
     --namespace nanaki-system --values cluster-values.yaml
   ```

   The page of the cluster in the Portal says *Connected* within seconds.
3. In the Portal, create the **environment** for the cluster. Its namespaces have to be the ones in
   `namespaces` of the chart, which are `redis` and `dragonfly` by default.

Now your teams can provision instances.

**What the Agent may read.** By default, the Agent looks for Redis and Dragonfly in all namespaces, so
that existing instances appear in the Portal too. For that it may read every Secret in the cluster of
which it knows the name; it cannot list them. If you do not need this, set
`agent.watchAllNamespaces: false`, or name the namespaces that matter in `agent.extraNamespaces`.

**What the Agent may change.** It restarts instances and replaces passwords by setting annotations. Kubernetes can
only allow it to change a StatefulSet or a Dragonfly as a whole, so the chart comes with a
`ValidatingAdmissionPolicy` that refuses everything else. Leave `agent.admissionPolicy.enabled` on: without the
policy, whoever gets hold of the Agent's ServiceAccount can run any image with any ServiceAccount.

**Network policies for Nanaki itself.** `networkPolicy.enabled` limits what the Controller and the Agent can
reach. If the Portal and its gateway run in the same cluster, `networkPolicy.extraEgress` has to allow the
gateway's namespace: a policy sees the port of the gateway's pods, not that of its Service.

**Namespaces that exist already.** Set `create: false` for them. The chart otherwise creates them with
the Pod Security level `baseline`.

## 8. The command line

Developers can do everything for their instances with `nanaki` as well. Build it for all platforms:

```bash
make package-cli VERSION=v1.0.0
```

`bin/cli/v1.0.0` then has an archive with the program for each of macOS, Linux and Windows, on amd64 and
arm64, and their checksums in `SHA256SUMS`. Put them where your developers get their tools. On GitHub, they
are attached to the release. To install one:

```bash
tar -xzf nanaki-v1.0.0-darwin-arm64.tar.gz && sudo install nanaki /usr/local/bin/
```

```bash
nanaki login --server https://nanaki.example.com
```

The programs are not signed. macOS refuses one that was downloaded with a browser until its quarantine is
removed: `xattr -d com.apple.quarantine nanaki`.

## Upgrades

1. Read the release notes. If the Redis chart inside of the Controller has changed, the new Controller
   replaces the pods of every managed Redis instance, one after the other.
2. Upgrade the **Portal** first. It understands Agents of the version before.
3. Then upgrade `nanaki-cluster`, one environment after the other, beginning with the least important.

The first new pod of the Portal changes the database. To do that in a step of its own, set
`config.db.autoMigrate: false`: a Job then does it before each upgrade.

New settings of an environment, or defaults that a new version adds, reach an existing instance with its next
change. To apply them at once, administrators choose *Apply environment settings* in the menu of the
instance.

Going back to the version before is possible as long as only the Portal has been upgraded. The
database keeps the new schema, with which the version before still works.

The Portal reads its Secrets only when it starts. After changing one:

```bash
kubectl rollout restart --namespace nanaki deployment nanaki
```

## Uninstalling

Uninstalling `nanaki-cluster` leaves the instances alone, which then go on without anybody to look
after them. It keeps the CRDs and the namespaces of the instances: **deleting a CRD or such a namespace
deletes every instance with its data.** To get rid of the instances first, delete them in the Portal.

Uninstalling `nanaki-portal` keeps the volume with the exported catalog.
