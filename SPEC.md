# Nanaki: Implementation Specification

| | |
|---|---|
| **Status** | Draft v1 for implementation |
| **Date** | 2026-12-21 |
| **Source brief** | [PROJECT.md](PROJECT.md), [img.png](img.png) |
| **Go module** | `github.com/jkratz55/nanaki` |
| **Audience** | Engineers and coding agents implementing Nanaki |

---

## 0. How to read this document

This document is the single source of truth for building Nanaki v1. It is written so that an implementer with no other context can build any one work package (section 21) without re-deriving design decisions.

- The key words **MUST**, **MUST NOT**, **SHOULD**, **SHOULD NOT** and **MAY** are used as in RFC 2119.
- Every design decision has an ID (`D-01` ...) in section 2. When a later section depends on a decision it cites the ID. Do not re-open a decision while implementing; raise it as an open item instead (section 22).
- Text marked **VERIFY** names a fact that was established by research but must be re-checked against the pinned artifact (for example the vendored Helm chart) by the implementer of that work package, with a test that fails if the fact stops being true.
- Section 21 breaks the work into packages with dependencies and acceptance criteria. Sections 4 and 5 (conventions and pinned versions) apply to every package.

Section map:

| § | Topic | § | Topic |
|---|---|---|---|
| 1 | Product overview | 12 | Agent to Portal gRPC protocol |
| 2 | Decision record | 13 | Portal backend |
| 3 | System architecture | 14 | REST API reference |
| 4 | Repository layout and conventions | 15 | Portal frontend |
| 5 | Technology stack and pinned versions | 16 | CLI |
| 6 | Domain model and rules | 17 | Security |
| 7 | Kubernetes API (CRDs) | 18 | Observability |
| 8 | Controller | 19 | Packaging and deployment |
| 9 | Dragonfly integration | 20 | Testing strategy |
| 10 | Fleet repository and Argo CD | 21 | Work packages and milestones |
| 11 | Agent | 22 | Open items, risks, future work |

---

## 1. Product overview

### 1.1 What Nanaki is

Nanaki is a self-service portal, operated by a Platform Engineering team, through which product teams provision and operate their own Redis (Sentinel HA) and DragonflyDB instances on the organisation's Kubernetes clusters.

It has four deliverables:

| Deliverable | Binary | Runs in | Purpose |
|---|---|---|---|
| **Portal** | `cmd/portal` | Portal cluster | Web UI, REST API, agent hub (gRPC), GitOps writer. Stores inventory, catalog and audit in PostgreSQL. |
| **Controller** | `cmd/controller` | Every target cluster | Reconciles `RedisInstance` and `InstanceCredential` custom resources into running workloads, secrets and certificates. |
| **Agent** | `cmd/agent` | Every target cluster | Holds one outbound gRPC stream to the Portal. Reports instance state, samples metrics, executes operational commands. |
| **CLI** | `cmd/cli` (binary name `nanaki`) | Developer laptops, CI | Developer client over the Portal REST API. |

### 1.2 Goals for v1

1. A developer can provision a Redis or Dragonfly instance from a form and receive working connection details without filing a ticket.
2. A developer can restart, flush, diagnose, upgrade, resize and delete their team's instances.
3. Desired state lives in Git and is applied by Argo CD, so every change is reviewable, auditable and revertible (D-01).
4. The Portal shows near-real-time status and recent metrics for every instance in every registered cluster, including instances Nanaki did not create (D-04).
5. Losing the Portal database loses no desired state: managed inventory is rebuildable from Git plus agent snapshots (section 13.11).
6. Target clusters need no inbound connectivity from the Portal: agents dial out (as in `img.png`).

### 1.3 Non-goals for v1

- Redis Cluster (OSS cluster mode) and Dragonfly multi-shard cluster mode (D-13).
- Adopting existing instances into Nanaki management (D-04). They are visible and operable, not editable.
- Backup/restore workflows beyond Dragonfly's scheduled snapshots to a PVC.
- Cross-cluster replication, multi-region instances, external (out-of-cluster) exposure.
- End-to-end TLS between Redis pods (D-11 limits Redis TLS to the client-facing HAProxy edge).
- Per-team quotas and chargeback reports (cost center is recorded, not billed).
- Any Git host other than Bitbucket Data Center (the provider is behind an interface, D-02).

### 1.4 Personas and roles

| Role | Who | Can |
|---|---|---|
| **Team member** | Developer on a product team | See, provision, change, operate and delete instances owned by teams they belong to. Reveal credentials (audited). |
| **Team owner** | Lead on a product team | Everything a member can, plus add and remove members of that team. |
| **Platform admin** | Platform Engineering | Everything, on every instance. Manage the catalog (versions, environments, cost centers, config allow-list), clusters, teams, and approve or reject change requests. |

Authentication is Keycloak OIDC. Teams and memberships are managed inside the Portal and stored in PostgreSQL (D-08).

### 1.5 Glossary

| Term | Meaning |
|---|---|
| **Instance** | One logical Redis HA deployment or one Dragonfly deployment, in one cluster. |
| **Engine** | `redis` or `dragonfly`. |
| **Managed instance** | Created through Nanaki; its manifest lives in the fleet repo under Nanaki's path. Fully editable in the Portal. |
| **Unmanaged instance** | Discovered by the Agent (an existing `Dragonfly` resource or redis-ha Helm release). Status, metrics, diagnostics, restart and flush only. |
| **Cluster** | A Kubernetes cluster with a registered Agent. |
| **Environment** | A user-facing deployment target. Bound to exactly one cluster (D-06). |
| **Fleet repo** | The Bitbucket Data Center Git repository Argo CD syncs to clusters. Source of truth for desired state. |
| **Change request (CR)** | A Portal-tracked change to desired state: one branch, one commit, one pull request. |
| **Operation** | An imperative command executed by an Agent (restart, flush, diagnostic, reveal, rotate). Never changes desired state in Git. |
| **Catalog** | Admin-managed reference data: versions, environments, cost centers, config allow-list. |
| **Shared namespace** | The single namespace per cluster that holds all managed instances (D-07). |

To avoid confusion with Kubernetes custom resources, this document writes "change request" in full and reserves "CR" for tables and identifiers.

---

## 2. Decision record

Decisions D-01 to D-16 were made by the project owner in response to clarifying questions. Decisions D-17 onward are derived design decisions made in this specification; they follow from the first group and from research findings.

### 2.1 Owner decisions

| ID | Decision | Consequence |
|---|---|---|
| **D-01** | Desired state lives in a **Git fleet repo** synced by Argo CD. The Portal opens one pull request per change. Each environment has a merge policy: `auto` (Portal merges immediately) or `approval` (a human approves first). | PostgreSQL holds inventory, catalog and audit only. See 2.3 for the rationale. |
| **D-02** | Git host is **Bitbucket Data Center** (self-hosted). | Git writes use the Git protocol over HTTPS; pull requests use the Data Center REST API. Both sit behind a provider interface (section 13.6). |
| **D-03** | The Controller **embeds a pinned copy of the DandyDeveloper `redis-ha` Helm chart** and renders it in-process with the Helm Go SDK. No Helm releases are stored. | Behavioural parity with existing Redis deployments. Section 8. |
| **D-04** | Existing instances are **discovered and operable but not adoptable**. | Agent reports all `Dragonfly` resources and redis-ha releases cluster-wide. Section 11.4. |
| **D-05** | (Refines D-02.) Bitbucket **Data Center**, not Cloud. | REST base path `/rest/api/latest`. Section 13.6. |
| **D-06** | **One environment maps to exactly one cluster.** The provisioning form has a single Environment dropdown. | `environments.cluster_id` is unique. |
| **D-07** | Managed instances live in **one shared namespace per cluster**. | Instance names are unique per cluster across both engines. Apps cannot mount instance Secrets, which drives D-09. |
| **D-08** | **Teams are managed in the Portal.** Keycloak only authenticates. | `teams`, `team_members` tables; platform admin flag in `users`. |
| **D-09** | Credentials reach app teams by **reveal in the Portal** and by **push to Azure Key Vault**. | Reveal is an audited Agent operation. Key Vault sync is done by the Controller. |
| **D-10** | Metrics charts are **sampled by the Agent** and stored in PostgreSQL with short retention. Grafana deep links are optional. | Section 11.7 and 13.9. |
| **D-11** | TLS certificates come from **cert-manager**; both engines get a TLS toggle. | Redis TLS scope is refined by D-21. |
| **D-12** | Redis is **always persistent** (PVC per pod, sized from memory). | No persistence toggle on the Redis form. |
| **D-13** | Dragonfly **"Shards" means threads per pod** (`--proactor_threads`), with CPU request and limit set to match. | No cluster mode. |
| **D-14** | The **CLI is a developer client** over the Portal API. | Section 16. Admin tasks stay in the UI. |
| **D-15** | Custom Redis configuration is exposed through an **admin-managed allow-list of keys** that any team member may set. | `config_keys` catalog table. The same mechanism covers Dragonfly flags (D-24). |
| **D-16** | For `approval` environments, approval may happen **in the Portal or in Bitbucket**; whichever comes first. | Section 13.6.6. |

### 2.2 Derived decisions

| ID | Decision | Rationale |
|---|---|---|
| **D-17** | The Kubernetes API group is `nanaki.io`, version `v1alpha1`. | Compile-time constant. Listed as an open item (22.1) in case the owner prefers a domain they control. |
| **D-18** | Two CRDs: `RedisInstance` and `InstanceCredential`. Dragonfly uses the upstream `Dragonfly` CRD unwrapped. | PROJECT.md forbids building on top of the Dragonfly CRDs. `InstanceCredential` exists because a password Secret cannot be committed to Git in plaintext; it is a sibling resource, not a wrapper. |
| **D-19** | For managed Redis the Controller sets the StatefulSet update strategy to `OnDelete` and **orchestrates rollouts itself**: replicas first, then a coordinated Sentinel failover, then the old master. | With `RollingUpdate` the master can be bounced up to N times per rollout (reverse-ordinal order). Controller orchestration gives exactly one failover and does not depend on the chart's preStop logic, which was rewritten in chart 4.48.0 days before this spec was written. |
| **D-20** | The Portal's canonical desired state is a small engine-neutral JSON document, the **InstanceSpec**. Manifests are a pure, deterministic function of `(InstanceSpec, environment settings, catalog entry)`. The InstanceSpec is embedded in the manifest as the `nanaki.io/spec` annotation. | Makes Git to database re-indexing lossless and lets the Portal detect hand-edited manifests by re-rendering and comparing. |
| **D-21** | Redis TLS in v1 is **TLS at the client edge**: clients speak TLS to HAProxy on 6379 and 6380. HAProxy to Redis, replication and Sentinel traffic stay plaintext inside the shared namespace, protected by NetworkPolicy. | The chart's native Redis TLS support has gaps (the `redis.conf` TLS block is gated on `sentinel.tlsPort`; HAProxy backends are plaintext; the read-only frontend has no `ssl`). End-to-end TLS is future work. |
| **D-22** | All managed instances **always have password auth**. | Dragonfly refuses to start with TLS and no auth method. One rule for both engines keeps the credential flows uniform. |
| **D-23** | Imperative operations that need a pod restart are expressed as **annotation patches made by the Agent**, never as direct pod deletion: on `RedisInstance` metadata (managed Redis), on the StatefulSet pod template (unmanaged redis-ha), on `spec.podMetadata.annotations` of the `Dragonfly` resource (all Dragonfly). | Keeps restart orchestration with the component that owns the workload (Nanaki Controller or Dragonfly operator). The Dragonfly operator uses `OnDelete` and overwrites direct StatefulSet edits. |
| **D-24** | The config allow-list covers both engines. For Dragonfly an allowed key is a server flag rendered as `--key=value` in `spec.args`. | Dragonfly needs at least `cache_mode` exposed (without it the instance returns OOM errors instead of evicting). Unknown flags abort Dragonfly startup, so free-form flags are unsafe. |
| **D-25** | Browser auth uses the **backend-for-frontend pattern**: the Portal backend runs the OIDC code flow and issues an opaque, HttpOnly session cookie. The CLI uses the OAuth device flow and sends a bearer access token. | Tokens never reach browser JavaScript. One API accepts both credential types. |
| **D-26** | The Portal supports **multiple replicas**. Cross-replica coordination uses PostgreSQL only: `LISTEN/NOTIFY` for wake-ups, row claims with `FOR UPDATE SKIP LOCKED`, advisory locks for singleton jobs. | No additional infrastructure (no Redis, no message broker) for the Portal itself. |
| **D-27** | Secrets revealed through the Portal are **sealed end to end** from the Agent to the Portal replica that serves the HTTP request, using an ephemeral X25519 key per request. | The value transits PostgreSQL (operation result row) only as ciphertext and is never readable from the database. |
| **D-28** | The Controller is the only writer of Redis passwords; it also applies a rotated password live to the engine. The Agent never writes Secrets. | Single owner for secret material. Section 8.9. |
| **D-29** | Dragonfly version entries carry a licence note, and the Portal tracks aggregate Dragonfly vCPUs (shards x replicas). | From Dragonfly v2.1 the licence allows free production use only up to 100 vCPUs in aggregate. Section 13.10. |
| **D-30** | Only one open change request per instance at a time. | Removes merge conflicts between Portal-generated changes; each change touches exactly one file. |

### 2.3 Why Git for desired state (the research question in PROJECT.md)

PROJECT.md asks whether desired state should live in Git or in PostgreSQL. The two options were compared on the properties that matter here:

| Property | Git fleet repo + Argo CD | PostgreSQL + Agent applies |
|---|---|---|
| Survives loss of the Portal DB | Yes. Clusters keep converging on Git. Inventory is re-indexed from Git. | No. Desired state is gone until a backup is restored; a stale restore can roll instances back. |
| Rollback and history | Native (`git revert`, PR history). | Must be built (versioned spec table, revert logic). |
| Review and approval | Native (pull request, reviewers, merge checks). | Must be built. |
| Fits existing practice | Yes. The organisation already runs Argo CD GitOps. | Introduces a second deployment path that bypasses Argo CD. |
| Portal is in the blast radius of a cluster | No. Portal outage stops changes, not reconciliation. | Yes. Agent needs the Portal to know what to apply. |
| Latency of a change | Seconds to a few minutes (commit, PR, merge, Argo CD sync). | Sub-second to seconds. |
| Complexity added to the Portal | Git client, PR state machine, webhook handling, re-indexer. | Apply engine in the Agent, drift detection, versioning. |

**Conclusion (D-01):** Git is the source of truth. PostgreSQL is a cache of desired state plus the system of record for things Git does not hold (catalog, teams, audit, operations, metrics). The latency cost is acceptable because provisioning already takes minutes for pods to become ready, and day-two operations that must be instant (restart, flush, diagnostics) do not go through Git at all (section 3.3).

What is lost if the database is lost and no backup exists: audit history, operation history, metric samples, team memberships, catalog entries. Mitigation: CloudNativePG scheduled backups (section 19.4), and the catalog can be exported to and seeded from a YAML file (section 13.12).

---

## 3. System architecture

### 3.1 Topology

```
                         ┌──────────────────────── Portal cluster ───────────────────────┐
                         │                                                               │
   Browser ──HTTPS──────▶│  Portal (N replicas)                    PostgreSQL (CNPG)     │
   nanaki CLI ──HTTPS───▶│   ├─ HTTP :8080  SPA + REST + webhooks  inventory, catalog,   │
                         │   ├─ gRPC :9090  agent hub              audit, operations,    │
   Keycloak ◀──OIDC─────▶│   └─ HTTP :8081  health + metrics       metrics, sessions     │
                         └───────┬───────────────────────────────▲───────────────────────┘
                                 │ git push + REST (PRs)         │ gRPC bidi stream, TLS,
                                 ▼                               │ outbound from clusters
                    ┌─────────────────────────┐                  │
                    │ Bitbucket Data Center   │                  │
                    │ fleet repo (truth)      │                  │
                    └────────────┬────────────┘                  │
                                 │ Argo CD pulls                 │
        ┌────────────────────────▼───────────────────────────────┴──────────────┐
        │ Target cluster (one per environment)                                  │
        │                                                                       │
        │  Argo CD ──applies──▶ RedisInstance, InstanceCredential, Dragonfly,   │
        │                        Certificate, NetworkPolicy                     │
        │                                                                       │
        │  nanaki-system namespace          shared instance namespace           │
        │   ├─ Controller ──reconciles────▶ redis-ha objects, Secrets, Certs    │
        │   └─ Agent ──watches, commands──▶ Redis pods, Dragonfly pods          │
        │                                                                       │
        │  Dragonfly operator (pre-existing) ──reconciles──▶ Dragonfly pods     │
        │  cert-manager (pre-existing)        Azure Key Vault (external)        │
        └───────────────────────────────────────────────────────────────────────┘
```

### 3.2 Component responsibilities

| Component | Owns | Must not |
|---|---|---|
| **Portal** | Users, teams, catalog, change requests, operations, audit, metric storage. Rendering manifests. Writing to the fleet repo. Routing commands to agents. | Talk to any Kubernetes API or any Redis/Dragonfly instance directly. Store secret values. |
| **Controller** | Everything a `RedisInstance` expands into. Password generation and rotation. Key Vault sync. Redis rollout orchestration. | Call the Portal. Depend on the Agent. |
| **Agent** | Observing instances (managed and unmanaged). Sampling metrics. Executing operations. | Create or modify workloads beyond the annotation patches in D-23. Write Secrets. Accept inbound connections. |
| **Argo CD** (existing) | Applying the fleet repo to clusters, pruning removed manifests. | n/a |
| **Dragonfly operator** (existing) | Everything a `Dragonfly` resource expands into. | n/a |

The Controller and Agent are independent: either can be down without breaking the other. A cluster with the Controller but no Agent still reconciles Git; a cluster with the Agent but no Controller still reports and operates Dragonfly and unmanaged Redis.

