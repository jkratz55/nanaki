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
| | | A | Traceability to PROJECT.md |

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
| **Engine namespace** | The namespace in a cluster that holds all managed instances of one engine: `redis` for Redis and `dragonfly` for Dragonfly by default (D-07). |

To avoid confusion with Kubernetes custom resources, this document writes "change request" in full and reserves "CR" for tables and identifiers.

---

## 2. Decision record

Decisions D-01 to D-16, and D-31, were made by the project owner. Decisions D-17 to D-30 are derived design decisions made in this specification; they follow from the first group and from research findings. The owner then reviewed the assumptions those decisions rested on; the outcome is recorded in §22.1 and already folded into the tables below.

### 2.1 Owner decisions

| ID | Decision | Consequence |
|---|---|---|
| **D-01** | Desired state lives in a **Git fleet repo** synced by Argo CD. The Portal opens one pull request per change. Each environment has a merge policy: `auto` (Portal merges immediately) or `approval` (a human approves first). | PostgreSQL holds inventory, catalog and audit only. See 2.3 for the rationale. |
| **D-02** | Git host is **Bitbucket Data Center** (self-hosted). | Git writes use the Git protocol over HTTPS; pull requests use the Data Center REST API. Both sit behind a provider interface (section 13.6). |
| **D-03** | The Controller **embeds a pinned copy of the DandyDeveloper `redis-ha` Helm chart** and renders it in-process with the Helm Go SDK. No Helm releases are stored. | Behavioural parity with existing Redis deployments. Section 8. |
| **D-04** | Existing instances are **discovered and operable but not adoptable**. | Agent reports all `Dragonfly` resources and redis-ha releases cluster-wide. Section 11.4. |
| **D-05** | (Refines D-02.) Bitbucket **Data Center**, not Cloud. | REST base path `/rest/api/latest`. Section 13.6. |
| **D-06** | **One environment maps to exactly one cluster.** The provisioning form has a single Environment dropdown. | `environments.cluster_id` is unique. |
| **D-07** | Managed instances live in **one shared namespace per engine per cluster**: `redis` for Redis and `dragonfly` for Dragonfly by default (configurable per environment). | Managed instance names are unique per cluster across both engines (§6.2). Apps cannot mount instance Secrets, which drives D-09. |
| **D-08** | **Teams are managed in the Portal.** Keycloak only authenticates. | `teams`, `team_members` tables; platform admin flag in `users`. |
| **D-09** | Credentials reach app teams by **reveal in the Portal** and by **push to Azure Key Vault**. | Reveal is an audited Agent operation. Key Vault sync is done by the Controller. |
| **D-10** | Metrics charts are **sampled by the Agent** and stored in PostgreSQL with short retention. Grafana deep links are optional. | Section 11.7 and 13.9. |
| **D-11** | TLS certificates come from **cert-manager**; both engines get a TLS toggle. | Redis TLS scope is refined by D-21. |
| **D-12** | Redis is **always persistent** (PVC per pod, sized from memory). | No persistence toggle on the Redis form. |
| **D-13** | Dragonfly **"Shards" means threads per pod** (`--proactor_threads`), with CPU request and limit set to match. | No cluster mode. |
| **D-14** | The **CLI is a developer client** over the Portal API. | Section 16. Admin tasks stay in the UI. |
| **D-15** | Custom Redis configuration is exposed through an **admin-managed allow-list of keys** that any team member may set. | `config_keys` catalog table. The same mechanism covers Dragonfly flags (D-24). |
| **D-16** | For `approval` environments, approval may happen **in the Portal or in Bitbucket**; whichever comes first. The fleet repo is **Portal-gated**: it has no "minimum approvals" merge check, so a Portal approval alone is sufficient. | Section 13.6.6. |
| **D-31** | All Go code logs through **zap** (`go.uber.org/zap`) using the typed `*zap.Logger`. (Owner requirement, added after the first draft; numbered out of sequence for that reason.) | One logging API across all four binaries. Libraries with their own logging interfaces (controller-runtime, Echo, gRPC) are bridged into the same zap core. §4.2.7, §18.1. |

### 2.2 Derived decisions

| ID | Decision | Rationale |
|---|---|---|
| **D-17** | The Kubernetes API group is `nanaki.jkratz55.github.io`, version `v1alpha1` (chosen by the owner). The same domain prefixes every Nanaki label, annotation and finalizer. | Follows the Kubernetes convention of using a domain the project controls. Defined once as the constant `naming.Domain`; no other package spells the string. |
| **D-18** | Two CRDs: `RedisInstance` and `InstanceCredential`. Dragonfly uses the upstream `Dragonfly` CRD unwrapped. | PROJECT.md forbids building on top of the Dragonfly CRDs. `InstanceCredential` exists because a password Secret cannot be committed to Git in plaintext; it is a sibling resource, not a wrapper. |
| **D-19** | For managed Redis the Controller sets the StatefulSet update strategy to `OnDelete` and **orchestrates rollouts itself**: replicas first, then a coordinated Sentinel failover, then the old master. | With `RollingUpdate` the master can be bounced up to N times per rollout (reverse-ordinal order). Controller orchestration gives exactly one failover and does not depend on the chart's preStop logic, which was rewritten in chart 4.48.0 days before this spec was written. |
| **D-20** | The Portal's canonical desired state is a small engine-neutral JSON document, the **InstanceSpec**. Manifests are a pure, deterministic function of `(InstanceSpec, environment settings, catalog entry)`. The InstanceSpec is embedded in the manifest as the `nanaki.jkratz55.github.io/spec` annotation. | Makes Git to database re-indexing lossless and lets the Portal detect hand-edited manifests by re-rendering and comparing. |
| **D-21** | Redis TLS in v1 is **TLS at the client edge**: clients speak TLS to HAProxy on 6379 and 6380. HAProxy to Redis, replication and Sentinel traffic stay plaintext inside the Redis namespace, protected by NetworkPolicy. Confirmed as acceptable by the owner. | The chart's native Redis TLS support has gaps (the `redis.conf` TLS block is gated on `sentinel.tlsPort`; HAProxy backends are plaintext; the read-only frontend has no `ssl`). End-to-end TLS is future work. |
| **D-22** | All managed instances **always have password auth**. | Dragonfly refuses to start with TLS and no auth method. One rule for both engines keeps the credential flows uniform. |
| **D-23** | Imperative operations that need a pod restart are expressed as **annotation patches made by the Agent**, never as direct pod deletion: on `RedisInstance` metadata (managed Redis), on the StatefulSet pod template (unmanaged redis-ha), on `spec.podMetadata.annotations` of the `Dragonfly` resource (all Dragonfly). | Keeps restart orchestration with the component that owns the workload (Nanaki Controller or Dragonfly operator). The Dragonfly operator uses `OnDelete` and overwrites direct StatefulSet edits. |
| **D-24** | The config allow-list covers both engines. For Dragonfly an allowed key is a server flag rendered as `--key=value` in `spec.args`. | Dragonfly needs at least `cache_mode` exposed (without it the instance returns OOM errors instead of evicting). Unknown flags abort Dragonfly startup, so free-form flags are unsafe. |
| **D-25** | Browser auth uses the **backend-for-frontend pattern**: the Portal backend runs the OIDC code flow and issues an opaque, HttpOnly session cookie. The CLI uses the OAuth device flow and sends a bearer access token. | Tokens never reach browser JavaScript. One API accepts both credential types. |
| **D-26** | The Portal supports **multiple replicas**. Cross-replica coordination uses PostgreSQL only: `LISTEN/NOTIFY` for wake-ups, row claims with `FOR UPDATE SKIP LOCKED`, advisory locks for singleton jobs. | No additional infrastructure (no Redis, no message broker) for the Portal itself. |
| **D-27** | Secrets revealed through the Portal are **sealed end to end** from the Agent to the Portal replica that serves the HTTP request, using an ephemeral X25519 key per request. | The value transits PostgreSQL (operation result row) only as ciphertext and is never readable from the database. |
| **D-28** | The Controller is the only writer of Redis passwords; it also applies a rotated password live to the engine. The Agent never writes Secrets. | Single owner for secret material. Section 8.9. |
| **D-29** | Dragonfly version entries carry a licence note, and the Portal tracks aggregate Dragonfly vCPUs (shards x replicas) and **enforces** a limit of 100 by default: a change that would exceed it is rejected. | From Dragonfly v2.1 the licence allows free production use only up to 100 vCPUs in aggregate. The owner chose enforcement over a warning. Section 13.10. |
| **D-30** | Only one unmerged change request per instance at a time. A new change may be submitted once the previous one has merged, even if the cluster has not yet applied it. | Removes merge conflicts between Portal-generated changes (each change touches exactly one file), without letting a slow Argo CD sync block further changes. |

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

What is lost if the database is lost and no backup exists: audit history, operation history, metric samples, team memberships, catalog entries. Mitigation: CloudNativePG scheduled backups (§19.4), and the catalog (including team memberships) can be exported to and re-imported from a YAML file (§13.1, §13.11).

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
        │  nanaki-system namespace          redis and dragonfly namespaces      │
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
7. The Agent sees the new resource, reports it with its `nanaki.jkratz55.github.io/instance-id` and `nanaki.jkratz55.github.io/change-id` annotations (§11.3). The Portal marks the change request `applied` and the instance follows observed status to `ready`.

#### 3.4.2 Change spec (upgrade version, resize, replicas, config, snapshot schedule)

Same as provisioning from step 2, with `type = update`, modifying the existing file. For Redis the Controller's rollout manager performs the pod replacement (§8.7); for Dragonfly the operator does.

#### 3.4.3 Delete

Same path with `type = delete`; the commit removes the file. Argo CD prunes the resources. The `RedisInstance` finalizer removes PVCs and the Key Vault secret according to policy (§8.10). The Agent reports the resource gone; the Portal marks the instance `deleted`.

#### 3.4.4 Restart, flush, diagnostics, reveal, rotate

1. User triggers the action. `POST /api/v1/instances/{id}/operations` (§14.6).
2. Portal authorises, writes an `operations` row (`status = queued`), notifies replicas.
3. The replica holding the cluster's stream claims the row and sends a `Command` (§12.3).
4. The Agent executes (§11.8) and streams `CommandProgress` and a final `CommandResult`.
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
│   ├── clock/                      Clock interface with real and fake implementations
│   ├── foreignapi/                 Minimal typed mirrors of Dragonfly, Certificate, ServiceMonitor (§5.2)
│   ├── logging/                    zap logger construction, field helpers, context helpers, bridges (§4.2.7)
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
│   │   │   ├── bitbucketdc/        Bitbucket Data Center REST client + webhook decoding
│   │   │   └── localprovider/      Development-only Git provider (§19.6)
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
│   ├── vendor-chart/               Program that fetches and verifies the redis-ha chart (§8.3)
│   └── devsync/                    Development stand-in for Argo CD (§19.6)
│
├── build/                          Dockerfiles: portal, controller, agent (§19.1)
│
├── charts/
│   ├── nanaki-portal/              Helm chart: Portal Deployment, Services, routes, config (§19.2)
│   └── nanaki-cluster/             Helm chart: CRDs, Controller, Agent, RBAC, engine namespaces (§19.3)
│
├── deploy/
│   ├── argocd/                     Example Application, AppProject and health checks (§10.5, §17.6)
│   ├── postgres/                   Example CloudNativePG Cluster (§19.4)
│   └── dev/                        kind config, Keycloak realm export, dev stack scripts (§19.6)
│
├── docs/                           install.md, runbooks.md (§19.5)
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
4. Logging uses **zap** (`go.uber.org/zap`) and follows §4.2.7 without exception (D-31).
5. Secret values (passwords, tokens, private keys, revealed credentials) **MUST NOT** be logged, placed in error messages, or included in audit payloads. Types that hold secrets redact themselves in every formatting and encoding path (§4.2.7 rule 9).
6. Time is injected through the `clock.Clock` interface (`internal/clock`, with a real and a fake implementation) wherever logic depends on it, so tests do not sleep.

#### 4.2.6 Dependencies between layers (Portal)

Handlers (`httpapi`) call services (`instances`, `teams`, `catalog`, `operations`, `gitops`). Services call the database through sqlc-generated queries wrapped by small repository types defined in the service's own package. Services do not import `httpapi`. Cross-service calls go through narrow interfaces declared by the consumer.

#### 4.2.7 Logging with zap

All Go code in all four binaries produces structured logs through **zap** (`go.uber.org/zap`, D-31). There is exactly one logging API in Nanaki's own code: the typed `*zap.Logger`.

1. **One constructor.** `internal/logging.New(cfg logging.Config) (*zap.Logger, zap.AtomicLevel, error)` is the only place a logger is built. `Config` has `Level` (`debug`, `info`, `warn`, `error`), `Format` (`json`, `console`), `Component` (`portal`, `controller`, `agent`, `cli`) and `Version`. Each `main` calls it once, defers `logger.Sync()`, and passes the logger down. Every binary's `log: {level, format}` configuration (or `--log-level`, `--log-format` flags) maps onto this `Config`.
2. **Typed logger only.** Use `*zap.Logger` with typed fields (`zap.String`, `zap.Int`, `zap.Bool`, `zap.Duration`, `zap.Time`, `zap.Error`, ...). `*zap.SugaredLogger` and its `Infow`/`Infof` methods are **not** used: printf formatting and untyped key/value pairs defeat the point of structured logging. The message is a constant string; everything variable is a field.

   ```go
   // Right
   w.logger.Info("change request merged",
       logging.ChangeID(cr.ID), logging.InstanceID(cr.InstanceID), zap.Int64("pr_id", cr.PRID))

   // Wrong: data interpolated into the message, sugared API
   w.logger.Sugar().Infof("change request %s merged (PR %d)", cr.ID, cr.PRID)
   ```
3. **Injected, never global.** A logger is a constructor parameter of every long-lived type (`NewWorker(logger *zap.Logger, ...)`) and is kept in a field. `zap.L()`, `zap.S()` and `zap.ReplaceGlobals` are forbidden. Each type names its logger once, in its constructor: `logger.Named("gitops.worker")`. Names are lower-case, dot-separated, and mirror the package path below `internal/`.
4. **Scoped fields travel in the context.** Code that starts a unit of work (HTTP middleware, the gRPC stream handler, a reconcile, a job run, a command execution) builds a child with `logger.With(...)` and stores it with `logging.WithContext(ctx, child)`. Code further down retrieves it with `logging.FromContext(ctx, fallback)`, which returns the context's logger or, when there is none, the `fallback` the caller passes (its own field). There is no hidden default, so a log line is never silently dropped.
5. **Shared field names.** Keys are `snake_case` and are defined once, as constructor functions in `internal/logging/fields.go`: `logging.Component`, `RequestID`, `UserID`, `Cluster`, `InstanceID`, `Instance(namespace, name)`, `ChangeID`, `OperationID`, `SessionID`, `Engine`, `Pod`. Code uses these helpers rather than spelling the key, so one concept has one key in every binary (§18.1). Errors are always attached with `zap.Error(err)` (key `error`). Duration fields are named with a `_seconds` suffix.
6. **Levels.**

   | Level | Use for |
   |---|---|
   | `Debug` | High-volume detail: individual agent messages, per-pod samples, rendered values. Off in production by default. |
   | `Info` | State transitions and lifecycle events: a change request moved state, a rollout step started, a session connected. |
   | `Warn` | Something unexpected that the code recovered from or will retry: a transient Bitbucket error, a superseded session, a dropped metrics batch. |
   | `Error` | An operation failed and needs attention. Logged **once**, at the boundary where the error is handled, with `zap.Error`. |

   `logger.Fatal` and `logger.Panic` are allowed only in `main` during startup. `DPanic` is not used.
7. **Encoding.** Built from `zap.NewProductionConfig()` (format `json`, the default) or `zap.NewDevelopmentConfig()` (format `console`, for local work), with these adjustments in both cases:

   | Setting | Value | Why |
   |---|---|---|
   | Output | `stderr` | Container log collection |
   | `EncoderConfig.EncodeTime` | RFC 3339 UTC with milliseconds (`zapcore.TimeEncoderOfLayout`) | Readable and sortable; zap's production default is epoch seconds |
   | `EncoderConfig.EncodeDuration` | `zapcore.SecondsDurationEncoder` | Matches the `_seconds` key suffix |
   | `Sampling` | `nil` (disabled) | zap's production default samples repeated messages; state transitions must never be dropped |
   | `InitialFields` | `component`, `version` | Present on every line |
   | `Level` | A `zap.AtomicLevel` returned to the caller | Runtime level changes (rule 8) |

   The resulting JSON keys are `ts`, `level` (lower case), `logger`, `caller`, `msg`, the fields, and `stacktrace` (attached automatically at `error` and above).
8. **Runtime level.** `zap.AtomicLevel` is an `http.Handler`. Each long-running binary mounts it at `/loglevel` on its ops listener (Portal and Agent) or as an extra handler on the controller-runtime metrics server (Controller), so an operator can read the level with `GET` and raise it to `debug` temporarily with `PUT {"level":"debug"}` without a restart. These listeners are not exposed outside the cluster.
9. **Secrets never reach a logger.** `secret.Value` (§11.6) and every other secret-bearing type implement `fmt.Stringer`, `fmt.GoStringer`, `json.Marshaler` and `encoding.TextMarshaler`, each returning `[REDACTED]`. That covers `zap.Stringer`, `zap.Any` (which prefers `fmt.Stringer`) and `zap.Reflect` (which uses the JSON encoder), as well as `fmt` verbs. The only way to obtain the plaintext is the explicit `Reveal()` method, and its result is never passed to a logger, an error, or an audit entry.
10. **Third-party libraries write to the same core.** Several dependencies have their own logging interfaces. `internal/logging` provides the bridges, and each `main` installs the ones it needs. Nanaki's own code never calls `logr`, `log/slog`, `klog` or the standard `log` package directly.

    | Library | Its interface | Bridge (function in `internal/logging`) |
    |---|---|---|
    | controller-runtime, client-go | `logr.Logger`, `klog` | `logging.Logr(logger)` wraps `zapr.NewLogger`; `main` passes it to `ctrl.SetLogger` and `klog.SetLogger`. Used by the Controller and the Agent. |
    | Echo v5 | `*slog.Logger` (`e.Logger`) | `logging.Slog(logger)` returns `slog.New(zapslog.NewHandler(logger.Core()))` from `go.uber.org/zap/exp/zapslog`. **VERIFY** the `NewHandler` signature in the pinned `zap/exp` version; it changed between releases. |
    | grpc-go | `grpclog.LoggerV2` | `logging.InstallGRPC(logger)` calls `grpclog.SetLoggerV2(zapgrpc.NewLogger(logger.Named("grpc")))`. gRPC's own chatter is emitted at `warn` and above. |
    | Standard `log` (used internally by a few dependencies) | global | `zap.RedirectStdLog(logger)` in `main` |

    Reconcilers therefore hold a `*zap.Logger` field like every other type and derive a per-request child (`r.logger.With(logging.Instance(req.Namespace, req.Name))`); they do not use controller-runtime's `log.FromContext`.
11. **The CLI** writes command output to stdout through its own formatters, not through the logger. zap (console encoder, stderr) is used only for `--debug` diagnostics.
12. **Tests** use `zaptest.NewLogger(t)` when they only need a logger, and `zaptest/observer` when they assert on what was logged (redaction tests, "logged exactly once" tests). Tests never construct a production logger.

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

The logging rules of §4.2.7 are enforced by the same linter run:

| Linter | Rule |
|---|---|
| `depguard` | Outside `internal/logging`, importing `log`, `log/slog`, `k8s.io/klog/v2`, `github.com/go-logr/logr` or any other logging library (`logrus`, `zerolog`) is an error. |
| `forbidigo` | Forbidden everywhere: `zap.L`, `zap.S`, `zap.ReplaceGlobals`, and `.Sugar()` on a logger. Forbidden outside `cmd/` and `internal/cli`: `fmt.Print`, `fmt.Printf`, `fmt.Println`, and the `print`/`println` built-ins. Forbidden outside `cmd/`: `.Fatal(` and `.Panic(` on a `*zap.Logger`. |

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
| Rate limiting | `golang.org/x/time` | latest | Client-side limiter for Bitbucket calls. |
| Analysis | `golang.org/x/tools` | latest | `go/analysis` framework for `tools/filelint`. |
| Logging | `go.uber.org/zap` | v1.28.0 | The only logging API in Nanaki's Go code (§4.2.7). Includes `zapgrpc` and `zaptest`. |
| Logging | `go.uber.org/zap/exp` | v0.3.0 | `zapslog`: routes Echo's `*slog.Logger` into zap. |
| Logging | `github.com/go-logr/zapr` | v1.3.0 | Routes controller-runtime and client-go (`logr`, `klog`) into zap. |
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

**Foreign Kubernetes APIs.** Nanaki reads and writes three resource kinds it does not own: cert-manager `Certificate`, Dragonfly `Dragonfly`, and (optionally) Prometheus `ServiceMonitor`. It **MUST NOT** import those projects' Go modules. Instead `internal/foreignapi` declares minimal typed mirrors of exactly the fields Nanaki reads or writes, with JSON tags, plus converters to and from `unstructured.Unstructured`. Contract tests validate rendered objects against the upstream CRD schemas vendored under `test/fixtures/crds/` (§20.2). This keeps the dependency graph small and decouples Nanaki from operator release cadence.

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
4. `e.Logger` is a `*slog.Logger`. Nanaki logs with zap (§4.2.7), so set `e.Logger = logging.Slog(logger)`; framework messages then go to the same zap core. Request logs come from `middleware.RequestLoggerWithConfig`, whose mandatory `LogValuesFunc` writes one zap entry per request. `middleware.Logger` no longer exists.
5. Start with `echo.StartConfig{Address: ..., GracefulTimeout: ...}.Start(ctx, e)` where `ctx` comes from `signal.NotifyContext`. `e.Shutdown` and `e.Server` no longer exist.
6. SPA fallback: `middleware.StaticWithConfig(middleware.StaticConfig{Filesystem: webFS, HTML5: true})`.
7. Behind an ingress or gateway set `e.IPExtractor` explicitly; do not trust `X-Forwarded-For` by default.
8. JWT middleware is not in-tree. Nanaki does not use `echo-jwt`; bearer tokens are verified by a small middleware built on `go-oidc` (§13.3.2).
9. Server stubs are generated with oapi-codegen using `echo5-server: true` and `strict-server: true`.

### 5.5 Runtime platform assumptions

| Dependency | Assumed version | Used for |
|---|---|---|
| Kubernetes (target clusters, AKS) | ≥ 1.33 | Tested against 1.37 in envtest. |
| Argo CD | ≥ 3.1 (current 3.6.7) | Syncing the fleet repo. 3.1 made server-side diff stable, which §10.5 relies on. |
| cert-manager | ≥ 1.18 (current 1.22) | `cert-manager.io/v1` `Certificate`. |
| Dragonfly operator | ≥ 1.8.0 (current 1.9.0) | 1.8 added `persistentVolumeClaimRetentionPolicy` and `additionalVolumeMounts`; 1.7 removed `networkPolicyEnabled`. |
| Dragonfly server | 2.0.x or ≥ 2.1 | See D-29 for the licence difference. |
| Redis | 8.x (the catalog is seeded with 8.x only, §13.5) | Unmanaged instances on older versions are still observed and operated. Images must contain `sh`, `redis-cli`, `redis-check-rdb`, `getent`, `timeout`, `awk`, `sed` (the official Alpine images do). |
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
3. A managed instance's name **MUST** be unique within its cluster across **both** engines, regardless of namespace. It **MUST** also differ from the name of every unmanaged instance the Agent has reported in the target engine namespace.
4. Names are immutable.

Rule 2 exists because every instance derives several Kubernetes object names from its own name, and all instances of an engine share one namespace (D-07): without it, a Redis instance named `foo-haproxy` would collide with the HAProxy Service of an instance named `foo`. Rule 3 is cluster-wide, not per namespace, so that one name identifies one instance per environment: the CLI addresses instances as `<environment>/<name>`, and Key Vault secret names are derived from the instance name in a vault shared by the whole environment. The derived names are:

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

**Client endpoints** (shown in the Portal and CLI), where `ns` is the engine's namespace (`redis` or `dragonfly` by default):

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
| label `nanaki.jkratz55.github.io/instance` | primary resource, pods, all child objects | instance name | Portal renderer, Controller |
| label `nanaki.jkratz55.github.io/engine` | same | `redis` \| `dragonfly` | same |
| label `nanaki.jkratz55.github.io/team` | primary resource and pods | team slug | Portal renderer |
| label `nanaki.jkratz55.github.io/cost-center` | primary resource and pods | cost center code | Portal renderer |
| label `nanaki.jkratz55.github.io/environment` | primary resource | environment name | Portal renderer |
| annotation `nanaki.jkratz55.github.io/instance-id` | primary resource | Portal instance UUID | Portal renderer |
| annotation `nanaki.jkratz55.github.io/change-id` | primary resource | UUID of the change request that produced this revision | Portal renderer |
| annotation `nanaki.jkratz55.github.io/spec` | primary resource | Compact JSON InstanceSpec (§6.4) | Portal renderer |
| annotation `nanaki.jkratz55.github.io/requested-by` | primary resource | Email of the requester of the last change | Portal renderer |
| annotation `nanaki.jkratz55.github.io/restart-requested-at` | `RedisInstance` metadata | RFC 3339 timestamp | Agent (D-23) |
| annotation `nanaki.jkratz55.github.io/rotate-requested-at` | `InstanceCredential` metadata | RFC 3339 timestamp | Agent |
| annotation `nanaki.jkratz55.github.io/restarted-at` | pod templates | RFC 3339 timestamp | Controller (Redis), Agent via `spec.podMetadata.annotations` (Dragonfly) |
| annotation `nanaki.jkratz55.github.io/credentials-version` | Redis and HAProxy pod templates | integer | Controller |
| label `nanaki.jkratz55.github.io/component` | Redis instance pod templates | `redis` \| `proxy` | Controller |
| annotation `nanaki.jkratz55.github.io/tls-cert-hash` | HAProxy pod template | hex SHA-256 of `tls.crt` | Controller |

Team and cost-center labels are on pods so that cost-allocation tooling can attribute spend. Consequence: changing an instance's team or cost center changes the pod template and therefore **triggers a rolling restart**. The UI **MUST** warn about this.

Team slugs match `^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`. Cost center codes match `^[A-Za-z0-9]([A-Za-z0-9._-]{0,61}[A-Za-z0-9])?$`. Both are therefore valid label values.

### 6.4 InstanceSpec

The InstanceSpec is the Portal's canonical description of a managed instance (D-20). It is what the provisioning form produces, what `instances.desired_spec` stores, and what the `nanaki.jkratz55.github.io/spec` annotation carries. It is defined in `internal/instancespec/instance_spec.go`.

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
| V8 | Every `config` key is in the allow-list for the engine with status `active`, is not on the hard deny-list (§6.8), and its value satisfies the key's type and constraints. No value may contain a newline or carriage return, and no value may exceed 256 characters | `config_key_not_allowed`, `config_value_invalid` |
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

At most one change request in `pending`, `pr_open` or `awaiting_approval` may exist per instance (D-30), enforced by a partial unique index. Several may be `merged` at once; a `merged` change request becomes `applied` when the Agent reports its change ID or that of a later-merged change request of the same instance.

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
| `events` | Kubernetes events for the instance's workloads and pods, newest first, last 60 minutes, at most 200 | ✓ | ✓ |
| `logs` | Tail of one container's log. Params: `pod` (required), `container` (default: the engine container), `tailLines` (1 to 1000, default 200), `previous` (bool) | ✓ | ✓ |

An unsupported combination is rejected by the Portal with `422 diagnostic_not_supported` before any command is dispatched. The support matrix lives in one place, `internal/engine/capabilities.go`, and is exposed by the API (`GET /capabilities`, §14.2) so the UI can hide unsupported tabs.

### 6.12 Environment settings

Each environment row carries a `settings` JSON document. It is the cluster-specific input to manifest rendering and validation. Defined in `internal/instancespec/environment_settings.go`; defaults are applied by `EnvironmentSettings.WithDefaults()`.