### 3.3 Three planes

Every feature belongs to exactly one of three planes. Keeping them separate is the central architectural rule.

| Plane | Carries | Path | Latency | Durable record |
|---|---|---|---|---|
| **Desired state** | Create, change spec (version, memory, replicas, config, TLS, snapshot schedule), delete | Portal → Git PR → Argo CD → Controller / Dragonfly operator | Seconds to minutes | Git history, `change_requests` |
| **Observed state** | Status, topology, pod health, metric samples | Agent → gRPC stream → Portal → PostgreSQL → UI | 1 to 30 seconds | `instances.observed`, `metric_samples` |
| **Operations** | Restart, flush, diagnostics, reveal credentials, rotate credentials | Portal → gRPC stream → Agent → instance | Sub-second to minutes | `operations`, `audit_log` |

Rules:

1. A feature that changes what should exist **MUST** go through the desired-state plane. The Portal **MUST NOT** ask an Agent to change a spec field.
2. A feature that acts on what does exist without changing its spec **MUST** go through the operations plane.
3. The Portal **MUST** treat the observed-state plane as the only evidence that a desired-state change has taken effect (a merged PR is not "done"; an Agent report showing the new change ID is).

### 3.4 Key flows

Each step names the section that specifies it.

#### 3.4.1 Provision (both engines)

1. User submits the provisioning form. `POST /api/v1/instances` (§14.4).
2. Portal validates against catalog, environment settings and naming rules (§6), checks authorisation (§13.4), then in one transaction inserts an `instances` row (`status = requested`) and a `change_requests` row (`type = create`, `status = pending`).
3. The GitOps worker claims the change request (§13.6.5), renders the manifest file (§10.3), pushes a branch `nanaki/<change-id>` with one commit adding `clusters/<cluster>/<engine>/<name>.yaml`, and opens a pull request.
4. Merge policy `auto`: the worker merges as soon as Bitbucket reports the PR mergeable. Policy `approval`: the change request waits in `awaiting_approval` until D-16 is satisfied.
5. Argo CD syncs the merged commit to the cluster.
6. Redis: the Controller reconciles the `RedisInstance` (§8). Dragonfly: the Controller reconciles the `InstanceCredential`, cert-manager issues the `Certificate`, the Dragonfly operator reconciles the `Dragonfly` resource (§9).
7. The Agent sees the new resource, reports it with its `nanaki.io/instance-id` and `nanaki.io/change-id` annotations (§11.3). The Portal marks the change request `applied` and the instance follows observed status to `ready`.

#### 3.4.2 Change spec (upgrade version, resize, replicas, config, snapshot schedule)

Same as provisioning from step 2, with `type = update`, modifying the existing file. For Redis the Controller's rollout manager performs the pod replacement (§8.7); for Dragonfly the operator does.

#### 3.4.3 Delete

Same path with `type = delete`; the commit removes the file. Argo CD prunes the resources. The `RedisInstance` finalizer removes PVCs and the Key Vault secret according to policy (§8.10). The Agent reports the resource gone; the Portal marks the instance `deleted`.

#### 3.4.4 Restart, flush, diagnostics, reveal, rotate

1. User triggers the action. `POST /api/v1/instances/{id}/operations` (§14.6).
2. Portal authorises, writes an `operations` row (`status = queued`), notifies replicas.
3. The replica holding the cluster's stream claims the row and sends a `Command` (§12.4).
4. The Agent executes (§11.6) and streams `CommandProgress` and a final `CommandResult`.
5. Portal stores the result, emits a server-sent event; the UI updates.

#### 3.4.5 Discovery of unmanaged instances

On every connect the Agent sends a full snapshot of all instances it can see (§11.3). The Portal upserts any it does not know as `managed = false` (§13.7.4).

### 3.5 Failure behaviour

| Failure | Effect | Recovery |
|---|---|---|
| Portal down | No UI, no new changes or operations. Clusters keep running and keep converging on Git. Agents retry with backoff. | Portal restarts; agents reconnect and send full snapshots. |
| Agent down or partitioned | Cluster shows `disconnected` after 45 s. Observed state goes stale (UI shows its age). Operations for that cluster fail fast with `cluster_offline`. Desired-state changes still merge and apply. | Agent reconnects; full snapshot reconciles the Portal's view. |
| Controller down | Existing Redis instances keep serving. New or changed `RedisInstance` resources are not acted on. | Controller restarts and reconciles from the API server. |
| Bitbucket unreachable | Change requests stay `pending` or `pr_open`; the worker retries with backoff. Operations are unaffected. | Automatic. |
| Argo CD not syncing | Change requests stay `merged`. After 10 minutes the UI flags "waiting for cluster sync". | Operator fixes Argo CD; the Agent report completes the change request. |
| PostgreSQL lost | Portal unavailable. Clusters unaffected. | Restore backup, or start empty and run the re-index procedure (§13.11). |
| Portal replica holding a stream dies | Agent's stream breaks; it reconnects to another replica. In-flight operations dispatched by the dead replica time out at their deadline. | Automatic; user retries the operation. |

### 3.6 Network and trust boundaries

| From | To | Port / protocol | Auth | Notes |
|---|---|---|---|---|
| Browser, CLI | Portal | 443 HTTPS (ingress → :8080) | Session cookie or bearer JWT | |
| Portal | Keycloak | 443 HTTPS | OIDC client secret | |
| Portal | Bitbucket DC | 443 HTTPS (Git + REST) | HTTP access token | Service account |
| Bitbucket DC | Portal | 443 HTTPS `/webhooks/bitbucket` | HMAC signature | Optional; polling is the fallback |
| Agent | Portal | 443 gRPC over TLS (ingress → :9090) | Per-cluster bearer token | **Only** connection between a target cluster and the Portal; outbound from the cluster |
| Agent | Kubernetes API | in-cluster | ServiceAccount | |
| Agent | Redis pods | 6379 (Redis), 26379 (Sentinel), plaintext | Instance password | Pod IPs, not Services |
| Agent | Dragonfly pods | 9999 admin port, plaintext | None (operator sets `--admin_nopass`) | NetworkPolicy restricts who can reach 9999 (§9.5) |
| Controller | Kubernetes API | in-cluster | ServiceAccount | |
| Controller | Redis pods | 6379, 26379 | Instance password | Rollout orchestration and live password rotation only |
| Controller | Dragonfly pods | 9999 | None | Live password rotation only |
| Controller | Azure Key Vault | 443 HTTPS | Azure Workload Identity | |
| Apps | Redis HAProxy Service | 6379 primary, 6380 read-only | Password; TLS when enabled | |
| Apps | Dragonfly Service | 6379 | Password; TLS when enabled | |

---

## 4. Repository layout and engineering conventions

### 4.1 Directory tree

The repository is a single Go module plus one Node project. The existing empty directories (`api`, `charts`, `cmd`, `internal`, `proto`, `web`) are kept and used as follows.

```
nanaki/
├── PROJECT.md                      Original brief (do not edit)
├── SPEC.md                         This document
├── README.md                       Quick start for contributors
├── Makefile                        Single entry point for build, test, lint, generate (§4.5)
├── go.mod / go.sum
├── buf.yaml / buf.gen.yaml         Protobuf lint and code generation config
├── sqlc.yaml                       SQL to Go code generation config
├── .golangci.yml                   Linter config
│
├── api/
│   ├── v1alpha1/                   Kubernetes API types (kubebuilder markers)
│   │   ├── doc.go                  Package doc + groupName marker
│   │   ├── groupversion_info.go    SchemeBuilder, GroupVersion
│   │   ├── redisinstance_types.go
│   │   ├── instancecredential_types.go
│   │   └── zz_generated.deepcopy.go   (generated)
│   └── openapi/
│       └── portal.yaml             OpenAPI 3.1 contract for the Portal REST API (hand-written, §14)
│
├── proto/
│   └── nanaki/agent/v1/agent.proto Agent protocol (§12)
│
├── cmd/
│   ├── portal/main.go              Wire config, DB, servers; nothing else
│   ├── controller/main.go
│   ├── agent/main.go
│   └── cli/main.go                 Builds the `nanaki` binary
│
├── internal/
│   ├── agentpb/                    Generated Go for agent.proto (generated)
│   ├── buildinfo/                  Version, commit, date injected via -ldflags
│   ├── naming/                     Instance name rules, derived resource names, label/annotation keys
│   ├── instancespec/               InstanceSpec type, validation, sizing formulas (§6)
│   ├── manifest/                   InstanceSpec → fleet repo YAML, and the reverse parse (§10)
│   ├── engine/                     Redis and Dragonfly wire-level clients and parsers
│   │   ├── redisconn/              Dial helpers (password, TLS), INFO parser, ROLE, SLOWLOG decode
│   │   ├── sentinel/               Sentinel queries, coordinated failover
│   │   └── dragonfly/              Admin-port client, Dragonfly-specific command handling
│   │
│   ├── controller/                 Controller binary internals (§8)
│   │   ├── config/                 Flags and ControllerConfig file
│   │   ├── redisinstance/          RedisInstance reconciler
│   │   ├── credential/             InstanceCredential reconciler
│   │   ├── chart/                  Embedded redis-ha chart, values builder, renderer
│   │   ├── apply/                  Server-side apply, inventory, prune
│   │   ├── rollout/                OnDelete rollout manager
│   │   ├── volume/                 PVC expansion
│   │   └── keyvault/               Azure Key Vault client wrapper
│   │
│   ├── agent/                      Agent binary internals (§11)
│   │   ├── config/
│   │   ├── stream/                 gRPC client, reconnect, send queue
│   │   ├── inventory/              Informers, discovery, Instance message builder
│   │   ├── sampler/                Metrics sampling loop
│   │   ├── commands/               One file per command executor
│   │   └── access/                 Resolve how to reach and authenticate to an instance
│   │
│   ├── portal/                     Portal binary internals (§13)
│   │   ├── config/
│   │   ├── db/                     Migrations, sqlc queries, generated code, tx helper
│   │   │   ├── migrations/         Goose SQL migrations (embedded)
│   │   │   ├── queries/            *.sql inputs for sqlc
│   │   │   └── dbgen/              (generated)
│   │   ├── auth/                   OIDC login, sessions, bearer validation, CSRF
│   │   ├── authz/                  Permission checks
│   │   ├── catalog/                Versions, environments, cost centers, config keys
│   │   ├── teams/
│   │   ├── instances/              Instance service: create, update, delete, read models
│   │   ├── gitops/                 Change request state machine, worker, indexer
│   │   │   ├── gitrepo/            go-git wrapper: clone, commit, push
│   │   │   └── bitbucketdc/        Bitbucket Data Center REST client + webhook decoding
│   │   ├── hub/                    Agent hub: gRPC server, stream registry, snapshot ingest
│   │   ├── operations/             Operation lifecycle, dispatch, result sealing
│   │   ├── metrics/                Metric sample storage, partitions, query bucketing
│   │   ├── events/                 Postgres LISTEN fan-out + SSE broker
│   │   ├── audit/
│   │   ├── jobs/                   Background job runner (advisory-lock singletons)
│   │   └── httpapi/                Echo server, routes, handlers, DTOs, error mapping
│   │
│   ├── cli/                        CLI commands (§16)
│   └── testutil/                   Shared test helpers (regular package, §4.2.3)
│
├── tools/
│   ├── filelint/                   Analyzer enforcing §4.2.1 and §4.2.2
│   └── vendor-chart/               Script that fetches and verifies the redis-ha chart (§8.3)
│
├── charts/
│   ├── nanaki-portal/              Helm chart: Portal Deployment, Service, Ingress, config
│   └── nanaki-cluster/             Helm chart: CRDs, Controller, Agent, RBAC, shared namespace
│
├── deploy/
│   ├── argocd/                     Example Application manifests and health checks (§10.5)
│   └── dev/                        kind config, Keycloak realm export, local Postgres, Gitea-free dev notes
│
├── web/                            React + TypeScript + Vite SPA (§15)
│
└── test/
    ├── e2e/                        kind-based end-to-end suites (§20.4)
    └── fixtures/                   Golden manifests, INFO samples, webhook payloads
```

Rules:

- `cmd/*/main.go` **MUST** contain only wiring: parse config, construct dependencies, start, wait for signal, shut down. No business logic.
- Nothing outside `internal/portal` may import from `internal/portal`; the same holds for `internal/controller`, `internal/agent` and `internal/cli`. Code shared between binaries lives in the top-level `internal/*` packages (`naming`, `instancespec`, `manifest`, `engine`, `agentpb`, `buildinfo`).
- `internal/portal` **MUST NOT** import `k8s.io/client-go` or `sigs.k8s.io/controller-runtime`. It may import `api/v1alpha1` and upstream API types only to build typed manifests for serialisation.

### 4.2 Go conventions

These rules implement style items 5 and 6 of PROJECT.md. They are enforced in CI (§4.3).

#### 4.2.1 Types and their methods live together

1. Every method of a named type **MUST** be declared in the same file as the type declaration. A type's methods **MUST NOT** be spread across files.
2. A file **SHOULD** declare one primary exported type, its constructor (`NewX`), its methods, and the small unexported helper types and functions that only it uses. The file is named after the primary type in lower snake case: type `RolloutManager` lives in `rollout_manager.go`.
3. Closely related small types (for example a request and response pair, or an enum with its string method) **MAY** share a file named after the concept (`diagnostics.go`).
4. If a file grows past roughly 600 lines because a type has too many methods, the type is doing too much: split the **type** into collaborating types, each in its own file. Do not split the file.
5. Free functions live in a file named for what they do (`sizing.go`), not in `util.go` or `helpers.go`. Files named `util.go`, `utils.go`, `helpers.go`, `common.go` or `misc.go` are forbidden.
6. Generated files are exempt from rule 1 (deep-copy methods in `zz_generated.deepcopy.go`, protobuf methods in `*.pb.go`, sqlc output). Generated files **MUST** carry the standard `// Code generated ... DO NOT EDIT.` header so the linter can recognise them.

#### 4.2.2 Tests mirror the file under test

1. All tests for code in `x.go` **MUST** be in `x_test.go` in the same directory. `controller.go` is tested only by `controller_test.go`.
2. A `_test.go` file **MUST** have a sibling source file with the same base name. The only exception is `main_test.go` containing nothing but `TestMain`.
3. Test function names start with the identifier under test: `TestRolloutManager_NextStep_SkipsReadyPods`, `TestComputeStorageGb`.
4. Tests use the same package name as the code (white-box) unless the package's public API is what is being verified, in which case `package foo_test` in the same `x_test.go` file is allowed.
5. Table-driven tests are the default for pure functions. Each case has a `name` field and runs under `t.Run`.

#### 4.2.3 Shared test helpers

Helpers used by more than one test file **MUST NOT** live in a `_test.go` file. They go in `internal/testutil` (or a `<pkg>test` sub-package next to the package they support, for example `internal/portal/db/dbtest`). These are regular packages with their own tests where non-trivial.

#### 4.2.4 Documentation and readability

1. Every package has a `doc.go` with a package comment that states what the package is for, what it deliberately does not do, and its main entry points.
2. Every exported identifier has a doc comment starting with its name. Every unexported type and every function longer than about 15 lines has a comment explaining its purpose.
3. Comments explain **why** (invariants, ordering constraints, failure modes, links to the relevant SPEC section such as `// See SPEC §8.7.3`). They do not restate the code.
4. Functions **SHOULD** stay under about 60 lines and three levels of nesting. Extract named helper functions rather than writing long inline blocks.
5. No named-result naked returns. No `init()` functions except for scheme registration in `api/v1alpha1` and cobra command wiring.
6. Names are full words (`instance`, `changeRequest`), not abbreviations, except for conventional short receivers and loop indices.

#### 4.2.5 Errors, context, logging

1. Errors are wrapped with context using `fmt.Errorf("render chart for %s: %w", key, err)`. Messages are lower case, no trailing punctuation.
2. Sentinel errors and typed errors are declared in the package that produces them (`var ErrNotFound = errors.New(...)`), and callers use `errors.Is` / `errors.As`.
3. `context.Context` is the first parameter of every function that does I/O. No context is stored in a struct, except the root context of a long-running worker.
4. Logging uses `log/slog` with structured key/value pairs. The logger is passed explicitly or carried in context; there is no package-level logger. Controller code uses `logr` via controller-runtime, backed by the same slog handler.
5. Secret values (passwords, tokens, private keys, revealed credentials) **MUST NOT** be logged, placed in error messages, or included in audit payloads. Types that hold secrets implement `slog.LogValuer` returning `"[REDACTED]"`.
6. Time is injected (`clock.Clock` interface in `internal/testutil`-compatible form) wherever logic depends on it, so tests do not sleep.

#### 4.2.6 Dependencies between layers (Portal)

Handlers (`httpapi`) call services (`instances`, `teams`, `catalog`, `operations`, `gitops`). Services call the database through sqlc-generated queries wrapped by small repository types defined in the service's own package. Services do not import `httpapi`. Cross-service calls go through narrow interfaces declared by the consumer.

### 4.3 Enforcement

`tools/filelint` is a `golang.org/x/tools/go/analysis` multi-checker run by `make lint` and in CI. It fails the build when:

| Check | Rule |
|---|---|
| `methodfile` | A method's receiver type is declared in a different file of the same package (generated files exempt). §4.2.1 rule 1. |
| `testfile` | A `_test.go` file has no sibling source file with the same base name (except `main_test.go`). §4.2.2 rule 2. |
| `testname` | A `Test*` function in `x_test.go` exercises no identifier declared in `x.go` (heuristic: the test name's first segment must match a top-level identifier in `x.go`). §4.2.2 rule 3. |
| `bannedfile` | A file is named `util.go`, `utils.go`, `helpers.go`, `common.go` or `misc.go`. §4.2.1 rule 5. |
| `pkgdoc` | A package lacks `doc.go` with a package comment. §4.2.4 rule 1. |

`golangci-lint` additionally enables at least: `errcheck`, `govet`, `staticcheck`, `revive` (with `exported` rule so missing doc comments fail), `gocritic`, `errorlint`, `contextcheck`, `bodyclose`, `sqlclosecheck`, `gosec`, `misspell`, `unparam`, `funlen` (60 lines / 40 statements, tests excluded), `nestif`, `depguard` (to enforce the import boundaries in §4.1).

### 4.4 Frontend conventions

Specified in §15.2. In short: TypeScript `strict`, one component per file named after the component, a colocated `Component.test.tsx` per component with logic, feature folders, no default exports except route modules, API types generated from `api/openapi/portal.yaml`.

### 4.5 Makefile targets

| Target | Does |
|---|---|
| `make generate` | `controller-gen` (deepcopy + CRDs into `charts/nanaki-cluster/crds/`), `buf generate`, `sqlc generate`, `openapi-typescript` for the web client. |
| `make verify-generate` | Runs `generate` and fails if the working tree changed. Used in CI. |
| `make lint` | `golangci-lint run`, `go run ./tools/filelint ./...`, `buf lint`, `buf breaking` against `main`, web `eslint` and `tsc --noEmit`. |
| `make test` | `go test ./... -race` (unit + envtest + testcontainers), web `vitest run`. |
| `make test-e2e` | kind-based end-to-end suite (§20.4). |
| `make build` | Builds four Go binaries into `bin/` and the web bundle into `web/dist`. |
| `make docker` | Builds images `nanaki-portal`, `nanaki-controller`, `nanaki-agent` (multi-stage, distroless, non-root). The Portal image embeds `web/dist`. |
| `make vendor-chart` | Fetches and verifies the pinned redis-ha chart (§8.3). |
| `make dev-up` / `make dev-down` | Local stack: kind cluster, Postgres, Keycloak with a seeded realm (§19.6). |

### 4.6 Continuous integration

A pipeline definition is out of scope for the code, but the repository **MUST** be buildable and testable with only: Go, Node, Docker, `make`. CI runs `make verify-generate lint test build` on every PR and `make test-e2e` on merge to `main`.

---

## 5. Technology stack and pinned versions

Versions were verified against upstream registries on 2026-12-21. Implementers **MUST** start from these exact versions. Patch upgrades are allowed; minor or major upgrades require updating this table in the same change.

### 5.1 Toolchain

| Tool | Version | Notes |
|---|---|---|
| Go | 1.27.5 | `go.mod` already declares it. Several dependencies require Go ≥ 1.26. |
| Node.js | 26 LTS | Required by Vite 8, Vitest 5, MSW 3. |
| Buf CLI | 1.76.0 | `buf.gen.yaml` `version: v2`. |
| controller-gen | 0.23.0 | Pairs with k8s.io v0.37. |
| sqlc | 1.31.1 | pgx/v5 output. |
| golangci-lint | 2.16.0 | Config file needs `version: "2"`. |
| oapi-codegen | 2.9.0 | Installed with `go get -tool`. |
| kind | 0.33.0 | Local and e2e clusters. |

### 5.2 Go modules

| Area | Module | Version | Notes |
|---|---|---|---|
| HTTP | `github.com/labstack/echo/v5` | v5.5.0 | PROJECT.md requires the latest Echo. See 5.4 for v5 API traps. Do not use v4. |
| HTTP | `github.com/oapi-codegen/runtime` | v1.10.0 | Needed by generated server code. |
| HTTP | `github.com/oapi-codegen/echo-v5-middleware` | v0.3.0 | Validates requests against the OpenAPI document. |
| gRPC | `google.golang.org/grpc` | v1.86.0 | |
| gRPC | `google.golang.org/protobuf` | v1.36.12 | With `protoc-gen-go-grpc` v1.6.2. |
| PostgreSQL | `github.com/jackc/pgx/v5` | v5.13.0 | Do not go below v5.12 (security fixes). |
| PostgreSQL | `github.com/pressly/goose/v3` | v3.30.2 | Embedded SQL migrations. |
| Kubernetes | `sigs.k8s.io/controller-runtime` | v0.25.3 | |
| Kubernetes | `k8s.io/api`, `k8s.io/apimachinery`, `k8s.io/client-go` | v0.37.4 | **Do not** take v0.38.x; no matching controller-runtime exists yet. |
| Helm | `helm.sh/helm/v4` | v4.3.3 | Library use only (chart loading and template rendering). Helm 3 is end-of-life. |
| Redis client | `github.com/redis/go-redis/v9` | v9.24.1 | Used for both Redis and Dragonfly (RESP compatible). |
| Git | `github.com/go-git/go-git/v5` | v5.19.5 | v6 is still beta; do not use it. |
| OIDC | `github.com/coreos/go-oidc/v3` | v3.22.0 | |
| OAuth2 | `golang.org/x/oauth2` | v0.38.0 | |
| Crypto | `golang.org/x/crypto` | latest | `nacl/box` for D-27. |
| Config | `github.com/knadh/koanf/v2` | v2.4.1 | YAML file + environment overrides. |
| CLI | `github.com/spf13/cobra` | v1.10.2 | |
| Cron parsing | `github.com/robfig/cron/v3` | v3.0.1 | Validation of snapshot schedules only. |
| Metrics | `github.com/prometheus/client_golang` | v1.25.0 | |
| Tracing (optional) | `go.opentelemetry.io/otel` | v1.48.0 | Off by default. |
| Tests | `github.com/stretchr/testify` | v1.12.1 | `require` and `assert` only; no suites. |
| Tests | `github.com/testcontainers/testcontainers-go` (+ `modules/postgres`) | v0.45.0 | Portal database tests. |
| Azure | `github.com/Azure/azure-sdk-for-go/sdk/security/keyvault/azsecrets` | v1.5.1 | Controller only. |
| Azure | `github.com/Azure/azure-sdk-for-go/sdk/azidentity` | v1.15.0 | `NewWorkloadIdentityCredential`. |

No third-party Bitbucket client library is used. The maintained options are either Cloud-only or stale; `internal/portal/gitops/bitbucketdc` is a thin hand-written client over about fifteen endpoints (§13.6.4).

**IDs.** All primary keys are UUID version 7 (time-ordered). Use the Go 1.27 standard library `uuid` package if it can generate version 7; otherwise `github.com/google/uuid` (`uuid.NewV7`). Wrap generation in `internal/naming.NewID()` so the choice is made once.

**Foreign Kubernetes APIs.** Nanaki reads and writes three resource kinds it does not own: cert-manager `Certificate`, Dragonfly `Dragonfly`, and (optionally) Prometheus `ServiceMonitor`. It **MUST NOT** import those projects' Go modules. Instead `internal/foreignapi` declares minimal typed mirrors of exactly the fields Nanaki reads or writes, with JSON tags, plus converters to and from `unstructured.Unstructured`. Contract tests validate rendered objects against the upstream CRD schemas vendored under `test/fixtures/crds/` (§20.2). This keeps the dependency graph small and decouples Nanaki from operator release cadence. Add `internal/foreignapi/` to the tree in §4.1.

### 5.3 Frontend packages

| Package | Version | Notes |
|---|---|---|
| `react`, `react-dom` | 19.3.1 | |
| `typescript` | **6.0.3** | Deliberately not 7.x: TypeScript 7 (native compiler) is not yet supported by typescript-eslint. Revisit when it is. |
| `vite` | 8.4.5 | Rolldown-based. |
| `@vitejs/plugin-react` | 6.3.1 | |
| `@mui/material`, `@mui/icons-material` | 9.6.0 | With `@emotion/react` and `@emotion/styled` 11. |
| `@mui/x-data-grid` | 9.20.0 | **Community (MIT) edition only.** No Pro or Premium features (§15.6). |
| `@mui/x-charts` | 9.20.0 | Community edition. |
| `@tanstack/react-query` | 5.108.9 | |
| `react-router` | 8.5.5 | Data mode. `react-router-dom` no longer exists; import `RouterProvider` from `react-router/dom`. |
| `react-hook-form` | 7.94.0 | With `@hookform/resolvers` 7.0.24. |
| `zod` | 4.6.7 | |
| `@hey-api/openapi-ts` | 0.99.0 | Generates the typed API client from `api/openapi/portal.yaml`. Chosen over `openapi-typescript` because it declares TypeScript 6 support. |
| `vitest` | 5.1.2 | |
| `@testing-library/react` | 16.3.3 | With `@testing-library/user-event` 14.6.15 and `@testing-library/jest-dom` 8.0.0. |
| `msw` | 3.0.13 | API mocking in component tests. |
| `@playwright/test` | 1.66.1 | Browser end-to-end tests. |
| `eslint` | 10.17.0 | Flat config. With `typescript-eslint` 8.77.0, `eslint-plugin-react-hooks` 7.1.1, `eslint-plugin-react-refresh` 0.5.8. |
| `prettier` | 3.10.3 | |

No OIDC library is used in the browser (D-25).

### 5.4 Echo v5 notes for implementers

Echo v5 differs from the v4 API that most examples and older generated code use. The following are the points that cause silent bugs:

1. Handler signature is `func(c *echo.Context) error`. `Context` is a struct. There is no custom-context embedding; attach request-scoped values with `c.Set` and read them with `echo.ContextGet[T](c, key)`.
2. The error handler signature is `func(c *echo.Context, err error)` (arguments swapped relative to v4).
3. `echo.ErrNotFound` and `echo.ErrMethodNotAllowed` are **not** `*echo.HTTPError`. Derive the status with `echo.StatusCode(err)`; a v4-style type assertion turns 404 and 405 into 500.
4. `e.Logger` is a `*slog.Logger`. Use `middleware.RequestLoggerWithConfig` (its `LogValuesFunc` is mandatory). `middleware.Logger` no longer exists.
5. Start with `echo.StartConfig{Address: ..., GracefulTimeout: ...}.Start(ctx, e)` where `ctx` comes from `signal.NotifyContext`. `e.Shutdown` and `e.Server` no longer exist.
6. SPA fallback: `middleware.StaticWithConfig(middleware.StaticConfig{Filesystem: webFS, HTML5: true})`.
7. Behind an ingress or gateway set `e.IPExtractor` explicitly; do not trust `X-Forwarded-For` by default.
8. JWT middleware is not in-tree. Nanaki does not use `echo-jwt`; bearer tokens are verified by a small middleware built on `go-oidc` (§13.3.4).
9. Server stubs are generated with oapi-codegen using `echo5-server: true` and `strict-server: true`.

### 5.5 Runtime platform assumptions

| Dependency | Assumed version | Used for |
|---|---|---|
| Kubernetes (target clusters, AKS) | ≥ 1.33 | Tested against 1.37 in envtest. |
| Argo CD | ≥ 3.1 (current 3.6.7) | Syncing the fleet repo. 3.1 made server-side diff stable, which §10.5 relies on. |
| cert-manager | ≥ 1.18 (current 1.22) | `cert-manager.io/v1` `Certificate`. |
| Dragonfly operator | ≥ 1.8.0 (current 1.9.0) | 1.8 added `persistentVolumeClaimRetentionPolicy` and `additionalVolumeMounts`; 1.7 removed `networkPolicyEnabled`. |
| Dragonfly server | 2.0.x or ≥ 2.1 | See D-29 for the licence difference. |
| Redis | 7.2 to 8.12 | Images must contain `sh`, `redis-cli`, `redis-check-rdb`, `getent`, `timeout`, `awk`, `sed` (the official Alpine images do). |
| redis-ha chart | **4.52.0** (vendored, §8.3) | |
| PostgreSQL | 18 (CloudNativePG) | Uses declarative partitioning, `date_bin`, `LISTEN/NOTIFY`, advisory locks. Nothing newer than PostgreSQL 15 features is required. |
| Keycloak | 26.x | OIDC provider. |
| Bitbucket Data Center | ≥ 8.15 (current LTS 10.2) | HTTP access tokens, REST API `latest`. |
| Gateway API | v1 (`HTTPRoute`, `GRPCRoute`) | Preferred way to expose the Portal. ingress-nginx is retired upstream; classic `Ingress` remains available as a chart option (§19.2). |

---

## 6. Domain model and rules

This section defines the concepts shared by every component. The Go home of each rule is named so that the rule is implemented once.

### 6.1 Engines and kinds

```go
// package instancespec
type Engine string

const (
    EngineRedis     Engine = "redis"
    EngineDragonfly Engine = "dragonfly"
)
```

The Agent additionally distinguishes the Kubernetes source of an instance (`ResourceKind`, §12.3): `REDIS_INSTANCE` (managed Redis), `REDIS_HA_RELEASE` (unmanaged redis-ha Helm release), `DRAGONFLY` (any `Dragonfly` resource).

### 6.2 Instance names

Implemented in `internal/naming`.

1. An instance name **MUST** match `^[a-z][a-z0-9-]{1,38}[a-z0-9]$` (3 to 40 characters, DNS label, starts with a letter).
2. A name **MUST NOT** end with any reserved suffix: `-server`, `-haproxy`, `-configmap`, `-credentials`, `-tls`, `-pdb`, `-sentinel`, `-secret`, `-redis`, `-proxy`, or match `-announce-[0-9]+$` or `-[0-9]+$`.
3. A name **MUST** be unique within a cluster's shared namespace across **both** engines, including against unmanaged instances the Agent has reported in that namespace.
4. Names are immutable.

Rules 2 and 3 exist because both engines derive Kubernetes object names from the instance name and the namespace is shared (D-07):

| Object | Redis instance `n` | Dragonfly instance `n` |
|---|---|---|
| Primary resource | `RedisInstance/n` | `Dragonfly/n` |
| Credential resource and Secret | `InstanceCredential/n`, `Secret/n-credentials` | same |
| Certificate and Secret (TLS on) | `Certificate/n-tls`, `Secret/n-tls` | same |
| Workload | `StatefulSet/n-server`, `Deployment/n-haproxy` | `StatefulSet/n` |
| Pods | `n-server-<i>`, `n-haproxy-<hash>` | `n-<i>` |
| PVCs | `data-n-server-<i>` | `df-n-<i>`, `tiering-n-<i>` |
| Services | `n` (headless), `n-announce-<i>`, `n-haproxy` | `n` |
| ConfigMaps | `n-configmap`, `n-health-configmap` | none |
| PDBs | `n-pdb`, `n-haproxy-pdb` | `n` |
| NetworkPolicies | `n-redis`, `n-proxy` | `n` |
| ServiceAccounts | `n`, `n-haproxy` | none |

The redis-ha chart fails to render when its full name exceeds 45 characters; the 40-character limit leaves headroom.

**Client endpoints** (shown in the Portal and CLI), where `ns` is the shared namespace:

| Engine | Purpose | Host | Port |
|---|---|---|---|
| Redis | Read/write (current master) | `n-haproxy.ns.svc.cluster.local` | 6379 |
| Redis | Read-only (load-balanced replicas) | `n-haproxy.ns.svc.cluster.local` | 6380 |
| Dragonfly | Read/write (current master) | `n.ns.svc.cluster.local` | 6379 |

### 6.3 Labels and annotations

Constants live in `internal/naming/keys.go`.

| Key | On | Value | Set by |
|---|---|---|---|
| label `app.kubernetes.io/managed-by` | every Nanaki-rendered object | `nanaki` | Portal renderer, Controller |
| label `nanaki.io/instance` | primary resource, pods, all child objects | instance name | Portal renderer, Controller |
| label `nanaki.io/engine` | same | `redis` \| `dragonfly` | same |
| label `nanaki.io/team` | primary resource and pods | team slug | Portal renderer |
| label `nanaki.io/cost-center` | primary resource and pods | cost center code | Portal renderer |
| label `nanaki.io/environment` | primary resource | environment name | Portal renderer |
| annotation `nanaki.io/instance-id` | primary resource | Portal instance UUID | Portal renderer |
| annotation `nanaki.io/change-id` | primary resource | UUID of the change request that produced this revision | Portal renderer |
| annotation `nanaki.io/spec` | primary resource | Compact JSON InstanceSpec (§6.4) | Portal renderer |
| annotation `nanaki.io/requested-by` | primary resource | Email of the requester of the last change | Portal renderer |
| annotation `nanaki.io/restart-requested-at` | `RedisInstance` metadata | RFC 3339 timestamp | Agent (D-23) |
| annotation `nanaki.io/rotate-requested-at` | `InstanceCredential` metadata | RFC 3339 timestamp | Agent |
| annotation `nanaki.io/restarted-at` | pod templates | RFC 3339 timestamp | Controller (Redis), Agent via `spec.podMetadata.annotations` (Dragonfly) |
| annotation `nanaki.io/credentials-version` | Redis and HAProxy pod templates | integer | Controller |
| label `nanaki.io/component` | Redis instance pod templates | `redis` \| `proxy` | Controller |
| annotation `nanaki.io/tls-cert-hash` | HAProxy pod template | hex SHA-256 of `tls.crt` | Controller |

Team and cost-center labels are on pods so that cost-allocation tooling can attribute spend. Consequence: changing an instance's team or cost center changes the pod template and therefore **triggers a rolling restart**. The UI **MUST** warn about this.

Team slugs match `^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`. Cost center codes match `^[A-Za-z0-9]([A-Za-z0-9._-]{0,61}[A-Za-z0-9])?$`. Both are therefore valid label values.

### 6.4 InstanceSpec

The InstanceSpec is the Portal's canonical description of a managed instance (D-20). It is what the provisioning form produces, what `instances.desired_spec` stores, and what the `nanaki.io/spec` annotation carries. It is defined in `internal/instancespec/instance_spec.go`.

```go
// InstanceSpec is the engine-neutral desired state of one managed instance.
// It is serialised with encoding/json using the field order below; maps are
// emitted with sorted keys. The serialised form is stable and is compared
// byte-for-byte when detecting out-of-band manifest edits.
type InstanceSpec struct {
    SpecVersion int               `json:"specVersion"`          // always 1 in this release
    Engine      Engine            `json:"engine"`
    Name        string            `json:"name"`
    Environment string            `json:"environment"`          // environments.name
    Team        string            `json:"team"`                 // teams.slug
    CostCenter  string            `json:"costCenter"`           // cost_centers.code
    Version     string            `json:"version"`              // versions.version for this engine
    MemoryMb    int               `json:"memoryMb"`             // container memory, MiB
    Replicas    int               `json:"replicas"`             // total pods, including the master
    TLS         bool              `json:"tls"`
    Config      map[string]string `json:"config,omitempty"`     // allow-listed keys only (§6.8)
    Redis       *RedisOptions     `json:"redis,omitempty"`      // required iff engine == redis
    Dragonfly   *DragonflyOptions `json:"dragonfly,omitempty"`  // required iff engine == dragonfly
}

type RedisOptions struct {
    StorageGb int `json:"storageGb"` // PVC size per pod, GiB; system-derived, grow-only
}

type DragonflyOptions struct {
    Shards   int              `json:"shards"`             // --proactor_threads and CPU cores
    Snapshot *SnapshotOptions `json:"snapshot,omitempty"` // present iff a snapshot volume exists
    Tiering  *TieringOptions  `json:"tiering,omitempty"`  // present iff SSD tiering is enabled
}

type SnapshotOptions struct {
    Cron      string `json:"cron"`      // 5-field cron; "" pauses the schedule but keeps the volume
    StorageGb int    `json:"storageGb"` // PVC size per pod, GiB; fixed at creation
}

type TieringOptions struct {
    StorageGb int `json:"storageGb"` // PVC size per pod, GiB; fixed at creation
}
```

Mapping from PROJECT.md's form fields:

| Form field | Redis | Dragonfly | InstanceSpec field |
|---|---|---|---|
| Name (implied) | ✓ | ✓ | `name` |
| Version | ✓ | ✓ | `version` |
| Environment | ✓ | ✓ | `environment` |
| Memory | ✓ | ✓ | `memoryMb` |
| Replicas | ✓ | ✓ | `replicas` |
| Team | ✓ | ✓ | `team` |
| Cost Center | ✓ | ✓ | `costCenter` |
| TLS toggle | ✓ (D-11) | ✓ | `tls` |
| Advanced configuration | ✓ (D-15) | ✓ (D-24) | `config` |
| Shards | | ✓ | `dragonfly.shards` |
| Snapshot cron schedule | | ✓ | `dragonfly.snapshot.cron` |
| Tiering | | ✓ | `dragonfly.tiering` |

### 6.5 Validation rules

`instancespec.Validate(spec, env EnvironmentSettings, catalog CatalogView, existing *InstanceSpec) []FieldError` is the single validator. It is called by the Portal API on create and update, by the GitOps indexer when it reads a spec from Git (errors are recorded, not fatal), and by the CLI for client-side feedback. `existing` is nil on create.

Every `FieldError` has `Field` (JSON path such as `dragonfly.shards`), `Code` (machine-readable, below) and `Message`.

**Common**

| # | Rule | Code |
|---|---|---|
| V1 | `specVersion == 1` | `unsupported_spec_version` |
| V2 | `name` satisfies §6.2 rules 1 and 2 | `invalid_name` |
| V3 | `environment` exists, is active, and its cluster has engine support enabled for `engine` | `unknown_environment`, `engine_not_enabled` |
| V4 | `team` and `costCenter` exist and are active | `unknown_team`, `unknown_cost_center` |
| V5 | `version` exists for the engine and has status `active` (on create) or `active`/`deprecated` (unchanged on update) | `unknown_version`, `version_not_selectable` |
| V6 | `memoryMb` is within the environment's `[minMemoryMb, maxMemoryMb]` for the engine and is a multiple of `memoryStepMb` | `memory_out_of_range`, `memory_not_on_step` |
| V7 | `replicas` is in the environment's `allowedReplicas` for the engine | `replicas_not_allowed` |
| V8 | Every `config` key is in the allow-list for the engine with status `active`, is not on the hard deny-list (§6.8), and its value satisfies the key's type and constraints | `config_key_not_allowed`, `config_value_invalid` |
| V9 | If `tls` is true the environment has a TLS issuer configured | `tls_not_available` |

**Redis**

| # | Rule | Code |
|---|---|---|
| R1 | `redis` is set, `dragonfly` is nil | `engine_options_mismatch` |
| R2 | `replicas` is odd and ≥ 3 (Sentinel quorum) | `replicas_not_allowed` |
| R3 | `redis.storageGb ≥ RedisStorageGb(memoryMb, env)` (§6.6) | `storage_too_small` |

**Dragonfly**

| # | Rule | Code |
|---|---|---|
| F1 | `dragonfly` is set, `redis` is nil | `engine_options_mismatch` |
| F2 | `1 ≤ shards ≤ env.dragonfly.maxShards` | `shards_out_of_range` |
| F3 | `memoryMb ≥ shards × max(320, env.dragonfly.minMemoryPerShardMb)`. Dragonfly exits at startup when `maxmemory < threads × 256 MB`, and auto-sizes `maxmemory` to 80 % of the limit | `memory_too_small_for_shards` |
| F4 | If `snapshot` is set and `cron != ""`, `cron` parses as a standard 5-field expression | `invalid_cron` |
| F5 | If `snapshot` is set, `snapshot.storageGb × 1024 ≥ memoryMb × 1.2` | `snapshot_volume_too_small` |
| F6 | If `tiering` is set, `tiering.storageGb × 1024 ≥ shards × 256` and `≤ env.dragonfly.maxTieringStorageGb` and the environment has `tieringEnabled` | `tiering_storage_out_of_range`, `tiering_not_available` |

**Update-only** (when `existing != nil`)

| # | Rule | Code |
|---|---|---|
| U1 | `engine`, `name`, `environment` unchanged | `immutable_field` |
| U2 | `version` is unchanged or strictly greater by semantic version. A lower version requires the `allowDowngrade` request flag, which only platform admins may set | `downgrade_not_allowed` |
| U3 | `redis.storageGb ≥ existing.redis.storageGb` | `storage_cannot_shrink` |
| U4 | `dragonfly.snapshot` presence and `snapshot.storageGb` unchanged (the volume claim template is immutable in the operator). `snapshot.cron` may change | `immutable_field` with message explaining that enabling snapshots or resizing the snapshot volume requires recreating the instance |
| U5 | `dragonfly.tiering` unchanged | `immutable_field` |

### 6.6 Sizing formulas

Implemented in `internal/instancespec/sizing.go` as pure functions with table-driven tests. These are the only place sizes are computed.

**Redis**

| Quantity | Formula | Default inputs |
|---|---|---|
| Container memory request and limit | `memoryMb` Mi (request = limit) | |
| `maxmemory` | `floor(memoryMb × env.redis.maxMemoryPercent / 100)` MB | `maxMemoryPercent = 75` (headroom for fork copy-on-write and replication buffers) |
| CPU request | `env.redis.cpuRequestMillis` | 500m |
| CPU limit | `env.redis.cpuLimitMillis`; omitted when null | null |
| `RedisStorageGb(memoryMb, env)` | `max(1, ceil(memoryMb × env.redis.storageFactor / 1024))` | `storageFactor = 2.0` |
| Sentinel quorum | `floor(replicas / 2) + 1` | |

On create the Portal sets `redis.storageGb = RedisStorageGb(...)`. On a memory change it sets `redis.storageGb = max(existing, RedisStorageGb(newMemory))`, so storage only ever grows (§8.8 performs the expansion).

**Dragonfly**

| Quantity | Formula | Default inputs |
|---|---|---|
| Container memory request and limit | `memoryMb` Mi | |
| CPU request and limit | `shards` cores (request = limit) | |
| `--proactor_threads` | `shards` | |
| `maxmemory` | Not set; Dragonfly derives 80 % of the cgroup limit | |
| Default snapshot volume | `max(1, ceil(memoryMb × env.dragonfly.snapshotStorageFactor / 1024))` GiB | `snapshotStorageFactor = 2.0` |
| Default tiering volume (form default) | `max(1, ceil(memoryMb × 4 / 1024))` GiB | |
| Licence vCPUs (D-29) | `shards × replicas` | |

### 6.7 Mutability summary (what the "Edit" form allows)

| Field | Redis | Dragonfly | Effect when changed |
|---|---|---|---|
| Version | upgrade | upgrade | Rolling replacement of pods |
| Memory | yes | yes (within F3, F5) | Rolling replacement; Redis may expand PVCs first |
| Replicas | yes | yes | Scale; Redis also rolls all pods (Sentinel config changes) |
| TLS | yes | yes | Redis: HAProxy rollout. Dragonfly: rolling replacement. **Clients must switch protocol**; the UI requires an explicit acknowledgement |
| Config | yes | yes | Rolling replacement |
| Team, Cost Center | yes | yes | Rolling replacement (labels on pods, §6.3) |
| Shards | n/a | yes | Rolling replacement |
| Snapshot cron | n/a | only if a snapshot volume exists | Rolling replacement |
| Snapshot enable / volume size, Tiering | n/a | no | Recreate required |
| Name, Engine, Environment | no | no | |

### 6.8 Configuration allow-list

`config_keys` rows (§13.5) define what `InstanceSpec.config` may contain. Each row: `engine`, `key`, `value_type` (`string` \| `int` \| `bool` \| `enum`), constraints (`enum_values`, `min`, `max`, `pattern`), `description`, `status`.

For Redis a config entry becomes a `redis.conf` line through the chart's `redis.config` map. For Dragonfly it becomes the argument `--<key>=<value>` in `spec.args`.

**Hard deny-list.** These keys are rejected by code even if an admin adds them to the catalog, because Nanaki manages them or because they would break the deployment:

- Redis: `requirepass`, `masterauth`, `masteruser`, `port`, `tls-*` (any key with that prefix), `bind`, `dir`, `dbfilename`, `replicaof`, `slaveof`, `rename-command`, `include`, `loadmodule`, `protected-mode`, `maxmemory`, `daemonize`, `pidfile`, `logfile`, `unixsocket`, `user`, `aclfile`, and any key beginning with `sentinel`.
- Dragonfly: `requirepass`, `port`, `admin_port`, `admin_nopass`, `tls`, `tls_*`, `no_tls_on_admin_port`, `dir`, `dbfilename`, `snapshot_cron`, `proactor_threads`, `num_shards`, `maxmemory`, `tiered_prefix`, `cluster_mode`, `replicaof`, `primary_port_http_enabled`, `memcached_port`, `aclfile`, `break_replication_on_master_restart`, `alsologtostderr`.

**Seed data** (inserted by migration, editable by admins afterwards):

| Engine | Key | Type | Constraint |
|---|---|---|---|
| redis | `maxmemory-policy` | enum | `noeviction`, `allkeys-lru`, `allkeys-lfu`, `allkeys-random`, `volatile-lru`, `volatile-lfu`, `volatile-random`, `volatile-ttl` |
| redis | `timeout` | int | 0 to 86400 |
| redis | `tcp-keepalive` | int | 0 to 3600 |
| redis | `maxclients` | int | 100 to 100000 |
| redis | `notify-keyspace-events` | string | pattern `^[KEg$lshzxetdmnA]{0,16}$` |
| redis | `slowlog-log-slower-than` | int | -1 to 60000000 |
| redis | `slowlog-max-len` | int | 16 to 10000 |
| redis | `latency-monitor-threshold` | int | 0 to 60000 |
| redis | `appendonly` | enum | `yes`, `no` |
| redis | `appendfsync` | enum | `always`, `everysec`, `no` |
| redis | `activedefrag` | enum | `yes`, `no` |
| redis | `lazyfree-lazy-eviction` | enum | `yes`, `no` |
| dragonfly | `cache_mode` | bool | Without it Dragonfly returns out-of-memory errors instead of evicting |
| dragonfly | `slowlog_log_slower_than` | int | 0 to 60000000 |
| dragonfly | `slowlog_max_len` | int | 16 to 10000 |
| dragonfly | `latency_tracking` | bool | Enables `INFO LATENCYSTATS` |

Dragonfly aborts on unknown flags. Before an admin adds a Dragonfly key, they must confirm the flag exists in every `active` catalog version; the admin UI shows this warning.

### 6.9 Instance status (Portal view)

`instances.status` is derived, never set directly by a handler. `instances.DeriveStatus(row, openChangeRequest, observed)` in `internal/portal/instances/status.go` implements the table. The first matching row wins.

| # | Condition | Status |
|---|---|---|
| 1 | `deleted_at` is set | `deleted` |
| 2 | Managed, never observed, create change request is `declined`, `cancelled` or `failed` | `rejected` |
| 3 | Managed, never observed, create change request is `pending`, `pr_open` or `awaiting_approval` | `requested` |
| 4 | Managed, never observed, create change request is `merged` | `provisioning` |
| 5 | A delete change request is `merged`, or observed phase is `TERMINATING` | `deleting` |
| 6 | Managed, previously observed, Agent reported the resource removed, no delete change request | `missing` |
| 7 | Observed phase `PENDING` or `PROVISIONING` | `provisioning` |
| 8 | Observed phase `UPDATING` | `updating` |
| 9 | Observed phase `DEGRADED` | `degraded` |
| 10 | Observed phase `FAILED` | `failed` |
| 11 | Observed phase `READY` | `ready` |

Staleness is orthogonal: every read model includes `observedAt` and the cluster's `connected` flag. The UI renders a "stale since ..." badge instead of inventing an `unknown` status.

`rejected` instances free their name for reuse (the uniqueness index in §13.5 excludes `rejected` and `deleted`).

### 6.10 Change request lifecycle

```
            ┌────────── cancel (requester or admin) ──────────┐
            │                                                  ▼
 pending ──▶ pr_open ──▶ (policy=approval) awaiting_approval   cancelled
   │           │  │                 │   │
   │           │  └─(policy=auto, mergeable)──┐  └─ reject / PR declined ─▶ declined
   │           │                    │ approve │
   │           └─ PR declined ─▶ declined     ▼
   │                                       merged ──(agent evidence)──▶ applied
   └─ unrecoverable error ─▶ failed
```

| Status | Meaning | Terminal |
|---|---|---|
| `pending` | Recorded. The GitOps worker has not yet pushed the branch. | |
| `pr_open` | Branch pushed, pull request open. For `auto` policy: waiting for Bitbucket to report it mergeable. | |
| `awaiting_approval` | `approval` policy: waiting for an approval (D-16). | |
| `merged` | Pull request merged, by the Portal or by a human in Bitbucket. Waiting for evidence from the Agent. | |
| `applied` | Agent reported the primary resource carrying this change ID (create, update), or reported it gone (delete). | ✓ |
| `declined` | Pull request declined in Bitbucket, or rejected by an admin in the Portal. | ✓ |
| `cancelled` | Withdrawn by the requester or an admin before merge. | ✓ |
| `failed` | Unrecoverable error (render failure, merge conflict, retries exhausted). `error` holds the reason. | ✓ |

At most one non-terminal change request may exist per instance (D-30), enforced by a partial unique index.

### 6.11 Operation lifecycle

`queued` → `dispatched` → `running` → `succeeded` | `failed`. Also `timed_out` (deadline passed in any non-terminal state).

| Kind | Params | Applies to | Default deadline |
|---|---|---|---|
| `restart` | none | all | 30 min |
| `flush` | `db` (optional int; absent means all databases) | all | 2 min |
| `diagnostic` | `diagnostic` (see below), kind-specific params | all | 30 s |
| `reveal_credentials` | `recipientPublicKey` (set by the Portal, D-27) | all with a discoverable Secret | 15 s |
| `rotate_credentials` | none | managed only | 45 min |

Diagnostic kinds and engine support:

| `diagnostic` | Command(s) | Redis | Dragonfly |
|---|---|---|---|
| `info` | `INFO` (Redis: `INFO everything`; Dragonfly: `INFO ALL`) | ✓ | ✓ |
| `slowlog` | `SLOWLOG GET <count>` (count 1 to 128, default 50), `SLOWLOG LEN` | ✓ | ✓ |
| `latency` | `LATENCY LATEST`, `LATENCY DOCTOR`; with `event` param also `LATENCY HISTORY <event>` | ✓ | ✗ (unsupported by Dragonfly; UI points to `INFO LATENCYSTATS` in the info view) |
| `memory_stats` | `MEMORY STATS` | ✓ | ✓ (different, smaller field set) |
| `memory_doctor` | `MEMORY DOCTOR` | ✓ | ✗ |
| `client_list` | `CLIENT LIST` | ✓ | ✓ |
| `config` | `CONFIG GET *` with secret-bearing keys removed | ✓ | ✓ |
| `sentinel` | `SENTINEL MASTER`, `SENTINEL REPLICAS`, `SENTINEL SENTINELS` | ✓ | ✗ |
| `ping` | `PING` on every pod, with round-trip time | ✓ | ✓ |

An unsupported combination is rejected by the Portal with `422 diagnostic_not_supported` before any command is dispatched. The support matrix lives in one place, `internal/engine/capabilities.go`, and is exposed by the API (§14.6) so the UI can hide unsupported tabs.

### 6.12 Environment settings

Each environment row carries a `settings` JSON document. It is the cluster-specific input to manifest rendering and validation. Defined in `internal/instancespec/environment_settings.go`; defaults are applied by `EnvironmentSettings.WithDefaults()`.

```jsonc
{
  "namespace": "nanaki-instances",          // shared namespace (D-07); must exist in the cluster
  "production": false,                       // UI badge; stricter confirmations
  "mergePolicy": "auto",                     // "auto" | "approval" (D-01)
  "networkPolicy": {
    "enabled": true,
    "monitoringNamespaces": ["monitoring"],  // may scrape exporter and metrics ports
    "nanakiNamespace": "nanaki-system",      // Controller and Agent
    "dragonflyOperatorNamespace": "dragonfly-operator-system"
  },
  "tls": {                                   // omit to make TLS unavailable in this environment
    "issuerKind": "ClusterIssuer",
    "issuerName": "internal-ca",
    "issuerGroup": "cert-manager.io",
    "duration": "8760h",
    "renewBefore": "720h"
  },
  "keyVault": {                              // omit to disable Key Vault push
    "vaultUrl": "https://kv-platform-prod.vault.azure.net",
    "secretNamePrefix": "nanaki-",
    "deletionPolicy": "Delete"               // "Delete" | "Retain"
  },
  "scheduling": {                            // optional, applied to instance pods
    "nodeSelector": {},
    "tolerations": []
  },
  "redis": {
    "enabled": true,
    "storageClassName": "managed-csi-premium",
    "storageFactor": 2.0,
    "minMemoryMb": 256, "maxMemoryMb": 65536, "memoryStepMb": 256,
    "allowedReplicas": [3, 5], "defaultReplicas": 3,
    "maxMemoryPercent": 75,
    "cpuRequestMillis": 500, "cpuLimitMillis": null,
    "proxyReplicas": 3,
    "grafanaUrlTemplate": ""                 // e.g. "https://grafana/d/redis?var-namespace={{namespace}}&var-instance={{name}}"
  },
  "dragonfly": {
    "enabled": true,
    "storageClassName": "managed-csi-premium",
    "snapshotStorageFactor": 2.0,
    "minMemoryMb": 512, "maxMemoryMb": 131072, "memoryStepMb": 256,
    "allowedReplicas": [1, 2, 3], "defaultReplicas": 2,
    "maxShards": 16, "minMemoryPerShardMb": 512,
    "tieringEnabled": false,
    "tieringStorageClassName": "managed-csi-premium",
    "maxTieringStorageGb": 1024,
    "grafanaUrlTemplate": ""
  }
}
```

Changing environment settings never rewrites existing manifests. New values take effect the next time an instance in that environment is created or changed through the Portal (the renderer always uses current settings together with the stored InstanceSpec). Admins are told this in the settings UI.

---

## 7. Kubernetes API

Group `nanaki.io`, version `v1alpha1` (D-17). Types live in `api/v1alpha1`. CRDs are generated by controller-gen into `charts/nanaki-cluster/crds/`. Both kinds are namespaced and have a `status` subresource.

`groupversion_info.go` **MUST** build its scheme with `k8s.io/apimachinery/pkg/runtime.NewSchemeBuilder` rather than controller-runtime's `scheme.Builder`, so the Portal can import the types without linking controller-runtime (§4.1).

Validation uses CEL rules in the CRD schema (`+kubebuilder:validation:XValidation`). No admission webhooks are used in v1, which avoids webhook certificates and availability coupling.

### 7.1 RedisInstance

Short name `rdi`. Printer columns: `Version` (`.spec.version`), `Replicas` (`.spec.replicas`), `Ready` (`.status.readyReplicas`), `Phase` (`.status.phase`), `Master` (`.status.master.pod`), `Age`.

```go
// RedisInstanceSpec is the desired state of one Redis Sentinel HA deployment.
// Every cluster-specific value (image, storage class, issuer) is explicit so that
// the manifest in Git fully describes what will run.
type RedisInstanceSpec struct {
    // Image is the full Redis image reference in repository:tag form.
    // Digest references are not supported because the embedded chart composes
    // the image as "<repository>:<tag>".
    // +kubebuilder:validation:Pattern=`^[^@\s]+:[^@:\s]+$`
    Image string `json:"image"`

    // Version is the Redis version this image provides, for display. The
    // Controller does not interpret it.
    // +kubebuilder:validation:MinLength=1
    Version string `json:"version"`

    // Replicas is the total number of Redis pods (one master, the rest replicas).
    // Each pod also runs a Sentinel. Must be odd so Sentinel can form a majority.
    // +kubebuilder:validation:Minimum=3
    // +kubebuilder:validation:Maximum=7
    // +kubebuilder:validation:XValidation:rule="self % 2 == 1",message="replicas must be odd"
    Replicas int32 `json:"replicas"`

    // Resources are the requests and limits of the redis container. A memory
    // limit is required; maxmemory is derived from it.
    // +kubebuilder:validation:XValidation:rule="has(self.limits) && has(self.limits.memory)",message="a memory limit is required"
    Resources corev1.ResourceRequirements `json:"resources"`

    // MaxMemoryPercent is the share of the memory limit given to Redis as
    // maxmemory. The remainder is headroom for fork copy-on-write and buffers.
    // +kubebuilder:default=75
    // +kubebuilder:validation:Minimum=10
    // +kubebuilder:validation:Maximum=95
    MaxMemoryPercent int32 `json:"maxMemoryPercent,omitempty"`

    // Config holds additional redis.conf settings. Keys managed by Nanaki
    // (see SPEC §6.8 deny-list) are rejected by the Controller.
    // +optional
    Config map[string]string `json:"config,omitempty"`

    // Persistence configures the data volume of every pod. Always enabled (D-12).
    Persistence PersistenceSpec `json:"persistence"`

    // TLS enables TLS on the client-facing HAProxy ports when set (D-21).
    // +optional
    TLS *TLSSpec `json:"tls,omitempty"`

    // Proxy configures the HAProxy deployment that fronts the instance.
    // +optional
    Proxy ProxySpec `json:"proxy,omitempty"`

    // Credentials configures where the generated password is published.
    // +optional
    Credentials CredentialsSpec `json:"credentials,omitempty"`

    // NetworkPolicy restricts direct access to Redis and Sentinel ports.
    // +optional
    NetworkPolicy *NetworkPolicySpec `json:"networkPolicy,omitempty"`

    // Scheduling constrains where instance pods run.
    // +optional
    Scheduling *SchedulingSpec `json:"scheduling,omitempty"`

    // Paused stops the Controller from making any change to this instance.
    // Intended for incident response only.
    // +optional
    Paused bool `json:"paused,omitempty"`
}

type PersistenceSpec struct {
    // Size of each pod's data volume. May grow, never shrink.
    // +kubebuilder:validation:XValidation:rule="quantity(self).compareTo(quantity(oldSelf)) >= 0",message="persistence.size cannot shrink"
    Size resource.Quantity `json:"size"`

    // StorageClassName for the data volumes. Immutable.
    // +kubebuilder:validation:XValidation:rule="self == oldSelf",message="storageClassName is immutable"
    StorageClassName string `json:"storageClassName"`
}

type TLSSpec struct {
    // IssuerRef names the cert-manager issuer that signs the server certificate.
    IssuerRef IssuerReference `json:"issuerRef"`
    // Duration of issued certificates. Defaults to 8760h.
    // +optional
    Duration *metav1.Duration `json:"duration,omitempty"`
    // RenewBefore expiry. Defaults to 720h.
    // +optional
    RenewBefore *metav1.Duration `json:"renewBefore,omitempty"`
}

type IssuerReference struct {
    // +kubebuilder:default="cert-manager.io"
    Group string `json:"group,omitempty"`
    // +kubebuilder:validation:Enum=Issuer;ClusterIssuer
    Kind string `json:"kind"`
    Name string `json:"name"`
}

type ProxySpec struct {
    // Replicas of HAProxy.
    // +kubebuilder:default=3
    // +kubebuilder:validation:Minimum=2
    Replicas *int32 `json:"replicas,omitempty"`
    // Resources of the haproxy container. Defaults come from the Controller config.
    // +optional
    Resources *corev1.ResourceRequirements `json:"resources,omitempty"`
}

type CredentialsSpec struct {
    // KeyVault, when set, publishes the password to Azure Key Vault (D-09).
    // +optional
    KeyVault *KeyVaultSpec `json:"keyVault,omitempty"`
}

type KeyVaultSpec struct {
    // VaultURL, for example https://my-vault.vault.azure.net.
    // +kubebuilder:validation:Pattern=`^https://[a-zA-Z0-9-]{3,24}\.vault\.[a-z.]+/?$`
    VaultURL string `json:"vaultUrl"`
    // SecretName in the vault. 1 to 127 characters, alphanumerics and dashes.
    // +kubebuilder:validation:Pattern=`^[0-9a-zA-Z-]{1,127}$`
    SecretName string `json:"secretName"`
    // DeletionPolicy decides what happens to the vault secret when the
    // instance is deleted.
    // +kubebuilder:default=Delete
    // +kubebuilder:validation:Enum=Delete;Retain
    DeletionPolicy string `json:"deletionPolicy,omitempty"`
}