```jsonc
{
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
    "namespace": "redis",                    // engine namespace (D-07); must exist in the cluster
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
    "namespace": "dragonfly",                // engine namespace (D-07); must exist in the cluster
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

Group `nanaki.jkratz55.github.io`, version `v1alpha1` (D-17). Types live in `api/v1alpha1`. CRDs are generated by controller-gen into `charts/nanaki-cluster/crds/`. Both kinds are namespaced and have a `status` subresource.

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

    // Phase is a one-word summary derived from Conditions (SPEC §8.13).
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

    // ObservedRestartRequest echoes the nanaki.jkratz55.github.io/restart-requested-at value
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
apiVersion: nanaki.jkratz55.github.io/v1alpha1
kind: RedisInstance
metadata:
  name: orders-cache
  namespace: redis
  labels:
    app.kubernetes.io/managed-by: nanaki
    nanaki.jkratz55.github.io/cost-center: CC-4411
    nanaki.jkratz55.github.io/engine: redis
    nanaki.jkratz55.github.io/environment: prod-eastus2
    nanaki.jkratz55.github.io/instance: orders-cache
    nanaki.jkratz55.github.io/team: payments
  annotations:
    nanaki.jkratz55.github.io/change-id: 0195f2c4-7a10-7c3e-9b1e-2f6d0c1a9e55
    nanaki.jkratz55.github.io/instance-id: 0195f2c4-79ff-7d21-8a44-51b7e0c3d210
    nanaki.jkratz55.github.io/requested-by: dev@example.com
    nanaki.jkratz55.github.io/spec: '{"specVersion":1,"engine":"redis","name":"orders-cache","environment":"prod-eastus2","team":"payments","costCenter":"CC-4411","version":"8.12.2","memoryMb":4096,"replicas":3,"tls":true,"config":{"maxmemory-policy":"allkeys-lru"},"redis":{"storageGb":8}}'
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

    // ObservedRotationRequest echoes the nanaki.jkratz55.github.io/rotate-requested-at value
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
| annotation `nanaki.jkratz55.github.io/password-version` | Same integer as `status.passwordVersion` |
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
| Cache scope | `watchNamespaces` from config. Empty means all namespaces. The Helm chart sets it to the two engine namespaces (`redis`, `dragonfly`) so that the Controller needs only namespaced RBAC there. It needs the Dragonfly namespace because it reconciles `InstanceCredential` resources for Dragonfly instances. |
| Reconcilers | `redisinstance.Reconciler` (max 4 concurrent), `credential.Reconciler` (max 2 concurrent) |
| Resync | Every object is re-reconciled at least every 10 minutes |

**Watches of `redisinstance.Reconciler`**

| Source | Trigger |
|---|---|
| `RedisInstance` (primary) | Generation change, or change of annotation `nanaki.jkratz55.github.io/restart-requested-at`, or deletion timestamp set |
| Owned `StatefulSet`, `Deployment`, `Service`, `ConfigMap`, `ServiceAccount`, `PodDisruptionBudget`, `NetworkPolicy`, `Secret`, `InstanceCredential` | Any change (drift correction and status) |
| `Pod` with labels `nanaki.jkratz55.github.io/engine=redis` and `nanaki.jkratz55.github.io/instance` | Mapped to the instance named by the label (rollout progress) |
| `Secret` with label `nanaki.jkratz55.github.io/instance` and name suffix `-tls` | Mapped to the instance (certificate renewal) |
| `Certificate` (unstructured) owned by a `RedisInstance` | Only registered if the cert-manager CRD is installed at startup |

**Watches of `credential.Reconciler`**: `InstanceCredential` (generation change or change of annotation `nanaki.jkratz55.github.io/rotate-requested-at`), owned `Secret`.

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

> **Risk note.** The chart had fourteen releases in the week before this spec was written, and 4.48.0 rewrote its failover, preStop, init and split-brain scripts. Nanaki limits its exposure by orchestrating rollouts itself (D-19) and by golden-file tests over the rendered output (§20.2). The owner confirmed 4.52.0 as the version to embed because it is what production runs or is moving to, so managed and existing instances behave alike. Upgrading the chart follows §8.16.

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
| 3 | Ensure finalizer `nanaki.jkratz55.github.io/redisinstance`. | |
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
| `labels` (pod labels) | `nanaki.jkratz55.github.io/instance`, `nanaki.jkratz55.github.io/engine=redis`, `nanaki.jkratz55.github.io/component=redis`, and `nanaki.jkratz55.github.io/team`, `nanaki.jkratz55.github.io/cost-center` copied from the instance's labels | |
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
| `redis.podAnnotations` | `nanaki.jkratz55.github.io/restarted-at` (from the instance annotation, when present), `nanaki.jkratz55.github.io/credentials-version` (`FinalizedCredVersion`) | Changing either creates a new StatefulSet revision. |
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
3. **Object labels.** Add `app.kubernetes.io/managed-by=nanaki`, `nanaki.jkratz55.github.io/instance`, `nanaki.jkratz55.github.io/engine=redis` to every object's `metadata.labels`. Do **not** copy `app.kubernetes.io/instance` or any `argocd.argoproj.io/*` key from the parent; with Argo CD label tracking that would make Argo CD claim the children.
4. **Owner reference.** Set the `RedisInstance` as controller owner (`blockOwnerDeletion: true`) on every object.
5. **HAProxy pod labels.** Add `nanaki.jkratz55.github.io/instance`, `nanaki.jkratz55.github.io/engine=redis`, `nanaki.jkratz55.github.io/component=proxy`, and the team and cost-center labels to the Deployment's pod template (the chart has no working values path for HAProxy pod labels).
6. **HAProxy pod annotations.** Add `nanaki.jkratz55.github.io/credentials-version = InstanceCredential.status.acceptedVersion` and, when TLS is on, `nanaki.jkratz55.github.io/tls-cert-hash` to the Deployment's pod template. A change to either rolls the HAProxy Deployment (§8.9, §8.10).
7. **TLS on the read-only frontend** (only when TLS is on). The chart adds `ssl crt <path>` to the master frontend's `bind` lines but not to the read-only frontend's. `PatchReadOnlyFrontendTLS` edits the `haproxy.cfg` key of ConfigMap `<name>-configmap`: it locates the frontend block that binds port 6380, and appends to each `bind` line in that block the exact `ssl crt ...` suffix found on the master frontend's `bind` lines. It returns an error if it patches zero lines or finds no suffix to copy. Because the ConfigMap content changes, the chart's `checksum/config` annotation must be recomputed: the step also sets pod-template annotation `nanaki.jkratz55.github.io/haproxy-config-hash` to the SHA-256 of the patched file. **VERIFY** the frontend block structure against the vendored chart; the golden-file test for a TLS instance is the guard.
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
| 2 | `len(Pods) != DesiredReplicas` (the StatefulSet is scaling, or a deleted pod has not been recreated yet) | `Wait{"waiting for pods"}`; becomes `Stall` once `Now - StepStartedAt > podReadyTimeout` |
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

- **Pods**: list pods with labels `nanaki.jkratz55.github.io/instance=<name>`, `nanaki.jkratz55.github.io/component=redis`. Ordinal from the pod name suffix.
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

Any change to the StatefulSet pod template: image (version upgrade), resources (resize), the chart's `checksum/init-config` annotation (any `redis.conf`, `sentinel.conf` or script change, including a `replicas` change), `nanaki.jkratz55.github.io/restarted-at` (restart operation), `nanaki.jkratz55.github.io/credentials-version` (rotation finalised), pod labels (team or cost-center change).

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
| 1 | Ensure finalizer `nanaki.jkratz55.github.io/instancecredential` when `spec.keyVault` is set with `deletionPolicy: Delete`. |
| 2 | If the Secret does not exist: generate a password, create the Secret (§7.2), set `passwordVersion = acceptedVersion = finalizedVersion = 1`, `SecretReady=True`. A new engine reads the password from the Secret at first start, so nothing needs applying. |
| 3 | If the Secret exists but lacks the `password` key or the owner reference (tampering or partial failure): repair it without changing an existing password. |
| 4 | Rotation, if requested (§8.9.2). |
| 5 | Key Vault sync (§8.9.4). |
| 6 | `Ready=True` when `SecretReady` and `acceptedVersion == passwordVersion` (and `KeyVaultSynced` when a vault is configured). |

#### 8.9.2 Rotation for Redis

A rotation is requested when annotation `nanaki.jkratz55.github.io/rotate-requested-at` differs from `status.observedRotationRequest`. A new request is ignored (with a warning event) while `status.rotation != nil`.

Redis supports several valid passwords for the `default` user at once, which allows a grace period in which both the old and the new password work.

| Phase | Actions | Result |
|---|---|---|
| **Generate** | Generate a new password. Update the Secret: `previous-password` ← old, `password` ← new. `passwordVersion++`. Record `observedRotationRequest`. | Pods that restart from now on start with the new password only. |
| **DualPassword** | On every Redis pod (connect with the previous password): `ACL SETUSER default ><new>` (adds a second password), then `CONFIG SET masterauth <new>`. On every Sentinel: `SENTINEL SET mymaster auth-pass <new>`. Set `acceptedVersion = passwordVersion`, `rotation = {phase: DualPassword, finalizeAfter: now + rotationGracePeriod}`, `lastRotatedAt`. | Both passwords are accepted. HAProxy is rolled immediately onto the new password (post-processing step 6 follows `acceptedVersion`), so a Redis pod that crashes and restarts during the grace period is still health-checked correctly. |
| **Finalizing** | When `now ≥ finalizeAfter`: set `finalizedVersion = passwordVersion`, `rotation = nil`. | The `RedisInstance` reconciler sees `finalizedVersion` change, stamps `nanaki.jkratz55.github.io/credentials-version` on the Redis pod template, and the rollout manager replaces every pod. Restarted pods accept only the new password, so the old one stops working as the rollout completes. |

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
    labels: {nanaki.jkratz55.github.io/instance: <name>, nanaki.jkratz55.github.io/engine: redis, app.kubernetes.io/managed-by: nanaki}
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

HAProxy needs certificate and key in one PEM file. Rather than depend on cert-manager's `additionalOutputFormats`, the reconciler derives a second Secret `<name>-proxy-tls` with one key `tls.pem` = `tls.crt` followed by `tls.key`, owned by the `RedisInstance`, and rewrites it whenever the source Secret changes. `nanaki.jkratz55.github.io/tls-cert-hash` (SHA-256 of `tls.crt`) is stamped on the HAProxy pod template, so a renewal rolls HAProxy and nothing else.

Toggling TLS on an existing instance changes only the HAProxy configuration and Deployment. Redis pods are not restarted.

### 8.11 Network policies (Redis)

Generated when `spec.networkPolicy.enabled`. Both have `policyTypes: [Ingress]`; egress is unrestricted.

**`<name>-redis`** selects pods `nanaki.jkratz55.github.io/instance=<name>, nanaki.jkratz55.github.io/component=redis`:

| From | Ports |
|---|---|
| Pods with `nanaki.jkratz55.github.io/instance=<name>` in the same namespace (peers and HAProxy) | 6379, 26379 |
| Namespaces in `adminNamespaces` plus the Controller's own namespace (selected by `kubernetes.io/metadata.name`) | 6379, 26379 |
| Namespaces in `monitoringNamespaces` | 9121 |

**`<name>-proxy`** selects pods `nanaki.jkratz55.github.io/instance=<name>, nanaki.jkratz55.github.io/component=proxy`:

| From | Ports |
|---|---|
| Any namespace (`namespaceSelector: {}`) | 6379, 6380 |
| Namespaces in `monitoringNamespaces` | 9101 |

This is what makes D-21 acceptable: application namespaces can reach only HAProxy, which speaks TLS when enabled; the plaintext Redis and Sentinel ports are reachable only from inside the instance and from Nanaki's own namespace.

### 8.12 Deletion

`RedisInstance` finalizer:

1. Delete the StatefulSet and Deployment (foreground) and wait until no pod with `nanaki.jkratz55.github.io/instance=<name>` remains.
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
| `nanaki.jkratz55.github.io` | `redisinstances`, `instancecredentials` | get, list, watch, update, patch |
| `nanaki.jkratz55.github.io` | `redisinstances/status`, `instancecredentials/status`, `*/finalizers` | get, update, patch |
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
| 1 | `InstanceCredential` (`nanaki.jkratz55.github.io/v1alpha1`) | always (D-22) | Generates `Secret/<name>-credentials` |
| 2 | `Certificate` (`cert-manager.io/v1`) | `tls` | Produces `Secret/<name>-tls` with `tls.crt`, `tls.key` |
| 3 | `NetworkPolicy` | environment `networkPolicy.enabled` | Protects the admin port (§9.4) |
| 4 | `Dragonfly` (`dragonflydb.io/v1alpha1`) | always | The primary resource; carries the §6.3 annotations |

The `Dragonfly` resource is the **primary resource**: it alone carries `nanaki.jkratz55.github.io/instance-id`, `nanaki.jkratz55.github.io/change-id`, `nanaki.jkratz55.github.io/spec` and `nanaki.jkratz55.github.io/requested-by`.

### 9.2 Field mapping

`manifest.RenderDragonfly(spec, env, version)` produces the bundle. All four documents get the standard labels of §6.3.

| `Dragonfly` field | Value |
|---|---|
| `metadata.name`, `.namespace` | `spec.name`, `env.dragonfly.namespace` (the Redis renderer uses `env.redis.namespace`) |
| `spec.image` | `version.image` from the catalog |
| `spec.replicas` | `spec.replicas` (total pods including the master) |
| `spec.resources.requests` = `.limits` | `cpu: "<shards>"`, `memory: "<memoryMb>Mi"` |
| `spec.args` | `--proactor_threads=<shards>`; then, when a snapshot volume exists, `--dbfilename=snapshot`; then one `--<key>=<value>` per `config` entry in ascending key order |
| `spec.podMetadata.labels` | `nanaki.jkratz55.github.io/instance`, `nanaki.jkratz55.github.io/engine=dragonfly`, `nanaki.jkratz55.github.io/team`, `nanaki.jkratz55.github.io/cost-center` |
| `spec.ownedObjectsMetadata.labels` | `nanaki.jkratz55.github.io/instance`, `nanaki.jkratz55.github.io/engine=dragonfly`, `app.kubernetes.io/managed-by=nanaki` |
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
apiVersion: nanaki.jkratz55.github.io/v1alpha1
kind: InstanceCredential
metadata:
  name: session-store
  namespace: dragonfly
  labels: {app.kubernetes.io/managed-by: nanaki, nanaki.jkratz55.github.io/engine: dragonfly, nanaki.jkratz55.github.io/instance: session-store}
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
  namespace: dragonfly
  labels: {app.kubernetes.io/managed-by: nanaki, nanaki.jkratz55.github.io/engine: dragonfly, nanaki.jkratz55.github.io/instance: session-store}
spec:
  secretName: session-store-tls
  commonName: session-store.dragonfly.svc
  dnsNames:
    - session-store
    - session-store.dragonfly
    - session-store.dragonfly.svc
    - session-store.dragonfly.svc.cluster.local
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
  namespace: dragonfly
  labels: {app.kubernetes.io/managed-by: nanaki, nanaki.jkratz55.github.io/engine: dragonfly, nanaki.jkratz55.github.io/instance: session-store}
spec:
  podSelector: {matchLabels: {nanaki.jkratz55.github.io/instance: session-store}}
  policyTypes: [Ingress]
  ingress:
    - ports: [{port: 6379, protocol: TCP}]
      from: [{namespaceSelector: {}}]
    - ports: [{port: 9999, protocol: TCP}]
      from:
        - podSelector: {matchLabels: {nanaki.jkratz55.github.io/instance: session-store}}
        - namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: dragonfly-operator-system}}
        - namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: nanaki-system}}
        - namespaceSelector: {matchLabels: {kubernetes.io/metadata.name: monitoring}}
---
apiVersion: dragonflydb.io/v1alpha1
kind: Dragonfly
metadata:
  name: session-store
  namespace: dragonfly
  labels:
    app.kubernetes.io/managed-by: nanaki
    nanaki.jkratz55.github.io/cost-center: CC-2207
    nanaki.jkratz55.github.io/engine: dragonfly
    nanaki.jkratz55.github.io/environment: prod-eastus2
    nanaki.jkratz55.github.io/instance: session-store
    nanaki.jkratz55.github.io/team: identity
  annotations:
    nanaki.jkratz55.github.io/change-id: 0195f2d0-11aa-7b02-a3c1-90f4e2ab77c1
    nanaki.jkratz55.github.io/instance-id: 0195f2d0-1190-7e55-b0d7-3c61d2f08a4e
    nanaki.jkratz55.github.io/requested-by: dev@example.com
    nanaki.jkratz55.github.io/spec: '{"specVersion":1,"engine":"dragonfly","name":"session-store","environment":"prod-eastus2","team":"identity","costCenter":"CC-2207","version":"2.2.1","memoryMb":8192,"replicas":2,"tls":true,"config":{"cache_mode":"true"},"dragonfly":{"shards":4,"snapshot":{"cron":"0 */6 * * *","storageGb":16}}}'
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
      nanaki.jkratz55.github.io/cost-center: CC-2207
      nanaki.jkratz55.github.io/engine: dragonfly
      nanaki.jkratz55.github.io/instance: session-store
      nanaki.jkratz55.github.io/team: identity
  ownedObjectsMetadata:
    labels:
      app.kubernetes.io/managed-by: nanaki
      nanaki.jkratz55.github.io/engine: dragonfly
      nanaki.jkratz55.github.io/instance: session-store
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
| Renewed certificates are not reloaded automatically. `CONFIG SET tls true` reloads them without a restart. | The Agent reloads TLS on managed instances after a certificate renewal (§11.9). **VERIFY** in e2e. |
| Unknown flags and unknown `DFLY_*` environment variables abort startup. | D-24: flags come only from the allow-list. |
| Tiering needs `io_uring` (Linux ≥ 5.19) and at least 256 MB of file space per thread. | Rule F6; environments opt in with `tieringEnabled`. |
| From v2.1 the licence permits free production use up to 100 vCPUs in aggregate. | D-29, §13.10. |

---

## 10. Fleet repository and Argo CD

### 10.1 Ownership boundary

Nanaki owns one directory tree inside the fleet repo, rooted at `gitops.basePath` (default `clusters`). The repo may contain anything else; Nanaki **MUST NOT** read or write outside `<basePath>/<cluster>/`.

```
<basePath>/
└── <cluster-name>/                 clusters.name, e.g. prod-eastus2
    ├── redis/                      everything destined for the Redis namespace
    │   ├── _nanaki.yaml            marker ConfigMap (see 10.4)
    │   └── <instance>.yaml         one RedisInstance
    └── dragonfly/                  everything destined for the Dragonfly namespace
        ├── _nanaki.yaml            marker ConfigMap (see 10.4)
        └── <instance>.yaml         the bundle of §9.1
```

One file per instance means every change request touches exactly one file, so two change requests for different instances can never conflict (D-30 covers the same instance).

### 10.2 Rendering

Package `internal/manifest`.

```go
// RenderMeta is the per-change metadata stamped into the primary resource.
type RenderMeta struct {
    InstanceID  string
    ChangeID    string
    RequestedBy string
}

// Render returns the exact bytes of the instance's file in the fleet repo.
// It is deterministic: equal inputs give byte-identical output.
func Render(spec instancespec.InstanceSpec, env instancespec.EnvironmentSettings,
    version catalog.Version, meta RenderMeta) ([]byte, error)

// Parse reads a file previously produced by Render (or edited by hand) and
// recovers the Nanaki metadata from its primary resource.
func Parse(data []byte) (Parsed, error)

type Parsed struct {
    Engine     instancespec.Engine
    Name       string
    Namespace  string
    InstanceID string
    ChangeID   string
    Spec       *instancespec.InstanceSpec // nil if the annotation is missing or invalid
    SpecError  error                      // why Spec is nil
    Labels     map[string]string          // nanaki.jkratz55.github.io/* labels of the primary resource
}
```

Determinism rules:

1. First line is the comment `# Managed by Nanaki. Changes made by hand will be overwritten by the next Portal change.`
2. Each document is marshalled with `sigs.k8s.io/yaml` from typed structs (which emits map keys in sorted order). Documents are joined with `---\n`. The file ends with a single newline. Line endings are LF.
3. `nanaki.jkratz55.github.io/spec` is the compact `encoding/json` serialisation of the InstanceSpec (struct field order of §6.4, sorted map keys, no HTML escaping).
4. Lists whose order is not semantically meaningful are sorted (Dragonfly config args by key, DNS names in the order given in §8.10 and §9.2).
5. No timestamps, no random values.

**Out-of-band edit detection.** `manifest.IsCanonical(data, spec, env, version, meta)` re-renders and compares bytes. The indexer (§13.6.7) uses it to set `instances.manifest_drift`. Because environment settings and catalog entries can change after a file was written, the indexer first tries the stored render inputs snapshot (`instances.render_inputs`, the settings and catalog entry used at the last Portal render); a file is "drifted" only if it differs from that render.

Golden files under `test/fixtures/manifests/` cover: minimal Redis, Redis with TLS + Key Vault + config, minimal Dragonfly, Dragonfly with snapshot + tiering + TLS + config. Tests also validate every golden file against the CRD schemas in `test/fixtures/crds/`.

### 10.3 Commits, branches and pull requests