type NetworkPolicySpec struct {
    Enabled bool `json:"enabled"`
    // MonitoringNamespaces may reach exporter and HAProxy metrics ports.
    // +optional
    MonitoringNamespaces []string `json:"monitoringNamespaces,omitempty"`
    // AdminNamespaces may reach Redis and Sentinel ports directly. The
    // Controller's own namespace is always included.
    // +optional
    AdminNamespaces []string `json:"adminNamespaces,omitempty"`
}

type SchedulingSpec struct {
    // +optional
    NodeSelector map[string]string `json:"nodeSelector,omitempty"`
    // +optional
    Tolerations []corev1.Toleration `json:"tolerations,omitempty"`
}
```

```go
type RedisInstanceStatus struct {
    // ObservedGeneration is the metadata.generation last fully processed.
    ObservedGeneration int64 `json:"observedGeneration,omitempty"`

    // Phase is a one-word summary derived from Conditions (SPEC §8.11).
    // +kubebuilder:validation:Enum=Pending;Provisioning;Ready;Updating;Degraded;Failed;Terminating
    Phase string `json:"phase,omitempty"`

    // Conditions: Reconciled, CredentialsReady, CertificateReady, Available,
    // RolloutComplete, VolumesReady, Ready.
    // +listType=map
    // +listMapKey=type
    Conditions []metav1.Condition `json:"conditions,omitempty"`

    Replicas           int32 `json:"replicas,omitempty"`           // pods that exist
    ReadyReplicas      int32 `json:"readyReplicas,omitempty"`      // pods Ready
    UpdatedReplicas    int32 `json:"updatedReplicas,omitempty"`    // pods at the current revision
    ProxyReadyReplicas int32 `json:"proxyReadyReplicas,omitempty"` // HAProxy pods Ready

    // Master is the pod Sentinel currently reports as master.
    // +optional
    Master *MasterStatus `json:"master,omitempty"`

    // Endpoints are the addresses clients should use.
    // +optional
    Endpoints *EndpointsStatus `json:"endpoints,omitempty"`

    CredentialsSecretName string `json:"credentialsSecretName,omitempty"`
    TLSSecretName         string `json:"tlsSecretName,omitempty"`
    ChartVersion          string `json:"chartVersion,omitempty"`

    // Rollout describes the pod replacement in progress, if any.
    // +optional
    Rollout *RolloutStatus `json:"rollout,omitempty"`

    // ObservedRestartRequest echoes the nanaki.io/restart-requested-at value
    // whose rollout has completed.
    ObservedRestartRequest string `json:"observedRestartRequest,omitempty"`

    // FirstReadyAt is set once and never cleared; it separates "provisioning"
    // from "degraded".
    // +optional
    FirstReadyAt *metav1.Time `json:"firstReadyAt,omitempty"`

    // Inventory lists the objects the last successful apply produced. Used for pruning.
    // +optional
    Inventory []InventoryEntry `json:"inventory,omitempty"`
}

type MasterStatus struct {
    Pod        string      `json:"pod"`
    ObservedAt metav1.Time `json:"observedAt"`
}

type EndpointsStatus struct {
    PrimaryHost  string `json:"primaryHost"`
    PrimaryPort  int32  `json:"primaryPort"`
    ReadOnlyHost string `json:"readOnlyHost"`
    ReadOnlyPort int32  `json:"readOnlyPort"`
    TLS          bool   `json:"tls"`
}

type RolloutStatus struct {
    // +kubebuilder:validation:Enum=InProgress;Stalled
    State          string       `json:"state"`
    TargetRevision string       `json:"targetRevision"`
    Step           string       `json:"step"`    // e.g. "ReplacingReplica", "FailingOver"
    Pod            string       `json:"pod,omitempty"`
    Message        string       `json:"message,omitempty"`
    StartedAt      metav1.Time  `json:"startedAt"`
}

type InventoryEntry struct {
    Group string `json:"group,omitempty"`
    Kind  string `json:"kind"`
    Name  string `json:"name"`
}
```

Example, as the Portal writes it to the fleet repo:

```yaml
# Managed by Nanaki. Changes made by hand will be overwritten by the next Portal change.
apiVersion: nanaki.io/v1alpha1
kind: RedisInstance
metadata:
  name: orders-cache
  namespace: nanaki-instances
  labels:
    app.kubernetes.io/managed-by: nanaki
    nanaki.io/cost-center: CC-4411
    nanaki.io/engine: redis
    nanaki.io/environment: prod-eastus2
    nanaki.io/instance: orders-cache
    nanaki.io/team: payments
  annotations:
    nanaki.io/change-id: 0195f2c4-7a10-7c3e-9b1e-2f6d0c1a9e55
    nanaki.io/instance-id: 0195f2c4-79ff-7d21-8a44-51b7e0c3d210
    nanaki.io/requested-by: dev@example.com
    nanaki.io/spec: '{"specVersion":1,"engine":"redis","name":"orders-cache","environment":"prod-eastus2","team":"payments","costCenter":"CC-4411","version":"8.12.2","memoryMb":4096,"replicas":3,"tls":true,"config":{"maxmemory-policy":"allkeys-lru"},"redis":{"storageGb":8}}'
spec:
  image: public.ecr.aws/docker/library/redis:8.12.2-alpine
  version: 8.12.2
  replicas: 3
  resources:
    requests: {cpu: 500m, memory: 4096Mi}
    limits: {memory: 4096Mi}
  maxMemoryPercent: 75
  config:
    maxmemory-policy: allkeys-lru
  persistence:
    size: 8Gi
    storageClassName: managed-csi-premium
  tls:
    issuerRef: {group: cert-manager.io, kind: ClusterIssuer, name: internal-ca}
    duration: 8760h
    renewBefore: 720h
  proxy:
    replicas: 3
  credentials:
    keyVault:
      vaultUrl: https://kv-platform-prod.vault.azure.net
      secretName: nanaki-orders-cache
      deletionPolicy: Delete
  networkPolicy:
    enabled: true
    monitoringNamespaces: [monitoring]
```

### 7.2 InstanceCredential

Short name `icred`. Printer columns: `Engine`, `Instance` (`.spec.instanceName`), `Version` (`.status.passwordVersion`), `Accepted` (`.status.acceptedVersion`), `KeyVault` (condition `KeyVaultSynced`), `Age`.

An `InstanceCredential` asks the Controller to generate and own the password for one instance, to publish it, and to apply rotations to the running engine. For Redis it is created by the `RedisInstance` reconciler as an owned child. For Dragonfly it is written to Git by the Portal next to the `Dragonfly` resource (§9).

```go
type InstanceCredentialSpec struct {
    // Engine of the instance this credential belongs to.
    // +kubebuilder:validation:Enum=redis;dragonfly
    Engine string `json:"engine"`

    // InstanceName is the RedisInstance or Dragonfly resource in the same
    // namespace that consumes the password. Immutable.
    // +kubebuilder:validation:XValidation:rule="self == oldSelf",message="instanceName is immutable"
    InstanceName string `json:"instanceName"`

    // SecretName of the generated Secret. Defaults to "<metadata.name>-credentials". Immutable.
    // +optional
    SecretName string `json:"secretName,omitempty"`

    // PasswordLength in characters. The alphabet is [A-Za-z0-9].
    // +kubebuilder:default=32
    // +kubebuilder:validation:Minimum=24
    // +kubebuilder:validation:Maximum=128
    PasswordLength int32 `json:"passwordLength,omitempty"`

    // KeyVault, when set, publishes the password to Azure Key Vault.
    // +optional
    KeyVault *KeyVaultSpec `json:"keyVault,omitempty"`
}

type InstanceCredentialStatus struct {
    ObservedGeneration int64 `json:"observedGeneration,omitempty"`

    // Conditions: SecretReady, Applied, KeyVaultSynced, Ready.
    // +listType=map
    // +listMapKey=type
    Conditions []metav1.Condition `json:"conditions,omitempty"`

    // PasswordVersion increments each time a new password is generated. Starts at 1.
    PasswordVersion int64 `json:"passwordVersion,omitempty"`

    // AcceptedVersion is the newest password version the running engine
    // accepts. During a Redis rotation grace period the engine accepts both
    // this version and the previous one.
    AcceptedVersion int64 `json:"acceptedVersion,omitempty"`

    // FinalizedVersion is the newest password version whose grace period has
    // ended. Once it advances, Redis pods are restarted and the previous
    // password stops working. Equal to PasswordVersion when no rotation is
    // in flight.
    FinalizedVersion int64 `json:"finalizedVersion,omitempty"`

    // Rotation describes a rotation in progress, if any.
    // +optional
    Rotation *RotationStatus `json:"rotation,omitempty"`

    // ObservedRotationRequest echoes the nanaki.io/rotate-requested-at value
    // last acted on.
    ObservedRotationRequest string `json:"observedRotationRequest,omitempty"`

    // +optional
    LastRotatedAt *metav1.Time `json:"lastRotatedAt,omitempty"`

    // +optional
    KeyVault *KeyVaultStatus `json:"keyVault,omitempty"`
}

type RotationStatus struct {
    // +kubebuilder:validation:Enum=DualPassword;Finalizing
    Phase string `json:"phase"`
    // FinalizeAfter is when the grace period ends (Redis only).
    // +optional
    FinalizeAfter *metav1.Time `json:"finalizeAfter,omitempty"`
    Message string `json:"message,omitempty"`
}