| Item | Format |
|---|---|
| Branch | `nanaki/<change-id>` |
| Commits per branch | Exactly one |
| Commit author and committer | `gitops.author.name` / `gitops.author.email` from Portal config. Must be the name and e-mail of the Bitbucket service user (Bitbucket requires a valid user e-mail to merge). |
| Commit subject | `nanaki: <create\|update\|delete> <engine> <name> in <environment>` |
| Commit trailers | `Change-Id: <uuid>`, `Instance-Id: <uuid>`, `Requested-By: <email>` |
| PR title | Same as the commit subject |
| PR description | Markdown: a link to the change request in the Portal, the requester, and a table of changed InstanceSpec fields (`field`, `from`, `to`). For create: the full spec as a table. For delete: a warning that data will be destroyed. |
| PR target | `gitops.branch` (default: the repository's default branch) |
| PR reviewers | `gitops.defaultReviewers` (list of Bitbucket user slugs), only for `approval` environments |

The requester is recorded in a trailer rather than as the Git author, because Bitbucket may reject or mis-attribute commits by unknown authors and the service user must be the committer for the merge to work.

### 10.4 Marker file

Argo CD refuses to sync an application to zero resources unless `allowEmpty` is set, which is unsafe. So that deleting the last instance still prunes it, each engine directory contains `_nanaki.yaml`, a ConfigMap in that engine's namespace:

```yaml
apiVersion: v1
kind: ConfigMap
metadata:
  name: nanaki-fleet-marker
  namespace: <engine namespace>
  labels: {app.kubernetes.io/managed-by: nanaki}
data:
  cluster: <cluster-name>
  engine: <redis|dragonfly>
```

The GitOps worker adds this file in the same commit as the first instance in that directory if it is missing, and never removes it. Having one marker per engine directory also lets operators choose one Argo CD Application per engine instead of one per cluster.

### 10.5 Argo CD configuration (documentation deliverable)

`deploy/argocd/` contains ready-to-adapt examples. They are documentation, not something Nanaki applies.

**Application** (one per cluster):

```yaml
apiVersion: argoproj.io/v1alpha1
kind: Application
metadata:
  name: nanaki-prod-eastus2
  namespace: argocd
spec:
  project: platform
  source:
    repoURL: https://bitbucket.example.com/scm/ops/fleet.git
    targetRevision: main
    path: clusters/prod-eastus2
    directory: {recurse: true}
  destination:
    name: prod-eastus2
    namespace: redis        # default only: every manifest names its own namespace (redis or dragonfly)
  syncPolicy:
    automated: {prune: true, selfHeal: true}
    syncOptions:
      - ServerSideApply=true
      - PruneLast=true
      - RespectIgnoreDifferences=true
      - SkipDryRunOnMissingResource=true
      - FailOnSharedResource=true
    retry: {limit: 5, backoff: {duration: 5s, factor: 2, maxDuration: 3m}}
  ignoreDifferences:
    - group: nanaki.jkratz55.github.io
      kind: RedisInstance
      jqPathExpressions: ['.metadata.annotations["nanaki.jkratz55.github.io/restart-requested-at"]']
    - group: nanaki.jkratz55.github.io
      kind: InstanceCredential
      jqPathExpressions: ['.metadata.annotations["nanaki.jkratz55.github.io/rotate-requested-at"]']
    - group: dragonflydb.io
      kind: Dragonfly
      jqPathExpressions:
        - '.spec.podMetadata.annotations["nanaki.jkratz55.github.io/restarted-at"]'
        - '.metadata.annotations["nanaki.jkratz55.github.io/tls-reloaded-hash"]'
```

Requirements and reasons:

| Setting | Why |
|---|---|
| `prune: true` | Deleting an instance is done by removing its file. Without pruning, deletes never happen. |
| `ServerSideApply=true` | Argo CD then owns only the fields present in Git. Fields set by the Agent under its own field manager (D-23 annotations) are not reverted. |
| `ignoreDifferences` + `RespectIgnoreDifferences=true` | Belt and braces for the same fields, in case an Argo CD instance is configured with client-side apply. |
| **Never** `Replace=true` | It would overwrite the Agent's annotations and trigger a second rollout. |
| Annotation-based resource tracking (Argo CD default) | With label tracking, do not let children inherit `app.kubernetes.io/instance`. Nanaki's Controller never copies it (§8.6 step 3). |

**Health checks** for `argocd-cm` (keys `resource.customizations.health.nanaki.jkratz55.github.io_RedisInstance`, `...nanaki.jkratz55.github.io_InstanceCredential`, `...dragonflydb.io_Dragonfly`). For the two Nanaki kinds: `Progressing` while `status.observedGeneration != metadata.generation` or `Ready` is absent; `Healthy` when the `Ready` condition is `True`; `Degraded` when `status.phase == "Failed"` or `Ready` is `False` with `phase` in `Degraded`, `Failed`; otherwise `Progressing`. For `Dragonfly`: `Healthy` when `status.phase` is `Ready` or `ready`; `Degraded` when `NotReady`; otherwise `Progressing`. The Lua sources are provided in `deploy/argocd/health/` with a test harness note.

**Sync latency.** Argo CD polls Git every two to three minutes by default. To make Portal changes apply within seconds, configure a Bitbucket webhook for `repo:refs_changed` to Argo CD's `/api/webhook` endpoint with `webhook.bitbucketserver.secret` set. The Portal does not trigger Argo CD itself.

### 10.6 Hand edits to the fleet repo

Git is the source of truth, so humans can edit Nanaki's files. The Portal handles each case deterministically (implemented by the indexer, §13.6.7):

| What changed in Git outside the Portal | Portal behaviour |
|---|---|
| Fields of the manifest, without updating `nanaki.jkratz55.github.io/spec` | `manifest_drift = true`. UI shows "Edited outside Nanaki". The next Portal update must pass `overwriteManualEdits: true` (the UI asks for confirmation), otherwise `409 manifest_drift`. |
| `nanaki.jkratz55.github.io/spec` and the manifest consistently | Treated as a normal change: `desired_spec` is updated from Git. A synthetic change request (`source = git`, status `merged`) records it in history. |
| File deleted | Synthetic delete change request (`source = git`, `merged`). The instance becomes `deleting`, then `deleted` when the Agent confirms. |
| New file with a valid `nanaki.jkratz55.github.io/spec` and an unknown `instance-id` | A managed instance row is created (this is also the database rebuild path, §13.11). If the team or cost center label does not resolve, the row is created with a null team and an indexer warning; an admin assigns it. |
| File that does not parse, or lacks a primary resource | Indexer warning recorded and shown on the admin "Fleet repo" page. No instance is changed. |

---

## 11. Agent

One Agent runs in each target cluster. It is the Portal's eyes and hands there. It opens a single outbound gRPC stream (§12), reports every instance it can see, samples metrics, and executes operations.

### 11.1 Process model

| Aspect | Specification |
|---|---|
| Deployment | 1 replica, `strategy: Recreate`, namespace `nanaki-system` |
| Leader election | None. The Portal accepts the newest session per cluster and closes the older one (§13.7.2). |
| Kubernetes access | Shared informers via `sigs.k8s.io/controller-runtime/pkg/cache` (no reconcilers) and a typed/dynamic client |
| Stateless | No disk state. Everything is rebuilt from the API server on start. |
| Ports | `:8080` Prometheus metrics, `:8081` `/healthz`, `/readyz` and `/loglevel` (§4.2.7 rule 8). No inbound application ports. |

Configuration file (`--config`), defaults shown:

```yaml
clusterName: ""                       # required; must equal clusters.name in the Portal
portal:
  address: ""                         # required; host:port of the agent hub
  tokenFile: /var/run/secrets/nanaki/agent-token
  tls:
    enabled: true
    caFile: ""                        # empty = system roots
    serverName: ""                    # empty = derived from address
watchNamespaces: []                   # empty = all namespaces
clusterDomain: cluster.local
discovery:
  dragonfly: true
  redisHA:
    enabled: true
    appLabelValues: [redis-ha]        # values of the chart's "app" label to recognise
sampler:
  concurrency: 8
  podTimeout: 3s
commands:
  concurrency: 4
  resultCacheSize: 1000
log: {level: info, format: json}
```

Intervals (heartbeat, metric sampling) are not local configuration; the Portal sends them in `Welcome` so they can be tuned centrally.

`/readyz` is true once informers have synced. It does not depend on the Portal connection, so a Portal outage does not restart Agents.

### 11.2 Stream lifecycle

Package `internal/agent/stream`, type `Session`.

1. **Dial** with TLS, per-RPC bearer token read from `tokenFile` on every (re)connect, and keepalive `ClientParameters{Time: 30s, Timeout: 10s, PermitWithoutStream: true}`.
2. Send `Hello`. Wait up to 10 seconds for `Welcome`; on `Goodbye` or timeout, close and retry.
3. Send a full snapshot: `SnapshotBegin`, one `InstanceUpdate` per instance, `SnapshotEnd`.
4. Enter the steady state: send deltas, metric batches, heartbeats and command traffic; receive commands.
5. On any stream error: close, wait, reconnect from step 1. Backoff starts at 1 second, doubles to a maximum of 60 seconds, with ±20 % jitter, and resets after the stream has been healthy for 60 seconds.

**Outbox.** A single goroutine owns `stream.Send`. Everything else enqueues into the outbox, which has three lanes drained in priority order:

| Lane | Content | Bound and overflow policy |
|---|---|---|
| Control | `CommandAck`, `CommandProgress`, `CommandResult`, `Heartbeat` | FIFO, 1024 entries; when full, the producer blocks (back-pressure on command execution) |
| State | `InstanceUpdate`, `InstanceRemoved` | Coalescing map keyed by instance: only the latest pending message per instance is kept. Cannot overflow. |
| Metrics | `MetricsBatch` | Ring buffer of 64 batches; when full the **oldest** batch is dropped and `nanaki_agent_metrics_dropped_total` is incremented |

**Heartbeat.** The Agent sends `Heartbeat` every `Welcome.heartbeat_interval` (default 15 s). The Portal answers each with `HeartbeatAck`. If the Agent receives nothing for three intervals it closes the stream and reconnects. HTTP/2 keepalive pings are hop-by-hop and do not reset a proxy's idle-stream timer; the application heartbeat does.

**Resync.** On `ResyncRequest` the Agent sends a fresh full snapshot on the existing stream.

### 11.3 Inventory

Package `internal/agent/inventory`, type `Inventory`. It maintains informers, turns Kubernetes objects into `agentpb.Instance` messages, and emits a message to the State lane whenever the built message differs from the last one sent for that key.

**Informers** (each only if the resource exists in the cluster; presence is checked at startup and every 5 minutes, and the Agent exits cleanly to be restarted when the set of available CRDs changes):

| Resource | Selector |
|---|---|
| `nanaki.jkratz55.github.io/v1alpha1` `RedisInstance`, `InstanceCredential` | all |
| `dragonflydb.io/v1alpha1` `Dragonfly` (unstructured, via `internal/foreignapi`) | all |
| `apps/v1` `StatefulSet`, `Deployment` | all in watched namespaces; filtered in code |
| `v1` `Pod` | three label-selected informers: `nanaki.jkratz55.github.io/instance` exists; `app in (<appLabelValues>)`; `app.kubernetes.io/name=dragonfly` |
| `v1` `Service`, `PersistentVolumeClaim` | all in watched namespaces; filtered in code |

Secrets are **not** cached. They are read on demand by the access resolver (§11.6), so secret values are held in memory only for the duration of a command or sample.

**Change detection.** Rebuilds are triggered by informer events for any object belonging to the instance and by the sampler when a pod's role changes. Rebuilds are debounced per instance by 1 second. The built message is compared (deterministic protobuf marshal, with `observed_at` zeroed) against the last sent; identical messages are not resent.

### 11.4 Discovery rules

| `ResourceKind` | A Kubernetes object is an instance when | Instance name |
|---|---|---|
| `REDIS_INSTANCE` | It is a `RedisInstance` | `metadata.name` |
| `DRAGONFLY` | It is a `Dragonfly` resource (`discovery.dragonfly` true) | `metadata.name` |
| `REDIS_HA_RELEASE` | It is a `StatefulSet` whose pod template has label `app` in `appLabelValues` and a `release` label, **and** it has no owner reference of kind `RedisInstance` (`discovery.redisHA.enabled` true) | StatefulSet name with a trailing `-server` removed |

An instance is identified on the wire by `(kind, namespace, name)` plus the Kubernetes `uid` of its primary object.

Whether an instance is **managed** is decided by the Portal, not the Agent: an instance is managed when its `nanaki.jkratz55.github.io/instance-id` annotation matches an `instances` row that is present in the fleet repo (§13.7.4). The Agent reports `nanaki.jkratz55.github.io/*` labels and annotations for every instance and nothing else from metadata.

### 11.5 Building the `Instance` message

One builder per kind, each in its own file (`redis_instance_builder.go`, `dragonfly_builder.go`, `redis_ha_release_builder.go`), each a pure function from a set of Kubernetes objects plus the latest role observations to an `agentpb.Instance`. Field definitions are in §12.3.

#### 11.5.1 `REDIS_INSTANCE`

| Field | Source |
|---|---|
| `phase` | `status.phase`, mapped one to one |
| `message` | Message of the `Ready` condition |
| `conditions` | Copied |
| `generation`, `observed_generation` | `metadata.generation`, `status.observedGeneration` |
| `version`, `image` | `spec.version`, `spec.image` |
| `desired_replicas`, `ready_replicas` | `spec.replicas`, `status.readyReplicas` |
| `memory_bytes`, `cpu_millis` | `spec.resources.limits.memory`, `spec.resources.requests.cpu` |
| `storage_bytes` | `spec.persistence.size` |
| `pods` | Pods labelled `nanaki.jkratz55.github.io/instance=<name>`; `component` from `nanaki.jkratz55.github.io/component` |
| `endpoints` | `status.endpoints`; `ca_pem` from `Secret/<name>-tls` key `ca.crt` when TLS is on and the key exists |
| `credentials` | From the child `InstanceCredential` status (§12.3) |
| `rollout` | `status.rollout` |

#### 11.5.2 `DRAGONFLY`

The operator's status is only a phase string, so health is derived. First match wins:

| # | Condition | `phase` |
|---|---|---|
| 1 | `deletionTimestamp` set | `TERMINATING` |
| 2 | No StatefulSet named like the resource | `PENDING` |
| 3 | Every pod has a container waiting with reason `CrashLoopBackOff` or `ImagePullBackOff` | `FAILED` |
| 4 | Any pod's `controller-revision-hash` differs from the StatefulSet's `status.updateRevision`, or `status.phase == "RollingUpdate"` | `UPDATING` |
| 5 | No pod has ever been Ready (ready count 0 and no pod carries a `role` label) | `PROVISIONING` |
| 6 | Ready pods `== spec.replicas`, exactly one pod has `role=master`, and `status.phase` is `Ready` or `ready` | `READY` |
| 7 | Otherwise | `DEGRADED`, with a message such as `2/3 pods ready` or `no master elected` |

| Field | Source |
|---|---|
| `generation` | `metadata.generation`. `observed_generation` is left 0 (the operator does not report one). |
| `version` | Image tag with a leading `v` removed; `image` is `spec.image` |
| `desired_replicas`, `ready_replicas` | `spec.replicas`, count of Ready pods |
| `memory_bytes`, `cpu_millis` | `spec.resources.limits` |
| `shards` | Value of `--proactor_threads=` in `spec.args`; else CPU limit rounded up |
| `pods` | Pods labelled `app=<name>, app.kubernetes.io/name=dragonfly`; `role` from the pod's `role` label |
| `endpoints` | Host `<serviceName>.<ns>.svc.<clusterDomain>` (service name from `spec.serviceSpec.name`, default the resource name), port 6379, `tls = spec.tlsSecretRef != nil` |
| `snapshot_cron`, `tiering` | `spec.snapshot.cron`, `spec.tiering != nil` |
| `credentials` | `secret_name` and key from `spec.authentication.passwordFromSecret`; versions from an `InstanceCredential` with the same name if one exists |

#### 11.5.3 `REDIS_HA_RELEASE`

| # | Condition | `phase` |
|---|---|---|
| 1 | StatefulSet `deletionTimestamp` set | `TERMINATING` |
| 2 | `status.updateRevision != status.currentRevision` or `status.observedGeneration != metadata.generation` | `UPDATING` |
| 3 | `readyReplicas == spec.replicas` and the sampler knows a master | `READY` |
| 4 | `readyReplicas == 0` and the StatefulSet is younger than 10 minutes | `PROVISIONING` |
| 5 | Otherwise | `DEGRADED` |

| Field | Source |
|---|---|
| `version`, `image` | Tag and reference of the container named `redis` |
| `memory_bytes`, `cpu_millis` | That container's limits and requests |
| `pods` | StatefulSet pods (`component = ENGINE`), plus pods of `Deployment/<name>-haproxy` if it exists (`component = PROXY`) |
| `endpoints` | If `Service/<name>-haproxy` exists: its DNS name with the ports named `tcp-haproxy` and `tcp-haproxyreadonly`. Always: `sentinel_host = <name>.<ns>.svc.<clusterDomain>`, `sentinel_port = 26379`, `sentinel_master_group` |
| `credentials.secret_name`, `.secret_key` | From the `redis` container's `AUTH` environment variable `valueFrom.secretKeyRef`. Absent means no auth. **VERIFY** the variable name against the chart. |

### 11.6 Access resolver

Package `internal/agent/access`, type `Resolver`. It answers one question for the sampler and every command: how do I connect to this instance's pods right now?

```go
type Access struct {
    Kind            agentpb.ResourceKind
    Pods            []PodTarget        // engine pods with an IP
    Port            int                // 6379 for Redis, 9999 (admin) for Dragonfly
    Password        secret.Value       // empty for Dragonfly admin port
    PreviousPassword secret.Value      // tried second; set during a rotation
    SentinelPort    int                // 26379 for Redis, 0 for Dragonfly
    MasterGroup     string             // Sentinel master group name
}

type PodTarget struct {
    Name    string
    IP      string
    Ordinal int
    Role    agentpb.Role // last observed
}
```

| Kind | Port | Auth | Master discovery |
|---|---|---|---|
| `REDIS_INSTANCE` | pod IP : 6379, plaintext | `Secret/<name>-credentials` keys `password`, `previous-password` | Sentinel majority (same procedure as §8.7.3) |
| `REDIS_HA_RELEASE` | pod IP : 6379, plaintext | Secret discovered per §11.5.3 | Sentinel majority; master group parsed from `sentinel monitor <group>` in `ConfigMap/<name>-configmap`, default `mymaster` |
| `DRAGONFLY` | pod IP : 9999, plaintext | none | Pod label `role=master` |

`secret.Value` (in `internal/engine/redisconn`) wraps a string, redacts itself as `[REDACTED]` in every formatting and encoding path (§4.2.7 rule 9), and exposes the value only through `Reveal()`.

Connections are opened per use and closed afterwards. No pooling: the Dragonfly operator kills client connections on master changes, and operation volume is low.

**Limitation (v1):** an unmanaged redis-ha release that serves Redis only over TLS (`redis.port: 0`) cannot be sampled or operated. Its status is still reported from Kubernetes objects, and operations fail with `ENGINE_UNREACHABLE`.

### 11.7 Sampler

Package `internal/agent/sampler`, type `Sampler`. Every `Welcome.metrics_interval` (default 30 s) it samples every instance, bounded by `sampler.concurrency` workers.

Per instance:

1. Resolve access. For each engine pod run `INFO` with a `podTimeout` deadline (Redis: default sections; Dragonfly: `INFO ALL`).
2. Parse into `redisconn.Info` (a map of section to key/value, plus typed accessors). The parser is tolerant: unknown keys are kept, missing keys read as zero. Fixture files of real `INFO` output for Redis 7.2, Redis 8.12 and Dragonfly 2.2 live in `test/fixtures/info/`.
3. Update each pod's observed role (`role:master|slave`). If any role changed, trigger an inventory rebuild for the instance.
4. Aggregate into one `MetricSample` (§12.3) using the table below, computing rates from the previous sample's counters.
5. Append to the current `MetricsBatch`; flush when it holds 200 samples or the sampling round ends.

| Metric | Aggregation |
|---|---|
| `used_memory_bytes`, `rss_bytes`, `max_memory_bytes`, `keys`, `mem_fragmentation_ratio` | From the master (`keys` = sum of `keys=` over all `dbN` lines) |
| `connected_clients`, `blocked_clients` | Sum over pods |
| `ops_per_sec` | Sum of `instantaneous_ops_per_sec` over pods |
| `hit_rate` | `Δhits / (Δhits + Δmisses)` summed over pods; `-1` when the denominator is 0 |
| `evicted_keys_per_sec`, `expired_keys_per_sec`, `rejected_connections_per_sec` | Counter delta on the master divided by elapsed seconds |
| `net_input_bytes_per_sec`, `net_output_bytes_per_sec` | Counter delta of `total_net_input_bytes` / `total_net_output_bytes`, summed over pods |
| `cpu_cores_used` | Delta of `used_cpu_sys + used_cpu_user`, summed over pods, divided by elapsed seconds |
| `connected_replicas` | Master's `connected_slaves` |
| `max_replication_lag_bytes` | Max over replicas of `master_repl_offset − offset` from the master's `slaveN:` lines; `-1` if unknown |
| `reachable` | True if the master answered |

A counter that goes backwards (pod restart) yields a rate of 0 for that interval, not a negative number. The first sample after start has all rates 0.

### 11.8 Command executors

Package `internal/agent/commands`. `Dispatcher` receives `Command` messages, sends `CommandAck`, runs the matching executor on a worker pool (`commands.concurrency`), and sends `CommandResult`. One executor per file.

Cross-cutting rules:

- **Deadline.** The executor's context expires at `Command.deadline`. Expiry yields `TIMED_OUT`.
- **Idempotency.** The Dispatcher keeps an LRU (`resultCacheSize`) of finished command IDs with their results. A redelivered command ID returns the cached result without re-executing. A command ID that is currently running is acknowledged again and otherwise ignored.
- **Mutual exclusion.** At most one mutating command (`restart`, `flush`, `rotate_credentials`) runs per instance. A second one is rejected with `REJECTED / BUSY`. Diagnostics and reveal are not serialised.
- **Not found.** If the target does not exist (by kind, namespace, name **and** uid): `REJECTED / NOT_FOUND`.
- **Results** are JSON objects carried as `google.protobuf.Struct`. Shapes are specified per command below and mirrored as TypeScript types generated from the OpenAPI document (§14.6).

#### 11.8.1 `restart`

| Kind | Action | Complete when |
|---|---|---|
| `REDIS_INSTANCE` | Merge-patch `metadata.annotations["nanaki.jkratz55.github.io/restart-requested-at"] = <now RFC 3339>` on the `RedisInstance` | `status.observedRestartRequest` equals the value written |
| `DRAGONFLY` | Merge-patch `spec.podMetadata.annotations["nanaki.jkratz55.github.io/restarted-at"] = <now>` on the `Dragonfly` resource, field manager `nanaki-agent` | Every pod carries the annotation value, is Ready, and the resource's `status.phase` is `Ready` |
| `REDIS_HA_RELEASE` | If `updateStrategy.type` is `OnDelete`: fail with `UNSUPPORTED`. Otherwise merge-patch `spec.template.metadata.annotations["kubectl.kubernetes.io/restartedAt"] = <now>` on the StatefulSet (the same key `kubectl rollout restart` and Argo CD's restart action use) | `updatedReplicas == readyReplicas == spec.replicas` and `currentRevision == updateRevision` |

While waiting, the executor sends `CommandProgress` whenever the count of updated pods changes (`"2/3 pods restarted"`), and for `REDIS_INSTANCE` whenever `status.rollout.step` changes. Result: `{"podsRestarted": 3, "durationSeconds": 142}`.

#### 11.8.2 `flush`

1. Resolve the master. No master: `FAILED / NO_MASTER`.
2. Read `DBSIZE` (for the selected database, or summed over `INFO keyspace` for all).
3. Redis: `FLUSHALL ASYNC`, or `SELECT <db>` then `FLUSHDB ASYNC`. Dragonfly: `FLUSHALL`, or `SELECT <db>` then `FLUSHDB` (Dragonfly's flush is always non-blocking and does not accept `ASYNC`).
4. An `unknown command` reply (the instance has flush commands disabled, which is the redis-ha chart default for unmanaged releases): `FAILED / COMMAND_DISABLED`.

Result: `{"masterPod": "...", "db": null | n, "keysBefore": 123456}`.

#### 11.8.3 `diagnostic`

Each kind returns `{"kind": "<kind>", "collectedAt": "...", "pod": "<target pod or null>", "data": <kind-specific>}`. Unless stated, the command runs on the master; the optional `pod` parameter selects another engine pod.

| Kind | `data` shape |
|---|---|
| `info` | `{"sections": {"<section>": {"<key>": "<value>"}}, "raw": "<text>"}` |
| `slowlog` | `{"length": n, "entries": [{"id", "timestamp", "durationMicros", "command": ["..."], "clientAddr", "clientName"}]}`. Command arguments longer than 128 bytes are truncated with a marker. |
| `latency` | `{"latest": [{"event", "timestamp", "latestMs", "maxMs"}], "doctor": "<text>", "history": [{"timestamp", "ms"}] \| null}` |
| `memory_stats` | `{"stats": {"<key>": <number or nested object>}}` (flat for Dragonfly) |
| `memory_doctor` | `{"report": "<text>"}` |
| `client_list` | `{"clients": [{"id", "addr", "name", "ageSeconds", "idleSeconds", "db", "cmd", "flags", ...}], "total": n}`. Parsed tolerantly as `key=value` pairs; at most 1000 entries returned, sorted by idle time ascending. |
| `config` | `{"config": {"<key>": "<value>"}}` with keys matching `requirepass`, `masterauth`, `masteruser`, `*pass*`, `*secret*`, `*key-file-pass*` removed |
| `sentinel` | `{"master": {...}, "replicas": [{...}], "sentinels": [{...}], "quorumOk": bool}`. Runs against the Sentinel of the first reachable pod. |
| `ping` | `{"pods": [{"pod", "role", "reachable", "latencyMicros"}]}` |
| `events` | `{"events": [{"type", "reason", "message", "object", "count", "firstSeen", "lastSeen"}]}` from the Kubernetes API |
| `logs` | `{"pod", "container", "lines": ["..."], "truncated": bool}` from the Kubernetes API. Total size capped at 256 KiB. |

A reply of `unknown command` or an `ERR` for an unsupported subcommand maps to `FAILED / UNSUPPORTED` (defence in depth; the Portal already filters by §6.11).

#### 11.8.4 `reveal_credentials`

1. Read the credential Secret named in the instance's `credentials` (§11.5). None: `FAILED / NO_CREDENTIALS`.
2. Build the plaintext JSON `{"username": "default", "password": "<value>", "passwordVersion": n}`.
3. Seal it with `box.SealAnonymous` (`golang.org/x/crypto/nacl/box`) to `Command.reveal.recipient_public_key` (32 bytes, X25519).
4. Return the ciphertext in `CommandResult.sealed`. `result` contains only `{"passwordVersion": n}`.

The Agent never logs the plaintext and zeroes the buffer after sealing.

#### 11.8.5 `rotate_credentials`

Managed instances only (an `InstanceCredential` named like the instance must exist; otherwise `REJECTED / UNSUPPORTED`).

1. Record `status.passwordVersion` as `before`.
2. Merge-patch `metadata.annotations["nanaki.jkratz55.github.io/rotate-requested-at"] = <now>`.
3. Wait until `status.acceptedVersion > before`, and, if `spec.keyVault` is set, until `KeyVaultSynced=True` for that version. Progress messages relay `status.rotation.phase`.

Result: `{"passwordVersion": n, "finalizeAfter": "<RFC 3339 or null>", "keyVaultSynced": bool}`. The command completes as soon as the new password is usable; it does not wait for the Redis grace period or the final rollout.

### 11.9 Dragonfly certificate reload

Dragonfly does not pick up a renewed certificate by itself. For **managed** Dragonfly instances with `tlsSecretRef` set, the Agent:

1. On each inventory rebuild, reads `Secret/<name>-tls` and computes the SHA-256 of `tls.crt`.
2. If it differs from `metadata.annotations["nanaki.jkratz55.github.io/tls-reloaded-hash"]` on the `Dragonfly` resource, waits 120 seconds from first noticing the difference (the kubelet needs time to project the new Secret into the pods).
3. Runs `CONFIG SET tls true` on every pod through the admin port.
4. Merge-patches the annotation to the new hash. (A metadata-only annotation does not trigger an operator rollout.)

On a brand-new instance the annotation is absent; the Agent writes the hash without running the reload.

### 11.10 RBAC

Cluster-wide when `watchNamespaces` is empty, otherwise a Role per namespace.

| API group | Resources | Verbs | Why |
|---|---|---|---|
| `nanaki.jkratz55.github.io` | `redisinstances`, `instancecredentials` | get, list, watch, patch | Inventory; restart and rotate annotations |
| `dragonflydb.io` | `dragonflies` | get, list, watch, patch | Inventory; restart annotation; TLS reload marker |
| `apps` | `statefulsets` | get, list, watch, patch | Inventory; restart of unmanaged redis-ha |
| `apps` | `deployments` | get, list, watch | Inventory |
| `""` | `pods`, `services`, `persistentvolumeclaims`, `configmaps`, `events` | get, list, watch | Inventory, diagnostics |
| `""` | `pods/log` | get | `logs` diagnostic |
| `""` | `secrets` | get | Access resolver, reveal. **No** list or watch. |
| `apiextensions.k8s.io` | `customresourcedefinitions` | get, list | CRD presence |

`get` on Secrets across all watched namespaces is the most sensitive grant in the system. §17.4 discusses it and how `watchNamespaces` narrows it.

### 11.11 Agent metrics

`nanaki_agent_connected` (gauge 0/1), `nanaki_agent_reconnects_total`, `nanaki_agent_instances` (gauge by `kind`), `nanaki_agent_sample_duration_seconds` (histogram), `nanaki_agent_sample_failures_total` (by `kind`), `nanaki_agent_commands_total` (by `type`, `status`), `nanaki_agent_command_duration_seconds` (histogram by `type`), `nanaki_agent_metrics_dropped_total`, `nanaki_agent_outbox_depth` (gauge by `lane`).

---

## 12. Agent to Portal protocol

File `proto/nanaki/agent/v1/agent.proto`, Go package `internal/agentpb`. `buf lint` (STANDARD) and `buf breaking` (FILE, against `main`) run in CI. After the first release, changes **MUST** be backward compatible: add fields and enum values, never renumber or repurpose.

### 12.1 Transport and authentication

- One service, one bidirectional streaming RPC.
- TLS is mandatory in production. It is terminated either by the gateway in front of the Portal (HTTP/2 to the backend, `appProtocol: kubernetes.io/h2c`) or by the Portal itself (§19.2).
- The Agent sends `authorization: Bearer <token>` metadata. Token format: `nnk_` followed by 43 base64url characters (32 random bytes). The Portal stores only `SHA-256(token)` (§13.7.1).
- Server keepalive: `EnforcementPolicy{MinTime: 15s, PermitWithoutStream: true}`, `ServerParameters{Time: 30s, Timeout: 10s}`. No `MaxConnectionAge` (streams are meant to live for days).
- Maximum message size 4 MiB in both directions. Snapshots are sent one instance per message so they never approach it.

### 12.2 Session rules

1. The first Agent message **MUST** be `Hello`. Anything else closes the stream with `InvalidArgument`.
2. `Hello.cluster_name` **MUST** equal the name of the cluster the token belongs to; otherwise `PermissionDenied`.
3. `Hello.protocol_version` **MUST** be one the Portal supports (currently only `1`); otherwise the Portal sends `Goodbye{reason: UNSUPPORTED_PROTOCOL}` and closes.
4. If the cluster already has a live session, the Portal sends `Goodbye{reason: SUPERSEDED}` on the **old** stream, closes it, and accepts the new one.
5. After `Welcome`, the Agent sends a full snapshot. Between `SnapshotBegin` and `SnapshotEnd` it sends only `InstanceUpdate` messages for that snapshot (and heartbeats).
6. On `SnapshotEnd`, the Portal treats every instance of that cluster not updated during the snapshot as removed.
7. `AgentMessage.seq` starts at 1 per session and increases by 1 per message. The Portal logs a warning on a gap; it does not reject (gaps cannot occur on an ordered stream and indicate a bug).
8. A `Command` may be redelivered after a reconnect; the Agent deduplicates by ID (§11.8).

### 12.3 Messages

```proto
syntax = "proto3";

package nanaki.agent.v1;

import "google/protobuf/struct.proto";
import "google/protobuf/timestamp.proto";
import "google/protobuf/duration.proto";

option go_package = "github.com/jkratz55/nanaki/internal/agentpb;agentpb";

// AgentHub is implemented by the Portal and called by every cluster Agent.
service AgentHub {
  // Connect opens the single long-lived session between one Agent and the Portal.
  rpc Connect(stream AgentMessage) returns (stream PortalMessage);
}

// ---------- Envelopes ----------

message AgentMessage {
  uint64 seq = 1;
  oneof body {
    Hello hello = 10;
    SnapshotBegin snapshot_begin = 11;
    InstanceUpdate instance_update = 12;
    InstanceRemoved instance_removed = 13;
    SnapshotEnd snapshot_end = 14;
    MetricsBatch metrics_batch = 15;
    CommandAck command_ack = 16;
    CommandProgress command_progress = 17;
    CommandResult command_result = 18;
    Heartbeat heartbeat = 19;
  }
}

message PortalMessage {
  oneof body {
    Welcome welcome = 10;
    Command command = 11;
    ResyncRequest resync_request = 12;
    HeartbeatAck heartbeat_ack = 13;
    Goodbye goodbye = 14;
  }
}

// ---------- Session ----------

message Hello {
  uint32 protocol_version = 1;      // 1
  string cluster_name = 2;
  string session_id = 3;            // UUID generated at Agent process start
  string agent_version = 4;
  string kubernetes_version = 5;
  AgentCapabilities capabilities = 6;
}

message AgentCapabilities {
  bool redis_instance_crd = 1;      // nanaki.jkratz55.github.io CRDs are installed
  bool dragonfly_crd = 2;           // Dragonfly operator CRD is installed
  bool cert_manager_crd = 3;
}

message Welcome {
  string cluster_id = 1;
  google.protobuf.Duration heartbeat_interval = 2;  // default 15s
  google.protobuf.Duration metrics_interval = 3;    // default 30s
  google.protobuf.Timestamp server_time = 4;
}

message Goodbye {
  enum Reason {
    REASON_UNSPECIFIED = 0;
    SUPERSEDED = 1;            // a newer session for this cluster connected
    UNSUPPORTED_PROTOCOL = 2;
    SHUTTING_DOWN = 3;         // this Portal replica is draining; reconnect now
    TOKEN_REVOKED = 4;
  }
  Reason reason = 1;
  string message = 2;
}

message Heartbeat {
  google.protobuf.Timestamp sent_at = 1;
  uint32 instances = 2;             // instances currently in the inventory
  uint32 running_commands = 3;
}

message HeartbeatAck {
  google.protobuf.Timestamp sent_at = 1;   // echoed from Heartbeat
}

message ResyncRequest {
  string reason = 1;
}

// ---------- Inventory ----------

enum ResourceKind {
  RESOURCE_KIND_UNSPECIFIED = 0;
  REDIS_INSTANCE = 1;     // nanaki.jkratz55.github.io RedisInstance
  REDIS_HA_RELEASE = 2;   // unmanaged redis-ha Helm release
  DRAGONFLY = 3;          // dragonflydb.io Dragonfly
}

message InstanceRef {
  ResourceKind kind = 1;
  string namespace = 2;
  string name = 3;
  string uid = 4;         // UID of the primary Kubernetes object
}

message SnapshotBegin { string snapshot_id = 1; }
message SnapshotEnd   { string snapshot_id = 1; uint32 instance_count = 2; }

message InstanceUpdate {
  Instance instance = 1;
  string snapshot_id = 2;  // set only between SnapshotBegin and SnapshotEnd
}

message InstanceRemoved {
  InstanceRef ref = 1;
  google.protobuf.Timestamp removed_at = 2;
}

enum Phase {
  PHASE_UNSPECIFIED = 0;
  PENDING = 1;
  PROVISIONING = 2;
  READY = 3;
  UPDATING = 4;
  DEGRADED = 5;
  FAILED = 6;
  TERMINATING = 7;
}

message Instance {
  InstanceRef ref = 1;
  google.protobuf.Timestamp observed_at = 2;
  google.protobuf.Timestamp created_at = 3;

  // Only keys with the "nanaki.jkratz55.github.io/" prefix are reported.
  map<string, string> labels = 4;
  map<string, string> annotations = 5;

  int64 generation = 6;
  int64 observed_generation = 7;   // 0 when the source does not report one

  Phase phase = 8;
  string message = 9;
  repeated Condition conditions = 10;

  string version = 11;
  string image = 12;
  int32 desired_replicas = 13;
  int32 ready_replicas = 14;
  int64 memory_bytes = 15;         // engine container memory limit
  int64 cpu_millis = 16;
  int64 storage_bytes = 17;        // data or snapshot volume per pod; 0 if none
  int32 shards = 18;               // Dragonfly only
  string snapshot_cron = 19;       // Dragonfly only
  bool tiering = 20;               // Dragonfly only

  repeated PodInfo pods = 21;
  Endpoints endpoints = 22;
  CredentialsInfo credentials = 23;
  RolloutInfo rollout = 24;
}

message Condition {
  string type = 1;
  string status = 2;               // "True" | "False" | "Unknown"
  string reason = 3;
  string message = 4;
  google.protobuf.Timestamp last_transition_time = 5;
}

enum Component {
  COMPONENT_UNSPECIFIED = 0;
  ENGINE = 1;                      // Redis or Dragonfly server pod
  PROXY = 2;                       // HAProxy pod
}

enum Role {
  ROLE_UNSPECIFIED = 0;            // proxies, or not yet observed
  MASTER = 1;
  REPLICA = 2;
}

message PodInfo {
  string name = 1;
  Component component = 2;
  Role role = 3;
  bool ready = 4;
  string phase = 5;                // Kubernetes pod phase
  int32 restarts = 6;
  string node = 7;
  string ip = 8;
  google.protobuf.Timestamp started_at = 9;
  string image = 10;
  bool up_to_date = 11;            // at the workload's update revision
  string waiting_reason = 12;      // e.g. CrashLoopBackOff
}

message Endpoints {
  string primary_host = 1;
  int32 primary_port = 2;
  string read_only_host = 3;       // Redis with HAProxy only
  int32 read_only_port = 4;
  bool tls = 5;
  string ca_pem = 6;               // CA certificate clients should trust, if known
  google.protobuf.Timestamp certificate_not_after = 7;
  string sentinel_host = 8;        // Redis only
  int32 sentinel_port = 9;
  string sentinel_master_group = 10;
}

message CredentialsInfo {
  bool auth_enabled = 1;
  string secret_name = 2;
  string secret_key = 3;
  int64 password_version = 4;      // 0 when not managed by an InstanceCredential
  int64 accepted_version = 5;
  int64 finalized_version = 6;
  string rotation_phase = 7;       // "", "DualPassword", "Finalizing"
  google.protobuf.Timestamp rotation_finalize_after = 8;
  google.protobuf.Timestamp last_rotated_at = 9;
  bool key_vault_configured = 10;
  bool key_vault_synced = 11;
  string key_vault_secret_name = 12;
  string key_vault_message = 13;   // reason when not synced
}

message RolloutInfo {
  bool in_progress = 1;
  bool stalled = 2;
  string step = 3;
  string message = 4;
  google.protobuf.Timestamp started_at = 5;
}

// ---------- Metrics ----------

message MetricsBatch {
  repeated MetricSample samples = 1;   // at most 200
}

message MetricSample {
  InstanceRef instance = 1;
  google.protobuf.Timestamp at = 2;
  bool reachable = 3;
  uint64 used_memory_bytes = 4;
  uint64 max_memory_bytes = 5;
  uint64 rss_bytes = 6;
  uint32 connected_clients = 7;
  uint32 blocked_clients = 8;
  double ops_per_sec = 9;
  double hit_rate = 10;                    // 0..1, or -1 when there were no lookups
  uint64 keys = 11;
  double evicted_keys_per_sec = 12;
  double expired_keys_per_sec = 13;
  double net_input_bytes_per_sec = 14;
  double net_output_bytes_per_sec = 15;
  double cpu_cores_used = 16;
  int64 max_replication_lag_bytes = 17;    // -1 when unknown
  uint32 connected_replicas = 18;
  double rejected_connections_per_sec = 19;
  double mem_fragmentation_ratio = 20;     // 0 when the engine does not report it
}

// ---------- Commands ----------

message Command {
  string id = 1;                           // operations.id (UUID)
  InstanceRef target = 2;
  google.protobuf.Timestamp deadline = 3;
  oneof action {
    RestartCommand restart = 10;
    FlushCommand flush = 11;
    DiagnosticCommand diagnostic = 12;
    RevealCredentialsCommand reveal = 13;
    RotateCredentialsCommand rotate = 14;
  }
}

message RestartCommand {}

message FlushCommand {
  optional int32 db = 1;                   // unset = all databases
}

message DiagnosticCommand {
  string kind = 1;                         // see SPEC §6.11
  string pod = 2;                          // optional target pod
  google.protobuf.Struct params = 3;       // kind-specific parameters
}

message RevealCredentialsCommand {
  bytes recipient_public_key = 1;          // 32-byte X25519 public key
}

message RotateCredentialsCommand {}

message CommandAck {
  string command_id = 1;
  google.protobuf.Timestamp started_at = 2;
}

message CommandProgress {
  string command_id = 1;
  string message = 2;
  google.protobuf.Timestamp at = 3;
}

message CommandResult {
  enum Status {
    STATUS_UNSPECIFIED = 0;
    SUCCEEDED = 1;
    FAILED = 2;
    TIMED_OUT = 3;
    REJECTED = 4;                          // not attempted
  }
  enum ErrorCode {
    ERROR_CODE_UNSPECIFIED = 0;
    NOT_FOUND = 1;                         // target instance does not exist
    BUSY = 2;                              // another mutating command is running
    UNSUPPORTED = 3;                       // not possible for this kind or engine
    NO_MASTER = 4;
    ENGINE_UNREACHABLE = 5;
    AUTH_FAILED = 6;
    COMMAND_DISABLED = 7;                  // engine has the command disabled or renamed
    NO_CREDENTIALS = 8;
    KUBERNETES_ERROR = 9;
    INTERNAL = 10;
  }
  string command_id = 1;
  Status status = 2;
  ErrorCode error_code = 3;
  string error_message = 4;                // never contains secret material
  google.protobuf.Struct result = 5;       // command-specific JSON (SPEC §11.8)
  bytes sealed = 6;                        // reveal only: NaCl sealed box
  google.protobuf.Timestamp started_at = 7;
  google.protobuf.Timestamp finished_at = 8;
}
```

---

## 13. Portal backend

### 13.1 Process model

One binary, `portal`, run as a Deployment with two or more replicas (D-26). Replicas are interchangeable; the only in-memory state is the set of agent streams a replica currently holds and short-lived reveal keys.

| Listener | Default | Serves |
|---|---|---|
| HTTP | `:8080` | SPA static files, `/api/v1/*`, `/auth/*`, `/webhooks/*` (Echo v5) |
| gRPC | `:9090` | `nanaki.agent.v1.AgentHub` |
| Ops | `:8081` | `/healthz`, `/readyz`, `/metrics`, `/loglevel` (plain `net/http`; `/loglevel` is the zap level handler of §4.2.7 rule 8) |

Subcommands (cobra):

| Command | Purpose |
|---|---|
| `portal serve` | Run the servers and background jobs. Default. |
| `portal migrate` | Apply database migrations and exit. |
| `portal catalog export [--file f]` | Write teams, cost centers, versions, config keys, clusters (without tokens) and environments as YAML. |
| `portal catalog import --file f` | Upsert the same from YAML (idempotent; never deletes). |
| `portal reindex` | Force a full re-index of the fleet repo (§13.11). |

**Startup order.** Load and validate config → open the database pool → apply migrations under advisory lock `nanaki:migrate` (when `db.autoMigrate`) → OIDC discovery → start the `LISTEN` connection → start background jobs → start gRPC, HTTP and ops listeners → report ready.

**Shutdown** on SIGTERM: report not ready; send `Goodbye{SHUTTING_DOWN}` on every agent stream and close them; stop accepting HTTP; drain in-flight HTTP for up to 30 seconds (SSE connections are closed immediately); stop jobs; close the pool.

**Replica identity.** Each process generates `replicaID = <hostname>-<8 random hex>` at start. It appears in `clusters.connected_replica`, `operations.dispatched_by` and `change_requests.locked_by`.

### 13.2 Configuration

`internal/portal/config`. A YAML file (`--config`) overlaid by environment variables with prefix `NANAKI_` and `__` as the nesting separator (`NANAKI_DB__URL`). Every secret-bearing key `x` also accepts `xFile`, a path whose contents are used; the Helm chart mounts secrets as files. Unknown keys are an error. Defaults shown.

```yaml
http:
  address: ":8080"
  publicUrl: ""                    # required, e.g. https://nanaki.example.com (redirect URIs, PR links)
  trustedProxyCidrs: []            # peers allowed to set X-Forwarded-For
grpc:
  address: ":9090"
  tls: {certFile: "", keyFile: ""} # both empty = plaintext HTTP/2 behind a TLS-terminating gateway
ops:
  address: ":8081"
db:
  url: ""                          # required (or urlFile)
  maxConns: 20
  autoMigrate: true
auth:
  oidc:
    issuerUrl: ""                  # required, e.g. https://keycloak.example.com/realms/platform
    clientId: nanaki-portal        # confidential client for the browser flow
    clientSecret: ""               # required (or clientSecretFile)
    scopes: [openid, profile, email]
    audience: nanaki-portal        # required "aud" of CLI bearer tokens
    cliClientId: nanaki-cli        # public client the CLI uses for the device flow
  session:
    cookieName: nanaki_session
    absoluteTtl: 12h
    idleTtl: 2h
    secureCookie: true
  bootstrapAdmins: []              # e-mail addresses granted platform admin at login
gitops:
  provider: bitbucket-datacenter
  bitbucket:
    baseUrl: ""                    # required, e.g. https://bitbucket.example.com
    projectKey: ""                 # required
    repositorySlug: ""             # required
    username: ""                   # required: slug of the service user
    token: ""                      # required (or tokenFile): that user's personal HTTP access token
    gitAuth: bearer                # bearer | basic
    webhookSecret: ""              # optional (or webhookSecretFile); empty disables the webhook endpoint
    mergeStrategyId: ""            # empty = repository default
    requestsPerSecond: 4
  branch: ""                       # empty = repository default branch
  basePath: clusters
  author: {name: Nanaki, email: ""}  # e-mail required; must be the service user's e-mail
  defaultReviewers: []             # Bitbucket user slugs added to PRs in approval environments
  allowSelfApproval: false         # may an admin approve their own change request in the Portal
  workDir: /var/lib/nanaki/git     # per-replica clone; an emptyDir is sufficient
  pollInterval: 30s
  applyWarningAfter: 10m
agents:
  heartbeatInterval: 15s
  metricsInterval: 30s
  disconnectAfter: 45s
retention:
  metrics: 168h
  operations: 2160h
  audit: 8760h
dragonfly:
  licenseVcpuLimit: 100            # 0 disables accounting
  enforceLicenseLimit: true        # reject changes that would exceed the limit; false = warn only
log: {level: info, format: json}
```

### 13.3 Authentication

Package `internal/portal/auth`.

#### 13.3.1 Browser sessions (D-25)

| Route | Behaviour |
|---|---|
| `GET /auth/login?returnTo=<path>` | Validate `returnTo` (must start with a single `/`; default `/`). Generate `state`, `nonce` and a PKCE verifier (32 random bytes each). Insert a `login_states` row (expires in 10 minutes). Redirect to the authorization endpoint with `response_type=code`, `code_challenge_method=S256`. |
| `GET /auth/callback?code&state` | Load and delete the `login_states` row (missing or expired: redirect to `/auth/login`). Exchange the code with the verifier. Verify the ID token (issuer, audience = `clientId`, expiry, nonce). Require claims `sub` and `email`. Resolve the user (13.3.3). Create a session. Set the cookie. Redirect to `returnTo`. |
| `POST /auth/logout` | Delete the session row, clear the cookie, respond `{"logoutUrl": "<end_session_endpoint>?id_token_hint=...&post_logout_redirect_uri=<publicUrl>"}`. The SPA navigates there. |

Session cookie: value is 32 random bytes, base64url. Attributes `HttpOnly; Secure; SameSite=Lax; Path=/`. The database stores only `SHA-256(value)` as `sessions.id_hash`, so a database leak does not yield usable sessions. A request is authenticated when the row exists, `expires_at > now()` and `last_seen_at > now() - idleTtl`. `last_seen_at` is refreshed at most once per minute per session.

**CSRF.** Each session has a random `csrf_token`, returned by `GET /api/v1/me`. Every cookie-authenticated request with method `POST`, `PUT`, `PATCH` or `DELETE` **MUST** carry header `X-CSRF-Token` with that value (constant-time comparison); otherwise `403 csrf_failed`. Bearer-authenticated requests are exempt.

#### 13.3.2 Bearer tokens (CLI)

`Authorization: Bearer <access token>` is verified with `go-oidc`: `provider.Verifier(&oidc.Config{ClientID: cfg.Audience})`, which checks signature (JWKS cached and rotated by the library), issuer, audience and expiry. Required claims: `sub`, `email`. `name` or `preferred_username` is used for display. The user is resolved exactly as for the browser flow.

If both a session cookie and a bearer token are present, the bearer token wins.

#### 13.3.3 User resolution

1. Find by `subject`. If found, update `email` and `display_name` if they changed.
2. Else find by `email` where `subject IS NULL` (a user pre-provisioned by adding them to a team before their first login); set `subject`.
3. Else insert a new user.
4. If the e-mail is in `auth.bootstrapAdmins` (case-insensitive) and `email_verified` is not `false`, set `is_admin = true`.
5. Set `last_login_at`.

Each authenticated request loads an `auth.Identity`:

```go
type Identity struct {
    UserID  string
    Email   string
    Name    string
    IsAdmin bool
    Teams   map[string]TeamRole // team ID → "member" | "owner"
    Via     string              // "session" | "bearer"
}
```

It is loaded with one query per request and stored on the Echo context under a typed key. There is no cache, so membership changes take effect immediately.

### 13.4 Authorisation

Package `internal/portal/authz`. A single function decides everything; handlers never inspect roles themselves.

```go
// Authorize returns nil if the identity may perform the action on the resource,
// ErrForbidden otherwise. It performs no I/O.
func Authorize(id auth.Identity, action Action, res Resource) error

type Resource struct {
    TeamID      string // owning team of the instance, or the team itself; "" if none
    RequesterID string // for change requests
}
```

| Action | Member of the owning team | Owner of the owning team | Platform admin | Others |
|---|---|---|---|---|
| `instance.read` | ✓ | ✓ | ✓ | ✗ |
| `instance.create` (for a team) | ✓ | ✓ | ✓ | ✗ |
| `instance.update`, `instance.delete` (managed only) | ✓ | ✓ | ✓ | ✗ |
| `instance.operate` (restart, flush, diagnostics) | ✓ | ✓ | ✓ | ✗ |
| `instance.reveal_credentials`, `instance.rotate_credentials` | ✓ | ✓ | ✓ | ✗ |
| `instance.assign_team` (unmanaged) | ✗ | ✗ | ✓ | ✗ |
| `change.read` | ✓ | ✓ | ✓ | ✗ |
| `change.cancel` | own requests | ✓ | ✓ | ✗ |
| `change.approve`, `change.reject` | ✗ | ✗ | ✓ (not own request unless `allowSelfApproval`) | ✗ |
| `team.read` | ✓ | ✓ | ✓ | ✗ |
| `team.manage_members` | ✗ | ✓ | ✓ | ✗ |
| `team.manage` (create, rename, deactivate) | ✗ | ✗ | ✓ | ✗ |
| `catalog.read` (versions, environments, cost centers, config keys) | any authenticated user | | | |
| `catalog.manage`, `cluster.manage`, `user.manage`, `audit.read` | ✗ | ✗ | ✓ | ✗ |

An instance with no team (an unmanaged instance not yet assigned) is visible and operable by platform admins only. List endpoints filter in SQL by the caller's team IDs; they never fetch and then filter.

A denied request returns `403 forbidden` and writes an audit row with `outcome = denied`. A request for an instance the caller cannot read returns `404 not_found`, so that instance names are not disclosed across teams.

### 13.5 Database

PostgreSQL through `pgx/v5` (`pgxpool`). Queries are written in SQL under `internal/portal/db/queries/` and compiled by sqlc into `internal/portal/db/dbgen`. Migrations are goose SQL files under `internal/portal/db/migrations/`, embedded with `go:embed` and applied by `portal migrate` or at startup.

Rules:

- All timestamps are `timestamptz`, written as UTC.
- Multi-statement changes use `db.WithTx(ctx, pool, func(q *dbgen.Queries) error)`.
- JSON columns hold documents whose Go types are defined once (`instancespec.InstanceSpec`, `instancespec.EnvironmentSettings`, protojson of `agentpb.Instance`).
- Enumerations are `text` with `CHECK` constraints (cheaper to evolve than PostgreSQL enum types).

Schema (migration `0001_init.sql`; column lists are complete, `created_at`/`updated_at` are `timestamptz NOT NULL DEFAULT now()` wherever named):

```sql
CREATE EXTENSION IF NOT EXISTS citext;

-- Identity ---------------------------------------------------------------
CREATE TABLE users (
  id            uuid PRIMARY KEY,
  subject       text UNIQUE,              -- OIDC "sub"; NULL until first login
  email         citext NOT NULL UNIQUE,
  display_name  text NOT NULL DEFAULT '',
  is_admin      boolean NOT NULL DEFAULT false,
  created_at    timestamptz NOT NULL DEFAULT now(),
  last_login_at timestamptz
);

CREATE TABLE sessions (
  id_hash      bytea PRIMARY KEY,         -- SHA-256 of the cookie value
  user_id      uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  csrf_token   text NOT NULL,
  id_token     text NOT NULL,             -- kept for RP-initiated logout
  created_at   timestamptz NOT NULL DEFAULT now(),
  last_seen_at timestamptz NOT NULL DEFAULT now(),
  expires_at   timestamptz NOT NULL
);
CREATE INDEX sessions_expires_at_idx ON sessions (expires_at);

CREATE TABLE login_states (
  state         text PRIMARY KEY,
  nonce         text NOT NULL,
  code_verifier text NOT NULL,
  return_to     text NOT NULL,
  expires_at    timestamptz NOT NULL
);

-- Catalog ----------------------------------------------------------------
CREATE TABLE cost_centers (
  id         uuid PRIMARY KEY,
  code       text NOT NULL UNIQUE
             CHECK (code ~ '^[A-Za-z0-9]([A-Za-z0-9._-]{0,61}[A-Za-z0-9])?$'),
  name       text NOT NULL,
  active     boolean NOT NULL DEFAULT true,
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE teams (
  id                     uuid PRIMARY KEY,
  slug                   text NOT NULL UNIQUE
                         CHECK (slug ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$'),
  name                   text NOT NULL,
  default_cost_center_id uuid REFERENCES cost_centers(id),
  active                 boolean NOT NULL DEFAULT true,
  created_at             timestamptz NOT NULL DEFAULT now(),
  updated_at             timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE team_members (
  team_id  uuid NOT NULL REFERENCES teams(id) ON DELETE CASCADE,
  user_id  uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  role     text NOT NULL CHECK (role IN ('member', 'owner')),
  added_by uuid REFERENCES users(id),
  added_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (team_id, user_id)
);
CREATE INDEX team_members_user_idx ON team_members (user_id);

CREATE TABLE clusters (
  id                 uuid PRIMARY KEY,
  name               text NOT NULL UNIQUE
                     CHECK (name ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$'),
  display_name       text NOT NULL,
  description        text NOT NULL DEFAULT '',
  -- connection state, written only by the agent hub
  connected          boolean NOT NULL DEFAULT false,
  session_id         text,
  connected_replica  text,
  connected_at       timestamptz,
  disconnected_at    timestamptz,
  last_heartbeat_at  timestamptz,
  last_snapshot_at   timestamptz,
  agent_version      text,
  kubernetes_version text,
  capabilities       jsonb NOT NULL DEFAULT '{}',
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE cluster_tokens (
  id           uuid PRIMARY KEY,
  cluster_id   uuid NOT NULL REFERENCES clusters(id) ON DELETE CASCADE,
  token_hash   bytea NOT NULL UNIQUE,     -- SHA-256 of the token
  description  text NOT NULL DEFAULT '',
  created_by   uuid REFERENCES users(id),
  created_at   timestamptz NOT NULL DEFAULT now(),
  last_used_at timestamptz,
  revoked_at   timestamptz
);

CREATE TABLE environments (
  id           uuid PRIMARY KEY,
  name         text NOT NULL UNIQUE
               CHECK (name ~ '^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$'),
  display_name text NOT NULL,
  cluster_id   uuid NOT NULL UNIQUE REFERENCES clusters(id),   -- D-06: one to one
  settings     jsonb NOT NULL,            -- instancespec.EnvironmentSettings
  active       boolean NOT NULL DEFAULT true,
  sort_order   integer NOT NULL DEFAULT 0,
  created_at   timestamptz NOT NULL DEFAULT now(),
  updated_at   timestamptz NOT NULL DEFAULT now()
);

CREATE TABLE versions (
  id                       uuid PRIMARY KEY,
  engine                   text NOT NULL CHECK (engine IN ('redis', 'dragonfly')),
  version                  text NOT NULL,   -- semantic version, e.g. 8.12.2
  image                    text NOT NULL,   -- repository:tag
  status                   text NOT NULL CHECK (status IN ('active', 'deprecated', 'disabled')),
  is_default               boolean NOT NULL DEFAULT false,
  notes                    text NOT NULL DEFAULT '',
  license_note             text NOT NULL DEFAULT '',
  counts_toward_vcpu_limit boolean NOT NULL DEFAULT false,   -- D-29
  created_at               timestamptz NOT NULL DEFAULT now(),
  updated_at               timestamptz NOT NULL DEFAULT now(),
  UNIQUE (engine, version)
);
CREATE UNIQUE INDEX versions_one_default_per_engine ON versions (engine) WHERE is_default;

CREATE TABLE config_keys (
  id          uuid PRIMARY KEY,
  engine      text NOT NULL CHECK (engine IN ('redis', 'dragonfly')),
  key         text NOT NULL,
  value_type  text NOT NULL CHECK (value_type IN ('string', 'int', 'bool', 'enum')),
  enum_values text[] NOT NULL DEFAULT '{}',
  min_value   bigint,
  max_value   bigint,
  pattern     text,
  description text NOT NULL DEFAULT '',
  status      text NOT NULL DEFAULT 'active' CHECK (status IN ('active', 'disabled')),
  created_at  timestamptz NOT NULL DEFAULT now(),
  updated_at  timestamptz NOT NULL DEFAULT now(),
  UNIQUE (engine, key)
);

-- Inventory --------------------------------------------------------------
CREATE TABLE instances (
  id                 uuid PRIMARY KEY,
  cluster_id         uuid NOT NULL REFERENCES clusters(id),
  environment_id     uuid REFERENCES environments(id),
  namespace          text NOT NULL,
  name               text NOT NULL,
  engine             text NOT NULL CHECK (engine IN ('redis', 'dragonfly')),
  resource_kind      text NOT NULL CHECK (resource_kind IN ('redis_instance', 'redis_ha_release', 'dragonfly')),
  managed            boolean NOT NULL,
  team_id            uuid REFERENCES teams(id),
  team_source        text NOT NULL DEFAULT 'none' CHECK (team_source IN ('none', 'spec', 'label', 'admin')),
  cost_center_id     uuid REFERENCES cost_centers(id),
  status             text NOT NULL CHECK (status IN ('requested', 'provisioning', 'ready', 'updating',
                       'degraded', 'failed', 'deleting', 'deleted', 'missing', 'rejected')),
  -- desired state cache (managed only); Git is the source of truth
  desired_spec       jsonb,
  render_inputs      jsonb,               -- environment settings + version entry used at the last Portal render
  git_path           text,
  git_commit         text,
  git_present        boolean NOT NULL DEFAULT false,
  manifest_drift     boolean NOT NULL DEFAULT false,
  -- observed state (from the Agent)
  observed           jsonb,               -- protojson of agentpb.Instance
  observed_uid       text,
  observed_at        timestamptz,
  observed_change_id uuid,
  first_ready_at     timestamptz,
  -- denormalised for listing; desired values when managed, observed otherwise
  version            text,
  memory_mb          integer,
  replicas           integer,
  vcpus              integer,             -- Dragonfly: shards x replicas
  created_by         uuid REFERENCES users(id),
  created_at         timestamptz NOT NULL DEFAULT now(),
  updated_at         timestamptz NOT NULL DEFAULT now(),
  deleted_at         timestamptz
);
-- No two live instances, managed or not, share a namespace and name.
CREATE UNIQUE INDEX instances_live_name_idx ON instances (cluster_id, namespace, name)
  WHERE status NOT IN ('deleted', 'rejected');
-- Managed instance names are unique per cluster across both engines (§6.2 rule 3).
CREATE UNIQUE INDEX instances_managed_name_idx ON instances (cluster_id, name)
  WHERE managed AND status NOT IN ('deleted', 'rejected');
CREATE INDEX instances_team_idx ON instances (team_id) WHERE deleted_at IS NULL;
CREATE INDEX instances_cluster_idx ON instances (cluster_id) WHERE deleted_at IS NULL;

-- Desired-state plane ----------------------------------------------------
CREATE TABLE change_requests (
  id                     uuid PRIMARY KEY,
  instance_id            uuid NOT NULL REFERENCES instances(id),
  type                   text NOT NULL CHECK (type IN ('create', 'update', 'delete')),
  source                 text NOT NULL DEFAULT 'portal' CHECK (source IN ('portal', 'git')),
  status                 text NOT NULL CHECK (status IN ('pending', 'pr_open', 'awaiting_approval',
                           'merged', 'applied', 'declined', 'cancelled', 'failed')),
  merge_policy           text NOT NULL CHECK (merge_policy IN ('auto', 'approval')),
  spec_before            jsonb,
  spec_after             jsonb,           -- NULL for delete
  render_inputs          jsonb,
  overwrite_manual_edits boolean NOT NULL DEFAULT false,
  reason                 text NOT NULL DEFAULT '',   -- optional note from the requester
  requested_by           uuid REFERENCES users(id),
  -- Git and pull request
  branch                 text,
  base_commit            text,
  commit_sha             text,
  merge_commit           text,
  pr_id                  bigint,
  pr_url                 text,
  pr_version             integer,
  merge_blocked_reason   text,
  -- approval (D-16)
  approved_by            uuid REFERENCES users(id),  -- Portal approval
  approved_at            timestamptz,
  approval_source        text CHECK (approval_source IN ('portal', 'bitbucket')),
  bitbucket_approver     text,
  decided_by             uuid REFERENCES users(id),  -- who rejected or cancelled
  decision_comment       text,
  -- worker bookkeeping
  attempts               integer NOT NULL DEFAULT 0,
  next_attempt_at        timestamptz NOT NULL DEFAULT now(),
  locked_by              text,
  locked_until           timestamptz,
  error                  text,
  created_at             timestamptz NOT NULL DEFAULT now(),
  updated_at             timestamptz NOT NULL DEFAULT now(),
  merged_at              timestamptz,
  applied_at             timestamptz,
  closed_at              timestamptz
);
-- D-30: one change request awaiting merge per instance.
CREATE UNIQUE INDEX change_requests_one_open_per_instance ON change_requests (instance_id)
  WHERE status IN ('pending', 'pr_open', 'awaiting_approval');
CREATE INDEX change_requests_work_idx ON change_requests (next_attempt_at)
  WHERE status IN ('pending', 'pr_open', 'awaiting_approval', 'merged');
CREATE INDEX change_requests_instance_idx ON change_requests (instance_id, created_at DESC);
CREATE INDEX change_requests_pr_idx ON change_requests (pr_id) WHERE pr_id IS NOT NULL;

CREATE TABLE git_state (
  id             boolean PRIMARY KEY DEFAULT true CHECK (id),  -- single row
  indexed_commit text,
  indexed_at     timestamptz,
  last_error     text
);

CREATE TABLE indexer_warnings (
  id          uuid PRIMARY KEY,
  path        text NOT NULL,
  commit      text NOT NULL,
  message     text NOT NULL,
  created_at  timestamptz NOT NULL DEFAULT now(),
  resolved_at timestamptz
);

-- Operations plane -------------------------------------------------------
CREATE TABLE operations (
  id            uuid PRIMARY KEY,
  instance_id   uuid NOT NULL REFERENCES instances(id),
  cluster_id    uuid NOT NULL REFERENCES clusters(id),
  kind          text NOT NULL CHECK (kind IN ('restart', 'flush', 'diagnostic',
                  'reveal_credentials', 'rotate_credentials')),
  params        jsonb NOT NULL DEFAULT '{}',
  status        text NOT NULL CHECK (status IN ('queued', 'dispatched', 'running',
                  'succeeded', 'failed', 'timed_out')),
  error_code    text,
  error_message text,
  result        jsonb,
  sealed_result bytea,                   -- reveal only; removed on first read or after 60 s
  progress      jsonb NOT NULL DEFAULT '[]',   -- [{"at": ..., "message": ...}], newest last, max 50
  requested_by  uuid REFERENCES users(id),
  dispatched_by text,
  deadline      timestamptz NOT NULL,
  created_at    timestamptz NOT NULL DEFAULT now(),
  dispatched_at timestamptz,
  started_at    timestamptz,
  finished_at   timestamptz
);
CREATE INDEX operations_instance_idx ON operations (instance_id, created_at DESC);
CREATE INDEX operations_queued_idx ON operations (cluster_id, created_at) WHERE status = 'queued';
-- At most one mutating operation in flight per instance.
CREATE UNIQUE INDEX operations_one_mutating_per_instance ON operations (instance_id)
  WHERE status IN ('queued', 'dispatched', 'running')
    AND kind IN ('restart', 'flush', 'rotate_credentials');

-- Observed-state plane ---------------------------------------------------
CREATE TABLE metric_samples (
  instance_id                  uuid NOT NULL,
  at                           timestamptz NOT NULL,
  reachable                    boolean NOT NULL,
  used_memory_bytes            bigint,
  max_memory_bytes             bigint,
  rss_bytes                    bigint,
  connected_clients            integer,
  blocked_clients              integer,
  ops_per_sec                  double precision,
  hit_rate                     double precision,
  keys                         bigint,
  evicted_keys_per_sec         double precision,
  expired_keys_per_sec         double precision,
  net_input_bytes_per_sec      double precision,
  net_output_bytes_per_sec     double precision,
  cpu_cores_used               double precision,
  max_replication_lag_bytes    bigint,
  connected_replicas           integer,
  rejected_connections_per_sec double precision,
  mem_fragmentation_ratio      double precision,
  PRIMARY KEY (instance_id, at)
) PARTITION BY RANGE (at);
-- Daily partitions named metric_samples_YYYYMMDD are created and dropped by a job (§13.9).

-- Audit ------------------------------------------------------------------
CREATE TABLE audit_log (
  id          uuid PRIMARY KEY,
  at          timestamptz NOT NULL DEFAULT now(),
  actor_id    uuid REFERENCES users(id),
  actor_email text NOT NULL,             -- 'system' for automatic actions
  action      text NOT NULL,             -- e.g. instance.create, operation.flush, credentials.reveal
  target_type text NOT NULL,             -- instance | change_request | operation | team | cluster | ...
  target_id   uuid,
  target_name text NOT NULL DEFAULT '',
  instance_id uuid,
  team_id     uuid,
  cluster_id  uuid,
  outcome     text NOT NULL CHECK (outcome IN ('success', 'denied', 'error')),
  details     jsonb NOT NULL DEFAULT '{}',   -- never contains secret values
  request_id  text,
  source_ip   inet,
  user_agent  text
);
CREATE INDEX audit_log_at_idx ON audit_log (at DESC);
CREATE INDEX audit_log_instance_idx ON audit_log (instance_id, at DESC) WHERE instance_id IS NOT NULL;
CREATE INDEX audit_log_actor_idx ON audit_log (actor_id, at DESC);
```

Migration `0002_seed_config_keys.sql` inserts the seed rows of §6.8.

Migration `0003_seed_versions.sql` inserts the initial version catalog. Redis is seeded with 8.x only (§22.1 item 3); admins can add, deprecate or disable versions afterwards.

| Engine | Version | Image | Default | Counts toward vCPU limit |
|---|---|---|---|---|
| redis | 8.12.2 | `public.ecr.aws/docker/library/redis:8.12.2-alpine` | yes | no |
| redis | 8.10.5 | `public.ecr.aws/docker/library/redis:8.10.5-alpine` | no | no |
| dragonfly | 2.2.1 | `docker.dragonflydb.io/dragonflydb/dragonfly:v2.2.1` | yes | yes |

Two Redis versions are seeded so that the upgrade path can be exercised from the first day. The Redis rows carry `license_note = 'Redis 8 is licensed under RSALv2, SSPLv1 or AGPLv3.'` and the Dragonfly row carries `license_note = 'Free in production up to 100 vCPUs in aggregate.'`. **VERIFY** before release that each image tag exists and that the pinned redis-ha chart starts cleanly with both Redis images.

### 13.6 GitOps engine

Package `internal/portal/gitops`. It owns the desired-state plane: turning change requests into merged pull requests, and keeping the database's cache of desired state in step with Git.

#### 13.6.1 Provider interfaces

Declared in `internal/portal/gitops` (the consumer), implemented in `gitops/gitrepo` and `gitops/bitbucketdc`. Tests use in-memory fakes of both.

```go
// Repo reads from and pushes to the fleet repository using the Git protocol.
// It is host-agnostic.
type Repo interface {
    // Sync fetches the target branch and returns its head commit.
    Sync(ctx context.Context) (head string, err error)
    ReadFile(ctx context.Context, commit, path string) (data []byte, found bool, err error)
    ListFiles(ctx context.Context, commit, dir string) ([]string, error)
    // ChangedFiles lists paths under dir that differ between two commits.
    ChangedFiles(ctx context.Context, from, to, dir string) ([]FileChange, error)
    // PushBranch creates branch at base plus exactly one commit applying edits.
    PushBranch(ctx context.Context, req PushRequest) (commit string, err error)
    RemoteBranchHead(ctx context.Context, branch string) (commit string, found bool, err error)
    DeleteRemoteBranch(ctx context.Context, branch string) error
}

type PushRequest struct {
    Branch  string
    Base    string        // commit the branch starts from
    Edits   []FileEdit    // Content == nil means delete the file
    Message string
}

// PullRequests is the Git host's pull request API.
type PullRequests interface {
    Open(ctx context.Context, req OpenRequest) (PullRequest, error)
    Get(ctx context.Context, id int64) (PullRequest, error)
    FindOpenByBranch(ctx context.Context, branch string) (*PullRequest, error)
    Mergeability(ctx context.Context, id int64) (Mergeability, error)
    Merge(ctx context.Context, id int64, version int, message string) (PullRequest, error)
    Decline(ctx context.Context, id int64, version int, comment string) error
    Comment(ctx context.Context, id int64, text string) error
}

type PullRequest struct {
    ID          int64
    Version     int      // optimistic-locking version
    State       string   // OPEN | MERGED | DECLINED
    URL         string
    MergeCommit string
    Approvers   []string // user slugs with status APPROVED
    NeedsWork   []string
}

type Mergeability struct {
    Mergeable  bool
    Conflicted bool
    Vetoes     []string // human-readable merge-check failures
}
```

#### 13.6.2 `gitrepo` (go-git)

- One on-disk clone per replica under `gitops.workDir`, created on first use: single branch (`SingleBranch: true`), `Tags: git.NoTags`. A mutex serialises all access to the clone within the process.
- `Sync` fetches the target branch and hard-resets the worktree to it. Every public method that needs current data calls `Sync` first.
- `PushBranch`: check out `Base` (detached), apply the edits to the worktree, stage them, commit with the configured author and committer, push with refspec `HEAD:refs/heads/<branch>`, then return to the target branch. Nothing is ever pushed to the target branch directly.
- Authentication: `gitAuth: bearer` uses `http.TokenAuth{Token}` (sends `Authorization: Bearer`); `gitAuth: basic` uses `http.BasicAuth{Username, Password: token}`. Both are documented by Atlassian for personal tokens; `bearer` is the default.
- Not shallow by default. go-git speaks pack protocol v1 and shallow pushes have server-side caveats; correctness is preferred over clone size. If the fleet repo is very large, operators can dedicate a repository to Nanaki.
- **VERIFY** in a contract test against a real Bitbucket Data Center (or the `atlassian/bitbucket` container in CI where licensing allows; otherwise a manual pre-release check): clone, branch push, file delete, branch delete.

#### 13.6.3 Bitbucket service user

Research established three constraints that the deployment **MUST** satisfy:

1. **A personal HTTP access token of a dedicated, licensed Bitbucket user** is required. Project- and repository-level tokens cannot merge pull requests (a merge creates a commit and needs a user with an e-mail address).
2. The user needs **repository write** on the fleet repo (and **repository admin** only if the Portal is to register its own webhook, which it does not do; webhooks are configured by hand, §19.5).
3. A pull request's author cannot approve it. Since the service user authors every PR, **a Portal approval is not a Bitbucket approval**. This shapes D-16 (see 13.6.6).

The fleet branch should not use a Bitbucket merge queue, and Bitbucket's own auto-merge feature is not used (the Portal performs merges itself).

#### 13.6.4 `bitbucketdc` client

Base: `{baseUrl}/rest/api/latest/projects/{projectKey}/repos/{repositorySlug}` (written `R` below). `Authorization: Bearer <token>`. JSON.

| Method | Call | Notes |
|---|---|---|
| `Open` | `POST R/pull-requests` with `title`, `description`, `fromRef{id, repository{slug, project{key}}}`, `toRef{...}`, `reviewers[{user{name}}]` | `409` with an existing open PR for the branch: fall back to `FindOpenByBranch`. |
| `Get` | `GET R/pull-requests/{id}` | Reads `id`, `version`, `state`, `links.self[0].href`, `reviewers[].{user.slug, status}`. |
| `FindOpenByBranch` | `GET R/pull-requests?at=refs/heads/<branch>&direction=OUTGOING&state=OPEN` | Paged; follow `nextPageStart`. |
| `Mergeability` | `GET R/pull-requests/{id}/merge` | `Mergeable = canMerge` when the field is present, else `!conflicted && len(vetoes) == 0`. `Vetoes` from `vetoes[].summaryMessage`. |
| `Merge` | `POST R/pull-requests/{id}/merge?version=<v>` with `{"version": v, "message": ..., "strategyId": <if configured>}` | Returns the PR with `state: MERGED`. Merge commit from `properties.mergeCommit.id` when present, else from a follow-up `Get`/branch head. |
| `Decline` | `POST R/pull-requests/{id}/decline?version=<v>` with `{"version": v, "comment": ...}` | |
| `Comment` | `POST R/pull-requests/{id}/comments` with `{"text": ...}` | |
| (branch delete) | `DELETE {baseUrl}/rest/branch-utils/latest/projects/{key}/repos/{slug}/branches` with `{"name": "refs/heads/<branch>", "dryRun": false}` | Used by `Repo.DeleteRemoteBranch` as the primary path (idempotent, 204). |
| (self-check) | `GET R`, `GET R/default-branch` | At startup and on the admin status page. |

Client behaviour:

- **Rate limiting.** A `golang.org/x/time/rate` limiter at `requestsPerSecond` (default 4; Bitbucket's default bucket refills at 5 per second per user). On `429`: honour `Retry-After` if present, else exponential backoff with jitter starting at 1 second, up to 5 attempts.
- **Optimistic locking.** `409` on merge or decline caused by a stale `version`: re-`Get` and retry, at most 3 times.
- **Errors.** Decode `{"errors": [{"message", "exceptionName"}]}` into `bitbucketdc.Error{Status, Messages}`. `401` from Bitbucket also covers "authenticated but not permitted"; surface it as a configuration error on the admin status page.
- **Timeouts.** 20 seconds per request.

#### 13.6.5 Worker

`gitops.Worker` runs in every replica. It is woken by `NOTIFY nanaki_changes` and by a 5-second ticker.

**Claiming.** In one statement, select up to 5 rows with status in (`pending`, `pr_open`, `awaiting_approval`, `merged`), `next_attempt_at <= now()` and (`locked_until IS NULL OR locked_until < now()`), `ORDER BY next_attempt_at FOR UPDATE SKIP LOCKED`, and set `locked_by = replicaID`, `locked_until = now() + 2 minutes`. Each claimed row is handled once, then unlocked with a new `next_attempt_at`.

**Handlers by status**

`pending`:
1. Load the instance, environment settings and catalog version. For `update` and `delete`, `Sync` and read the current file.
2. `update` only: if `instances.manifest_drift` and not `overwrite_manual_edits` → `failed`, error `manifest_drift`.
3. `create`/`update`: `manifest.Render` with `RenderMeta{InstanceID, ChangeID: cr.id, RequestedBy}`. Store `render_inputs`. A render error → `failed`.
4. If the rendered bytes equal the file at head (`update` that changes nothing) → `applied` with `error = "no changes"`.
5. Idempotency: if `RemoteBranchHead(branch)` exists and its commit message carries this `Change-Id`, reuse it; if it exists with anything else, delete it first.
6. `PushBranch` with the file edit (content, or delete), plus the marker file of §10.4 if the engine directory lacks it.
7. `Open` the pull request (reviewers only for `approval`). Store `branch`, `base_commit`, `commit_sha`, `pr_id`, `pr_url`, `pr_version`.
8. → `pr_open` (policy `auto`) or `awaiting_approval` (policy `approval`). Audit `change_request.pr_opened`.

`pr_open`:
1. `Get` the PR. `MERGED` → `merged` (someone merged it in Bitbucket). `DECLINED` → `declined`.
2. `Mergeability`. Mergeable → `Merge`, delete the branch, → `merged` with `merge_commit`, `merged_at`; wake the indexer.
3. Conflicted → `Decline` with a comment, delete the branch, clear the Git fields, `attempts++`, → `pending` (re-render on the new head). After 3 such loops → `failed`, error `merge_conflict`.
4. Vetoed → stay; store the joined vetoes in `merge_blocked_reason`; retry in `pollInterval`.

`awaiting_approval`:
1. `Get` the PR. `MERGED` → `merged` with `approval_source = bitbucket`, `bitbucket_approver` = first approver (or empty). `DECLINED` → `declined`.
2. Approved when `approved_at IS NOT NULL` (Portal) **or** `len(pr.Approvers) > 0` (Bitbucket). Not approved → retry in `pollInterval`.
3. Approved → same as `pr_open` steps 2 to 4. Record `approval_source` and `bitbucket_approver` when the approval came from Bitbucket.

`merged`:
1. Evidence check. `create`/`update`: `instances.observed_change_id` equals this change request's ID, or the ID of a later-merged change request of the same instance; and, for `resource_kind = redis_instance`, the observed `observed_generation == generation`. `delete`: the instance has no observed resource.
2. Evidence present → `applied`, `applied_at`, `closed_at`. Audit `change_request.applied`.
3. Otherwise retry in 10 seconds. (The hub also issues `NOTIFY nanaki_changes` when it ingests an update for an instance with a `merged` change request, so this is normally immediate.) There is no timeout; the UI shows a warning after `applyWarningAfter`.

**Errors and retries.** Transient failures (network errors, HTTP 5xx, 429, Git transport errors) leave the status unchanged, store the message in `error`, increment `attempts`, and set `next_attempt_at` by exponential backoff from 5 seconds to a 5-minute cap. They never transition to `failed`; the UI shows the stored error. Only the deterministic failures named above produce `failed`.

Every transition updates `updated_at`, writes an audit row, re-derives the instance status, and publishes a `change_request.updated` event (§13.13).

#### 13.6.6 Approvals (D-16)

| Actor | Action | Effect |
|---|---|---|
| Platform admin in the Portal | Approve | Sets `approved_by`, `approved_at`, `approval_source = portal`; wakes the worker, which merges if Bitbucket reports the PR mergeable. The Portal also posts a PR comment "Approved in Nanaki by <email>". |
| Platform admin in the Portal | Reject (comment required) | Declines the PR with the comment, deletes the branch, → `declined`. |
| Reviewer in Bitbucket | Approve | Detected by webhook or polling; the worker merges. |
| Anyone with rights in Bitbucket | Merge | Detected; → `merged`. |
| Anyone with rights in Bitbucket | Decline | Detected; → `declined`. |
| Requester, team owner, or admin | Cancel (before merge) | Declines the PR, deletes the branch, → `cancelled`. |

Approve, reject and cancel are executed inside the API request under a row lock (`SELECT ... FOR UPDATE` on the change request): the handler validates the current status, calls Bitbucket synchronously where needed (10-second timeout), and commits. A Bitbucket failure returns `502 git_provider_error` and leaves the state unchanged.

**Interaction with Bitbucket merge checks.** The fleet repository is **Portal-gated** (D-16): its target branch **MUST NOT** have a "minimum approvals" merge check. Because of constraint 3 in 13.6.3, such a check could never be satisfied by a Portal approval. Without it, a Portal approval is sufficient, and a reviewer approving or merging in Bitbucket works as well. Other merge checks (required builds, for example) are compatible: while one is failing the change request shows `merge_blocked_reason` and the worker keeps retrying.

If a minimum-approvals check is enabled anyway, nothing breaks, but approval must then be given in Bitbucket: a Portal approval is recorded and the merge stays vetoed, visibly, until a Bitbucket reviewer approves. `GET /admin/gitops/status` includes the most recent veto reason so this misconfiguration is easy to spot.

An admin cannot approve their own change request in the Portal unless `gitops.allowSelfApproval` is true.

#### 13.6.7 Indexer

`gitops.Indexer` keeps `instances.desired_spec` equal to what is in Git. It runs as a singleton (advisory lock `nanaki:indexer`), triggered by: the worker after a merge, the `repo:refs_changed` webhook for the target branch, and a `pollInterval` ticker.

1. `Sync`. If head equals `git_state.indexed_commit`, stop.
2. If `indexed_commit` is null or unknown to the clone: full scan with `ListFiles(head, basePath)`. Otherwise `ChangedFiles(indexed_commit, head, basePath)`.
3. For every path matching `<basePath>/<cluster>/(redis|dragonfly)/<name>.yaml` (others are ignored; the marker file is ignored):
   - **Present at head:** `manifest.Parse`. Resolve the cluster by name. Then apply the rules of §10.6:
     - Known `InstanceID`: update `desired_spec`, `git_path`, `git_commit`, `git_present = true`, team and cost center from the spec, the denormalised columns, and `manifest_drift` (via `IsCanonical` against `render_inputs`).
     - If `Parsed.ChangeID` is not a known Portal change request of this instance **and** the spec differs from the cached one: insert a synthetic change request (`source = git`, `status = merged`, `spec_before`, `spec_after`, `merge_commit = head`).
     - Unknown `InstanceID` with a valid spec: insert the instance (`managed = true`, `status` derived, `created_by = NULL`) and a synthetic `create` change request.
     - Parse failure or invalid spec: insert an `indexer_warnings` row.
   - **Absent at head:** if a managed instance has this `git_path`: `git_present = false`; unless a Portal `delete` change request is already `merged` for it, insert a synthetic `delete` change request.
4. Set `git_state.indexed_commit = head`, `indexed_at`. Publish `instance.updated` for each touched instance and `NOTIFY nanaki_changes`.

All of step 3 and 4 runs in one transaction per indexing pass, so a crash never leaves a half-indexed commit.

#### 13.6.8 Webhook endpoint

`POST /webhooks/bitbucket` (enabled only when `webhookSecret` is set).

1. Read the raw body (limit 1 MiB). Verify `X-Hub-Signature: sha256=<hex>` as HMAC-SHA256 of the raw body with the secret, in constant time. Mismatch → `401`.
2. Dispatch on `X-Event-Key`:
   - `diagnostics:ping` → `200`.
   - `pr:merged`, `pr:declined`, `pr:deleted`, `pr:reviewer:approved`, `pr:reviewer:unapproved`, `pr:reviewer:needs_work`, `pr:reviewer:changes_requested`, `pr:from_ref_updated`: find the change request by `pullRequest.id`; if found, set `next_attempt_at = now()` and `NOTIFY nanaki_changes`.
   - `repo:refs_changed`: if any `changes[].ref.id` equals the target branch ref, trigger the indexer.
   - Anything else → `200`, ignored.
3. Always respond within a second; do no provider calls in the handler.

Webhooks are **hints**. Bitbucket does not redeliver failed webhooks, so every state change is also discovered by polling. The system is correct with webhooks disabled, only slower (up to `pollInterval`).

### 13.7 Agent hub

Package `internal/portal/hub`. Implements `AgentHub.Connect`.

#### 13.7.1 Cluster tokens

An admin registers a cluster (`POST /api/v1/admin/clusters`) and creates a token (`POST .../tokens`). The token is generated as `nnk_` + base64url(32 random bytes), returned **once** in the response, and stored only as `SHA-256(token)`. A cluster may have several active tokens so they can be rotated without downtime; revoking sets `revoked_at` and, if a live session was authenticated with that token, closes it with `Goodbye{TOKEN_REVOKED}`.

A gRPC stream interceptor reads the `authorization` metadata, hashes the token, loads the non-revoked `cluster_tokens` row and its cluster, and attaches the cluster to the stream context. Failure → `Unauthenticated`. `last_used_at` is updated at most once per minute.

#### 13.7.2 Session registry

Each replica keeps `map[clusterID]*Session` for the streams it holds.

- **Accept.** After validating `Hello` (§12.2): `UPDATE clusters SET connected = true, session_id, connected_replica = replicaID, connected_at = now(), last_heartbeat_at = now(), agent_version, kubernetes_version, capabilities`. Then `NOTIFY nanaki_hub` with `{"clusterId", "sessionId", "replica"}`. Any replica (including this one) holding a different session for that cluster sends `Goodbye{SUPERSEDED}` and closes it. Send `Welcome`.
- **Heartbeat.** On each `Heartbeat`: reply `HeartbeatAck`; update `last_heartbeat_at` (at most every 10 seconds).
- **Close.** `UPDATE clusters SET connected = false, disconnected_at = now() WHERE id = $1 AND session_id = $2`. The `session_id` guard stops a late close from clobbering a newer session.
- **Liveness sweeper** (singleton job, every 15 seconds): clusters with `connected = true` and `last_heartbeat_at < now() - disconnectAfter` are set to `connected = false`. This covers a replica that died without closing its streams.

Every connection-state change publishes `cluster.updated`.

#### 13.7.3 Snapshot ingest

Between `SnapshotBegin` and `SnapshotEnd` the session records the `(kind, namespace, name, uid)` of every `InstanceUpdate`. On `SnapshotEnd`, in one transaction, every instance row of that cluster that has an observed resource and was not in the set is processed as if `InstanceRemoved` had been received. `clusters.last_snapshot_at` is set. A snapshot whose `instance_count` does not match the number received is discarded and a `ResyncRequest` is sent.

#### 13.7.4 Instance upsert

For each `InstanceUpdate`:

1. **Locate the row.**
   a. If annotation `nanaki.jkratz55.github.io/instance-id` is a UUID and a row with that ID exists **in this cluster with the same namespace and name**: use it.
   b. Else the live row with `(cluster_id, namespace, name)`.
   c. Else insert a new row: `managed = false`, `engine` and `resource_kind` from the message, `environment_id` = the cluster's environment if one exists, team from label `nanaki.jkratz55.github.io/team` if it resolves to an active team (`team_source = label`).
   An `instance-id` annotation that points to a row in another cluster, or with a different name, is ignored and logged: a copied manifest must not hijack another instance.
2. **Never change `managed`.** It is true exactly when the indexer has seen the instance in Git.
3. **Kind change.** If the located row's `resource_kind` differs from the message's (for example an unmanaged redis-ha release was replaced by a managed `RedisInstance` of the same name), mark the old row `deleted` and continue from 1c or 1a.
4. **Write** `observed` (protojson), `observed_uid`, `observed_at`, `observed_change_id` (from annotation `nanaki.jkratz55.github.io/change-id`), `first_ready_at` (set once when phase first becomes `READY`). For unmanaged rows also write the denormalised `version`, `memory_mb`, `replicas`, `vcpus` from the message.
5. **Derive status** (§6.9). If it changed, write it.
6. Publish `instance.updated`. If the instance has a change request in status `merged`, `NOTIFY nanaki_changes`.

`InstanceRemoved`: clear `observed`. Unmanaged → `status = deleted`, `deleted_at = now()`. Managed → derive status (`deleting` → the worker completes the delete change request and the instance becomes `deleted`; otherwise `missing`).

The hub compares the incoming message with the stored one and skips the write when nothing but `observed_at` changed and the last write was less than 60 seconds ago.

#### 13.7.5 Metrics ingest

`MetricsBatch` samples are mapped from `InstanceRef` to instance ID through a per-session cache filled by the upserts. Samples for unknown references are dropped. Rows are inserted with a single multi-row `INSERT ... ON CONFLICT (instance_id, at) DO NOTHING` per batch.

### 13.8 Operations

Package `internal/portal/operations`.

**Create** (`POST /api/v1/instances/{id}/operations`), in one transaction:

1. Authorise (`instance.operate`, or `instance.rotate_credentials` for a rotation).
2. Validate kind, parameters and engine support (§6.11). `rotate_credentials` requires a managed instance.
3. The instance must have an observed resource and its cluster must be `connected`; otherwise `409 cluster_offline`.
4. Insert the row with `status = queued` and `deadline = now() + default` (§6.11). A unique-index violation on `operations_one_mutating_per_instance` → `409 operation_in_progress`.
5. Write the audit row. `NOTIFY nanaki_ops` with the cluster ID.

**Dispatch.** Each replica runs a dispatcher woken by `NOTIFY nanaki_ops` and a 2-second ticker. For every cluster whose stream it holds:

```sql
UPDATE operations SET status = 'dispatched', dispatched_by = $2, dispatched_at = now()
WHERE id IN (
  SELECT id FROM operations
  WHERE cluster_id = $1 AND status = 'queued'
  ORDER BY created_at
  FOR UPDATE SKIP LOCKED
  LIMIT 10)
RETURNING *;
```

Each returned row becomes a `Command` (§12.3) sent on the stream. If the send fails the row is set back to `queued`.

**Results.** `CommandAck` → `running`, `started_at`. `CommandProgress` → append to `progress` (keep the newest 50). `CommandResult` → terminal status mapped from `Status` (`SUCCEEDED` → `succeeded`; `FAILED`, `REJECTED` → `failed`; `TIMED_OUT` → `timed_out`), with `error_code`, `error_message`, `result`, `sealed_result`, `finished_at`. Results are accepted for any non-terminal operation of the session's cluster, regardless of which replica dispatched it (an Agent may deliver a result after reconnecting to a different replica). Each update publishes `operation.updated`.

**Sweepers** (singleton jobs): every 5 seconds, non-terminal operations past `deadline` → `timed_out`; every 15 seconds, `sealed_result` is nulled on rows finished more than 60 seconds ago.

**Reveal credentials (D-27).** Reveal is a synchronous endpoint, `POST /api/v1/instances/{id}/credentials/reveal`, because the decryption key exists only in the memory of the replica handling the request:

1. Authorise `instance.reveal_credentials`. Write the audit row (`credentials.reveal`) before doing anything else, so an attempt is recorded even if it fails.
2. Generate an X25519 key pair (`box.GenerateKey`). Create a `reveal_credentials` operation with `params.recipientPublicKey` = base64 of the public key and a 15-second deadline.
3. Wait for the operation to finish (subscribed to `operation.updated` through the event broker; no polling). Timeout → `504 operation_timed_out`.
4. Atomically read and clear `sealed_result`. Open it with `box.OpenAnonymous`. Discard the private key.
5. Respond `200` with `{"username", "password", "passwordVersion"}` and headers `Cache-Control: no-store`, `Pragma: no-cache`.

The plaintext exists only in the Agent's memory, in the handling replica's memory, and in the TLS-protected HTTP response. It is never logged, never audited, never stored.

### 13.9 Metric storage and queries

Package `internal/portal/metrics`.

- **Partitions.** A singleton job runs hourly: create daily partitions for today and the next two days if missing (`CREATE TABLE IF NOT EXISTS metric_samples_YYYYMMDD PARTITION OF metric_samples FOR VALUES FROM (...) TO (...)`); drop partitions entirely older than `retention.metrics`. The first run happens during startup before the hub accepts streams.
- **Query.** `GET /api/v1/instances/{id}/metrics?range=<r>` (§14.5). Bucketing is done in SQL with `date_bin`:

| `range` | Bucket | Points |
|---|---|---|
| `1h` | 30 s (raw) | ≤ 120 |
| `6h` | 2 min | 180 |
| `24h` | 5 min | 288 |
| `7d` | 30 min | 336 |

Per bucket: `avg` for every numeric column, and additionally `max` for `used_memory_bytes`, `connected_clients` and `max_replication_lag_bytes`. A `hit_rate` of -1 is treated as null. Buckets without samples are returned as null so charts show gaps rather than interpolating.

### 13.10 Dragonfly licence accounting (D-29)

`instances.vcpus` holds `shards × replicas` for every live Dragonfly instance (desired values when managed, observed otherwise). The licensed total is the sum over instances whose catalog version has `counts_toward_vcpu_limit = true`; an unmanaged instance whose version is not in the catalog counts if its version is ≥ 2.1.0.

- `GET /api/v1/admin/dragonfly-license` returns `{"limit", "used", "instances": [{"id", "name", "cluster", "version", "vcpus"}]}`.
- On create or update of a Dragonfly instance, the Portal computes the total after the change. If it exceeds `licenseVcpuLimit`, the request fails with `422 dragonfly_vcpu_limit_exceeded`; the message states the limit, current use and what the change would add. Enforcement is the default (D-29). A change that lowers or does not raise the total is always allowed, even when the total is already over the limit.
- Unmanaged instances count toward the total but cannot be blocked, since Nanaki does not control them. If they alone push the total over the limit, the admin page highlights it and further managed provisioning is refused.
- After buying a licence an admin raises `licenseVcpuLimit`. Setting `enforceLicenseLimit: false` turns the rejection into a `warnings` entry on the response instead.

This is an operational aid, not legal advice; §22.1 lists licence review as an open item.

### 13.11 Rebuilding after database loss

If the database is restored from an old backup, or started empty:

1. `portal catalog import --file catalog.yaml` (from the most recent `catalog export`, which the Helm chart can run as a CronJob writing to a ConfigMap or volume) restores teams, cost centers, versions, config keys, clusters and environments.
2. Cluster tokens are not in the export. Create new tokens and update the Agents' Secrets (the Agent re-reads the token file on every connect).
3. `portal reindex` (or simply starting the Portal with `git_state.indexed_commit` null) scans the fleet repo and recreates every managed instance from its manifest: ID from `nanaki.jkratz55.github.io/instance-id`, spec from `nanaki.jkratz55.github.io/spec`, team and cost center from the spec.
4. Agents connect and send snapshots, restoring observed state and re-discovering unmanaged instances.

Not recoverable without a backup: audit history, operation history, change request history (Git history and Bitbucket PRs remain as the record), metric samples, team memberships beyond what the catalog export holds (the export includes memberships by e-mail), admin-assigned teams of unmanaged instances.

### 13.12 Background jobs

Package `internal/portal/jobs`. `jobs.Runner` runs each job on its schedule. **Singleton** jobs take `pg_try_advisory_lock(hashtext('nanaki:' || name))` on a dedicated connection for the duration of one run and skip the run if the lock is held elsewhere.

| Job | Every | Singleton | Does |
|---|---|---|---|
| `gitops-worker` | wake-up + 5 s | no (row claims) | §13.6.5 |
| `git-indexer` | wake-up + `pollInterval` | yes | §13.6.7 |
| `ops-dispatcher` | wake-up + 2 s | no (per held stream) | §13.8 |
| `ops-deadline-sweeper` | 5 s | yes | Time out overdue operations |
| `sealed-result-scrubber` | 15 s | yes | Null stale `sealed_result` |
| `cluster-liveness-sweeper` | 15 s | yes | §13.7.2 |
| `metric-partitions` | 1 h | yes | §13.9 |
| `session-cleanup` | 5 min | yes | Delete expired `sessions` and `login_states` |
| `retention` | 24 h | yes | Delete terminal `operations` and `audit_log` rows older than their retention; delete `deleted`/`rejected` instances older than `retention.audit` together with their change requests |

### 13.13 Events and server-sent events

Package `internal/portal/events`.

**Publishing.** `events.Publish(ctx, tx, Event)` issues `pg_notify('nanaki_events', <json>)` inside the caller's transaction, so an event is delivered only if the change commits. Payload (well under PostgreSQL's 8000-byte limit):

```json
{"type": "instance.updated", "id": "<uuid>", "teamId": "<uuid or empty>", "clusterId": "<uuid or empty>"}
```

Event types: `instance.updated`, `change_request.updated`, `operation.updated`, `cluster.updated`.

**Listening.** Each replica holds one dedicated connection (not from the pool) that `LISTEN`s on `nanaki_events`, `nanaki_changes`, `nanaki_ops` and `nanaki_hub` and reads with `conn.WaitForNotification`. If the connection drops it reconnects with backoff and, once back, emits a synthetic `resync` event to all subscribers (notifications may have been missed) and wakes every local worker once.

**Broker.** `events.Broker` fans events out to in-process subscribers (SSE connections, the reveal handler). Each subscriber has a buffered channel of 64. A subscriber that falls behind is disconnected rather than blocking the broker.

**SSE endpoint.** `GET /api/v1/events`, `Content-Type: text/event-stream`. The handler authorises once, then forwards events the caller may see: admins get everything; others get events whose `teamId` is one of their teams (`cluster.updated` is admin-only). Events carry identifiers only, never data: the client reacts by invalidating its query cache for that entity. A comment line (`: keepalive`) is written every 20 seconds. `resync` tells the client to invalidate everything.

### 13.14 Audit

Package `internal/portal/audit`. `audit.Record(ctx, tx, Entry)` writes one row, in the same transaction as the change it describes where there is one.

Audited: every successful or denied state-changing API call; every credentials reveal; every change request transition; every operation creation and completion; login; cluster token creation and revocation; catalog changes; team membership changes.

`details` holds request parameters and before/after values with secrets removed. The `Entry` builder takes typed arguments; there is deliberately no way to pass an arbitrary request body.

### 13.15 HTTP server

Package `internal/portal/httpapi`.

- **Routing.** Server interface and request/response types are generated by oapi-codegen (`echo5-server`, `strict-server`) from `api/openapi/portal.yaml` into `httpapi/apigen` (generated). `httpapi.Server` implements the strict interface; each resource group's handlers live in their own file with their own type (`InstancesHandler`, `TeamsHandler`, ...) embedded in or delegated from `Server`, so no type's methods span files (§4.2.1).
- **Middleware order:** request ID → recover → request-scoped logger (a zap child with `request_id` stored in the context, §4.2.7 rule 4) → request logger (one zap entry per request; never logs bodies or the `Authorization` and `Cookie` headers) → body limit 1 MiB → secure headers → authentication → CSRF → OpenAPI request validation → handler.
- **Non-API routes** registered by hand: `/auth/*`, `/webhooks/bitbucket`, `/api/v1/events` (SSE, excluded from request validation and timeouts), static SPA with HTML5 fallback for every path not starting with `/api/`, `/auth/` or `/webhooks/`.
- **Static assets.** `web/dist` is embedded in the binary (`go:embed`) behind a build tag so backend-only development does not need a web build. Hashed asset files are served with `Cache-Control: public, max-age=31536000, immutable`; `index.html` with `no-cache`.
- **Security headers:** `Content-Security-Policy: default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: same-origin`, `Strict-Transport-Security` when `secureCookie` is true. (`'unsafe-inline'` for styles is required by Emotion, MUI's styling engine.)
- **Errors.** One error handler maps domain errors to the envelope of §14.1. It uses `echo.StatusCode(err)` for framework errors (§5.4 item 3). Internal errors are logged with the request ID and returned as `500 internal` with no detail.

---

## 14. REST API reference

The contract is `api/openapi/portal.yaml` (OpenAPI 3.1), written by hand and reviewed like code. Server stubs (Go), the CLI client (Go) and the web client (TypeScript) are all generated from it. This section defines what that document **MUST** contain; where they differ, fix the OpenAPI document to match this section.

### 14.1 Conventions

| Topic | Rule |
|---|---|
| Base path | `/api/v1` |
| Format | JSON, UTF-8. Property names are camelCase. |
| IDs | UUID strings |
| Time | RFC 3339 UTC strings (`2026-12-21T15:04:05Z`). Durations in responses are integer seconds. |
| Auth | Session cookie (+ `X-CSRF-Token` on unsafe methods) or `Authorization: Bearer` (§13.3) |
| Pagination | Request `?page=1&pageSize=25` (`pageSize` 1 to 100). Response `{"items": [...], "page": 1, "pageSize": 25, "total": 137}` |
| Sorting | `?sort=name` ascending, `?sort=-name` descending. Each list endpoint documents its sortable fields. |
| Asynchronous work | Endpoints that start a change request or operation return `202 Accepted` with the created resource. |
| Concurrency | `PUT /instances/{id}` requires `If-Match` with the `desiredSpecEtag` from the last read. |
| Operation IDs | `<verb><Resource>` in lowerCamelCase (`listInstances`, `createInstance`, `revealInstanceCredentials`). They become function names in generated clients. |
| Request IDs | Every response has `X-Request-Id`. A client-supplied `X-Request-Id` is honoured if it is a UUID. |

**Error envelope** (every non-2xx response from `/api/v1`):

```json
{
  "error": {
    "code": "validation_failed",
    "message": "The request is invalid.",
    "requestId": "0195f2f0-...",
    "fields": [
      {"field": "dragonfly.shards", "code": "shards_out_of_range", "message": "Shards must be between 1 and 16."}
    ]
  }
}
```

`fields` is present only for `validation_failed`. `message` is safe to show to users.

| HTTP | `code` | When |
|---|---|---|
| 400 | `bad_request` | Malformed JSON, schema violation |
| 401 | `unauthenticated` | No valid session or token |
| 403 | `forbidden`, `csrf_failed` | Authenticated but not allowed |
| 404 | `not_found` | Missing, or not visible to the caller |
| 409 | `name_taken`, `change_in_progress`, `operation_in_progress`, `cluster_offline`, `manifest_drift`, `invalid_state` | State conflicts |
| 412 | `precondition_failed` | `If-Match` does not match |
| 422 | `validation_failed`, `confirmation_mismatch`, `diagnostic_not_supported`, `not_managed`, `dragonfly_vcpu_limit_exceeded` | Semantically invalid |
| 428 | `precondition_required` | `If-Match` missing where required |
| 500 | `internal` | Unexpected error (no detail) |
| 502 | `git_provider_error` | Bitbucket call failed during a synchronous action |
| 504 | `operation_timed_out` | Synchronous wait exceeded |

### 14.2 Session and bootstrap

| Method and path | Auth | Description |
|---|---|---|
| `GET /auth/config` | none | `{"issuerUrl", "cliClientId", "scopes", "audience"}` for the CLI's device flow. |
| `GET /me` | any | `{"user": {"id", "email", "name", "isAdmin"}, "teams": [{"id", "slug", "name", "role"}], "csrfToken"}`. `csrfToken` is null for bearer auth. |
| `GET /capabilities` | any | The engine capability matrix of §6.11: `{"engines": {"redis": {"diagnostics": [...]}, "dragonfly": {...}}, "resourceKinds": {"redis_ha_release": {"operations": ["restart", "flush", "diagnostic", "reveal_credentials"]}, ...}}`. |

### 14.3 Catalog (read)

Readable by any authenticated user; these feed the forms.

| Method and path | Returns |
|---|---|
| `GET /catalog/environments` | Active environments: `id`, `name`, `displayName`, `production`, `mergePolicy`, `cluster {id, name, connected}`, `tlsAvailable`, `keyVaultEnabled`, and per engine `{enabled, namespace, minMemoryMb, maxMemoryMb, memoryStepMb, allowedReplicas, defaultReplicas}` plus for Dragonfly `maxShards`, `minMemoryPerShardMb`, `tieringEnabled`, `maxTieringStorageGb`. Infrastructure details (storage classes, issuer names, vault URLs) are **not** exposed here. |
| `GET /catalog/versions?engine=` | `id`, `engine`, `version`, `status`, `isDefault`, `notes`, `licenseNote`. Excludes `disabled`. The image reference is admin-only. |
| `GET /catalog/cost-centers` | Active cost centers: `id`, `code`, `name`. |
| `GET /catalog/config-keys?engine=` | Active keys: `key`, `valueType`, `enumValues`, `min`, `max`, `pattern`, `description`. |

### 14.4 Instances

**Schemas**

`InstanceSummary`:

```jsonc
{
  "id": "…", "name": "orders-cache", "engine": "redis",
  "resourceKind": "redis_instance",          // redis_instance | redis_ha_release | dragonfly
  "managed": true,
  "status": "ready", "statusMessage": "",
  "environment": {"id": "…", "name": "prod-eastus2", "displayName": "Production (East US 2)", "production": true}, // null if the cluster has no environment
  "cluster": {"id": "…", "name": "prod-eastus2", "connected": true},
  "namespace": "redis",
  "team": {"id": "…", "slug": "payments", "name": "Payments"},       // null if unassigned
  "costCenter": {"id": "…", "code": "CC-4411", "name": "Payments Platform"}, // null if unknown
  "version": "8.12.2", "memoryMb": 4096, "replicas": 3, "readyReplicas": 3, "tls": true,
  "observedAt": "2026-12-21T15:04:05Z",
  "stale": false,                             // cluster disconnected or observedAt older than 2 minutes
  "manifestDrift": false,
  "openChangeRequest": {"id": "…", "type": "update", "status": "awaiting_approval"}, // or null
  "createdAt": "…"
}
```

`InstanceDetail` = `InstanceSummary` plus:

```jsonc
{
  "desiredSpec": { /* InstanceSpec, managed only */ },
  "desiredSpecEtag": "\"9f2c…\"",             // SHA-256 of the canonical spec JSON
  "gitPath": "clusters/prod-eastus2/redis/orders-cache.yaml",
  "connection": {
    "primary":  {"host": "orders-cache-haproxy.redis.svc.cluster.local", "port": 6379},
    "readOnly": {"host": "orders-cache-haproxy.redis.svc.cluster.local", "port": 6380}, // null for Dragonfly
    "sentinel": null,                          // {host, port, masterGroup} for unmanaged redis-ha
    "tls": true,
    "caPem": "-----BEGIN CERTIFICATE-----…",   // null when unknown
    "certificateNotAfter": "…",
    "authEnabled": true,
    "keyVault": {"configured": true, "synced": true, "secretName": "nanaki-orders-cache", "message": ""}
  },
  "credentials": {"passwordVersion": 3, "rotationPhase": "", "rotationFinalizeAfter": null, "lastRotatedAt": "…"},
  "pods": [{"name": "…", "component": "engine", "role": "master", "ready": true, "restarts": 0,
            "node": "…", "startedAt": "…", "image": "…", "upToDate": true, "waitingReason": ""}],
  "conditions": [{"type": "Ready", "status": "True", "reason": "…", "message": "…", "lastTransitionTime": "…"}],
  "rollout": {"inProgress": false, "stalled": false, "step": "", "message": "", "startedAt": null},
  "dragonfly": {"shards": 4, "snapshotCron": "0 */6 * * *", "snapshotStorageGb": 16, "tieringStorageGb": null}, // Dragonfly only
  "storageGb": 8,
  "permissions": {"update": true, "delete": true, "operate": true, "revealCredentials": true, "rotateCredentials": true, "assignTeam": false},
  "links": {"grafana": "https://…", "pullRequest": "https://…"}       // either may be null
}
```

`permissions` is computed for the caller, combining authorisation with what the instance supports (unmanaged instances have `update`, `delete`, `rotateCredentials` false). The UI uses it to show or hide actions; the server still enforces every rule.

**Endpoints**

| Method and path | Description |
|---|---|
| `GET /instances` | List. Filters: `engine`, `environmentId`, `clusterId`, `teamId`, `status` (repeatable), `managed` (bool), `q` (case-insensitive substring of name), `includeDeleted` (default false; also hides `rejected`). Sort: `name` (default), `createdAt`, `status`, `memoryMb`, `version`. |
| `POST /instances/validate` | Dry run of create or update. Body: the create body, optionally with `instanceId` to validate as an update. Always `200` with `{"valid", "fields": [...], "derived": {...}, "warnings": [...]}`. |
| `POST /instances` | Provision. `202` with `{"instance": InstanceDetail, "changeRequest": ChangeRequest, "warnings": [...]}`. |
| `GET /instances/{id}` | `InstanceDetail`. |
| `PUT /instances/{id}` | Change a managed instance. Requires `If-Match`. `202` with `{"instance", "changeRequest", "warnings"}`. |
| `DELETE /instances/{id}` | Delete a managed instance. Body `{"confirmName": "<name>", "reason": "…"}`. `202` with `{"changeRequest"}`. |
| `PUT /instances/{id}/assignment` | Admin: set team and cost center of an **unmanaged** instance. Body `{"teamId", "costCenterId"}` (either may be null). `200` `InstanceDetail`. |
| `POST /instances/{id}/credentials/reveal` | §13.8. `200` `{"username", "password", "passwordVersion"}`. |
| `GET /instances/{id}/metrics?range=1h\|6h\|24h\|7d` | §14.5. |
| `GET /instances/{id}/activity` | Paged, newest first, merged timeline of change requests, operations and audit entries for the instance: `{"type": "change_request"\|"operation"\|"audit", "at", "actor": {email, name}, "summary", "ref": {id}}`. |

Create body:

```jsonc
{
  "engine": "dragonfly",                 // required
  "name": "session-store",               // required
  "environmentId": "…",                  // required
  "teamId": "…",                         // required; caller must be a member (or admin)
  "costCenterId": "…",                   // required
  "version": "2.2.1",                    // required
  "memoryMb": 8192,                      // required
  "replicas": 2,                         // required
  "tls": true,                           // default false
  "config": {"cache_mode": "true"},      // default {}
  "dragonfly": {                         // required iff engine == dragonfly
    "shards": 4,
    "snapshotCron": "0 */6 * * *",       // "" or absent = no snapshot volume
    "snapshotStorageGb": null,           // optional override of the derived default
    "tieringStorageGb": null             // null or absent = tiering off
  },
  "reason": ""                           // optional note shown on the change request and PR
}
```

The server builds the InstanceSpec: it resolves names from IDs, derives `redis.storageGb` or the snapshot volume size (§6.6), and runs `instancespec.Validate`. It then checks name availability (`409 name_taken`), the Dragonfly licence budget (§13.10), and creates the instance and change request (§3.4.1).

Update body (all fields optional; absent means unchanged):

```jsonc
{
  "version": "8.12.2", "memoryMb": 8192, "replicas": 5, "tls": true,
  "config": {"maxmemory-policy": "allkeys-lfu"},   // replaces the whole map
  "teamId": "…", "costCenterId": "…",
  "dragonfly": {"shards": 8, "snapshotCron": "0 3 * * *"},
  "allowDowngrade": false,              // admin only
  "overwriteManualEdits": false,        // required true when manifestDrift
  "acknowledgeTlsChange": false,        // required true when tls changes
  "reason": ""
}
```

Update outcomes: `409 change_in_progress` if a change request is awaiting merge; `409 manifest_drift`; `412`; `422 not_managed`; `422 validation_failed`; an update that changes nothing returns `200` with the unchanged instance and no change request.

`derived` in the validate response (used by the form's summary panel):

```jsonc
{"cpuMillis": 4000, "memoryMb": 8192, "maxMemoryMb": 6553, "storageGbPerPod": 16, "tieringStorageGbPerPod": null,
 "totalPods": 2, "proxyPods": 0, "vcpus": 8, "mergePolicy": "approval", "namespace": "dragonfly",
 "endpoints": {"primary": "session-store.dragonfly.svc.cluster.local:6379", "readOnly": null}}
```

### 14.5 Metrics response

```jsonc
{
  "from": "2026-12-21T14:00:00Z", "to": "2026-12-21T15:00:00Z", "stepSeconds": 30,
  "timestamps": [1766325600, 1766325630],          // Unix seconds, one per bucket
  "series": {
    "usedMemoryBytes": [123, 456], "usedMemoryBytesMax": [130, 470], "maxMemoryBytes": [...], "rssBytes": [...],
    "connectedClients": [...], "connectedClientsMax": [...], "blockedClients": [...],
    "opsPerSec": [...], "hitRate": [...], "keys": [...],
    "evictedKeysPerSec": [...], "expiredKeysPerSec": [...],
    "netInputBytesPerSec": [...], "netOutputBytesPerSec": [...],
    "cpuCoresUsed": [...], "maxReplicationLagBytes": [...], "connectedReplicas": [...],
    "rejectedConnectionsPerSec": [...], "memFragmentationRatio": [...], "reachable": [1, 0]
  }
}
```

Each series has exactly one entry per timestamp; `null` marks a bucket with no data. `reachable` is the fraction of samples in the bucket that reached the master.

### 14.6 Operations

`Operation`:

```jsonc
{
  "id": "…", "instanceId": "…", "kind": "diagnostic",
  "params": {"diagnostic": "slowlog", "count": 50},
  "status": "succeeded",                       // queued | dispatched | running | succeeded | failed | timed_out
  "errorCode": null, "errorMessage": null,     // errorCode is the lower-case Agent ErrorCode, e.g. "no_master"
  "result": { /* §11.8 shapes */ },
  "progress": [{"at": "…", "message": "2/3 pods restarted"}],
  "requestedBy": {"id": "…", "email": "…", "name": "…"},
  "createdAt": "…", "startedAt": "…", "finishedAt": "…", "deadline": "…"
}
```

| Method and path | Description |
|---|---|
| `POST /instances/{id}/operations` | Body `{"kind", "params", "confirmName"}`. `kind` is `restart`, `flush`, `diagnostic` or `rotate_credentials` (`reveal_credentials` has its own endpoint). `confirmName` is required and must equal the instance name for `flush` and `rotate_credentials`, and for `restart` in a production environment. `202` `Operation`. |
| `GET /operations/{id}?wait=<seconds>` | The operation. With `wait` (1 to 30), the server holds the request until the operation is terminal or the wait elapses, then returns the current state. Used by the CLI and as the UI's fallback when SSE is unavailable. |
| `GET /instances/{id}/operations` | Paged history. Filters: `kind`, `status`. |

`params` by kind: `flush` → `{"db": 0}` or `{}`; `diagnostic` → `{"diagnostic": "<kind>", "pod": "<optional>", …kind-specific (count, event, container, tailLines, previous)}`; others `{}`.

### 14.7 Change requests

`ChangeRequest`:

```jsonc
{
  "id": "…", "instance": {"id": "…", "name": "orders-cache", "engine": "redis"},
  "type": "update", "source": "portal", "status": "awaiting_approval", "mergePolicy": "approval",
  "requestedBy": {"id": "…", "email": "…", "name": "…"}, "reason": "",
  "diff": [{"field": "memoryMb", "from": 4096, "to": 8192}],     // for create: every field with from = null
  "specBefore": { /* InstanceSpec or null */ }, "specAfter": { /* InstanceSpec or null */ },
  "pullRequest": {"id": 412, "url": "https://bitbucket.example.com/projects/OPS/repos/fleet/pull-requests/412"}, // or null
  "approval": {"source": "portal", "by": "admin@example.com", "at": "…"},   // or null
  "mergeBlockedReason": null, "error": null,
  "applyDelayed": false,                        // merged for longer than gitops.applyWarningAfter without evidence
  "permissions": {"approve": true, "reject": true, "cancel": true, "retry": false},
  "createdAt": "…", "updatedAt": "…", "mergedAt": null, "appliedAt": null
}
```

| Method and path | Description |
|---|---|
| `GET /change-requests` | Paged. Filters: `status` (repeatable), `instanceId`, `teamId`, `environmentId`, `requestedByMe` (bool), `needsApproval` (bool: status `awaiting_approval` and not yet approved). Sort: `-createdAt` (default). |
| `GET /change-requests/{id}` | One change request. |
| `POST /change-requests/{id}/approve` | Admin. Body `{"comment": ""}`. `200` `ChangeRequest`. `409 invalid_state` unless `awaiting_approval`. |
| `POST /change-requests/{id}/reject` | Admin. Body `{"comment": "<required>"}`. `200`. |
| `POST /change-requests/{id}/cancel` | Requester, team owner or admin; only before merge. `200`. |
| `POST /change-requests/{id}/retry` | For a `failed` change request: creates a new one with the same `specAfter` against current state. `202` with the new `ChangeRequest`. |

### 14.8 Teams

| Method and path | Auth | Description |
|---|---|---|
| `GET /teams` | any | Teams the caller belongs to; admins get all (`?all=true` is implied for admins). Each: `id`, `slug`, `name`, `defaultCostCenter`, `active`, `memberCount`, `instanceCount`, `myRole`. |
| `POST /teams` | admin | Body `{"slug", "name", "defaultCostCenterId"}`. |
| `GET /teams/{id}` | member | Team with `members: [{"userId", "email", "name", "role", "pending"}]`. `pending` is true for a user who has never logged in. |
| `PATCH /teams/{id}` | admin | `name`, `defaultCostCenterId`, `active`. The slug is immutable (it is a pod label). |
| `POST /teams/{id}/members` | owner, admin | Body `{"email", "role"}`. Creates a placeholder user if the e-mail is unknown (§13.3.3). Idempotent. |
| `PATCH /teams/{id}/members/{userId}` | owner, admin | Body `{"role"}`. |
| `DELETE /teams/{id}/members/{userId}` | owner, admin | A team's last owner can be removed only by an admin (`409 invalid_state` otherwise). |

A team with live instances cannot be deactivated (`409 invalid_state`).

### 14.9 Administration

All under `/admin`, all require platform admin.

| Resource | Endpoints | Notes |
|---|---|---|
| Clusters | `GET /admin/clusters`, `POST`, `GET /{id}`, `PATCH /{id}`, `DELETE /{id}` | Includes connection state, agent and Kubernetes versions, capabilities, instance counts. Delete is refused while the cluster has an environment or live managed instances. |
| Cluster tokens | `GET /admin/clusters/{id}/tokens`, `POST`, `DELETE /{tokenId}` | `POST` body `{"description"}`; the response is the **only** time `token` is returned. `DELETE` revokes. |
| Environments | `GET /admin/environments`, `POST`, `GET /{id}`, `PUT /{id}` | Full `settings` document (§6.12), validated server-side. An environment cannot be deleted, only set inactive (existing instances keep working; new provisioning is blocked). |
| Versions | `GET /admin/versions`, `POST`, `PATCH /{id}` | Includes `image` and `countsTowardVcpuLimit`. Versions are never deleted; set `disabled`. Setting `isDefault` clears it on the engine's other versions in the same transaction. |
| Cost centers | `GET /admin/cost-centers`, `POST`, `PATCH /{id}` | Code is immutable. |
| Config keys | `GET /admin/config-keys`, `POST`, `PATCH /{id}` | A key on the hard deny-list (§6.8) is rejected with `422`. |
| Users | `GET /admin/users`, `PATCH /admin/users/{id}` | `PATCH` body `{"isAdmin"}`. An admin cannot remove their own admin flag. |
| Audit | `GET /admin/audit` | Paged. Filters: `actor` (e-mail substring), `action`, `targetType`, `instanceId`, `teamId`, `outcome`, `from`, `to`. |
| Fleet repo | `GET /admin/gitops/status` | `{"provider", "repository", "branch", "head", "indexedCommit", "indexedAt", "lastError", "lastSuccessfulPushAt", "webhookEnabled", "lastWebhookAt"}` and unresolved indexer warnings. |
| Fleet repo | `POST /admin/gitops/reindex`, `POST /admin/gitops/warnings/{id}/resolve` | |
| Dragonfly licence | `GET /admin/dragonfly-license` | §13.10. |

### 14.10 Event stream

`GET /api/v1/events` (§13.13). Each message:

```
event: instance.updated
data: {"id":"0195f2c4-79ff-7d21-8a44-51b7e0c3d210"}
```

---

## 15. Portal frontend

### 15.1 Stack and build

React 19 + TypeScript 6 + Vite 8 + MUI 9 (PROJECT.md style items 1 to 3), with the versions pinned in §5.3.

- `web/` is a standalone npm project. `npm run dev` starts Vite on port 5173 with a proxy for `/api`, `/auth` and `/webhooks` to `http://localhost:8080`, so cookies are same-origin in development.
- `npm run build` runs `tsc --noEmit` then `vite build` into `web/dist`, which the Portal binary embeds (§13.15).
- `npm run generate` runs `@hey-api/openapi-ts` against `../api/openapi/portal.yaml` into `src/api/generated/`. Generated code is committed and checked by `make verify-generate`.
- TypeScript: `strict`, `noUncheckedIndexedAccess`, `exactOptionalPropertyTypes`, `verbatimModuleSyntax`. Path alias `@/*` → `src/*` (`resolve.tsconfigPaths` in Vite).

### 15.2 Project structure

```
web/src/
├── main.tsx                     Providers: QueryClient, Theme, Session, EventStream, Router
├── app/
│   ├── router.tsx               Route table (createBrowserRouter), lazy route modules
│   ├── AppShell.tsx             Top bar, navigation drawer, <Outlet/>
│   ├── queryClient.ts           TanStack Query defaults
│   ├── theme/                   theme.ts, ColorModeToggle.tsx
│   ├── session/                 SessionProvider.tsx, useSession.ts, RequireAdmin.tsx
│   ├── events/                  EventStreamProvider.tsx (SSE → query invalidation)
│   └── errors/                  ErrorBoundary.tsx, RouteErrorPage.tsx, apiError.ts
├── api/
│   ├── generated/               @hey-api/openapi-ts output (never edited by hand)
│   ├── client.ts                Fetch configuration: credentials, CSRF header, error mapping
│   └── queryKeys.ts             Central query-key factory
├── features/
│   ├── instances/
│   │   ├── list/                InstancesPage.tsx, InstancesTable.tsx, InstanceFilters.tsx
│   │   ├── provision/           ProvisionPage.tsx, EnginePicker.tsx, RedisFields.tsx, DragonflyFields.tsx,
│   │   │                        ConfigEditor.tsx, ProvisionSummary.tsx, provisionSchema.ts
│   │   ├── detail/              InstanceDetailPage.tsx, InstanceHeader.tsx, tabs/{Overview,Metrics,Diagnostics,
│   │   │                        Configuration,Activity}Tab.tsx, ConnectionCard.tsx, CredentialsCard.tsx,
│   │   │                        TopologyCard.tsx, DangerZone.tsx
│   │   ├── edit/                EditInstanceDialog.tsx, editSchema.ts
│   │   └── hooks/               useInstance.ts, useInstances.ts, useInstanceMetrics.ts, ...
│   ├── operations/              RestartDialog.tsx, FlushDialog.tsx, RotateDialog.tsx, OperationProgress.tsx,
│   │                            diagnostics/{InfoView,SlowlogView,LatencyView,MemoryView,ClientsView,
│   │                            ConfigView,SentinelView,PingView,EventsView,LogsView}.tsx
│   ├── changes/                 ChangeRequestsPage.tsx, ChangeRequestPage.tsx, SpecDiff.tsx, ApprovalActions.tsx
│   ├── teams/                   TeamsPage.tsx, TeamPage.tsx, AddMemberDialog.tsx
│   └── admin/                   clusters/, environments/, versions/, costCenters/, configKeys/, users/,
│                                audit/, fleetRepo/, license/
├── components/                  Shared presentational components (15.5)
├── lib/                         format.ts, cron.ts, time.ts
└── test/                        setup.ts, server.ts (MSW), handlers/, renderWithProviders.tsx, fixtures/
```

Conventions:

1. One React component per file; the file is named after the component (`InstancesTable.tsx`). A component with logic has a colocated `InstancesTable.test.tsx`. Hooks are `useThing.ts` with `useThing.test.ts`.
2. Named exports only. Route modules are the exception: they default-export for `lazy`.
3. Feature folders do not import from each other except through a feature's `index.ts`. `components/` and `lib/` import from no feature.
4. Components are function components with explicit prop types. No `any`; `unknown` plus narrowing at boundaries.
5. Server state lives only in TanStack Query. There is no global client-state library; UI state is local, URL state lives in the URL (filters, tabs, ranges).
6. Every exported component, hook and function has a TSDoc comment stating its purpose (PROJECT.md style item 6).
7. Styling uses the `sx` prop and theme tokens. No inline hex colours or pixel literals outside `theme.ts`. MUI 9 specifics: `Grid` uses `size={{ xs: 12, md: 6 }}` (no `item`), system props are removed from `Box`/`Stack`/`Typography` (use `sx`), and `slots`/`slotProps` replace `components`/`componentsProps`.

### 15.3 Theme

`app/theme/theme.ts` builds one theme with CSS variables and both colour schemes:

```ts
export const theme = createTheme({
  cssVariables: { colorSchemeSelector: 'class' },
  colorSchemes: { light: { palette: lightPalette }, dark: { palette: darkPalette } },
  shape: { borderRadius: 10 },
  typography: { fontFamily: '"Inter Variable", system-ui, sans-serif', /* scale below */ },
  components: { /* defaults below */ },
});
```

| Token | Light | Dark |
|---|---|---|
| `primary.main` | `#3D5AFE` | `#8C9EFF` |
| `secondary.main` | `#00897B` | `#4DB6AC` |
| `background.default` | `#F6F7F9` | `#0F1115` |
| `background.paper` | `#FFFFFF` | `#171A21` |
| `divider` | `rgba(15,17,21,0.10)` | `rgba(255,255,255,0.10)` |

- Fonts: `@fontsource-variable/inter` for UI text, `@fontsource-variable/jetbrains-mono` for hosts, ports, commands and code (self-hosted; the CSP forbids external fonts).
- Type scale: page title `h5` 600; card title `subtitle1` 600; body `body2`; table cells `body2`; captions `caption` with `text.secondary`.
- Spacing unit 8 px. Page gutters 24 px (16 px below `md`). Content max width 1440 px.
- Component defaults: `Card` `variant="outlined"`; `Button` `disableElevation`, `textTransform: 'none'`; `TextField` `size="small"`, `variant="outlined"`; `Chip` `size="small"`; `Tooltip` `arrow`; `Dialog` `fullWidth`, `maxWidth="sm"`.
- Colour mode: `InitColorSchemeScript` in `index.html` (prevents a flash), a toggle in the top bar using `useColorScheme()`, default `system`.

**Status colours** (one mapping in `components/StatusChip.tsx`, used everywhere):

| Instance status | Colour | Icon |
|---|---|---|
| `ready` | success | check circle |
| `requested`, `provisioning`, `updating`, `deleting` | info | progress spinner |
| `degraded`, `missing` | warning | warning |
| `failed`, `rejected` | error | error |
| `deleted` | default | block |

Status is never conveyed by colour alone: every chip has an icon and a text label.

### 15.4 Routes

All routes require a session. `SessionProvider` calls `GET /api/v1/me`; on `401` it redirects the browser to `/auth/login?returnTo=<current path>`.

| Path | Page | Access |
|---|---|---|
| `/` | Redirect to `/instances` | all |
| `/instances` | Instances list | all |
| `/instances/new` | Provision | all (needs a team) |
| `/instances/:id` | Instance detail; tab in `?tab=overview\|metrics\|diagnostics\|configuration\|activity` | team |
| `/changes` | Change requests | all |
| `/changes/:id` | Change request detail | team |
| `/teams`, `/teams/:id` | Teams, team members | member |
| `/admin/clusters`, `/admin/clusters/:id` | Clusters and tokens | admin |
| `/admin/environments`, `/admin/environments/:id` | Environments | admin |
| `/admin/versions`, `/admin/cost-centers`, `/admin/config-keys`, `/admin/users` | Catalog and users | admin |
| `/admin/audit` | Audit log | admin |
| `/admin/fleet-repo` | GitOps status and indexer warnings | admin |
| `/admin/license` | Dragonfly licence usage | admin |
| `*` | Not found | |

Navigation drawer (permanent ≥ `lg`, temporary below): **Instances**, **Changes** (badge: count needing the caller's approval, admins only), **Teams**; an **Administration** group visible to admins. Top bar: product name, global "Provision" button, colour-mode toggle, user menu (name, e-mail, sign out).

### 15.5 Shared components

| Component | Purpose |
|---|---|
| `PageHeader` | Title, optional breadcrumbs, right-aligned actions |
| `StatusChip` | Instance, change request and operation status (15.3) |
| `EngineIcon`, `EngineLabel` | Redis and Dragonfly marks with accessible names |
| `ManagedBadge` | "Unmanaged" outlined chip with an explanatory tooltip |
| `StaleBadge` | "Stale since …" when `stale` is true |
| `CopyField` | Read-only monospace value with a copy button and "Copied" feedback |
| `SecretField` | Masked value with reveal, copy and auto-hide after 30 seconds |
| `ConfirmDialog` | Simple confirmation |
| `TypedConfirmDialog` | Destructive confirmation: the action button is enabled only when the user types the instance name |
| `KeyValueGrid` | Definition-list layout for detail cards |
| `RelativeTime` | "3 minutes ago" with the absolute UTC time in a tooltip |
| `EmptyState` | Icon, message and optional call to action |
| `QueryBoundary` | Renders loading skeleton, error state with retry, or children for a query |
| `CodeBlock` | Monospace block with copy, optional wrapping |
| `DataTable` | Thin wrapper over the community `DataGrid` configured for server-side pagination and sorting |
| `TimeSeriesChart` | Wrapper over MUI X `LineChart` with shared axis formatting, null gaps and a common tooltip |
| `useNotify` + `Notifier` | Snackbar queue for success and error toasts |

### 15.6 Data-grid constraints

Only the MIT-licensed community `DataGrid` is used. Therefore: server-side pagination with page sizes 25, 50, 100 (`paginationMode="server"`); server-side single-column sorting (`sortingMode="server"`); filtering is done with the page's own filter controls and query parameters, not the grid's filter panel (`disableColumnFilter`). No column pinning, row grouping, tree data or Excel export.

### 15.7 Pages

Every page handles four states explicitly: loading (skeletons shaped like the content, not spinners), empty, error (message plus retry), and populated.

#### 15.7.1 Instances list (`/instances`)

- **Filters** (above the table, reflected in the URL): search by name (debounced 300 ms), Engine, Environment, Team, Status (multi-select), "Show unmanaged" switch (default on), "Show deleted" switch (default off).
- **Columns**: Name (link; engine icon; `ManagedBadge` when unmanaged), Status (`StatusChip`, `StaleBadge`), Environment (chip; a "PROD" accent when production), Team, Version, Memory, Replicas (`ready/desired`), Pending change (chip linking to the change request), Created.
- **Empty state**: "No instances yet" with a Provision button; when filters are active, "No instances match these filters" with Clear filters.
- Rows update live through the event stream (15.8).

#### 15.7.2 Provision (`/instances/new`)

A single page with the form on the left (8 of 12 columns) and a sticky summary on the right (4 columns).

1. **Engine**: two selectable cards, Redis ("Sentinel high availability, primary on 6379, read replicas on 6380") and Dragonfly ("Multi-threaded, Redis-compatible"). `?engine=` preselects.
2. **Basics**: Name (helper text states the rules; validated on blur and by the server), Environment (select; shows the production accent and the merge policy as helper text: "Changes are applied automatically" or "Changes need approval by Platform Engineering"), Team (select of the caller's teams; preselected when there is exactly one), Cost Center (select; preselected from the team's default).
3. **Sizing**: Version (select; default preselected; deprecated versions are not offered; `licenseNote` shown as helper text), Memory (slider plus numeric input, bounds and step from the environment; displayed in MiB or GiB), Replicas (toggle button group of the environment's allowed values). Dragonfly also: Shards (numeric stepper 1 to `maxShards`; helper text "CPU cores and threads per pod"; an inline error when memory is below the per-shard minimum).
4. **Durability** (Dragonfly only): Snapshot schedule (text field for a cron expression with a human-readable preview such as "Every 6 hours"; presets: Off, Hourly, Every 6 hours, Daily at 03:00; helper text when off: "Snapshots cannot be enabled later without recreating the instance"). Tiering switch (shown only when the environment enables it) with a Tiering storage (GiB) field defaulting to four times memory.
5. **Security**: TLS switch (disabled with an explanation when the environment has no issuer). Read-only note: "A password is generated automatically" and, when the environment has Key Vault, "and published to Azure Key Vault as `<prefix><name>`".
6. **Advanced configuration** (collapsed): `ConfigEditor`, a list of rows, each a key chosen from the allow-list (autocomplete with descriptions) and a typed value control (select for enum, switch for bool, number field with min and max for int, text field with pattern for string). A key can be added once.
7. **Reason** (optional multi-line text): "Shown to reviewers".

**Summary panel**: derived values from `POST /instances/validate` (debounced 400 ms after any change): pods, CPU, memory per pod, `maxmemory` (Redis), storage per pod, total footprint (pods × resources), the endpoints clients will use, and what happens next ("A pull request will be opened and merged automatically" or "…and must be approved before it is applied"). Warnings from the server appear here.

**Submit** ("Provision instance") is disabled while the last validation reports errors. On `202`, navigate to the instance detail page, where the provisioning timeline is visible. Field errors from the server are mapped onto fields by their `field` path; errors without a matching field appear in an alert above the button.

#### 15.7.3 Instance detail (`/instances/:id`)

**Header**: engine icon, name, `StatusChip`, `StaleBadge`, environment chip, team, `ManagedBadge`. Actions on the right, each shown only when `permissions` allows: **Restart**, **Flush**, **Edit** (managed), overflow menu with **Rotate password** (managed), **Open in Grafana** (when linked), **Delete** (managed).

**Banners** (below the header, most important first, at most two shown):

- Open change request: its type and status, a link to it, the PR link, and for admins the Approve/Reject buttons.
- `manifestDrift`: "This instance's manifest was edited outside Nanaki. The next change made here will overwrite those edits."
- Rollout stalled: the stall message.
- `missing`: "The resource is in Git but not in the cluster. Argo CD should recreate it."
- Password rotation grace period: "The previous password stops working after <time>."

**Tabs**

*Overview*
- **Status card**: status, message, conditions (each with status icon, reason, message, relative transition time), observed-at time.
- **Provisioning timeline** (only until first ready): steps Requested → Pull request opened → Approved (approval environments) → Merged → Synced to cluster → Pods starting → Ready, each with a state and timestamp, driven by the change request and instance status.
- **Connection card**: primary endpoint and (Redis) read-only endpoint as `CopyField`s; TLS state with certificate expiry and a "Download CA certificate" button when `caPem` is present; Key Vault secret name and sync state; a ready-to-paste `redis-cli` command and a connection URL template with the password shown as `<password>`.
- **Credentials card**: `SecretField` for the password. "Reveal" calls the reveal endpoint, holds the value in component state only (never in the query cache), and clears it after 30 seconds or on unmount. Text: "Reveals are recorded in the audit log." Shows password version and last rotation time.
- **Topology card**: a table of pods grouped by component: name, role chip (master highlighted), ready, restarts, node, age, up-to-date, waiting reason. During a rollout a progress line shows the current step.
- **Resources card**: version, memory, `maxmemory` or shards, replicas, storage, snapshot schedule, tiering.

*Metrics*
- Range toggle (1h, 6h, 24h, 7d; in the URL). Auto-refresh every 30 seconds for 1h, every 5 minutes otherwise.
- A responsive grid of `TimeSeriesChart`s: Memory (used, RSS, limit line), Operations per second, Connected clients, Hit rate (%), Keys, Evictions and expirations per second, Network in/out, CPU cores used, Replication lag (bytes), Rejected connections per second. Gaps are shown as gaps. A shaded band marks buckets where the master was unreachable.
- "Open in Grafana" when linked. Empty state for instances with no samples yet.

*Diagnostics*
- A vertical list of diagnostic kinds supported for this instance (from `/capabilities`); unsupported ones are hidden, except Latency on Dragonfly, which is shown disabled with the explanation from §6.11.
- Selecting a kind shows its parameters (pod selector where applicable; count for slowlog; container, lines and "previous container" for logs) and a **Run** button. Running creates an operation and shows `OperationProgress` until it finishes, then the kind's view:
  - *Info*: searchable accordion of sections, key/value tables, a "raw" toggle.
  - *Slowlog*: table (time, duration, command, client), sortable client-side by duration.
  - *Latency*: latest events table, doctor report as `CodeBlock`, optional history chart.
  - *Memory*: key/value tree; doctor report (Redis).
  - *Clients*: table with client-side search; total count.
  - *Config*: searchable key/value table.
  - *Sentinel*: master summary, replicas table, sentinels table, quorum indicator.
  - *Ping*: per-pod reachability and latency.
  - *Events*: table with type, reason, object, message, count, last seen; warnings highlighted.
  - *Logs*: monospace viewer with wrap toggle, copy, download; a note when truncated.
- Results are kept for the session in the query cache keyed by operation ID; a "History" drawer lists recent diagnostic operations for the instance.

*Configuration* (managed only; for unmanaged instances the tab explains that the instance is read-only here and where its definition lives if known)
- Read-only rendering of the desired spec, grouped as in the provision form, with an **Edit** button opening `EditInstanceDialog`.
- `EditInstanceDialog`: the provision form's Sizing, Durability, Security, Advanced and Reason sections plus Team and Cost Center, prefilled; immutable fields are shown disabled with the reason (§6.7). A "What will happen" panel lists consequences computed client-side from the changed fields: "Pods will be replaced one at a time", "Storage will be expanded from 8 GiB to 16 GiB", "Clients must switch to TLS" (with a required acknowledgement checkbox), "Manual edits will be overwritten" (required checkbox when `manifestDrift`). Submit sends `PUT` with `If-Match`; on `412` the dialog offers to reload.
- Fleet repo path and a link to the file in Bitbucket.

*Activity*
- Paged timeline from `/instances/{id}/activity`: icon by type, summary, actor, relative time; change requests and operations link to their detail.

**Dialogs**

| Dialog | Content | Confirmation |
|---|---|---|
| Restart | What will happen for this engine and replica count (rolling, one failover; or downtime when Dragonfly has one replica) | Simple confirm; typed name in production |
| Flush | Scope: all databases, or a database index. Warning that data is permanently removed. | Typed name, always |
| Rotate password | Engine-specific explanation (§8.9): Redis grace period; Dragonfly immediate cut-over. Key Vault note. | Typed name |
| Delete | Data and volumes are destroyed; the name becomes available again; in approval environments the delete needs approval. | Typed name |

After confirmation, mutating dialogs switch to `OperationProgress`: status, progress messages as they arrive, elapsed time, and the final result or error with its code. The dialog can be closed while the operation continues; the header shows a small "Restart in progress" indicator linked to it.

#### 15.7.4 Change requests (`/changes`, `/changes/:id`)

- List: filters Status, Environment, Team, "Requested by me", and for admins "Needs approval" (default on when the admin has pending items). Columns: Instance, Type, Status, Environment, Requested by, Created, Pull request (external link).
- Detail: header (type, instance link, status); `SpecDiff` (a table of changed fields with before and after; whole spec for create; a destructive warning for delete); the timeline of transitions; the PR link; `mergeBlockedReason` and `error` in alerts; a warning when `applyDelayed`; `ApprovalActions` (Approve with optional comment; Reject with required comment; Cancel; Retry) according to `permissions`.

#### 15.7.5 Teams

- List of the caller's teams (all teams for admins) with member and instance counts; admins can create a team.
- Team page: details, members table (name, e-mail, role, pending), add member by e-mail with role, change role, remove. Owners and admins see the controls.

#### 15.7.6 Administration

Plain CRUD pages built from the same pieces (table, create/edit dialog, zod-validated form):

- **Clusters**: table with connection state (connected chip, last heartbeat, agent version, Kubernetes version, capabilities), instance counts. Detail: tokens table (description, created, last used, revoked) and "Create token", which shows the token once in a dialog with a copy button, the exact `kubectl create secret` command for the Agent, and an explicit "I have stored this token" confirmation before it closes.
- **Environments**: table (name, cluster, merge policy, production). Editor: a structured form covering every field of §6.12 grouped into General, Network policy, TLS, Key Vault, Scheduling, Redis, Dragonfly; plus an "Edit as JSON" toggle for the whole settings document. A notice explains that changes apply to future renders only.
- **Versions**: per engine; status, default, image, licence note, "counts toward vCPU limit".
- **Cost centers**, **Config keys** (with the Dragonfly flag warning of §6.8), **Users** (admin toggle).
- **Audit**: filterable table; a row expands to show `details` as formatted JSON.
- **Fleet repo**: status card from `/admin/gitops/status`, "Re-index now", indexer warnings with Resolve.
- **Licence**: used versus limit as a progress bar, and the table of contributing instances.

### 15.8 Data fetching

- **Query keys** come only from `api/queryKeys.ts` (`queryKeys.instances.list(filters)`, `queryKeys.instances.detail(id)`, `queryKeys.changes.detail(id)`, ...).
- **Defaults**: `staleTime` 30 s, `gcTime` 5 min, `retry` once for idempotent reads, `refetchOnWindowFocus` true. Catalog queries use `staleTime` 5 min.
- **Live updates**: `EventStreamProvider` opens one `EventSource('/api/v1/events')` for the app. On `instance.updated` it invalidates that instance's detail query and all instance list queries; likewise for `change_request.updated`, `operation.updated`, `cluster.updated`. On `resync` or on reconnect it invalidates everything. While the stream is disconnected, list and detail queries fall back to `refetchInterval` 15 s.
- **Operations**: after creating one, the UI watches `queryKeys.operations.detail(id)`, refreshed by events, with `GET /operations/{id}?wait=20` as a fallback loop when the stream is down.
- **Mutations** invalidate the affected keys on success and show a toast. There are no optimistic updates: state changes here are asynchronous and the server is the authority.
- **API client** (`api/client.ts`): `credentials: 'same-origin'`; adds `X-CSRF-Token` from the session context on unsafe methods; turns non-2xx responses into `ApiError { status, code, message, fields, requestId }`; on `401` triggers the login redirect once.
- **Secrets**: the reveal response is never placed in the query cache (`useMutation`, result kept in local state).

### 15.9 Forms and validation

`react-hook-form` with `zod` resolvers. `provisionSchema.ts` and `editSchema.ts` build their schemas from the selected environment's bounds and the config-key catalog, mirroring §6.5 so most errors appear instantly. The server remains authoritative: `POST /instances/validate` runs on every debounced change, and its field errors override client results. Error text is rendered next to the field and linked with `aria-describedby`.

### 15.10 Accessibility and responsiveness

- WCAG 2.1 AA: text contrast ≥ 4.5:1 in both colour schemes (checked for the palette in 15.3), visible focus rings, full keyboard operation including dialogs, tabs and the data grid, labelled icon buttons, `aria-live="polite"` for toasts and operation progress.
- Layout targets ≥ 1280 px wide and remains usable down to 768 px: the provision summary moves below the form, detail cards stack, tables scroll horizontally.
- User-visible text is English and lives next to the component that renders it. No internationalisation framework in v1.

### 15.11 Frontend testing

- **Unit and component** (Vitest + Testing Library + MSW): every form (validation, server-error mapping, submit payload), `StatusChip` mapping, `SpecDiff`, `TypedConfirmDialog`, `SecretField` auto-hide, each diagnostics view with fixture results, `EventStreamProvider` invalidation logic.
- **End to end** (Playwright, against the local dev stack of §19.6): sign in; provision Redis and reach ready; reveal credentials; run a diagnostic; edit memory and see the change request; approve as admin; restart; delete with typed confirmation.
- `npm run lint` (ESLint flat config with `typescript-eslint` strict type-checked rules, `react-hooks`, `react-refresh`) and `npm run typecheck` run in `make lint`.

---

## 16. CLI

Binary `nanaki`, built from `cmd/cli`, implemented in `internal/cli` with cobra (D-14). It is a thin client over the REST API with the same permissions as the user in the UI.

### 16.1 Authentication and configuration

- `nanaki login --server https://nanaki.example.com`: fetches `GET /api/v1/auth/config`, runs the OAuth 2.0 device authorization flow against Keycloak with the public client `cliClientId` (`oauth2.Config.DeviceAuth`, then `DeviceAccessToken`), prints the verification URL and code, and stores the tokens.
- Tokens are refreshed automatically with the refresh token (`oauth2.TokenSource`). When refresh fails the CLI says `Session expired. Run "nanaki login".` and exits with code 4.
- Files (created with mode `0600` in a `0700` directory): `$XDG_CONFIG_HOME/nanaki/config.yaml` (`currentContext`, `contexts: [{name, server}]`) and `$XDG_CONFIG_HOME/nanaki/credentials.json` (tokens per context). Defaults to `~/.config/nanaki`.
- Environment overrides: `NANAKI_SERVER`, `NANAKI_TOKEN` (a pre-obtained access token, for CI), `NANAKI_CONTEXT`.
- The API client is generated by oapi-codegen (`client: true`, `models: true`) from `api/openapi/portal.yaml` into `internal/cli/apiclient` (generated).

### 16.2 Commands

Instances are addressed as `<environment>/<name>` or by ID. `<name>` alone is accepted when it is unique among the caller's visible instances.

| Command | Description |
|---|---|
| `nanaki login`, `logout`, `whoami` | Session management; `whoami` prints user, teams and roles. |
| `nanaki context list\|use <name>` | Switch between Portal servers. |
| `nanaki env list` | Environments with merge policy and per-engine bounds. |
| `nanaki version list [--engine]` | Selectable versions. (`nanaki --version` prints the CLI build.) |
| `nanaki instance list [--engine] [--env] [--team] [--status] [--unmanaged]` | Table of instances. Alias `nanaki ls`. |
| `nanaki instance get <ref>` | Detail: status, endpoints, pods, conditions, pending change. |
| `nanaki instance create redis --name --env --team --cost-center --version --memory 4Gi --replicas 3 [--tls] [--config k=v ...] [--reason] [--wait]` | Provision Redis. `--memory` accepts `Mi`/`Gi` suffixes. |
| `nanaki instance create dragonfly ... --shards 4 [--snapshot-cron "0 */6 * * *"] [--tiering-storage 64Gi]` | Provision Dragonfly. |
| `nanaki instance update <ref> [--version] [--memory] [--replicas] [--tls=true\|false] [--config k=v] [--unset-config k] [--shards] [--snapshot-cron] [--team] [--cost-center] [--yes] [--wait]` | Change spec. Reads the current spec, applies the flags, sends `PUT` with `If-Match`. Prints the diff and asks for confirmation unless `--yes`. |
| `nanaki instance delete <ref> [--yes] [--wait]` | Asks the user to type the name unless `--yes`. |
| `nanaki instance restart <ref> [--yes] [--wait]` | |
| `nanaki instance flush <ref> [--db N] [--yes]` | Typed confirmation unless `--yes`. Waits for the result. |
| `nanaki instance rotate-password <ref> [--yes]` | |
| `nanaki instance credentials <ref> [--field password\|username\|url]` | Reveals credentials. Prints only the requested field when `--field` is given, for use in scripts. |
| `nanaki instance diagnose <ref> <kind> [--pod] [--count] [--event] [--container] [--tail] [--previous]` | Runs a diagnostic and prints a formatted result (`-o json` for raw). |
| `nanaki instance metrics <ref> [--range 1h]` | Latest values and min/avg/max over the range per metric. |
| `nanaki change list [--status] [--mine]`, `nanaki change get <id>`, `nanaki change cancel <id>` | Change requests. |
| `nanaki operation get <id> [--wait]` | Operation status and result. |
| `nanaki completion bash\|zsh\|fish\|powershell` | Shell completion. |

### 16.3 Behaviour

- **Output**: `-o table` (default, aligned columns, colour only on a TTY and unless `--no-color` or `NO_COLOR`), `-o json`, `-o yaml`. JSON and YAML print the API response objects unchanged.
- **`--wait`** follows the created change request and instance until `ready` (create, update), `deleted` (delete) or a terminal operation status, printing one progress line per state change. `--timeout` (default 20 m). Without `--wait` the command prints the change request or operation ID and exits.
- **Exit codes**: 0 success; 1 generic error; 2 usage error; 3 not found; 4 authentication or authorisation failure; 5 validation failed (field errors printed one per line); 6 wait timed out; 7 the awaited change or operation failed.
- **Errors** print the API `message`, field errors, and the request ID on stderr. `--debug` logs HTTP requests without `Authorization` headers or credential values.
- The CLI performs no validation of its own beyond flag syntax; it relies on `POST /instances/validate` semantics by letting the server reject, so rules exist in one place.

---

## 17. Security

### 17.1 What is being protected

| Asset | Worst case if compromised |
|---|---|
| Instance data | Read, modified or destroyed (flush, delete) |
| Instance passwords | Unauthorised access to instance data |
| Fleet repo write access | Arbitrary manifests deployed to clusters, within what Argo CD allows |
| Portal database | Disclosure of inventory, audit trail and session hashes; loss of history |
| Cluster agent token | A rogue agent impersonating a cluster: false status, and receipt of commands meant for it |

### 17.2 Trust relationships, stated plainly

- **A compromised Portal** can issue any command the protocol defines to any cluster: restart, flush, diagnostics, rotate, and reveal (it chooses the key the result is sealed to). It can also push to the fleet repo. It **cannot** run arbitrary commands or arbitrary Kubernetes API calls: the Agent implements a closed set of commands with validated parameters, and there is no "exec" or "apply" command. Deployments are limited by the Argo CD project (17.6).
- **A compromised Agent** can read Secrets in its watched namespaces, restart workloads through the three annotation patches, and send false status. It cannot write Secrets, change specs, or write to Git.
- **A compromised Controller** can read and write Secrets and workloads in its watched namespaces and write to the configured Key Vault.
- **A stolen agent token** lets an attacker connect as that cluster. The legitimate Agent is superseded and logs it; the Portal shows the session change in the audit log (`cluster.session_replaced` with both session IDs and peer addresses). Tokens can be revoked individually.

### 17.3 Where secrets live

| Secret | Stored | Never stored |
|---|---|---|
| Instance password | Kubernetes Secret `<name>-credentials`; Azure Key Vault (if configured) | Git, PostgreSQL, logs, audit, events |
| Revealed password in transit | Sealed box in `operations.sealed_result` for at most 60 seconds; plaintext only in Agent memory, one Portal replica's memory, and the HTTPS response | Browser storage, query cache |
| TLS private keys | Kubernetes Secrets (`<name>-tls`, `<name>-proxy-tls`) | Anywhere else |
| Agent token | Kubernetes Secret in `nanaki-system`; SHA-256 in `cluster_tokens` | Portal logs; plaintext in the database |
| Session cookie value | Browser cookie; SHA-256 in `sessions` | Plaintext in the database |
| OIDC client secret, Bitbucket token, webhook secret, DB URL | Kubernetes Secret mounted as files into the Portal | ConfigMaps, logs |

Types holding secret values redact themselves as `[REDACTED]` in every formatting and encoding path (§4.2.7 rule 9). A unit test per such type asserts that the value appears in none of: `fmt.Sprintf("%v %+v %#v %s", v, v, v, v)`, `json.Marshal(v)`, and the output of a zap logger (captured with `zaptest/observer` and with a JSON encoder writing to a buffer) given `zap.Any`, `zap.Stringer` and `zap.Reflect` fields holding it.

### 17.4 The Agent's access to Secrets

The Agent needs `get` on Secrets to authenticate to Redis and to serve reveal. Mitigations, all in v1:

1. `get` only. No `list`, no `watch`: the Agent must already know a Secret's name, which it derives from an instance it has discovered.
2. Secrets are never cached; they are read per use and dropped.
3. `watchNamespaces` narrows the grant from a ClusterRole to Roles in named namespaces. Clusters that do not need discovery of unmanaged instances **SHOULD** set it to the two engine namespaces only.
4. The Agent accepts no inbound connections, and the only way to make it read a Secret is a Portal command naming an existing instance.
5. Kubernetes audit logging records every Secret read by the Agent's ServiceAccount.

### 17.5 Input handling

- Every user-supplied value that reaches a manifest passes `instancespec.Validate`. Names, team slugs and cost-center codes are constrained by regular expressions that make them safe as Kubernetes names and label values.
- Manifests are built from typed structs and serialised by a YAML library. There is no string templating of YAML anywhere in Nanaki's own code, so there is no manifest injection path.
- Config values are restricted by the allow-list's types and patterns and by the hard deny-list; values may not contain newlines (rejected for every `string` key regardless of pattern), which blocks `redis.conf` line injection.
- Diagnostic parameters are validated in the Portal (schema) and again in the Agent (ranges, pod must belong to the instance). `logs` can only read containers of pods that belong to the target instance.
- Commands sent to engines are built with the client library's argument API, never by concatenating strings.

### 17.6 Fleet repo and Argo CD

The Bitbucket service user can merge to the fleet repo. To bound what that implies, the Argo CD `AppProject` used by the Nanaki applications **SHOULD** allow only: destination namespaces = the two engine namespaces; namespaced kinds `RedisInstance`, `InstanceCredential` (`nanaki.jkratz55.github.io`), `Dragonfly` (`dragonflydb.io`), `Certificate` (`cert-manager.io`), `NetworkPolicy` (`networking.k8s.io`), `ConfigMap` (core, for the marker); no cluster-scoped kinds; source repo = the fleet repo. An example is in `deploy/argocd/appproject.example.yaml`.

### 17.7 Web application

- Session cookie: `HttpOnly; Secure; SameSite=Lax`. Tokens never reach JavaScript (D-25).
- CSRF: synchroniser token on unsafe methods (§13.3.1).
- Content Security Policy and other headers per §13.15. No third-party scripts, fonts or analytics.
- Open-redirect protection on `returnTo`.
- Rate limits (Echo `RateLimiter`, in-memory per replica): `/auth/*` 10 requests per minute per IP; credentials reveal 10 per minute per user; the API as a whole 50 requests per second per session with a burst of 100. Limits exist to blunt abuse, not for fairness, so per-replica accounting is acceptable.
- `e.IPExtractor` trusts `X-Forwarded-For` only from `http.trustedProxyCidrs`.

### 17.8 Transport

| Hop | Protection |
|---|---|
| Browser/CLI ↔ Portal, Portal ↔ Keycloak, Portal ↔ Bitbucket, Controller ↔ Key Vault | TLS |
| Agent ↔ Portal | TLS (mandatory outside development) + bearer token |
| App ↔ Redis HAProxy, App ↔ Dragonfly | TLS when the instance enables it; password always |
| HAProxy ↔ Redis, Redis ↔ Redis, Sentinel | Plaintext inside the Redis namespace, restricted by NetworkPolicy (D-21) |
| Agent/Controller ↔ Redis pods | Plaintext with password, pod IPs, same restriction |
| Agent/Controller/operator ↔ Dragonfly admin port | Plaintext, unauthenticated, restricted by NetworkPolicy (§9.4) |

The plaintext in-namespace hops are the explicit trade-off of D-21 and of the Dragonfly operator's design. They assume a CNI that enforces NetworkPolicy (Azure CNI with Cilium or Calico does). An environment whose CNI does not enforce NetworkPolicy **MUST NOT** be treated as providing in-transit protection; the environment editor says so next to the NetworkPolicy switch.

### 17.9 Workload hardening

All three images are distroless, run as a non-root UID, and their pods set `runAsNonRoot: true`, `readOnlyRootFilesystem: true` (the Portal mounts an `emptyDir` at `gitops.workDir`), `allowPrivilegeEscalation: false`, `capabilities.drop: [ALL]`, `seccompProfile: RuntimeDefault`, and resource requests and limits. ServiceAccount tokens are mounted only where the Kubernetes API is used (Controller, Agent; not the Portal).

---

## 18. Observability

### 18.1 Logging

zap (`go.uber.org/zap`), configured and used as specified in §4.2.7: JSON by default, one line per event, with keys `ts`, `level`, `logger`, `caller`, `msg` and, on errors, `error` and `stacktrace`. Standard fields, always produced through the helpers in `internal/logging/fields.go`: `component` (`portal`, `controller`, `agent`, `cli`), `version`, and where applicable `request_id`, `user_id`, `cluster`, `instance_id`, `instance` (`namespace/name`), `engine`, `pod`, `change_id`, `operation_id`, `session_id`.

Example line:

```json
{"ts":"2026-12-21T15:04:05.123Z","level":"info","logger":"gitops.worker","caller":"gitops/worker.go:214","msg":"change request merged","component":"portal","version":"1.0.0","change_id":"0195f2c4-7a10-7c3e-9b1e-2f6d0c1a9e55","instance_id":"0195f2c4-79ff-7d21-8a44-51b7e0c3d210","pr_id":412}
```

- HTTP: one line per request with method, route template (not the raw path), status, duration, bytes, user ID. Bodies and credential headers are never logged.
- gRPC hub: session accept, supersede, close (with reason and duration), snapshot summaries. Individual instance updates are logged at `debug`.
- State machines: every change request and operation transition at `info` with `from` and `to`.
- Errors are logged once, at the boundary where they are handled, with the wrapped chain.

### 18.2 Metrics

All components expose Prometheus metrics. Controller and Agent metrics are listed in §8.14 and §11.11. Portal:

| Metric | Type | Labels |
|---|---|---|
| `nanaki_portal_http_requests_total` | counter | `route`, `method`, `status` |
| `nanaki_portal_http_request_duration_seconds` | histogram | `route`, `method` |
| `nanaki_portal_agents_connected` | gauge | |
| `nanaki_portal_agent_sessions_total` | counter | `outcome` (`accepted`, `rejected`, `superseded`) |
| `nanaki_portal_agent_messages_total` | counter | `type`, `direction` |
| `nanaki_portal_instances` | gauge | `engine`, `status`, `managed` |
| `nanaki_portal_change_requests` | gauge | `status` |
| `nanaki_portal_change_request_transitions_total` | counter | `from`, `to` |
| `nanaki_portal_change_request_merge_seconds` | histogram | `policy` (creation to merge) |
| `nanaki_portal_change_request_apply_seconds` | histogram | (merge to applied) |
| `nanaki_portal_operations_total` | counter | `kind`, `status` |
| `nanaki_portal_operation_duration_seconds` | histogram | `kind` |
| `nanaki_portal_git_requests_total` | counter | `operation`, `result` |
| `nanaki_portal_bitbucket_requests_total` | counter | `endpoint`, `status` |
| `nanaki_portal_indexer_last_success_timestamp_seconds` | gauge | |
| `nanaki_portal_metric_samples_ingested_total` | counter | |
| `nanaki_portal_sse_subscribers` | gauge | |
| `nanaki_portal_job_runs_total`, `nanaki_portal_job_duration_seconds` | counter, histogram | `job`, `result` |
| `nanaki_portal_dragonfly_vcpus` | gauge | `kind` (`used`, `limit`) |

Label cardinality rule: no label may carry an instance name, user, or free-form string. Per-instance engine metrics belong to the existing Prometheus stack (redis_exporter, Dragonfly's `/metrics`), not to Nanaki's own metrics.

### 18.3 Health

| Component | `/healthz` (liveness) | `/readyz` (readiness) |
|---|---|---|
| Portal | Process is running | Database reachable, migrations applied, `LISTEN` connection up, OIDC discovery done |
| Controller | controller-runtime `healthz.Ping` | Caches synced |
| Agent | Process is running | Informers synced (independent of the Portal connection) |

### 18.4 Tracing

Optional OpenTelemetry tracing in the Portal, off unless `OTEL_EXPORTER_OTLP_ENDPOINT` is set: spans for HTTP requests, database queries and Bitbucket calls. Cross-process propagation to Agents is out of scope for v1.

### 18.5 Suggested alerts (documentation deliverable)

Portal has no connected agent for a registered cluster for 5 minutes; a change request has been `merged` without evidence for 15 minutes; indexer has not succeeded for 10 minutes; Bitbucket error rate above 20 % for 10 minutes; a `RedisInstance` has `RolloutComplete=False/Stalled`; `KeyVaultSynced=False` for 15 minutes; Agent metrics dropped; Dragonfly vCPUs above the limit.

---

## 19. Packaging and deployment

### 19.1 Images

Three images, built by multi-stage Dockerfiles under `build/` (`build/portal.Dockerfile` and so on): a Go builder stage (`CGO_ENABLED=0`, `-trimpath`, `-ldflags "-s -w -X .../buildinfo.Version=..."`), for the Portal a Node builder stage for `web/dist`, and a `gcr.io/distroless/static:nonroot` final stage. Tags are the Git tag; Helm values accept a digest.

### 19.2 Chart `nanaki-portal`

| Object | Notes |
|---|---|
| `Deployment` | 2 replicas by default, rolling update `maxUnavailable: 0`, topology spread across nodes, `terminationGracePeriodSeconds: 45` |
| `Service` `<release>-http` | Port 80 → 8080 |
| `Service` `<release>-grpc` | Port 9090, `appProtocol: kubernetes.io/h2c` (or `https` when the Portal terminates TLS itself) |
| `HTTPRoute` + `GRPCRoute` | The default (`gateway.enabled: true`): `parentRefs`, a hostname for the UI/API and a separate hostname for agents |
| `Ingress` (two) | Alternative, off by default (`ingress.enabled`): one for HTTP, one for gRPC with controller-specific backend-protocol annotations supplied through values |
| `ConfigMap` | The config file of §13.2, rendered from values |
| `Secret` references | `existingSecret` names for the database URL, OIDC client secret, Bitbucket token, webhook secret; mounted as files |
| `PodDisruptionBudget` | `minAvailable: 1` |
| `ServiceMonitor` | Optional |
| `CronJob` `catalog-export` | Optional: runs `portal catalog export` nightly into a PVC or ConfigMap (§13.11) |
| `Job` `migrate` | Optional pre-upgrade hook running `portal migrate` when `db.autoMigrate` is false |

Exposing the agent hub: the gateway terminates TLS and forwards HTTP/2 to the backend. Whatever gateway is used, its **stream idle timeout for the gRPC route must exceed the heartbeat interval** (15 s) with margin; the application heartbeat keeps the stream active. Where a gateway cannot carry long-lived streams, set `grpc.tls` and expose port 9090 through a TLS-passthrough route or a `LoadBalancer` Service.

### 19.3 Chart `nanaki-cluster`

Installed in every target cluster, normally through Argo CD.

| Object | Notes |
|---|---|
| CRDs | `RedisInstance`, `InstanceCredential`, templated under `templates/crds/` behind `crds.enabled` with `helm.sh/resource-policy: keep`, so that chart upgrades update them and uninstall does not delete instances |
| Controller `Deployment` | 2 replicas, leader election; ServiceAccount annotated for Azure Workload Identity (`azure.workload.identity/client-id` from values) and pods labelled `azure.workload.identity/use: "true"` |
| Controller `ConfigMap` | §8.2 from values |
| Agent `Deployment` | 1 replica, `Recreate` |
| Agent `ConfigMap` | §11.1 from values |
| Agent token | `agent.tokenSecretName` (existing Secret with key `token`); never created from plain values |
| RBAC | §8.15 and §11.10; ClusterRoles or per-namespace Roles depending on `watchNamespaces` |
| Engine namespaces | `namespaces.redis` and `namespaces.dragonfly`, each with `name` (defaults `redis`, `dragonfly`) and `create` (default true). Created namespaces are labelled `pod-security.kubernetes.io/enforce: baseline`; the redis-ha and Dragonfly pods are expected to satisfy `baseline`. The names must match the environment's settings in the Portal (§6.12). |
| `NetworkPolicy` for `nanaki-system` | Optional: allow egress to the API server, DNS, the Portal, Key Vault and the engine namespaces |
| `ServiceMonitor`s | Optional |

`controller.enabled` and `agent.enabled` allow installing either alone.

### 19.4 PostgreSQL

Any PostgreSQL ≥ 15 works; the reference deployment is a CloudNativePG `Cluster` (as in `img.png`) with three instances, the `citext` extension available, a database `nanaki` owned by role `nanaki`, and scheduled base backups plus WAL archiving to object storage. `deploy/postgres/cluster.example.yaml` is provided as documentation. The Portal needs only a connection URL. Sizing guide: metric samples dominate; 200 instances at a 30-second interval for 7 days is about 4 million rows, roughly 1 GB including indexes.

### 19.5 External prerequisites (documentation deliverable: `docs/install.md`)

**Keycloak**
1. Confidential client `nanaki-portal`: standard flow on, redirect URI `<publicUrl>/auth/callback`, post-logout redirect `<publicUrl>`, PKCE S256 required.
2. Public client `nanaki-cli`: OAuth 2.0 device authorization grant on; an audience mapper adding `nanaki-portal` to access tokens; the `email` and `profile` scopes as defaults.
3. No group or role mappers are needed (D-08).

**Bitbucket Data Center**
1. A dedicated, licensed user (for example `svc-nanaki`) with a real e-mail address and **write** permission on the fleet repo.
2. A **personal** HTTP access token for that user with repository write. Project and repository tokens do not work (§13.6.3).
3. Do **not** enable a "minimum approvals" merge check or a merge queue on the fleet branch: the repository is Portal-gated (§13.6.6). Other merge checks, such as required builds, are fine.
4. Optional but recommended: a repository webhook to `<publicUrl>/webhooks/bitbucket` with a secret and events `repo:refs_changed`, `pr:merged`, `pr:declined`, `pr:deleted`, `pr:reviewer:approved`, `pr:reviewer:unapproved`.
5. Recommended: a second webhook (`repo:refs_changed`) to Argo CD's `/api/webhook`.
6. Ask the Bitbucket administrator to exempt the service user from rate limiting, or keep `requestsPerSecond` at 4.

**Azure** (per target cluster)
1. A user-assigned managed identity for the Controller, with a federated credential: issuer = the cluster's OIDC issuer URL, subject `system:serviceaccount:nanaki-system:<controller service account>`, audience `api://AzureADTokenExchange`. Use one identity per cluster (an identity holds at most 20 federated credentials).
2. Role **Key Vault Secrets Officer** on the environment's vault. The vault must use the Azure RBAC permission model.

**Each target cluster**
1. cert-manager with a CA-type `ClusterIssuer` (ACME issuers cannot issue `*.svc` names).
2. Dragonfly operator ≥ 1.8.
3. A CNI that enforces NetworkPolicy.
4. A StorageClass with `allowVolumeExpansion: true`.
5. Argo CD `AppProject`, `Application` and health checks from `deploy/argocd/` (§10.5, §17.6).
6. `nanaki-cluster` chart, and the agent token Secret created from the token shown once in the Portal.

**Portal bootstrap order**: database → Portal chart → sign in as a bootstrap admin → create cost centers, teams, versions → register a cluster and create its token → install `nanaki-cluster` there → create the environment bound to that cluster.

### 19.6 Local development and the `local` Git provider

Bitbucket Data Center and Argo CD are too heavy for a laptop or a CI job, so the repository includes development stand-ins. They are compiled in but refused unless `devMode: true` is set in the Portal config.

- **`gitops.provider: local`** (`internal/portal/gitops/localprovider`): `Repo` runs against a bare Git repository on the local filesystem; `PullRequests` is an in-memory implementation whose `Merge` fast-forwards the target branch in that repository. It supports approve, decline and "merged externally" through a small dev-only endpoint (`POST /dev/pull-requests/{id}/{action}`) so that every change request path can be exercised.
- **`tools/devsync`**: a small program that watches the bare repository's target branch and runs the equivalent of `kubectl apply --server-side --prune` for one cluster directory against the current kube context. It stands in for Argo CD.
- **`make dev-up`**: creates a kind cluster (three workers, so anti-affinity is satisfiable), installs cert-manager with a self-signed CA `ClusterIssuer`, the Dragonfly operator and the Nanaki CRDs; starts PostgreSQL and Keycloak in containers with a seeded realm (`admin@example.com` as bootstrap admin, `dev@example.com` as a regular user; passwords in `deploy/dev/README.md`); initialises the bare fleet repository; and writes ready-to-use config files for all three binaries under `.dev/`.
- Then `go run ./cmd/portal serve --config .dev/portal.yaml`, `go run ./cmd/controller --config .dev/controller.yaml`, `go run ./cmd/agent --config .dev/agent.yaml`, `go run ./tools/devsync`, and `npm run dev` in `web/`. Key Vault is disabled in development (`keyVault.enabled: false`).

### 19.7 Versioning and upgrades

- One product version (semantic versioning) for all binaries and both charts.
- **Upgrade order**: Portal first, then `nanaki-cluster` per environment. The Portal therefore must accept Agents of the previous minor version; the protocol rules in §12 guarantee that additions are compatible.
- Database migrations are forward-only and must be compatible with the previous Portal version running concurrently during a rolling update (add columns as nullable or defaulted; drop in a later release).
- CRD changes within `v1alpha1` are additive. A breaking change requires a new API version and a conversion plan.
- An upgrade that changes the embedded chart rolls every managed Redis instance (§8.16); release notes call this out.

---

## 20. Testing strategy

### 20.1 Principles

1. Logic lives in pure functions wherever possible (validation, sizing, rendering, status derivation, rollout decisions, authorisation), and those functions get exhaustive table-driven tests. Target ≥ 90 % statement coverage for `internal/naming`, `internal/instancespec`, `internal/manifest`, `internal/controller/rollout`, `internal/controller/chart`, `internal/portal/authz`, and the status-derivation files.
2. I/O boundaries are interfaces declared by their consumer, with hand-written fakes in the same package's test support (`gitops.Repo`, `gitops.PullRequests`, `keyvault.SecretStore`, engine clients). No mocking framework.
3. Tests never sleep on wall-clock time; they use a fake clock (`internal/clock`) and `testing/synctest` where goroutines are involved.
4. Every bug fix comes with a test that fails without the fix.
5. Test layout follows §4.2.2 without exception.

### 20.2 Unit and contract tests (must exist)

| Package | Required cases |
|---|---|
| `logging` | JSON output has the keys and time format of §4.2.7 rule 7 and no sampling; level parsing and the `/loglevel` handler; `FromContext` returns the context logger, else the fallback; each bridge (`Logr`, `Slog`, `InstallGRPC`) delivers entries to the same core, asserted with `zaptest/observer`; field helpers emit the documented keys |
| `naming` | Valid and invalid names (length bounds, reserved suffixes, numeric suffix), derived object names, label-value safety |
| `instancespec` | Every rule in §6.5 has at least one passing and one failing case; sizing formulas at boundaries; `EnvironmentSettings.WithDefaults`; JSON round-trip stability (marshal → unmarshal → marshal is byte-identical) |
| `manifest` | Golden files (§10.2); `Parse(Render(x))` recovers the spec; `IsCanonical` detects a one-character edit; rendered objects validate against vendored CRD schemas (contract test for `foreignapi`) |
| `controller/chart` | Golden renders for: minimal, TLS, 5 replicas, custom config, service monitors on/off; values-path existence test; forbidden-template-function test; kind allow-list; null normalisation; HAProxy TLS patch (positive, and failure when the anchor is missing) |
| `controller/rollout` | `Decide` table covering every rule in §8.7.2, including: nothing outdated; scaling; one replica outdated; master outdated only; outdated pod not ready; no sentinel majority; stall timeouts; full simulated rollout sequence for 3 and 5 replicas asserting exactly one `Failover` |
| `controller/credential` | Password generator (length, alphabet, uniform sampling); state transitions of §8.9.2 and §8.9.3 against a fake engine; Key Vault 409 recovery path against a fake store |
| `controller/volume` | Expansion sequence; not-supported path; no-op when sizes match |
| `engine/redisconn` | `INFO` parser against fixtures (Redis 7.2, 8.12, Dragonfly 2.2); `CLIENT LIST` and `SLOWLOG` decoding; secret redaction |
| `engine/sentinel` | Majority computation; announce-IP to ordinal mapping; coordinated failover against a fake |
| `agent/inventory` | Each builder's phase table (§11.5) row by row; discovery rules (§11.4); change detection suppresses identical messages |
| `agent/stream` | Outbox lane priorities, coalescing, metrics overflow; reconnect backoff with a fake clock |
| `agent/commands` | Dedup by command ID; mutual exclusion; deadline handling; each executor against fakes; result shapes |
| `portal/authz` | The full matrix of §13.4 as a table |
| `portal/instances` | `DeriveStatus` rows of §6.9; spec building from create and update bodies; diff computation |
| `portal/gitops` | Worker handlers per status with fake `Repo` and `PullRequests`: happy paths for both policies, external merge, external decline, conflict retry, veto, transient error backoff, idempotent re-push; indexer rules of §10.6 |
| `portal/gitops/bitbucketdc` | Request and response shapes against an `httptest` server using fixture JSON; mergeability fallback when `canMerge` is absent; 409 stale-version retry; 429 backoff; webhook signature verification (valid, invalid, missing) |
| `portal/operations` | Reveal seal/open round trip; `sealed_result` cleared after read; dispatch claim semantics |
| `portal/auth` | `returnTo` validation; session expiry rules; CSRF enforcement; user resolution steps |
| `tools/filelint` | Each check with positive and negative fixtures |

### 20.3 Integration tests

Run by `make test`; they need Docker.

- **Portal + PostgreSQL** (testcontainers): migrations apply cleanly and are idempotent; every sqlc query is exercised; partial unique indexes behave as specified (one unmerged change request per instance, one mutating operation per instance, name uniqueness excluding `deleted` and `rejected`); metric partition creation and bucketed queries; `LISTEN/NOTIFY` fan-out across two in-process "replicas" sharing one database.
- **Hub + Agent stream** (`bufconn`, in-process): authentication failures; `Hello` validation; snapshot then delta ingest; supersede; heartbeat timeout; command dispatch through to result, including when the result arrives on a different "replica" than the one that dispatched.
- **Controller** (envtest): CRD validation rules accept and reject the right objects (including the CEL rules for odd replicas, non-shrinking storage and immutable fields); a `RedisInstance` produces the expected owned objects with owner references and inventory; toggling TLS and service monitors prunes correctly; announce Services are not pruned for live ordinals. envtest runs no workload controllers and no garbage collector, so pods never appear and deletions do not cascade: these tests assert on applied objects and owner references, and rollout behaviour is covered by the pure tests in 20.2 and by e2e.
- **Engines** (testcontainers with real `redis:8.12` and Dragonfly images): `INFO`, `SLOWLOG`, `CLIENT LIST`, `CONFIG GET/SET`, `FLUSHALL`, `ACL SETUSER default >pw` dual-password behaviour on Redis, `CONFIG SET requirepass` on Dragonfly, and the unsupported-command mapping for `LATENCY` on Dragonfly.

### 20.4 End-to-end tests

`make test-e2e`, Go tests under `test/e2e` using the generated REST client and a Kubernetes client against the stack of §19.6 (kind, local Git provider, devsync). Scenarios:

| Suite | Steps and assertions |
|---|---|
| **Redis lifecycle** | Provision (auto policy) → `ready`; write keys through the primary endpoint, read through the read-only endpoint; reveal credentials and authenticate with them; upgrade version while a writer loop runs → exactly one master change, no lost acknowledged writes beyond the documented pause, all pods at the new image; restart → `observedRestartRequest` set, one master change; flush → `DBSIZE` 0; scale 3 → 5 → 3 with Sentinel reporting the right counts; delete → no pods, no PVCs, name reusable |
| **Redis TLS** | Provision with TLS → both HAProxy ports require TLS and present a certificate valid for the Service name; plaintext connection refused; toggle TLS off → only HAProxy rolls |
| **Redis rotation** | Rotate → both passwords work during the grace period; HAProxy never reports the master down; after finalisation the old password fails |
| **Dragonfly lifecycle** | Provision with snapshot and TLS → `ready`; data survives a restart; version upgrade through the operator; flush; rotate (new connections need the new password); delete removes PVCs |
| **Approval flow** | Environment with `approval`: change request waits; approve in the Portal → merges and applies; second change rejected → instance unchanged; third change "merged externally" through the dev endpoint → detected |
| **Unmanaged discovery** | Apply a redis-ha release rendered from the vendored chart and a hand-written `Dragonfly` resource in another namespace → both listed as unmanaged; diagnostics, restart and flush work; edit and delete are refused with `422 not_managed` |
| **Drift and rebuild** | Hand-edit a manifest in the bare repo → `manifestDrift`; update without the flag → `409`; with the flag → overwritten. Then drop the Portal database, start empty, import the catalog → managed instances reappear with the same IDs and specs |
| **Portal HA** | Two Portal processes; kill the one holding the agent stream → Agent reconnects to the other; operations and SSE continue |

Volume expansion cannot be tested on kind's default storage (no expansion support); it is covered by unit and envtest tests and by a manual pre-release check on AKS recorded in the release checklist.

### 20.5 Definition of done for any work package

1. Code follows §4.2; `make lint` passes, including `filelint`.
2. Tests listed for the package's area exist and pass under `-race`.
3. `make verify-generate` is clean.
4. Every **VERIFY** item in the sections the package implements has a test, and any that turned out false is reported back as a spec defect rather than silently worked around.
5. Public behaviour that differs from this document is either fixed or the document is updated in the same change.

---

## 21. Work packages and milestones

Packages are sized for one implementer (or agent) each. "Depends on" lists hard prerequisites; packages without a dependency between them can proceed in parallel. Each package's acceptance criteria are in addition to §20.5.

### M0: Foundations

| ID | Package | Scope | Depends on | Acceptance |
|---|---|---|---|---|
| WP-00 | Tooling | `Makefile`, `.golangci.yml` (including the logging rules of §4.3), `tools/filelint`, `internal/buildinfo`, `internal/clock`, `internal/logging` (§4.2.7), Dockerfiles, CI recipe in `README.md` | none | `make lint test build` succeed on the empty skeleton; `filelint` rejects each fixture violation; a fixture file that imports `log/slog` or calls `zap.L()` fails lint; `logging` tests of §20.2 pass |
| WP-01 | Domain core | `internal/naming`, `internal/instancespec` (types, `Validate`, sizing, `EnvironmentSettings`), `internal/engine/capabilities.go` | WP-00 | §6 implemented; tests of §20.2 for both packages |
| WP-02 | Kubernetes API | `api/v1alpha1`, CRD generation, `internal/foreignapi`, vendored upstream CRD schemas in `test/fixtures/crds` | WP-00 | CRDs generate; envtest accepts the §7 examples and rejects each CEL violation |
| WP-03 | Protocol | `agent.proto`, buf config, `internal/agentpb` | WP-00 | `buf lint` clean; generated code compiles |
| WP-04 | API contract | `api/openapi/portal.yaml` covering all of §14; oapi-codegen config for server and CLI client; `@hey-api/openapi-ts` config | WP-01 | Document validates; all three generators produce compiling code |

### M1: Controller

| ID | Package | Scope | Depends on | Acceptance |
|---|---|---|---|---|
| WP-10 | Chart rendering | `tools/vendor-chart`, `controller/chart` (§8.3, §8.5, §8.6) | WP-02 | Golden renders; all chart **VERIFY** tests |
| WP-11 | Apply and reconcile | `controller/apply`, `controller/redisinstance` steps 1 to 6, 9, 10, 13 of §8.4; status and conditions (§8.13); `cmd/controller` | WP-10, WP-12 | On kind: a `RedisInstance` reaches `Ready`; primary and read-only endpoints work |
| WP-12 | Credentials (basic) | `controller/credential` steady state (§8.9.1) | WP-02 | Secret generated once, repaired when damaged, never regenerated |
| WP-13 | Engine clients | `internal/engine/{redisconn,sentinel,dragonfly}` | WP-00 | Engine integration tests of §20.3 |
| WP-14 | Rollout manager | `controller/rollout` (§8.7), restart annotation handling, scale-down pre-step | WP-11, WP-13 | `Decide` table tests; e2e upgrade and restart show exactly one failover |
| WP-15 | TLS and network policy | §8.10, §8.11, post-processing steps 6 and 7 | WP-11 | Redis TLS e2e suite |
| WP-16 | Volumes and deletion | §8.8, §8.12, scale-down PVC cleanup | WP-11 | Unit and envtest coverage; delete e2e leaves no PVCs |
| WP-17 | Key Vault | `controller/keyvault`, §8.9.4, finalizer | WP-12 | Fake-store tests including 409 recovery; manual check against a real vault recorded |
| WP-18 | Rotation | §8.9.2, §8.9.3 | WP-14, WP-13 | Rotation e2e suites for both engines |

### M2: Portal core

| ID | Package | Scope | Depends on | Acceptance |
|---|---|---|---|---|
| WP-20 | Portal skeleton | `portal/config`, `portal/db` (migrations, sqlc), `portal/jobs`, `portal/events`, ops listener, `cmd/portal` subcommands | WP-00 | Migrations apply; `LISTEN/NOTIFY` integration test; health endpoints |
| WP-21 | Auth | `portal/auth`, `portal/authz` | WP-20 | Browser login against the dev Keycloak; bearer verification; authz matrix test |
| WP-22 | Catalog and teams | `portal/catalog`, `portal/teams`, catalog import/export | WP-20, WP-01 | CRUD with validation; export → import round trip on an empty database |
| WP-23 | HTTP API | `portal/httpapi`: server wiring, middleware, error mapping, static assets; handlers for §14.2, §14.3, §14.8, §14.9 (catalog, teams, users, clusters, tokens, environments) | WP-04, WP-21, WP-22 | Contract tests: every implemented endpoint returns responses valid against the OpenAPI document |

### M3: Agent and hub

| ID | Package | Scope | Depends on | Acceptance |
|---|---|---|---|---|
| WP-30 | Stream | `agent/stream`, `agent/config`, `cmd/agent`; `portal/hub` server, token auth, session registry, heartbeat, supersede | WP-03, WP-20 | `bufconn` integration tests of §20.3 |
| WP-31 | Inventory | `agent/inventory`, `agent/access`; hub snapshot and instance ingest (§13.7.3, §13.7.4); `GET /instances`, `GET /instances/{id}` | WP-30, WP-02, WP-13 | Managed and unmanaged instances on kind appear in the API with correct phases |
| WP-32 | Metrics | `agent/sampler`; hub metrics ingest; `portal/metrics`; metrics endpoint | WP-31 | Samples flow end to end; bucketed query tests |

### M4: GitOps

| ID | Package | Scope | Depends on | Acceptance |
|---|---|---|---|---|
| WP-40 | Manifests | `internal/manifest` (§9, §10.2) | WP-01, WP-02 | Golden and contract tests |
| WP-41 | Git and local provider | `gitops/gitrepo`, `gitops/localprovider`, `tools/devsync`, `make dev-up` | WP-20 | Push, read, diff against a local bare repo; dev stack starts |
| WP-42 | Bitbucket | `gitops/bitbucketdc`, webhook endpoint | WP-20 | Fixture-based client tests; signature tests; optional live contract test behind an environment variable |
| WP-43 | Change requests | `portal/gitops` worker and approvals; `portal/instances` create, update, delete, validate; change request endpoints (§14.7) | WP-40, WP-41, WP-23, WP-31 | Redis and Dragonfly provisioning e2e on the local provider; approval flow e2e |
| WP-44 | Indexer | §13.6.7, drift detection, `portal reindex`, admin gitops endpoints | WP-43 | Drift and rebuild e2e suite |

### M5: Operations

| ID | Package | Scope | Depends on | Acceptance |
|---|---|---|---|---|
| WP-50 | Operations core | `portal/operations`; `agent/commands` dispatcher; `restart`, `flush`; operation endpoints | WP-31, WP-14 | Restart and flush e2e for managed Redis, Dragonfly and unmanaged redis-ha |
| WP-51 | Diagnostics | All kinds of §6.11 and §11.8.3; `GET /capabilities` | WP-50 | Each kind returns the specified shape on both engines where supported |
| WP-52 | Credentials operations | Reveal (D-27), `rotate_credentials`, Dragonfly TLS reload (§11.9) | WP-50, WP-18 | Seal/open tests; reveal e2e; rotation e2e through the Portal |
| WP-53 | Events and reporting | SSE endpoint, activity timeline, audit queries, Dragonfly licence accounting | WP-43, WP-50 | SSE delivers and filters by team; licence totals match fixtures |

### M6: Frontend

| ID | Package | Scope | Depends on | Acceptance |
|---|---|---|---|---|
| WP-60 | Shell | Build setup, theme, session, API client, event stream, shared components (§15.2 to §15.5) | WP-04 | Component tests; signed-in shell renders against MSW |
| WP-61 | Instances | List and detail (Overview, Activity) | WP-60, WP-31 | §15.7.1 and the Overview tab against the dev stack |
| WP-62 | Provision and changes | Provision, edit, delete; change request pages | WP-61, WP-43 | Playwright: provision to ready; edit to approval to applied |
| WP-63 | Operations and metrics | Dialogs, diagnostics views, Metrics tab | WP-61, WP-51, WP-52, WP-32 | Playwright: restart, flush, reveal, one diagnostic; charts render with gaps |
| WP-64 | Teams and admin | §15.7.5, §15.7.6 | WP-60, WP-23 | CRUD flows; token shown exactly once |

### M7: CLI, packaging, hardening

| ID | Package | Scope | Depends on | Acceptance |
|---|---|---|---|---|
| WP-70 | CLI | §16 | WP-04, WP-43, WP-51 | Device login against dev Keycloak; each command against the dev stack; exit codes |
| WP-71 | Charts and docs | `charts/nanaki-portal`, `charts/nanaki-cluster`, `deploy/argocd`, `deploy/postgres`, `docs/install.md`, `docs/runbooks.md` | WP-11, WP-30, WP-23 | `helm lint`; `helm template` output validates; install on kind from the charts |
| WP-72 | End-to-end | All suites of §20.4 wired into `make test-e2e` | everything above | Suites pass twice in a row from a clean cluster |
| WP-73 | Hardening | Rate limits, security headers, redaction tests, metrics of §18.2, alert documentation, release checklist | WP-53 | §17 and §18 verified item by item |

### Suggested order and parallelism

```
M0 ──┬─▶ M1 (WP-10 → 11 → 14 → 15/16/17 → 18)        Controller track
     ├─▶ M2 (WP-20 → 21/22 → 23) ─┬─▶ M3 ─┬─▶ M5      Portal + Agent track
     │                             └─▶ M4 ─┘
     └─▶ WP-60 (after WP-04) ─▶ M6 as backend packages land    Frontend track
                                                    M7 last
```

First demonstrable slice (end of M1 + WP-31): apply a `RedisInstance` by hand and watch it appear in the API. Second slice (end of M4): provision from the API through Git. Third slice (end of M6): the full Portal experience.

---

## 22. Open items, risks, future work

### 22.1 Assumptions reviewed with the owner

The first draft of this specification rested on thirteen assumptions. The owner reviewed each of them on 2026-12-21. The outcomes are final and are already reflected throughout the document; this table is the record.

| # | Item | Outcome | Where it lands |
|---|---|---|---|
| 1 | Kubernetes API group | `nanaki.jkratz55.github.io`. It is also the prefix of every Nanaki label, annotation and finalizer. | D-17, §6.3, §7 |
| 2 | Redis TLS scope | TLS at the HAProxy edge only is acceptable for v1. | D-21, §8.10, §8.11 |
| 3 | Redis versions offered | The catalog is seeded with Redis 8.x only. | §13.5 |
| 4 | Dragonfly licence limit | Enforced: a change that would take the total past 100 vCPUs is rejected. | D-29, §13.10 |
| 5 | Approval mode | Portal-gated: no minimum-approvals merge check on the fleet branch. | D-16, §13.6.6, §19.5 |
| 6 | Bitbucket service user | A licensed user with a personal HTTP access token will be provisioned. | §13.6.3, §19.5 |
| 7 | Redis chart pin | redis-ha 4.52.0, the version production runs or is moving to. | §8.3.1 |
| 8 | Existing Redis releases | All use the chart defaults (`app=redis-ha` label, plaintext port 6379), so the discovery defaults apply and the TLS-only limitation of §11.6 affects nothing today. | §11.4, §11.6 |
| 9 | Ownership of unmanaged instances | From the `nanaki.jkratz55.github.io/team` label when present, otherwise assigned by an admin in the Portal. Adding the label to existing manifests makes ownership survive a database rebuild. | §13.7.4, §14.4 |
| 10 | Namespaces | **Changed from the draft:** one namespace per engine, `redis` and `dragonfly`, instead of a single shared namespace. Pod Security level `baseline`. | D-07, §6.2, §6.12, §10.1, §19.3 |
| 11 | Key Vault layout | One vault per environment; one managed identity per cluster. | §6.12, §19.5 |
| 12 | Agent hub exposure | Gateway API (`GRPCRoute`). | §19.2 |
| 13 | Team and cost-center labels | They stay on pods for cost allocation; changing either restarts the instance, and the UI warns. | §6.3, §6.7 |

**Still open**

| # | Item | Who resolves it | What it blocks |
|---|---|---|---|
| 1 | **Licence review.** Seeding Redis 8.x and enforcing the Dragonfly limit are operational choices, not legal conclusions. Redis 8.x is offered under RSALv2, SSPLv1 or AGPLv3, and someone with the authority to do so must confirm which terms the organisation operates under. | The organisation | Production use. It does not block implementation. |
| 2 | **The VERIFY items** marked throughout this document. They are facts read from upstream source or documentation that have not been exercised. | The implementer of each affected work package | Completion of that work package (§20.5) |

### 22.2 Risks

| Risk | Likelihood | Impact | Mitigation |
|---|---|---|---|
| redis-ha chart churn breaks rendering or runtime behaviour on upgrade | Medium | High | Pinned and vendored chart; golden, values-path and template-function tests; own rollout orchestration; staged Controller rollout (§8.16) |
| go-git incompatibility with the Bitbucket instance (auth mode, protocol) | Low to medium | Medium | Both auth modes implemented; contract test before first production use; `Repo` is an interface, so shelling out to `git` is a contained fallback |
| Argo CD reverts Agent annotations in some configuration | Low | Medium (double rollout) | Server-side apply plus `ignoreDifferences`; documented "never `Replace=true`"; e2e on a real Argo CD before production |
| Dual-password rotation behaves differently than specified on some Redis version | Medium | High (auth outage) | **VERIFY** items in §8.9.2; engine integration tests across catalog versions; rotation ships last (WP-18) and can be withheld per engine by not exposing the action |
| Unauthenticated Dragonfly admin port reachable where NetworkPolicy is not enforced | Depends on CNI | High | Policy rendered by default; warning in the environment editor; prerequisite in §19.5 |
| PostgreSQL growth from metric samples | Low | Low | Daily partitions dropped by retention; sizing in §19.4 |
| Portal becomes a high-value target (fleet-wide flush and reveal) | n/a | High | Closed command set, audit of every action, typed confirmations, admin-only approval, short sessions, optional network restriction of the Portal's ingress |
| Hand edits to the fleet repo confuse users | Medium | Low | Drift badge and explicit overwrite confirmation (§10.6) |

### 22.3 Known limitations of v1

- Redis traffic between pods is not encrypted (D-21).
- Unmanaged instances cannot be edited, deleted, or have credentials rotated; TLS-only unmanaged Redis cannot be operated (§11.6).
- Dragonfly snapshot volume and tiering are fixed at creation (operator constraint).
- Dragonfly password rotation has no grace period.
- A Dragonfly instance with one replica has downtime on every restart, upgrade or resize.
- Volume expansion needs a StorageClass that allows it; there is no shrink.
- Metrics history is at most the retention window (default 7 days) and one aggregated series per instance; per-pod history lives in the existing Prometheus stack.
- English-only UI.

### 22.4 Future work (explicitly out of scope now)

End-to-end Redis TLS; adoption of unmanaged instances; per-team quotas and cost reports; scheduled password rotation; backup and restore workflows (Redis RDB export, Dragonfly snapshots to object storage); additional Git providers (the interfaces of §13.6.1 are the seam); key-space analysis diagnostics (big keys, hot keys) with safe sampling; Slack or e-mail notifications for approvals and failures; maintenance windows for rollouts; Valkey as a third engine option; an MCP or API-token surface for automation beyond the CLI.

---

## Appendix A. Traceability to PROJECT.md

| PROJECT.md requirement | Where specified |
|---|---|
| Controller reconciles a `RedisInstance` into StatefulSet, Service, PDB, Secrets, Certs | §7.1, §8 |
| Controller creates and rotates Secrets | §7.2, §8.9 |
| Agent: long-lived gRPC connection, full snapshot on connect, updates on change | §11.2, §11.3, §12 |
| Agent: restart and local commands | §11.8 |
| Agent: diagnostics (INFO, SLOWLOG, LATENCY, MEMORY STATS, ...) | §6.11, §11.8.3 |
| Portal: displays all instances, stores known state in PostgreSQL | §13.5, §13.7, §15.7.1 |
| Portal: provision, upgrade, restart | §3.4, §14.4, §14.6 |
| Research: where to store desired state | §2.3 (D-01) |
| Work with the existing Dragonfly operator and CRDs, do not build on top | §9 (D-18) |
| Redis via Sentinel using the DandyDev chart's functionality | §8.3 to §8.6 (D-03) |
| Master on 6379, replicas load-balanced on 6380 | §6.2, §8.5 (`haproxy.readOnly`) |
| Custom Redis config and resources | §6.8, §7.1, §8.5 |
| Redis provisioning fields | §6.4, §15.7.2 |
| Dragonfly provisioning fields (incl. shards, snapshot cron, tiering, TLS) | §6.4, §9.2, §15.7.2 |
| Manage: restart, flush, diagnose, upgrade, view status and metrics, delete | §14.4 to §14.6, §15.7.3 |
| React + TypeScript, Vite, MUI | §5.3, §15 |
| Go backend on the latest Echo | §5.2, §5.4, §13.15 |
| Types and tests grouped; methods of a type in one file; tests named after the file under test | §4.2.1, §4.2.2, §4.3 |
| Well documented, human-maintainable code | §4.2.4, §15.2 |
| Structured logging with zap in all Go code (owner follow-up, D-31) | §4.2.7, §4.3, §18.1 |
| Architecture diagram (fleet repo, Portal + Keycloak, Postgres/CNPG, Argo CD, Agent, Controller per cluster) | §3.1, §19 |