type KeyVaultStatus struct {
    SecretName            string      `json:"secretName"`
    SyncedPasswordVersion int64       `json:"syncedPasswordVersion"`
    SecretVersion         string      `json:"secretVersion,omitempty"` // Key Vault version id
    SyncedAt              metav1.Time `json:"syncedAt"`
}
```

The generated Secret:

| Field | Value |
|---|---|
| `type` | `Opaque` |
| `data.password` | Current password |
| `data.previous-password` | Password before the most recent rotation; absent until the first rotation |
| annotation `nanaki.io/password-version` | Same integer as `status.passwordVersion` |
| labels | §6.3 standard labels |
| owner reference | The `InstanceCredential` (controller owner) |

The password alphabet is restricted to `[A-Za-z0-9]` because the redis-ha chart substitutes the password into configuration files with `sed` in its init script and passes it on command lines; punctuation would need escaping the chart does not perform. At 32 characters this is about 190 bits of entropy. Passwords are generated with `crypto/rand`, using rejection sampling to avoid modulo bias.

---

## 8. Controller

The Controller turns a `RedisInstance` into a running redis-ha deployment and keeps it converged. It also reconciles `InstanceCredential` for both engines. It runs in every target cluster in the `nanaki-system` namespace.

### 8.1 Process model

| Aspect | Specification |
|---|---|
| Framework | controller-runtime Manager |
| Replicas | 2, with leader election (Lease `nanaki-controller` in the pod's namespace) |
| Flags | `--config=<path>` (required), `--metrics-bind-address=:8080`, `--health-probe-bind-address=:8081`, `--leader-elect=true`, `--log-level=info`, `--log-format=json` |
| Cache scope | `watchNamespaces` from config. Empty means all namespaces. The Helm chart sets it to the shared namespace so that the Controller needs only namespaced RBAC there. |
| Reconcilers | `redisinstance.Reconciler` (max 4 concurrent), `credential.Reconciler` (max 2 concurrent) |
| Resync | Every object is re-reconciled at least every 10 minutes |

**Watches of `redisinstance.Reconciler`**

| Source | Trigger |
|---|---|
| `RedisInstance` (primary) | Generation change, or change of annotation `nanaki.io/restart-requested-at`, or deletion timestamp set |
| Owned `StatefulSet`, `Deployment`, `Service`, `ConfigMap`, `ServiceAccount`, `PodDisruptionBudget`, `NetworkPolicy`, `Secret`, `InstanceCredential` | Any change (drift correction and status) |
| `Pod` with labels `nanaki.io/engine=redis` and `nanaki.io/instance` | Mapped to the instance named by the label (rollout progress) |
| `Secret` with label `nanaki.io/instance` and name suffix `-tls` | Mapped to the instance (certificate renewal) |
| `Certificate` (unstructured) owned by a `RedisInstance` | Only registered if the cert-manager CRD is installed at startup |

**Watches of `credential.Reconciler`**: `InstanceCredential` (generation change or change of annotation `nanaki.io/rotate-requested-at`), owned `Secret`.

### 8.2 Configuration file

`internal/controller/config/controller_config.go` defines the type; unknown keys are an error. Values shown are defaults.

```yaml
watchNamespaces: []                # empty = all namespaces
clusterDomain: cluster.local

redis:
  hardAntiAffinity: true           # one Redis pod per node; set false on clusters with < 3 nodes
  terminationGracePeriodSeconds: 60
  sentinel:
    resources: {requests: {cpu: 50m, memory: 64Mi}, limits: {memory: 128Mi}}
  splitBrainDetection:
    resources: {requests: {cpu: 20m, memory: 32Mi}, limits: {memory: 64Mi}}
  init:
    resources: {requests: {cpu: 50m, memory: 64Mi}, limits: {memory: 128Mi}}
  exporter:
    enabled: true
    resources: {requests: {cpu: 20m, memory: 32Mi}, limits: {memory: 64Mi}}

proxy:
  hardAntiAffinity: true
  resources: {requests: {cpu: 100m, memory: 128Mi}, limits: {memory: 256Mi}}
  metricsEnabled: true

serviceMonitors: auto              # auto | enabled | disabled. auto = create them iff the CRD exists

rollout:
  podReadyTimeout: 10m             # a replaced pod must be Ready and replicating within this time
  failoverTimeout: 60s             # Sentinel must report a new master within this time
  clientPauseMs: 15000             # write pause on the old master during hand-over
  catchUpTimeout: 5s               # wait for a replica to reach the master's offset before failover
  stallRetryInterval: 2m

credentials:
  rotationGracePeriod: 15m         # how long both passwords stay valid (Redis only)

keyVault:
  enabled: true                    # false = ignore spec.keyVault and report KeyVaultSynced=False/Disabled
  requestTimeout: 15s
```

### 8.3 Embedded chart

#### 8.3.1 Vendoring

- The chart is **redis-ha 4.52.0** from `https://dandydeveloper.github.io/charts`, archive SHA-256 `ae79030ba6665f6d66fdb114831617b46ce760f634e8375c2692758f168cfe0a`.
- `make vendor-chart` runs `tools/vendor-chart`, which resolves the archive URL from the repository `index.yaml`, downloads it, **verifies the digest**, and extracts it to `internal/controller/chart/embedded/redis-ha/`. It also writes `internal/controller/chart/embedded/CHART.lock` (`version`, `appVersion`, `sha256`). The extracted chart is committed to Git; builds never download it.
- The directory is not named `vendor`, because Go gives that name special meaning.
- The chart **MUST NOT** be edited in place. Every deviation from chart behaviour is a value (§8.5) or a post-processing step (§8.6).

> **Risk note.** The chart had fourteen releases in the week before this spec was written, and 4.48.0 rewrote its failover, preStop, init and split-brain scripts. Nanaki limits its exposure by orchestrating rollouts itself (D-19) and by golden-file tests over the rendered output (§20.2). Upgrading the chart follows §8.16.

#### 8.3.2 Loading and rendering

Package `internal/controller/chart`:

| File | Primary type or function | Responsibility |
|---|---|---|
| `chart.go` | `Chart` | Loads the embedded chart once at startup. `Version() string`. |
| `values.go` | `ValuesInput`, `BuildValues(ValuesInput) map[string]any` | Pure mapping from instance + config to chart values (§8.5). |
| `renderer.go` | `Renderer` | Renders templates to `[]*unstructured.Unstructured`. |
| `postprocess.go` | `PostProcessor` | The pipeline of §8.6. |
| `haproxy_tls.go` | `PatchReadOnlyFrontendTLS` | The single text patch of §8.6 step 7. |
| `capabilities.go` | `Capabilities` | Discovers and caches Kubernetes version and API availability. |

```go
//go:embed all:embedded/redis-ha
var chartFS embed.FS
// The "all:" prefix is required. Without it go:embed skips files beginning
// with "_", which silently drops _helpers.tpl and _configs.tpl.
```

Rendering uses the Helm v4 SDK as a template library only:

1. **Load** (once): walk `chartFS` into `[]*archive.BufferedFile` with names relative to the chart root; call `loader.LoadFiles` (`helm.sh/helm/v4/pkg/chart/v2/loader`).
2. **Capabilities**: start from `common.DefaultCapabilities.Copy()`. Set `KubeVersion` from `common.ParseKubeVersion(<server version>)`; never leave the default, which under `go test` is v1.20 and changes rendered output. Set `APIVersions` to exactly `v1`, `apps/v1`, `policy/v1`, `networking.k8s.io/v1`, plus `monitoring.coreos.com/v1` only when service monitors are enabled. The server version and CRD presence are discovered at startup and refreshed hourly.
3. **Values**: `cutil.ToRenderValues(chart, values, common.ReleaseOptions{Name: instance.Name, Namespace: instance.Namespace, IsInstall: true, Revision: 1}, caps)` (`helm.sh/helm/v4/pkg/chart/common/util`).
4. **Render**: `engine.Engine{}.RenderWithContext(ctx, chart, renderValues)` (`helm.sh/helm/v4/pkg/engine`). The result is a map from template path to rendered text.
5. **Split**: delete keys ending in `NOTES.txt`; call `rutil.SortManifests(files, nil, rutil.InstallOrder)` (`helm.sh/helm/v4/pkg/release/v1/util`); discard the returned hooks (the chart's two test Pods); decode each manifest with `sigs.k8s.io/yaml` into `unstructured.Unstructured`; skip empty documents.

`action.Install` in dry-run mode is **not** used: it needs an `action.Configuration`, fake clients and release storage, and returns a concatenated string that has to be split again.

The chart's templates contain no `lookup`, no random generation, no `now`, and no dependence on `.Release.IsUpgrade` or `.Release.Revision`. Rendering is therefore a pure function of `(chart, values, name, namespace, capabilities)`. **VERIFY** with a test that greps the embedded templates for `lookup`, `rand`, `uuidv4`, `now`, `genCA`, `genPrivateKey`, `.Release.IsUpgrade`, `.Release.Revision` and fails if any appear (it will catch a future chart upgrade that breaks the assumption).

### 8.4 Reconcile algorithm (`RedisInstance`)

Each step either completes, or records a condition and returns (with or without requeue). All steps are idempotent; the reconciler holds no in-memory state between invocations.

| # | Step | On not-ready / failure |
|---|---|---|
| 1 | Fetch the instance. If not found, return. | |
| 2 | If `deletionTimestamp` is set, run finalization (§8.12) and return. | |
| 3 | Ensure finalizer `nanaki.io/redisinstance`. | |
| 4 | If `spec.paused`, set `Reconciled=False/Paused`, update status, return without requeue. | |
| 5 | Validate what CEL cannot: `spec.config` keys against the deny-list (§6.8); `spec.image` parses into repository and tag. | `Reconciled=False/InvalidSpec`, phase `Failed`, warning event, no requeue. |
| 6 | Ensure the child `InstanceCredential` named like the instance (owner reference, `engine: redis`, `instanceName`, `keyVault` copied from `spec.credentials.keyVault`). | Wait for `SecretReady=True`: `Reconciled=False/WaitingForCredentials`. The `Owns` watch re-triggers. |
| 7 | If `spec.tls` is set, ensure the `Certificate` (§8.10) and the derived HAProxy PEM Secret. If the cert-manager CRD is absent: `CertificateReady=False/CertManagerNotInstalled`. | Wait for `Ready=True` on the Certificate: `Reconciled=False/WaitingForCertificate`. |
| 8 | Volume expansion check (§8.8). May perform one expansion action and requeue. | `VolumesReady=False/<reason>` |
| 9 | Build values (§8.5), render (§8.3.2), post-process (§8.6). | `Reconciled=False/RenderFailed`, phase `Failed`. |
| 10 | Apply objects and prune (§8.6.1). | `Reconciled=False/ApplyFailed`, requeue with backoff. |
| 11 | Run one step of the rollout manager (§8.7). | Requeue after 5 s while a rollout is in progress. |
| 12 | Scale-down cleanup: delete PVCs `data-<name>-server-<i>` with `i ≥ spec.replicas` once no pod with that ordinal exists. | |
| 13 | Compute status (§8.13) and patch the status subresource if it changed. | |

### 8.5 Values mapping

`BuildValues` is a pure function. Its input gathers everything it needs so it can be tested without a cluster:

```go
// ValuesInput is everything BuildValues needs. It is assembled by the reconciler
// from the RedisInstance, the ControllerConfig and observed cluster state.
type ValuesInput struct {
    Instance            *nanakiv1alpha1.RedisInstance
    Config              config.ControllerConfig
    CredentialsSecret   string // name of the Secret holding key "password"
    FinalizedCredVersion int64 // InstanceCredential.status.finalizedVersion
    ProxyTLSSecret      string // "" when TLS is off; else the derived HAProxy PEM Secret
    EffectiveStorage    resource.Quantity // see §8.8; may lag spec.persistence.size
    ServiceMonitors     bool
}
```

| Chart value | Source | Notes |
|---|---|---|
| `fullnameOverride` | `metadata.name` | Gives the object names in §6.2. |
| `image.repository`, `image.tag` | `spec.image` split at the last `:` | |
| `replicas` | `spec.replicas` | |
| `labels` (pod labels) | `nanaki.io/instance`, `nanaki.io/engine=redis`, `nanaki.io/component=redis`, and `nanaki.io/team`, `nanaki.io/cost-center` copied from the instance's labels | |
| `auth` | `true` | D-22 |
| `existingSecret` | `CredentialsSecret` | |
| `authKey` | `password` | |
| `redis.port` | `6379` | |
| `redis.masterGroupName` | `mymaster` | Constant `naming.SentinelMasterGroup`. |
| `redis.config` | chart defaults, then `maxmemory: "<N>mb"` (§6.6), then `spec.config` | `spec.config` can never contain `maxmemory` (deny-list). |
| `redis.disableCommands` | `[]` | The chart default disables `FLUSHDB` and `FLUSHALL`, which would break the Flush operation. |
| `redis.resources` | `spec.resources` | |
| `redis.terminationGracePeriodSeconds` | config | |
| `redis.updateStrategy.type` | `OnDelete` | D-19 |
| `redis.podAnnotations` | `nanaki.io/restarted-at` (from the instance annotation, when present), `nanaki.io/credentials-version` (`FinalizedCredVersion`) | Changing either creates a new StatefulSet revision. |
| `sentinel.quorum` | `floor(replicas/2)+1` | |
| `sentinel.resources`, `splitBrainDetection.resources`, `init.resources` | config | |
| `haproxy.enabled` | `true` | |
| `haproxy.replicas` | `spec.proxy.replicas` (default 3) | |
| `haproxy.servicePort`, `haproxy.containerPort` | `6379` | |
| `haproxy.readOnly.enabled`, `.port` | `true`, `6380` | PROJECT.md requirement. |
| `haproxy.service.type` | `ClusterIP` | |
| `haproxy.resources` | `spec.proxy.resources`, else config | |
| `haproxy.hardAntiAffinity` | config | |
| `haproxy.podDisruptionBudget` | `{maxUnavailable: 1}` | |
| `haproxy.metrics.enabled` | config | |
| `haproxy.metrics.serviceMonitor.enabled` | `ServiceMonitors` | |
| `haproxy.tls.enabled` | `ProxyTLSSecret != ""` | D-21 |
| `haproxy.tls.secretName`, `.keyName`, `.certMountPath` | `ProxyTLSSecret`, `tls.pem`, `/tmp/` | |
| `exporter.enabled`, `.resources` | config | |
| `exporter.serviceMonitor.enabled` | `ServiceMonitors` | |
| `podDisruptionBudget` | `{maxUnavailable: 1}` | |
| `persistentVolume.enabled` | `true` | D-12 |
| `persistentVolume.storageClass` | `spec.persistence.storageClassName` | |
| `persistentVolume.size` | `EffectiveStorage` | Not `spec.persistence.size` directly; see §8.8. |
| `hardAntiAffinity` | config | |
| `nodeSelector`, `tolerations` | `spec.scheduling` | Applied to Redis pods; `haproxy.nodeSelector` gets the same selector. |
| `rbac.create` | `false` | The chart's scripts do not call the Kubernetes API; skipping its Roles means the Controller needs no RBAC-escalation rights. |
| `serviceAccount.create`, `.automountToken` | `true`, `false` | |
| `haproxy.serviceAccount.create` | `true` | |
| `networkPolicy.enabled`, `haproxy.networkPolicy.enabled` | `false` | Nanaki generates its own policies (§8.11). |
| `prometheusRule.enabled` | `false` | Alert rules are the platform team's responsibility. |

Everything not listed keeps the chart default. **VERIFY** every key in this table against the vendored chart's `values.yaml` with a test that fails when `BuildValues` emits a key path that does not exist in the chart defaults (a typo in a values path is otherwise silently ignored by Helm).

### 8.6 Post-processing pipeline

`PostProcessor.Process(objects, instance, input)` runs these steps in order. Each step is a separate, individually tested function.

1. **Kind allow-list.** Allowed kinds: `StatefulSet`, `Deployment`, `Service`, `ConfigMap`, `ServiceAccount`, `PodDisruptionBudget`, `ServiceMonitor`. Any other kind is an error (`RenderFailed/UnexpectedObject`). This catches a values mistake or chart change that would make the chart emit Secrets, Roles or NetworkPolicies.
2. **Normalise.** Remove keys whose value is `null` and maps or lists that are empty after that (the chart emits bare `annotations:` in several templates, which server-side apply rejects or misreads). Set `metadata.namespace`.
3. **Object labels.** Add `app.kubernetes.io/managed-by=nanaki`, `nanaki.io/instance`, `nanaki.io/engine=redis` to every object's `metadata.labels`. Do **not** copy `app.kubernetes.io/instance` or any `argocd.argoproj.io/*` key from the parent; with Argo CD label tracking that would make Argo CD claim the children.
4. **Owner reference.** Set the `RedisInstance` as controller owner (`blockOwnerDeletion: true`) on every object.
5. **HAProxy pod labels.** Add `nanaki.io/instance`, `nanaki.io/engine=redis`, `nanaki.io/component=proxy`, and the team and cost-center labels to the Deployment's pod template (the chart has no working values path for HAProxy pod labels).
6. **HAProxy pod annotations.** Add `nanaki.io/credentials-version = InstanceCredential.status.acceptedVersion` and, when TLS is on, `nanaki.io/tls-cert-hash` to the Deployment's pod template. A change to either rolls the HAProxy Deployment (§8.9, §8.10).
7. **TLS on the read-only frontend** (only when TLS is on). The chart adds `ssl crt <path>` to the master frontend's `bind` lines but not to the read-only frontend's. `PatchReadOnlyFrontendTLS` edits the `haproxy.cfg` key of ConfigMap `<name>-configmap`: it locates the frontend block that binds port 6380, and appends to each `bind` line in that block the exact `ssl crt ...` suffix found on the master frontend's `bind` lines. It returns an error if it patches zero lines or finds no suffix to copy. Because the ConfigMap content changes, the chart's `checksum/config` annotation must be recomputed: the step also sets pod-template annotation `nanaki.io/haproxy-config-hash` to the SHA-256 of the patched file. **VERIFY** the frontend block structure against the vendored chart; the golden-file test for a TLS instance is the guard.
8. **Generated objects.** Append the NetworkPolicies of §8.11 (when enabled).

#### 8.6.1 Apply and prune

Package `internal/controller/apply`, type `Applier`.

- Apply each object with server-side apply: `client.Apply(ctx, client.ApplyConfigurationFromUnstructured(obj), client.FieldOwner("nanaki-controller"), client.ForceOwnership)`. (controller-runtime 0.25 deprecates the older `client.Patch(..., client.Apply)` form.)
- Apply order: ServiceAccounts, ConfigMaps, Secrets, Services, NetworkPolicies, PodDisruptionBudgets, StatefulSet, Deployment, ServiceMonitors.
- **Inventory.** After a fully successful apply, write the list of applied objects to `status.inventory`. Objects present in the previous inventory but absent from the new one are deleted, **except**:
  - `PersistentVolumeClaim` is never pruned here (PVCs are not in the inventory at all; step 12 of §8.4 and §8.12 handle them).
  - `Service` objects named `<name>-announce-<i>` are deleted only when `i ≥ spec.replicas`. Their ClusterIPs are written into Redis and Sentinel configuration, so they must never be recreated for a live ordinal.
- If apply fails part-way, the inventory is not updated and nothing is pruned.
- `StatefulSet` immutable-field errors (HTTP 422 on `volumeClaimTemplates`) are expected only during §8.8 and are handled there; anywhere else they surface as `ApplyFailed`.

### 8.7 Rollout manager

Package `internal/controller/rollout`. Because the StatefulSet uses `OnDelete` (D-19), Kubernetes never replaces a Redis pod on its own when the pod template changes. The rollout manager replaces pods in an order that causes exactly one master hand-over.

#### 8.7.1 Design

The manager is a **pure decision function** plus a thin executor:

```go
// Snapshot is the complete observed state the decision needs. It is built
// fresh on every reconcile from the API server and from Redis/Sentinel.
type Snapshot struct {
    DesiredReplicas int32
    UpdateRevision  string        // StatefulSet.status.updateRevision
    Pods            []PodState    // one per existing pod, by ordinal
    Master          *MasterView   // nil when Sentinels do not agree
    Now             time.Time
    StepStartedAt   time.Time     // from status.rollout, zero if none
}

type PodState struct {
    Name            string
    Ordinal         int
    UID             types.UID
    Revision        string  // label controller-revision-hash
    Ready           bool
    Terminating     bool
    Role            string  // "master" | "replica" | "" (unreachable)
    LinkUp          bool    // replica: master_link_status == up && master_sync_in_progress == 0
    ReplOffset      int64
}

// Decide returns the single next action. It never performs I/O.
func Decide(s Snapshot, cfg Config) Action
```

`Action` is one of: `None` (rollout complete), `Wait{Reason}`, `DeletePod{Name, UID}`, `Failover{OldMaster}`, `Stall{Reason}`.

The executor performs the action and returns; the reconciler requeues after 5 seconds. Nothing but `status.rollout` (informational) is persisted, so a Controller restart at any point is safe: the next reconcile observes the cluster and decides again.

#### 8.7.2 Decision rules

Evaluated top to bottom; the first match is returned. "Outdated" means `Revision != UpdateRevision`.

| # | Condition | Action |
|---|---|---|
| 1 | No pod is outdated | `None` |
| 2 | `len(Pods) != DesiredReplicas` (the StatefulSet is still scaling) | `Wait{"scaling"}` |
| 3 | Any pod is `Terminating`, or any **up-to-date** pod is not Ready, or any up-to-date replica has `LinkUp == false` | `Wait{"pod <name> not ready"}`; becomes `Stall` once `Now - StepStartedAt > podReadyTimeout` |
| 4 | An outdated pod is not Ready | `DeletePod` that pod (lowest risk: it is already not serving). If several, the highest ordinal first. |
| 5 | `Master == nil` | `Wait{"no sentinel majority"}`; becomes `Stall` after `failoverTimeout` |
| 6 | At least one outdated pod is not the master | `DeletePod` the outdated non-master pod with the highest ordinal |
| 7 | Only the master is outdated, and at least one up-to-date replica has `LinkUp` | `Failover{OldMaster: master}` |
| 8 | Only the master is outdated, no replica has `LinkUp` | `Wait{"no healthy replica"}`; `Stall` after `podReadyTimeout` |

After a successful `Failover`, the old master is an outdated **non-master** pod, so rule 6 deletes it on the next pass. Rule 3 guarantees that at most one pod is unavailable at a time.

`Stall` sets `RolloutComplete=False/Stalled` with the reason, emits a warning event, and is re-evaluated every `stallRetryInterval`. A stall never takes destructive action; it waits for the condition to clear or for a human.

#### 8.7.3 Building the snapshot

`internal/engine/sentinel` and `internal/engine/redisconn` provide the engine access:

- **Pods**: list pods with labels `nanaki.io/instance=<name>`, `nanaki.io/component=redis`. Ordinal from the pod name suffix.
- **Role, link, offset**: for each pod with an IP, connect to `<podIP>:6379` (plaintext, password from the credentials Secret; try `password`, then `previous-password`), run `INFO replication`. Per-pod timeout 2 seconds. An unreachable pod has `Role == ""`.
- **Master**: for each pod, connect to Sentinel at `<podIP>:26379` and run `SENTINEL GET-MASTER-ADDR-BY-NAME mymaster`. The returned IP is the ClusterIP of an announce Service; map it to an ordinal by listing Services `<name>-announce-<i>`. `Master` is set only when a strict majority of `DesiredReplicas` Sentinels return the same ordinal **and** that pod reports `Role == "master"`.

#### 8.7.4 Coordinated failover

`sentinel.CoordinatedFailover(ctx, topology, cfg)`:

1. `CLIENT PAUSE <clientPauseMs> WRITE` on the old master. Writes block; reads continue.
2. Poll every 100 ms, up to `catchUpTimeout`, until some replica's `slave_repl_offset` equals the master's `master_repl_offset`. Proceed after the timeout even if not equal (the pause bounds the loss to in-flight replication).
3. Send `SENTINEL FAILOVER mymaster` to the Sentinel in a pod that is not the old master.
4. Poll every second, up to `failoverTimeout`, until a majority of Sentinels report a different master.
5. `CLIENT UNPAUSE` on the old master. Best effort; errors are ignored because the node may already be a replica and the pause expires on its own.
6. On timeout in step 4: `CLIENT UNPAUSE`, return an error. The decision function will retry on the next pass; after `failoverTimeout` of consecutive failures rule 5 or 8 stalls.

Clients connected through HAProxy see writes pause for roughly one to three seconds and are then routed to the new master. Clients still holding a connection to the old master are disconnected when that pod is deleted in the next step.

#### 8.7.5 What triggers a rollout

Any change to the StatefulSet pod template: image (version upgrade), resources (resize), the chart's `checksum/init-config` annotation (any `redis.conf`, `sentinel.conf` or script change, including a `replicas` change), `nanaki.io/restarted-at` (restart operation), `nanaki.io/credentials-version` (rotation finalised), pod labels (team or cost-center change).

The HAProxy Deployment uses the standard `RollingUpdate` strategy and is not managed by the rollout manager; it is stateless.

#### 8.7.6 Scale-down

Before applying a StatefulSet with fewer replicas than exist, the reconciler runs a pre-step: for every pod whose ordinal is `≥ spec.replicas`, set `CONFIG SET replica-priority 0` so Sentinel will not promote it; if the current master is one of those pods, run a coordinated failover first. Only then is the StatefulSet applied. The replica-count change alters Sentinel configuration, so a full rollout of the remaining pods follows, which regenerates each pod's Sentinel state from the chart's init script. **VERIFY** in the e2e scale-down test that remaining Sentinels report the reduced replica and Sentinel counts after the rollout.

### 8.8 Volume expansion

`volumeClaimTemplates` are immutable, so growing `spec.persistence.size` cannot be done by applying a new StatefulSet. Package `internal/controller/volume`, type `Expander`.

`EffectiveStorage` (input to §8.5) is the storage request currently in the live StatefulSet's claim template, or `spec.persistence.size` when the StatefulSet does not exist yet. Using it keeps normal applies valid while an expansion is pending.

When `spec.persistence.size > EffectiveStorage`:

1. Read the StorageClass. If `allowVolumeExpansion` is not true: `VolumesReady=False/ExpansionNotSupported` and stop. The instance keeps running at the old size; everything else continues to reconcile.
2. Patch every PVC `data-<name>-server-<i>` to request the new size. `VolumesReady=False/Expanding`.
3. Delete the StatefulSet with `propagationPolicy: Orphan`. Pods and PVCs survive.
4. On the next reconcile the StatefulSet does not exist, so `EffectiveStorage` becomes `spec.persistence.size` and the normal apply recreates it with the new claim template. The recreated StatefulSet adopts the existing pods.
5. `VolumesReady=True` once every PVC reports `status.capacity.storage ≥` the requested size. If a PVC carries condition `FileSystemResizePending`, the message says a pod restart is needed; a memory resize normally accompanies a storage resize and its rollout restarts the pods anyway.

Steps 2 to 4 run **before** the pod template change of the same reconcile is applied, so a combined memory-and-storage change expands volumes first.

### 8.9 InstanceCredential reconciler

Package `internal/controller/credential`.

#### 8.9.1 Steady state

| # | Step |
|---|---|
| 1 | Ensure finalizer `nanaki.io/instancecredential` when `spec.keyVault` is set with `deletionPolicy: Delete`. |
| 2 | If the Secret does not exist: generate a password, create the Secret (§7.2), set `passwordVersion = acceptedVersion = finalizedVersion = 1`, `SecretReady=True`. A new engine reads the password from the Secret at first start, so nothing needs applying. |
| 3 | If the Secret exists but lacks the `password` key or the owner reference (tampering or partial failure): repair it without changing an existing password. |
| 4 | Rotation, if requested (§8.9.2). |
| 5 | Key Vault sync (§8.9.4). |
| 6 | `Ready=True` when `SecretReady` and `acceptedVersion == passwordVersion` (and `KeyVaultSynced` when a vault is configured). |

#### 8.9.2 Rotation for Redis

A rotation is requested when annotation `nanaki.io/rotate-requested-at` differs from `status.observedRotationRequest`. A new request is ignored (with a warning event) while `status.rotation != nil`.

Redis supports several valid passwords for the `default` user at once, which allows a grace period in which both the old and the new password work.

| Phase | Actions | Result |
|---|---|---|
| **Generate** | Generate a new password. Update the Secret: `previous-password` ← old, `password` ← new. `passwordVersion++`. Record `observedRotationRequest`. | Pods that restart from now on start with the new password only. |
| **DualPassword** | On every Redis pod (connect with the previous password): `ACL SETUSER default ><new>` (adds a second password), then `CONFIG SET masterauth <new>`. On every Sentinel: `SENTINEL SET mymaster auth-pass <new>`. Set `acceptedVersion = passwordVersion`, `rotation = {phase: DualPassword, finalizeAfter: now + rotationGracePeriod}`, `lastRotatedAt`. | Both passwords are accepted. HAProxy is rolled immediately onto the new password (post-processing step 6 follows `acceptedVersion`), so a Redis pod that crashes and restarts during the grace period is still health-checked correctly. |
| **Finalizing** | When `now ≥ finalizeAfter`: set `finalizedVersion = passwordVersion`, `rotation = nil`. | The `RedisInstance` reconciler sees `finalizedVersion` change, stamps `nanaki.io/credentials-version` on the Redis pod template, and the rollout manager replaces every pod. Restarted pods accept only the new password, so the old one stops working as the rollout completes. |

Every engine command in the DualPassword phase is idempotent and retried: connecting tries the new password first, then the previous one; `ACL SETUSER default ><pw>` is a no-op if the password is already present. If the phase cannot complete on all pods, `Applied=False/PartiallyApplied` is set with the failing pod names and the phase is retried every 30 seconds.

> **VERIFY** on the pinned chart, in the e2e rotation test: (a) `ACL SETUSER default ><new>` coexists with the chart's `requirepass`-based configuration; (b) a pod restarted during the grace period replicates from a master that has both passwords; (c) after the final rollout the old password is rejected; (d) HAProxy never marks the master down during the sequence.

#### 8.9.3 Rotation for Dragonfly

Under the operator, replication and the Agent use the unauthenticated admin port, so only client connections are affected by a password change. Dragonfly rotation is a hard cut-over:

1. Generate and update the Secret as above.
2. On every pod of the instance (`<podIP>:9999`, no auth): `CONFIG SET requirepass <new>`.
3. Set `acceptedVersion = finalizedVersion = passwordVersion`, `lastRotatedAt`. `rotation` stays nil.

Existing client connections stay authenticated; new connections must use the new password. The pod environment variable `DFLY_requirepass` still holds the old value until the pod next restarts, at which point it reads the updated Secret. No restart is forced. The Portal UI states that Dragonfly rotation takes effect immediately for new connections.

#### 8.9.4 Key Vault sync

Package `internal/controller/keyvault`, type `Client` (interface `SecretStore` with `Set`, `Delete`, so tests use a fake).

- Credential: `azidentity.NewWorkloadIdentityCredential(nil)`. One `azsecrets.Client` per vault URL, cached.
- Sync runs when `status.keyVault.syncedPasswordVersion != passwordVersion`. It is never run when the version is unchanged, because every `SetSecret` creates a new secret version in the vault.
- `SetSecret(name, {Value: password, ContentType: "text/plain", Tags})`. Tags: `managed-by=nanaki`, `instance`, `engine`, `namespace`, `host` (the primary client host from §6.2), `port`, `password-version`.
- HTTP 409 on set means the name is soft-deleted (an earlier instance with the same name was deleted). Handle by `RecoverDeletedSecret`, polling `GetSecret` until it succeeds (up to 60 seconds), then `SetSecret` again.
- HTTP 403: `KeyVaultSynced=False/Forbidden` (the identity lacks Key Vault Secrets Officer on the vault). HTTP 429: retry with backoff 1, 2, 4, 8, 16 seconds.
- Key Vault failures never block instance readiness. They surface only through `KeyVaultSynced`, which the Agent reports and the Portal shows.
- Secret names must match `^[a-zA-Z][0-9a-zA-Z-]{0,126}$`. The Portal generates `<secretNamePrefix><instance-name>`.

### 8.10 TLS certificate (Redis)

When `spec.tls` is set the reconciler ensures a cert-manager `Certificate` through `internal/foreignapi`:

```yaml
apiVersion: cert-manager.io/v1
kind: Certificate
metadata:
  name: <name>-tls
  ownerReferences: [RedisInstance]
spec:
  secretName: <name>-tls
  secretTemplate:
    labels: {nanaki.io/instance: <name>, nanaki.io/engine: redis, app.kubernetes.io/managed-by: nanaki}
  commonName: <name>-haproxy.<namespace>.svc
  dnsNames:
    - <name>-haproxy
    - <name>-haproxy.<namespace>
    - <name>-haproxy.<namespace>.svc
    - <name>-haproxy.<namespace>.svc.<clusterDomain>
  usages: [server auth]
  privateKey: {algorithm: RSA, size: 2048, rotationPolicy: Always}
  duration: <spec.tls.duration, default 8760h>
  renewBefore: <spec.tls.renewBefore, default 720h>
  issuerRef: <spec.tls.issuerRef>
```

HAProxy needs certificate and key in one PEM file. Rather than depend on cert-manager's `additionalOutputFormats`, the reconciler derives a second Secret `<name>-proxy-tls` with one key `tls.pem` = `tls.crt` followed by `tls.key`, owned by the `RedisInstance`, and rewrites it whenever the source Secret changes. `nanaki.io/tls-cert-hash` (SHA-256 of `tls.crt`) is stamped on the HAProxy pod template, so a renewal rolls HAProxy and nothing else.

Toggling TLS on an existing instance changes only the HAProxy configuration and Deployment. Redis pods are not restarted.

### 8.11 Network policies (Redis)

Generated when `spec.networkPolicy.enabled`. Both have `policyTypes: [Ingress]`; egress is unrestricted.

**`<name>-redis`** selects pods `nanaki.io/instance=<name>, nanaki.io/component=redis`:

| From | Ports |
|---|---|
| Pods with `nanaki.io/instance=<name>` in the same namespace (peers and HAProxy) | 6379, 26379 |
| Namespaces in `adminNamespaces` plus the Controller's own namespace (selected by `kubernetes.io/metadata.name`) | 6379, 26379 |
| Namespaces in `monitoringNamespaces` | 9121 |

**`<name>-proxy`** selects pods `nanaki.io/instance=<name>, nanaki.io/component=proxy`:

| From | Ports |
|---|---|
| Any namespace (`namespaceSelector: {}`) | 6379, 6380 |
| Namespaces in `monitoringNamespaces` | 9101 |

This is what makes D-21 acceptable: application namespaces can reach only HAProxy, which speaks TLS when enabled; the plaintext Redis and Sentinel ports are reachable only from inside the instance and from Nanaki's own namespace.

### 8.12 Deletion

`RedisInstance` finalizer:

1. Delete the StatefulSet and Deployment (foreground) and wait until no pod with `nanaki.io/instance=<name>` remains.
2. Delete all PVCs matching `data-<name>-server-*`. Instance data is destroyed here; the Portal has already required typed confirmation and, in `approval` environments, an approval.
3. Remove the finalizer. Remaining children (Services, ConfigMaps, the `InstanceCredential`, the Certificate) are garbage-collected through owner references.

`InstanceCredential` finalizer: if `spec.keyVault.deletionPolicy == Delete`, call `DeleteSecret` (a soft delete; 404 is success), then remove the finalizer. Failure to reach Key Vault blocks finalization for at most 10 minutes; after that the finalizer is removed with a warning event `KeyVaultCleanupSkipped` so that a vault outage cannot wedge deletion.

### 8.13 Status, conditions, phase

| Condition | `True` when | `False` reasons |
|---|---|---|
| `Reconciled` | All objects for `metadata.generation` were applied | `Paused`, `InvalidSpec`, `RenderFailed`, `ApplyFailed`, `WaitingForCredentials`, `WaitingForCertificate` |
| `CredentialsReady` | The `InstanceCredential` has `SecretReady=True` | `Pending`, `RotationInProgress` (informational; still `True` during rotation, with this reason in the message) |
| `CertificateReady` | TLS is off (reason `NotRequired`) or the Certificate is Ready | `Issuing`, `CertManagerNotInstalled`, `Failed` |
| `VolumesReady` | Every PVC is Bound at the requested size | `Pending`, `Expanding`, `ExpansionNotSupported` |
| `RolloutComplete` | Every pod is at the update revision and Ready | `InProgress`, `Stalled` |
| `Available` | A master is known and at least one HAProxy pod is Ready | `NoMaster`, `ProxyUnavailable` |
| `Ready` | All of the above are True, `readyReplicas == spec.replicas`, and all HAProxy replicas are Ready | The reason of the first failing condition |

Phase, first match wins:

| Phase | When |
|---|---|
| `Terminating` | Deletion timestamp set |
| `Failed` | `Reconciled=False` with reason `InvalidSpec` or `RenderFailed` |
| `Pending` | No StatefulSet exists yet |
| `Provisioning` | `firstReadyAt` is unset and `Ready` is not True |
| `Updating` | `RolloutComplete=False/InProgress`, or `VolumesReady=False/Expanding`, or the HAProxy Deployment is mid-rollout |
| `Degraded` | `firstReadyAt` is set and `Ready` is not True (includes a stalled rollout) |
| `Ready` | `Ready=True` |

`observedGeneration` is set to `metadata.generation` only when `Reconciled=True`. `status.observedRestartRequest` is set to the annotation value when `RolloutComplete` becomes True with that value on every pod.

### 8.14 Events and metrics

Kubernetes events (reason): `RolloutStarted`, `PodReplaced`, `FailoverStarted`, `FailoverCompleted`, `FailoverFailed` (warning), `RolloutCompleted`, `RolloutStalled` (warning), `VolumeExpansionStarted`, `VolumeExpansionNotSupported` (warning), `CredentialsRotated`, `RotationFinalized`, `KeyVaultSyncFailed` (warning), `InvalidSpec` (warning).

Prometheus metrics, in addition to controller-runtime's defaults:

| Metric | Type | Labels |
|---|---|---|
| `nanaki_redisinstance_phase` | gauge (1 for the current phase) | `namespace`, `name`, `phase` |
| `nanaki_controller_rollout_duration_seconds` | histogram | `result` |
| `nanaki_controller_failovers_total` | counter | `result` |
| `nanaki_controller_keyvault_requests_total` | counter | `operation`, `result` |
| `nanaki_controller_chart_info` | gauge (always 1) | `chart_version` |

### 8.15 RBAC

In each watched namespace (Role when `watchNamespaces` is set, ClusterRole otherwise):

| API group | Resources | Verbs |
|---|---|---|
| `nanaki.io` | `redisinstances`, `instancecredentials` | get, list, watch, update, patch |
| `nanaki.io` | `redisinstances/status`, `instancecredentials/status`, `*/finalizers` | get, update, patch |
| `""` | `services`, `configmaps`, `serviceaccounts`, `secrets` | get, list, watch, create, update, patch, delete |
| `""` | `pods` | get, list, watch, delete |
| `""` | `persistentvolumeclaims` | get, list, watch, update, patch, delete |
| `""` | `events` | create, patch |
| `apps` | `statefulsets`, `deployments` | get, list, watch, create, update, patch, delete |
| `policy` | `poddisruptionbudgets` | get, list, watch, create, update, patch, delete |
| `networking.k8s.io` | `networkpolicies` | get, list, watch, create, update, patch, delete |
| `cert-manager.io` | `certificates` | get, list, watch, create, update, patch, delete |
| `monitoring.coreos.com` | `servicemonitors` | get, list, watch, create, update, patch, delete |
| `dragonflydb.io` | `dragonflies` | get, list, watch (to find pods for §8.9.3) |

Cluster-scoped: `storage.k8s.io/storageclasses` get, list, watch; `apiextensions.k8s.io/customresourcedefinitions` get, list (capability discovery). In its own namespace: `coordination.k8s.io/leases` for leader election.

### 8.16 Upgrading the embedded chart

1. Change the version and digest in `tools/vendor-chart`, run `make vendor-chart`.
2. Run `make test`. The following tests are expected to flag every relevant difference: the values-path existence test (§8.5), the forbidden-template-function test (§8.3.2), the kind allow-list, the HAProxy TLS patch test, and the golden-file render tests.
3. Review the golden-file diffs line by line; regenerate with `go test ./internal/controller/chart -update` only after review.
4. Run `make test-e2e` (provision, upgrade, restart, failover, scale, rotate).
5. Because the chart's `checksum/init-config` usually changes, deploying the new Controller rolls every managed Redis instance. Release notes **MUST** say so. Roll the Controller out one environment at a time.

### 8.17 Behaviour inherited from the chart that operators should know

- Redis pods are spread one per node by default (`hardAntiAffinity`). A cluster needs at least as many schedulable nodes as `replicas`.
- After an unplanned failover, client connections that HAProxy had already established to the old master are not closed by HAProxy. If the old master is still alive as a replica those connections receive `READONLY` errors until the client reconnects. Client libraries should be configured to reconnect on `READONLY`.
- The HAProxy read-only pool contains replicas only and includes replicas that are still syncing.
- HAProxy resolves announce Service IPs once at start, which is why announce Services are never recreated (§8.6.1).
- Redis 8.12 writes RDB format 17. An instance that has run 8.12 cannot be downgraded to 8.8 or earlier, which is one reason the Portal blocks downgrades (rule U2).

---

## 9. Dragonfly integration

Nanaki does not wrap the Dragonfly operator (PROJECT.md). For a managed Dragonfly instance the Portal writes the upstream `Dragonfly` resource, plus the sibling resources that resource needs, directly to the fleet repo. Nothing in this section is implemented in the Controller except the `InstanceCredential` reconciler of §8.9.

### 9.1 The bundle

One file per instance, `clusters/<cluster>/dragonfly/<name>.yaml`, containing these documents in this order:

| # | Kind | Present when | Purpose |
|---|---|---|---|
| 1 | `InstanceCredential` (`nanaki.io/v1alpha1`) | always (D-22) | Generates `Secret/<name>-credentials` |
| 2 | `Certificate` (`cert-manager.io/v1`) | `tls` | Produces `Secret/<name>-tls` with `tls.crt`, `tls.key` |
| 3 | `NetworkPolicy` | environment `networkPolicy.enabled` | Protects the admin port (§9.4) |
| 4 | `Dragonfly` (`dragonflydb.io/v1alpha1`) | always | The primary resource; carries the §6.3 annotations |

The `Dragonfly` resource is the **primary resource**: it alone carries `nanaki.io/instance-id`, `nanaki.io/change-id`, `nanaki.io/spec` and `nanaki.io/requested-by`.

### 9.2 Field mapping

`manifest.RenderDragonfly(spec, env, version)` produces the bundle. All four documents get the standard labels of §6.3.

| `Dragonfly` field | Value |
|---|---|
| `metadata.name`, `.namespace` | `spec.name`, `env.namespace` |
| `spec.image` | `version.image` from the catalog |
| `spec.replicas` | `spec.replicas` (total pods including the master) |
| `spec.resources.requests` = `.limits` | `cpu: "<shards>"`, `memory: "<memoryMb>Mi"` |
| `spec.args` | `--proactor_threads=<shards>`; then, when a snapshot volume exists, `--dbfilename=snapshot`; then one `--<key>=<value>` per `config` entry in ascending key order |
| `spec.podMetadata.labels` | `nanaki.io/instance`, `nanaki.io/engine=dragonfly`, `nanaki.io/team`, `nanaki.io/cost-center` |
| `spec.ownedObjectsMetadata.labels` | `nanaki.io/instance`, `nanaki.io/engine=dragonfly`, `app.kubernetes.io/managed-by=nanaki` |
| `spec.authentication.passwordFromSecret` | `{name: <name>-credentials, key: password}` |
| `spec.tlsSecretRef.name` | `<name>-tls` when `tls` |
| `spec.snapshot.cron` | `dragonfly.snapshot.cron`; omitted when empty |
| `spec.snapshot.persistentVolumeClaimSpec` | `accessModes: [ReadWriteOnce]`, `storageClassName: env.dragonfly.storageClassName`, `resources.requests.storage: <snapshot.storageGb>Gi`; present iff `dragonfly.snapshot` is set |
| `spec.tiering.persistentVolumeClaimSpec` | Same shape with `env.dragonfly.tieringStorageClassName` and `<tiering.storageGb>Gi`; present iff `dragonfly.tiering` is set. The operator mounts it at `/dragonfly/tiering` and adds `--tiered_prefix` itself |
| `spec.persistentVolumeClaimRetentionPolicy` | `{whenDeleted: Delete, whenScaled: Retain}` so that deleting the instance removes its volumes |
| `spec.terminationGracePeriodSeconds` | `300` when a snapshot volume exists (Dragonfly writes a snapshot on shutdown); omitted otherwise |
| `spec.topologySpreadConstraints` | One soft constraint: `maxSkew: 1`, `topologyKey: kubernetes.io/hostname`, `whenUnsatisfiable: ScheduleAnyway`, `labelSelector.matchLabels: {app: <name>}` |
| `spec.nodeSelector`, `spec.tolerations` | `env.scheduling` |

Fields deliberately **not** emitted: `networkPolicyEnabled` (removed in operator 1.7; emitting it fails strict validation), `labels` and `annotations` (deprecated in favour of `podMetadata`), `serviceSpec` (defaults give a ClusterIP Service named after the instance).

`--dbfilename=snapshot` is set because Dragonfly never prunes snapshots; the default timestamped file name fills the volume.

The `Certificate` has `secretName: <name>-tls`, DNS names `<name>`, `<name>.<ns>`, `<name>.<ns>.svc`, `<name>.<ns>.svc.<clusterDomain>`, `usages: [server auth]`, RSA 2048 with `rotationPolicy: Always`, and duration, renewal window and issuer from `env.tls`.

The `InstanceCredential` has `engine: dragonfly`, `instanceName: <name>`, and `keyVault` from `env.keyVault` (`secretName = <prefix><name>`).

### 9.3 Example

```yaml
# Managed by Nanaki. Changes made by hand will be overwritten by the next Portal change.
apiVersion: nanaki.io/v1alpha1
kind: InstanceCredential
metadata:
  name: session-store
  namespace: nanaki-instances
  labels: {app.kubernetes.io/managed-by: nanaki, nanaki.io/engine: dragonfly, nanaki.io/instance: session-store}
spec:
  engine: dragonfly
  instanceName: session-store
  keyVault:
    vaultUrl: https://kv-platform-prod.vault.azure.net
    secretName: nanaki-session-store
    deletionPolicy: Delete
---
apiVersion: cert-manager.io/v1
kind: Certificate
metadata:
  name: session-store-tls
  namespace: nanaki-instances
  labels: {app.kubernetes.io/managed-by: nanaki, nanaki.io/engine: dragonfly, nanaki.io/instance: session-store}
spec:
  secretName: session-store-tls
  commonName: session-store.nanaki-instances.svc
  dnsNames:
    - session-store
    - session-store.nanaki-instances
    - session-store.nanaki-instances.svc
    - session-store.nanaki-instances.svc.cluster.local
  usages: [server auth]
  privateKey: {algorithm: RSA, size: 2048, rotationPolicy: Always}
  duration: 8760h
  renewBefore: 720h
  issuerRef: {group: cert-manager.io, kind: ClusterIssuer, name: internal-ca}
---
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: session-store
  namespace: nanaki-instances
  labels: {app.kubernetes.io/managed-by: nanaki, nanaki.io/engine: dragonfly, nanaki.io/instance: session-store}
spec:
  podSelector: {matchLabels: {nanaki.io/instance: session-store}}
  policyTypes: [Ingress]
  ingress:
    - ports: [{port: 6379, protocol: TCP}]
      from: [{namespaceSelector: {}}]
    - ports: [{port: 9999, protocol: TCP}]
      from:
        - podSelector: {matchLabels: {nanaki.io/instance: session-store}}
        - namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: dragonfly-operator-system}}
        - namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: nanaki-system}}
        - namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: monitoring}}
---
apiVersion: dragonflydb.io/v1alpha1
kind: Dragonfly
metadata:
  name: session-store
  namespace: nanaki-instances
  labels:
    app.kubernetes.io/managed-by: nanaki
    nanaki.io/cost-center: CC-2207
    nanaki.io/engine: dragonfly
    nanaki.io/environment: prod-eastus2
    nanaki.io/instance: session-store
    nanaki.io/team: identity
  annotations:
    nanaki.io/change-id: 0195f2d0-11aa-7b02-a3c1-90f4e2ab77c1
    nanaki.io/instance-id: 0195f2d0-1190-7e55-b0d7-3c61d2f08a4e
    nanaki.io/requested-by: dev@example.com
    nanaki.io/spec: '{"specVersion":1,"engine":"dragonfly","name":"session-store","environment":"prod-eastus2","team":"identity","costCenter":"CC-2207","version":"2.2.1","memoryMb":8192,"replicas":2,"tls":true,"config":{"cache_mode":"true"},"dragonfly":{"shards":4,"snapshot":{"cron":"0 */6 * * *","storageGb":16}}}'
spec:
  image: docker.dragonflydb.io/dragonflydb/dragonfly:v2.2.1
  replicas: 2
  resources:
    requests: {cpu: "4", memory: 8192Mi}
    limits: {cpu: "4", memory: 8192Mi}
  args:
    - --proactor_threads=4
    - --dbfilename=snapshot
    - --cache_mode=true
  podMetadata:
    labels:
      nanaki.io/cost-center: CC-2207
      nanaki.io/engine: dragonfly
      nanaki.io/instance: session-store
      nanaki.io/team: identity
  ownedObjectsMetadata:
    labels:
      app.kubernetes.io/managed-by: nanaki
      nanaki.io/engine: dragonfly
      nanaki.io/instance: session-store
  authentication:
    passwordFromSecret: {name: session-store-credentials, key: password}
  tlsSecretRef: {name: session-store-tls}
  snapshot:
    cron: "0 */6 * * *"
    persistentVolumeClaimSpec:
      accessModes: [ReadWriteOnce]
      storageClassName: managed-csi-premium
      resources: {requests: {storage: 16Gi}}
  persistentVolumeClaimRetentionPolicy: {whenDeleted: Delete, whenScaled: Retain}
  terminationGracePeriodSeconds: 300
  topologySpreadConstraints:
    - maxSkew: 1
      topologyKey: kubernetes.io/hostname
      whenUnsatisfiable: ScheduleAnyway
      labelSelector: {matchLabels: {app: session-store}}
```

### 9.4 Why the NetworkPolicy matters

Under the operator every Dragonfly pod listens on admin port 9999 with `--admin_nopass` and without TLS, regardless of the instance's auth and TLS settings. Anything that can reach 9999 has full, unauthenticated control. The operator stopped managing a NetworkPolicy in version 1.7. The policy in the bundle allows 6379 from anywhere in the cluster and 9999 only from: the instance's own pods (replication runs over the admin port), the operator's namespace, Nanaki's namespace, and monitoring namespaces (the Prometheus endpoint is `http://<pod>:9999/metrics`).

Environments with `networkPolicy.enabled: false` get no policy; the environment settings UI shows a warning explaining the exposure.

### 9.5 Operator behaviour the rest of the system relies on

These facts come from the operator source (v1.9.0) and shape the Agent and Portal design.

| Fact | Consequence |
|---|---|
| `status` has only `phase` (`ResourcesCreated`, `Configuring`, `Ready`, `RollingUpdate`, `NotReady`, legacy `ready`). No conditions, no `observedGeneration`. | The Agent derives health from pods and the StatefulSet (§11.5). |
| The StatefulSet uses `OnDelete`; the operator overwrites direct StatefulSet edits. | Restart is a patch to `spec.podMetadata.annotations` on the `Dragonfly` resource (D-23). `kubectl rollout restart` does nothing useful. |
| Any pod-template change triggers the operator's rollout: replicas one at a time, then `REPLTAKEOVER` to an updated replica, then the old master. | Upgrades, resizes and restarts are graceful with `replicas ≥ 2`. With `replicas: 1` they mean downtime; the UI warns. |
| The operator reacts only to `spec` generation changes. | A metadata-only annotation would not trigger a restart; it must be under `spec`. |
| Pods carry runtime label `role=master` or `role=replica`. The Service selects `role=master`. | The Agent reads roles from labels; no Sentinel-style queries are needed. |
| The Service is not headless; pods have no stable DNS names. | The Agent addresses pods by IP. |
| On master demotion the operator kills all client connections except its own and replication. | Agent connections must be re-established per command; do not hold long-lived connections. |
| `volumeClaimTemplates` are immutable; changes are ignored with an `ImmutableField` warning event. | Rules U4 and U5: snapshot volume and tiering are fixed at creation. |
| TLS with no auth method makes Dragonfly exit at startup; the operator does not validate this. | D-22: managed instances always have a password. |
| Renewed certificates are not reloaded automatically. `CONFIG SET tls true` reloads them without a restart. | The Agent reloads TLS on managed instances after a certificate renewal (§11.8). **VERIFY** in e2e. |
| Unknown flags and unknown `DFLY_*` environment variables abort startup. | D-24: flags come only from the allow-list. |
| Tiering needs `io_uring` (Linux ≥ 5.19) and at least 256 MB of file space per thread. | Rule F6; environments opt in with `tieringEnabled`. |
| From v2.1 the licence permits free production use up to 100 vCPUs in aggregate. | D-29, §13.10. |

<!-- SPEC-CONTINUES -->
