# Nanaki: Implementation Specification

| | |
|---|---|
| **Status** | Draft v2 for implementation (owner decisions of §22.1 and the design review of §22.5 incorporated) |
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

The following decisions were added when an adversarial design review of the first draft was incorporated (§22.5). They change behaviour that the draft specified differently.

| ID | Decision | Rationale |
|---|---|---|
| **D-32** | **Only the GitOps worker talks to the Git host.** API handlers for approve, reject and cancel record the request in one short transaction and return; the worker carries it out. Every state change is a guarded update, and no transaction is held open across an external call. | Removes the race in which a cancelled change request was revived and merged, and stops a slow Bitbucket from exhausting the database pool. §13.6.5, §13.6.6. |
| **D-33** | **An approval in Bitbucket counts only from a Portal platform admin** who is not the requester (unless self-approval is enabled), and any "needs work" review blocks the merge. | In Bitbucket anyone with read access can approve. Counting any approval let a requester approve their own production change. §13.6.6. |
| **D-34** | **The credential Secret is the source of truth** for the password and its version; `InstanceCredential.status` is derived from it. A rotation holds its lock until the final rollout has replaced every pod. | A crash between writing the Secret and writing status could otherwise generate a second password and lose the only one the running pods accept. §8.9. |
| **D-35** | **A rollout, and a restart, is complete only when observed on the pods**, after the StatefulSet controller has caught up with the current generation. | The draft could report a restart as finished within a second, with no pod restarted. §8.7.2. |
| **D-36** | **Staleness is a property of the cluster connection.** An instance is stale exactly when its cluster is disconnected, never because its last change was long ago. | The Agent only reports changes, so the draft's time-based rule marked every healthy instance stale after two minutes. §6.9. |
| **D-37** | **Values Kubernetes will not let an instance change are pinned at creation**: storage classes are copied into the InstanceSpec, and an environment's engine namespace cannot change while it has managed instances. | Otherwise a later change to environment settings makes the next render of an existing instance invalid, or strands it in its old namespace. §6.4, §14.9.1. |
| **D-38** | **The API contract is OpenAPI 3.0.3, every list uses one envelope, and no `DELETE` carries a body.** | The 3.0 schema model is what the validation middleware and generators implement fully; uniform lists and body-less deletes avoid per-endpoint surprises in gateways and generated clients. §14. |
| **D-39** | **Nothing leaves private key material or volumes behind.** Nanaki deletes the TLS Secrets cert-manager would leave, removes scaled-down volumes for both engines, refuses to start on a predecessor's leftover volumes, and reports an instance as gone only when its credential clean-up has finished. | In a namespace shared by all teams, a leftover Secret or volume is picked up by the next instance with the same name, possibly another team's. §8.4, §8.10, §8.12, §9.2, §11.5.2. |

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
| Portal replica holding a stream dies | Agent's stream breaks; it reconnects to another replica. Commands the dead replica had sent but the Agent had not acknowledged are re-queued within seconds (§13.8); commands already running finish, and their results are accepted by whichever replica the Agent reaches. | Automatic; user retries the operation. |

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
│   ├── crds/                       Raw CRD YAML written by controller-gen (generated; used by envtest, dev-up and tools/crdwrap)
│   └── openapi/
│       ├── portal.yaml             OpenAPI 3.0.3 contract for the Portal REST API (hand-written, §14)
│       ├── document.go             Embeds the contract for request validation; its test enforces the rules of §14.1
│       └── {server,client}.cfg.yaml   oapi-codegen settings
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
│   ├── foreignapi/                 Minimal typed mirrors of Dragonfly, Certificate, ServiceMonitor (§5.2); finding out which are installed
│   ├── configload/                 Shared config loader: YAML file, environment overrides, *File secrets (§13.2)
│   ├── logging/                    zap logger construction, field helpers, context helpers (§4.2.7)
│   │   ├── kubelog/                Bridge: controller-runtime, client-go and klog into zap (Controller and Agent only)
│   │   ├── echolog/                Bridge: Echo's *slog.Logger into zap (Portal only)
│   │   ├── grpclog/                Bridge: grpc-go's logger into zap
│   │   ├── otellog/                Bridge: errors of OpenTelemetry into zap
│   │   └── redislog/               Bridge: go-redis's logger into zap
│   ├── secret/                     Value: a string that redacts itself when formatted or encoded (§4.2.7 rule 9)
│   ├── sealing/                    Credentials in a box that only one Portal replica can open (D-27)
│   ├── ops/                        Listener for health checks, metrics and the log level (Portal and Agent)
│   ├── outbound/                   HTTP client for other systems: extra CAs, proxies, no redirects (§13.2)
│   ├── naming/                     Instance name rules, derived resource names, label/annotation keys
│   ├── instancespec/               InstanceSpec type, validation, sizing formulas (§6)
│   ├── manifest/                   InstanceSpec → fleet repo YAML, and the reverse parse (§10)
│   ├── engine/                     Redis and Dragonfly wire-level clients and parsers
│   │   ├── redisconn/              Connections (with several passwords to try), INFO parser, slow log, clients and configuration without credentials
│   │   ├── sentinel/               Sentinel queries, coordinated failover
│   │   └── dragonfly/              Changing the password and reloading the certificate through the admin port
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
│   │   ├── stream/                 gRPC client, reconnect, outbox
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
│   │   │   ├── dbgen/              (generated)
│   │   │   └── dbtest/             A database with the schema, for tests
│   │   ├── auth/                   OIDC login, sessions, bearer validation, CSRF
│   │   │   └── authtest/           An identity provider for tests
│   │   ├── authz/                  Permission checks
│   │   ├── clientip/               The address of a client, also behind a gateway
│   │   ├── tracing/                Spans for an OpenTelemetry collector (§18.4)
│   │   ├── catalog/                Cost centers, versions, config keys, clusters and their tokens, environments
│   │   ├── teams/                  Teams, members, platform administrators
│   │   ├── catalogfile/            Export and import of the catalog as YAML (§13.1)
│   │   ├── edit/                   Applies a request to a row, collecting audit details and field errors
│   │   ├── problem/                Errors that users can act on, with the codes of §14.1
│   │   ├── instances/              Instance service: create, update, delete, read models
│   │   ├── gitops/                 Change request state machine, worker, indexer
│   │   │   ├── gitrepo/            go-git wrapper: clone, commit, push
│   │   │   ├── bitbucketdc/        Bitbucket Data Center REST client + webhook decoding
│   │   │   └── localprovider/      Development-only Git provider (§19.6)
│   │   ├── hub/                    Agent hub: gRPC server, stream registry, snapshot ingest
│   │   ├── operations/             Operation lifecycle, dispatch, keeping sealed results for a moment
│   │   ├── metrics/                Metric sample storage, partitions, query bucketing
│   │   ├── events/                 Postgres LISTEN fan-out + SSE broker
│   │   ├── audit/
│   │   ├── jobs/                   Background job runner (advisory-lock singletons)
│   │   └── httpapi/                Echo server, routes, handlers, DTOs, error mapping
│   │
│   ├── cli/                        CLI commands (§16)
│   │   ├── apiclient/              (generated)
│   │   ├── portal/                 Calls the API: tokens, errors, lists of several pages
│   │   ├── session/                OAuth device flow, renewing and revoking tokens
│   │   ├── settings/               Contexts and tokens in the user's home directory
│   │   ├── output/                 Tables, JSON and YAML
│   │   └── clitest/                Stand-ins for a Portal and an identity provider, for tests
│   └── testutil/                   Shared test helpers (regular packages, §4.2.3)
│       ├── kubetest/               Runs a real API server for tests (envtest)
│       ├── gittest/                Makes Git repositories for tests with the program git
│       ├── postgrestest/           Runs a real PostgreSQL server for tests (container)
│       ├── enginetest/             Runs real Redis, Sentinel and Dragonfly servers for tests (containers)
│       ├── redistest/              RedisInstances for tests
│       └── charttest/              Renders the Helm charts for tests
│
├── tools/
│   ├── filelint/                   Analyzers enforcing §4.2.1 and §4.2.2
│   ├── lintcheck/                  Proves that the rules in .golangci.yml still catch violations (§4.3)
│   ├── vendor-chart/               Program that fetches and verifies the redis-ha chart (§8.3)
│   ├── crdwrap/                    Wraps api/crds/*.yaml into Helm templates for charts/nanaki-cluster (§19.3)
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
│   └── dev/                        Development services, the Portal's config for them, kind config (§19.6)
│
├── docs/                           install.md, runbooks.md (§19.5), release.md (release checklist)
│
├── web/                            React + TypeScript + Vite SPA (§15); web/embed.go exposes web/dist to Go (§13.15)
│
└── test/
    ├── e2e/                        kind-based end-to-end suites (§20.4)
    │   ├── stack/                  Runs the Portal and devsync, signs users in, reaches into the cluster
    │   └── environment/            Settings of the stack: cluster, Portal, chart, catalog
    ├── integration/                The Portal and the Agent together, in one process (§20.3)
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
2. A `_test.go` file **MUST** have a sibling source file with the same base name. There are two exceptions: `main_test.go` containing nothing but `TestMain`, and files under `test/e2e/` and `test/integration/`, which test several components together rather than one source file.
3. Test function names start with the identifier under test: `TestRolloutManager_NextStep_SkipsReadyPods`, `TestComputeStorageGb`. The first letter is compared case-insensitively, so the test of an unexported `parseLine` is `TestParseLine`.
4. Tests use the same package name as the code (white-box) unless the package's public API is what is being verified, in which case `package foo_test` in the same `x_test.go` file is allowed.
5. Table-driven tests are the default for pure functions. Each case has a `name` field and runs under `t.Run`.

#### 4.2.3 Shared test helpers

Helpers used by more than one test file **MUST NOT** live in a `_test.go` file. They go in `internal/testutil` (or a `<pkg>test` sub-package next to the package they support, for example `internal/portal/db/dbtest`). These are regular packages with their own tests where non-trivial.

#### 4.2.4 Documentation and readability

1. Every package other than `main` has a `doc.go` with a package comment that states what the package is for, what it deliberately does not do, and its main entry points. A `main` package carries its package comment in `main.go`.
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

Handlers (`httpapi`) call services (`instances`, `teams`, `catalog`, `operations`, `gitops`). Services call the sqlc-generated queries of `db/dbgen` directly. Services do not import `httpapi`. Cross-service calls go through narrow interfaces declared by the consumer.

Changes to the catalog and to teams are plain functions that take the caller's transaction and the `audit.Source` (who, and from where), such as `catalog.UpdateVersion(ctx, tx, by, id, input)`. There is no service type to construct, because they have no dependencies, and the API and the importer (§13.1) share every rule while an import stays one transaction. A service returns a `*problem.Error` for what the user can put right; `httpapi` maps its code to the status of §14.1. Any other error is internal. Permissions are the handler's business (§13.4).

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
5. **Shared field names.** Keys are `snake_case` and are defined once, as constructor functions in `internal/logging/fields.go`: `logging.Component`, `RequestID`, `UserID`, `Cluster`, `InstanceID`, `Instance(namespace, name)`, `ChangeID`, `OperationID`, `SessionID`, `Engine`, `Pod`. Code uses these helpers rather than spelling the key, so one concept has one key in every binary (§18.1). Errors are always attached with `zap.Error(err)` (key `error`). Duration fields are named with a `_seconds` suffix, such as `duration_seconds` and `retry_in_seconds`.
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
9. **Secrets never reach a logger.** `secret.Value` (`internal/secret`) is the one type for sensitive strings: configuration secrets, instance passwords, tokens. It implements `fmt.Formatter`, `fmt.Stringer`, `fmt.GoStringer`, `json.Marshaler` and `encoding.TextMarshaler`, each yielding `[REDACTED]`, and holds the plaintext behind a pointer, because `fmt` prints unexported struct fields by reflection without calling their methods. Any other secret-bearing type behaves the same way. That covers `zap.Stringer`, `zap.Any` (which prefers `fmt.Stringer`) and `zap.Reflect` (which uses the JSON encoder), as well as `fmt` verbs. The only way to obtain the plaintext is the explicit `Reveal()` method, and its result is never passed to a logger, an error, or an audit entry.
10. **Third-party libraries write to the same core.** Several dependencies have their own logging interfaces. Each bridge is its own subpackage of `internal/logging`, so that a binary links only the libraries it uses (the Portal must not link controller-runtime, §4.1). Each `main` calls the installers it needs. Nanaki's own code never calls `logr`, `log/slog`, `klog` or the standard `log` package directly; only these subpackages import them.

    | Library | Its interface | Bridge |
    |---|---|---|
    | controller-runtime, client-go | `logr.Logger`, `klog` | `kubelog.Install(logger)` in `internal/logging/kubelog`: builds `zapr.NewLogger(logger)` and passes it to both `ctrl.SetLogger` and `klog.SetLogger`. Called by the Controller and the Agent. |
    | Echo v5 | `*slog.Logger` (`e.Logger`) | `echolog.New(logger)` in `internal/logging/echolog` returns `slog.New(zapslog.NewHandler(logger.Core()))` from `go.uber.org/zap/exp/zapslog`. (Verified against `zap/exp` v0.3.0: `NewHandler(core, ...HandlerOption)`.) |
    | grpc-go | `grpclog.LoggerV2` | `grpclog.Install(logger)` in `internal/logging/grpclog` calls `grpclog.SetLoggerV2(zapgrpc.NewLogger(logger.Named("grpc")))`. gRPC's own chatter is emitted at `warn` and above. Called by the Portal and the Agent. |
    | go-redis | `Printf` | `redislog.Install(logger)` in `internal/logging/redislog` calls `redis.SetLogger`. Everything is logged at `debug`, because the library does not grade its messages. Called by the Controller and the Agent. |
    | OpenTelemetry | `otel.ErrorHandler` | `otellog.Install(logger)` in `internal/logging/otellog`. Traces that cannot be sent are a warning. Called by the Portal. |
    | Standard `log` (used internally by a few dependencies) | global | `zap.RedirectStdLog(logger)` in `main` |

    Reconcilers therefore hold a `*zap.Logger` field like every other type and derive a per-request child (`r.logger.With(logging.Instance(req.Namespace, req.Name))`); they do not use controller-runtime's `log.FromContext`.
11. **The CLI** writes command output to stdout through its own formatters, not through the logger. zap (console encoder, stderr) is used only for `--debug` diagnostics.
12. **Tests** use `zaptest.NewLogger(t)` when they only need a logger, and `zaptest/observer` when they assert on what was logged (redaction tests, "logged exactly once" tests). Tests never construct a production logger.

### 4.3 Enforcement

`tools/filelint` is a `golang.org/x/tools/go/analysis` multi-checker run by `make lint` and in CI. It fails the build when:

| Check | Rule |
|---|---|
| `methodfile` | A method's receiver type is declared in a different file of the same package. Methods in generated files are exempt; a hand-written method on a generated type is reported (wrap the type instead). §4.2.1 rule 1. |
| `testfile` | A `_test.go` file has no sibling source file with the same base name (except `main_test.go` and files under `test/e2e/` and `test/integration/`). §4.2.2 rule 2. |
| `testname` | A `Test*` function in `x_test.go` exercises no identifier declared in `x.go` (heuristic: the test name's first segment must match a top-level identifier in `x.go`, comparing the first letter case-insensitively). Not applied under `test/e2e/` and `test/integration/`. §4.2.2 rule 3. |
| `bannedfile` | A file is named `util.go`, `utils.go`, `helpers.go`, `common.go` or `misc.go`. §4.2.1 rule 5. |
| `pkgdoc` | A non-`main` package lacks `doc.go` with a package comment, or a `main` package has no package comment in `main.go`. Packages consisting only of generated files or only of tests are exempt. §4.2.4 rule 1. |

`golangci-lint` additionally enables at least: `errcheck`, `govet`, `staticcheck`, `revive` (with `exported` rule so missing doc comments fail), `gocritic`, `errorlint`, `contextcheck`, `bodyclose`, `sqlclosecheck`, `gosec`, `misspell`, `unparam`, `funlen` (60 lines / 40 statements, tests excluded), `nestif`, `depguard` (to enforce the import boundaries in §4.1).

The logging rules of §4.2.7 are enforced by the same linter run:

| Linter | Rule |
|---|---|
| `depguard` | Outside `internal/logging` and its subpackages, importing `log`, `log/slog`, `k8s.io/klog/v2`, `github.com/go-logr/logr` or any other logging library (`logrus`, `zerolog`) is an error. |
| `forbidigo` | Forbidden everywhere: `zap.L`, `zap.S`, `zap.ReplaceGlobals`, and `.Sugar()` on a logger. Forbidden outside `cmd/`, `tools/` and `internal/cli` (the places that print to a terminal): `fmt.Print`, `fmt.Printf`, `fmt.Println`, and the `print`/`println` built-ins. Forbidden outside `cmd/` and `tools/`: `.Fatal(` and `.Panic(` on a `*zap.Logger`. |

A misspelt pattern in `.golangci.yml` disables a rule without any error. `tools/lintcheck`, the last step of `make lint`, therefore lints the fixtures under `test/fixtures/lint/testdata`, each of which breaks one `depguard` or `forbidigo` rule on a line marked `// want <linter>`, and fails if the findings and the markers differ.

### 4.4 Frontend conventions

Specified in §15.2. In short: TypeScript `strict`, one component per file named after the component, a colocated `Component.test.tsx` per component with logic, feature folders, no default exports except route modules, API types generated from `api/openapi/portal.yaml`.

### 4.5 Makefile targets

| Target | Does |
|---|---|
| `make generate` | `controller-gen` (deepcopy, and raw CRDs into `api/crds/`), then `tools/crdwrap` (wraps each CRD into `charts/nanaki-cluster/templates/crds/`, §19.3), `buf generate`, `sqlc generate`, oapi-codegen (server and CLI client), and `@hey-api/openapi-ts` for the web client. |
| `make verify-generate` | Runs `generate` and fails if the working tree changed. Used in CI. |
| `make lint` | Independent stages, so `make -j4 lint` is much faster: `golangci-lint run`, `go run ./tools/filelint ./...`, `go run ./tools/lintcheck` (§4.3), `helm lint --strict` of both charts with the values in their `ci/`, `buf lint`, `buf breaking` against the protocol of the last release (`proto/released.binpb`; there is no way to skip it), `promtool` for the alerts and their tests (§18.5), web `eslint` and `tsc --noEmit`. |
| `make test` | Two independent stages, so `make -j2 test` is faster: `go test ./... -race` (unit + envtest + testcontainers), web `vitest run`. |
| `make test-e2e` | End-to-end suites in a kind cluster (§20.4). Starts their stack with `make e2e-up`, builds the Portal's image for one of them, and leaves the stack running for the next time. |
| `make e2e-up` / `make e2e-down` | The stack of the end-to-end tests. `e2e-down` deletes it with all of its data. |
| `make test-ui-e2e` | Playwright browser suite (§15.11) in the installed Google Chrome, against the stack of `make e2e-up`. It starts `tools/devsync` and a Portal with the web application built in. `npm --prefix web run test:e2e` runs the same suite against a development stack that is running already (§19.6), and starts the web application's development server itself; `NANAKI_URL` names another address. |
| `make package-charts VERSION=v1.2.3` | Packages both Helm charts for a release into `bin/charts` |
| `make package-cli VERSION=v1.2.3` | Builds the CLI for macOS, Linux and Windows, each for amd64 and arm64, as archives with `SHA256SUMS` in `bin/cli/v1.2.3` |
| `make publish-images VERSION=v1.2.3 IMAGE_REPOSITORY=…` | Builds the three images for amd64 and arm64 and pushes them (§19.1) |
| `make release-protocol` | Notes the present protocol of the Agents as the released one. Part of every release, and only then: what has not been released may still change |
| `make build` | Builds the web bundle into `web/dist`, then four Go binaries into `bin/`: `nanaki-portal`, `nanaki-controller`, `nanaki-agent` and `nanaki` (the CLI). The Portal is built with `-tags embedweb` so that it embeds the bundle (§13.15). |
| `make docker` | Builds images `nanaki-portal`, `nanaki-controller`, `nanaki-agent` (multi-stage, distroless, non-root). The Portal image embeds `web/dist`. |
| `make vendor-chart` | Fetches and verifies the pinned redis-ha chart (§8.3). |
| `make dev-services` / `make dev-services-down` | PostgreSQL and Keycloak only, in containers (§19.6). |
| `make dev-up` / `make dev-down` | Local stack: Postgres, Keycloak with a seeded realm, and a kind cluster with the Controller and the Agent (§19.6). |

### 4.6 Continuous integration

The repository **MUST** be buildable and testable with only: Go, Node, Docker, Git, `make`. (`make dev-up` and `make test-e2e` also need `kubectl` and `openssl`, and `make test-ui-e2e` Google Chrome.) CI runs `make verify-generate lint test build` on every PR, and `make test-e2e` followed by `make test-ui-e2e` on merge to `main`.

The pipelines are for GitHub Actions, because the module path and the default images name GitHub. `.github/workflows/ci.yaml` does the above; `release.yaml` publishes images, charts and the CLI when a version tag is pushed (§19.7). Every step is a target of the Makefile, so another CI system needs only a list of the same targets. Actions are pinned to a commit.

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
| oapi-codegen | 2.9.0 | Installed with `go get -tool`. Two settings are required: `name-normalizer: ToCamelCaseWithInitialisms` (`ID`, not `Id`) and `always-prefix-enum-values: true` (otherwise the value `engine` clashes with the type `Engine`). |
| kind | 0.33.0 | Local and e2e clusters. |
| promtool | 0.317.0 | Tests the alerts. It is the version of the Go module of Prometheus 3.317. |

### 5.2 Go modules

| Area | Module | Version | Notes |
|---|---|---|---|
| HTTP | `github.com/labstack/echo/v5` | v5.5.0 | PROJECT.md requires the latest Echo. See 5.4 for v5 API traps. Do not use v4. |
| HTTP | `github.com/oapi-codegen/runtime` | v1.10.0 | Needed by generated server code. |
| HTTP | `github.com/oapi-codegen/nullable` | v1.2.0 | Tells an omitted property from `null` in update bodies (§14.1). Used only for the properties that `null` clears, through `x-go-type` in the contract. |
| HTTP | `github.com/getkin/kin-openapi` | v0.153.0 | Reads the contract (`api/openapi`). |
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
| File lock | `github.com/gofrs/flock` | v0.13.2 | Of the CLI, for its credentials (§16.1). |
| Crypto | `golang.org/x/crypto` | latest | `nacl/box` for D-27. |
| Rate limiting | `golang.org/x/time` | latest | Client-side limiter for Bitbucket calls. |
| Analysis | `golang.org/x/tools` | latest | `go/analysis` framework for `tools/filelint`. |
| Logging | `go.uber.org/zap` | v1.28.0 | The only logging API in Nanaki's Go code (§4.2.7). Includes `zapgrpc` and `zaptest`. |
| Logging | `go.uber.org/zap/exp` | v0.3.0 | `zapslog`: routes Echo's `*slog.Logger` into zap. |
| Logging | `github.com/go-logr/zapr` | v1.3.0 | Routes controller-runtime and client-go (`logr`, `klog`) into zap. |
| Config | `github.com/knadh/koanf/v2` | v2.4.1 | YAML file + environment overrides, decoded with `github.com/go-viper/mapstructure/v2`. Used only by `internal/configload`. |
| Lua, only in tests | `github.com/yuin/gopher-lua` | v1.1.2 | Runs the health checks for Argo CD, which uses it too |
| CLI | `github.com/spf13/cobra` | v1.10.2 | With `golang.org/x/term` v0.49.0, which tells whether somebody is looking. |
| Cron parsing | `github.com/robfig/cron/v3` | v3.0.1 | Validation of snapshot schedules only. |
| Versions | `golang.org/x/mod` | latest | `semver`, for comparing engine versions (rule U2). |
| Metrics | `github.com/prometheus/client_golang` | v1.25.0 | |
| Tracing (optional) | `go.opentelemetry.io/otel` | v1.48.0 | Off by default. With `otel/sdk` and `otlptracehttp` of the same version. The spans are made by hand (§18.4), without instrumentation libraries. |
| Tests | `github.com/stretchr/testify` | v1.12.1 | `require` and `assert` only; no suites. |
| Tests | `github.com/testcontainers/testcontainers-go` | v0.45.0 | Portal database tests, engine tests. |
| Azure | `github.com/Azure/azure-sdk-for-go/sdk/security/keyvault/azsecrets` | v1.5.1 | Controller only. |
| Azure | `github.com/Azure/azure-sdk-for-go/sdk/azidentity` | v1.15.0 | `NewWorkloadIdentityCredential`. |

No third-party Bitbucket client library is used. The maintained options are either Cloud-only or stale; `internal/portal/gitops/bitbucketdc` is a thin hand-written client over about fifteen endpoints (§13.6.4).

**IDs.** All primary keys are UUID version 7 (time-ordered). Use the Go standard library `uuid` package (`uuid.NewV7()`, present in Go 1.27.5). No third-party UUID module is needed. Generation is wrapped in `internal/naming.NewID()` so there is one call site.

**Foreign Kubernetes APIs.** Nanaki reads and writes three resource kinds it does not own: cert-manager `Certificate`, Dragonfly `Dragonfly`, and (optionally) Prometheus `ServiceMonitor`. It **MUST NOT** import those projects' Go modules. Instead `internal/foreignapi` declares minimal typed mirrors of exactly the fields Nanaki reads or writes, with JSON tags, plus converters to and from `unstructured.Unstructured`. `ServiceMonitor` needs no type: the chart renders it and Nanaki only passes it on. Because the types leave fields out, an existing resource **MUST NOT** be read into one and written back; it is changed with a patch. Contract tests create the examples of §9.3 on an API server that has the projects' real CRDs installed, with strict field validation. The CRDs are kept unmodified under `test/fixtures/crds/`, with their versions and checksums (§20.2). This keeps the dependency graph small and decouples Nanaki from operator release cadence.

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
| `@hey-api/openapi-ts` | 0.99.0 | Generates the typed API client from `api/openapi/portal.yaml`. Its functions return the content of the answer and throw on errors (`openapi-ts.config.ts`). Chosen over `openapi-typescript` because it declares TypeScript 6 support. The HTTP runtime it generates does not compile under `exactOptionalPropertyTypes`, so generated files carry `// @ts-nocheck`; code that calls them is still fully checked. |
| `vitest` | 5.1.2 | |
| `@testing-library/react` | 16.3.3 | With `@testing-library/user-event` 14.6.15 and `@testing-library/jest-dom` 8.0.0. |
| `msw` | 3.0.13 | API mocking in component tests. Requests without a handler fail the test (`onUnhandledFrame: 'error'`; version 2 called it `onUnhandledRequest`). |
| `@playwright/test` | 1.66.1 | Browser end-to-end tests. |
| `jsdom` | 31.3.0 | The browser of component tests. It has no `EventSource`, no layout and no navigation; `src/test/` stands in for them. |
| `eslint` | 10.17.0 | Flat config. With `typescript-eslint` 8.77.0, `eslint-plugin-react-hooks` 7.1.1, `eslint-plugin-react-refresh` 0.5.8. |
| `prettier` | 3.10.3 | |

No OIDC library is used in the browser (D-25).

### 5.4 Echo v5 notes for implementers

Echo v5 differs from the v4 API that most examples and older generated code use. The following are the points that cause silent bugs:

1. Handler signature is `func(c *echo.Context) error`. `Context` is a struct. There is no custom-context embedding; attach request-scoped values with `c.Set` and read them with `echo.ContextGet[T](c, key)`.
2. The error handler signature is `func(c *echo.Context, err error)` (arguments swapped relative to v4).
3. `echo.ErrNotFound` and `echo.ErrMethodNotAllowed` are **not** `*echo.HTTPError`. Derive the status with `echo.StatusCode(err)`; a v4-style type assertion turns 404 and 405 into 500.
4. `e.Logger` is a `*slog.Logger`. Nanaki logs with zap (§4.2.7), so set `e.Logger = echolog.New(logger)`; framework messages then go to the same zap core. Request logs come from `middleware.RequestLoggerWithConfig`, whose mandatory `LogValuesFunc` writes one zap entry per request. `middleware.Logger` no longer exists.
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
2. A name **MUST NOT** end with any reserved suffix: `-server`, `-haproxy`, `-configmap`, `-health`, `-credentials`, `-tls`, `-pdb`, `-sentinel`, `-secret`, `-redis`, `-proxy`, or match `-announce-[0-9]+$` or `-[0-9]+$`. It **MUST NOT** be `true`, `false`, `yes`, `off` or `null` (the redis-ha chart writes the name into YAML without quotes), nor `app` or `release` (the chart also uses the name as the *key* of a pod label, `<name>: replica`, which would replace a label its selectors rely on), nor `default` or `kubernetes` (Kubernetes has objects of these names. The ServiceAccount of a Redis instance is called like the instance, and would take over the one that all other pods of the namespace use).
3. A managed instance's name **MUST** be unique within its cluster across **both** engines, regardless of namespace. It **MUST** also differ from the name of every unmanaged instance the Agent has reported in the target engine namespace.
4. Names are immutable.

Rule 2 exists because every instance derives several Kubernetes object names from its own name, and all instances of an engine share one namespace (D-07): without it, a Redis instance named `foo-haproxy` would collide with the HAProxy Service of an instance named `foo`. A test derives every possible collision from the object names below and fails if a needed suffix is not reserved, so the list cannot fall behind when an object is added. Rule 3 is cluster-wide, not per namespace, so that one name identifies one instance per environment: the CLI addresses instances as `<environment>/<name>`, and Key Vault secret names are derived from the instance name in a vault shared by the whole environment. The derived names are:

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
// Its one canonical serialisation is produced by CanonicalJSON (below): the
// field order of this struct, sorted map keys, no HTML escaping. That form is
// stable and is compared byte-for-byte when detecting out-of-band manifest edits.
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
    StorageGb        int    `json:"storageGb"`        // PVC size per pod, GiB; system-derived, grow-only
    StorageClassName string `json:"storageClassName"` // copied from the environment at creation; never changes
}

type DragonflyOptions struct {
    Shards   int              `json:"shards"`             // --proactor_threads and CPU cores
    Snapshot *SnapshotOptions `json:"snapshot,omitempty"` // present iff a snapshot volume exists
    Tiering  *TieringOptions  `json:"tiering,omitempty"`  // present iff SSD tiering is enabled
}

type SnapshotOptions struct {
    Cron             string `json:"cron"`             // 5-field cron; "" pauses the schedule but keeps the volume
    StorageGb        int    `json:"storageGb"`        // PVC size per pod, GiB; fixed at creation
    StorageClassName string `json:"storageClassName"` // copied from the environment at creation; never changes
}

type TieringOptions struct {
    StorageGb        int    `json:"storageGb"`        // PVC size per pod, GiB; fixed at creation
    StorageClassName string `json:"storageClassName"` // copied from the environment at creation; never changes
}
```

**Values pinned at creation.** A storage class cannot be changed on an existing volume claim template: the `RedisInstance` CRD rejects the change, and the Dragonfly operator ignores it. The environment's storage class is therefore copied into the InstanceSpec when the instance is created, and the renderer always uses the copy. An admin who later changes an environment's storage class affects new instances only, and re-rendering an existing instance never produces a manifest the cluster would refuse. The `storageClassName` fields are set by the server; no API request can supply or change them.

**Canonical serialisation.** `instancespec.CanonicalJSON(spec InstanceSpec) ([]byte, error)` is the only function that serialises an InstanceSpec for the `nanaki.jkratz55.github.io/spec` annotation, for the `desiredSpecEtag`, and for equality checks. It encodes with `json.NewEncoder` after `SetEscapeHTML(false)` and trims the trailing newline. Plain `json.Marshal` **MUST NOT** be used for these purposes: it escapes `<`, `>` and `&`, which would make the annotation differ from what a human or another tool writes. A spec read back from PostgreSQL `jsonb` (which reorders object keys) is always unmarshalled into the struct and re-serialised through `CanonicalJSON` before any comparison.

**Catalog reference.** Rendering and validation need to know what a version string means. They take it as a small value type declared here, not as a Portal type, so that shared packages never import `internal/portal`:

```go
// VersionRef is the part of a catalog version entry that shared code needs.
type VersionRef struct {
    Version string // semantic version, e.g. 8.12.2
    Image   string // repository:tag
    Status  string // active | deprecated | disabled
}
```

**Dragonfly snapshots.** `dragonfly.snapshot` being present means the instance has a snapshot volume. A user may ask for the volume without a schedule (`cron: ""`): Dragonfly then still writes a snapshot on shutdown and loads it on start, and a schedule can be added later without recreating the instance. The provisioning form, API and CLI expose this as a "Snapshots" switch with an optional schedule (§14.4, §15.7.2, §16.2).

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
| Snapshot cron schedule (with a "Snapshots" switch, so a volume can exist without a schedule) | | ✓ | `dragonfly.snapshot`, `dragonfly.snapshot.cron` |
| Tiering | | ✓ | `dragonfly.tiering` |

### 6.5 Validation rules

`instancespec.Validate` is the single validator. It is called by the Portal API on create, update and both validate endpoints, and by the GitOps indexer when it reads a spec from Git (errors are recorded, not fatal). The CLI does not link it; it relies on the server (§16.3).

```go
func Validate(spec InstanceSpec, existing *InstanceSpec, catalog CatalogView,
    opts ValidateOptions) []FieldError

// CatalogView is the read-only catalog access Validate needs. The Portal
// implements it over its database; tests use the in-memory one in
// internal/instancespec/instancespectest.
type CatalogView interface {
    Environment(name string) (settings EnvironmentSettings, exists, active bool)
    Version(engine Engine, version string) (entry VersionRef, exists bool)
    Team(slug string) (exists, active bool)
    CostCenter(code string) (exists, active bool)
    ConfigKey(engine Engine, key string) (entry ConfigKey, exists bool) // includes status and constraints
}

type ValidateOptions struct {
    AllowDowngrade bool // rule U2; the API sets it only for platform admins
}
```

`existing` is nil on create.

**Limits apply to what a request changes.** On update, a value that is the same as in `existing` is not rejected because an admin has since tightened a limit or retired a catalog entry. Otherwise, lowering an environment's `maxMemoryMb` below the size of an existing instance would stop that instance from ever being upgraded. This covers the policy checks V3 (inactive environment, engine switched off), V4, V6, V7, V8, F2, R3 and the environment's part of F3. Rules without which an instance could not run or its manifest could not be rendered always apply: V1, V2, V9, R2, F1, F5, Dragonfly's own memory floor in F3, a tiering volume that is too small for the shards, the configuration deny-list, and a `disabled` version (disabling one is how admins force instances off it).

A mistake that breaks two rules for the same field is reported once.

Every `FieldError` has `Field` (JSON path such as `dragonfly.shards`), `Code` (machine-readable, below) and `Message`.

**Common**

| # | Rule | Code |
|---|---|---|
| V1 | `specVersion == 1` | `unsupported_spec_version` |
| V2 | `name` satisfies §6.2 rules 1 and 2 | `invalid_name` |
| V3 | `engine` is a supported engine; `environment` exists, is active, and has the engine enabled | `unknown_engine`, `unknown_environment`, `engine_not_enabled` |
| V4 | `team` and `costCenter` exist and are active. On update, a value that is unchanged from `existing` is accepted even if it has since been deactivated, so that deactivating a cost center does not block unrelated changes | `unknown_team`, `unknown_cost_center` |
| V5 | `version` exists for the engine and has status `active` (on create) or `active`/`deprecated` (unchanged on update) | `unknown_version`, `version_not_selectable` |
| V6 | `memoryMb` is within the environment's `[minMemoryMb, maxMemoryMb]` for the engine and is a multiple of `memoryStepMb` | `memory_out_of_range`, `memory_not_on_step` |
| V7 | `replicas` is in the environment's `allowedReplicas` for the engine | `replicas_not_allowed` |
| V8 | Every `config` key is in the allow-list for the engine with status `active`, is not on the hard deny-list (§6.8), and its value satisfies the key's type and constraints. On update, an entry whose key and value are unchanged from `existing` is accepted even if the key has since been disabled (the deny-list still applies). No value may contain a control character, U+2028 or U+2029, and no value may exceed 256 characters (`CheckConfigText`). At most 32 entries | `config_key_not_allowed`, `config_value_invalid`, `config_too_many_entries` |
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
| F4 | If `snapshot` is set and `cron != ""`, `cron` is a plain 5-field expression. Extensions that cron libraries accept and Dragonfly does not (`@daily`, a `TZ=` prefix) are refused | `invalid_cron` |
| F5 | If `snapshot` is set, `snapshot.storageGb × 1024 ≥ memoryMb × 1.2` | `snapshot_volume_too_small` |
| F6 | If `tiering` is set, `tiering.storageGb × 1024 ≥ shards × 256` and `≤ env.dragonfly.maxTieringStorageGb` and the environment has `tieringEnabled`. On update the volume is fixed, so instead `shards × 256 ≤ tiering.storageGb × 1024` limits the shards | `tiering_storage_out_of_range`, `tiering_not_available`, `shards_out_of_range` |

**Update-only** (when `existing != nil`)

| # | Rule | Code |
|---|---|---|
| U1 | `engine`, `name`, `environment` unchanged | `immutable_field` |
| U2 | `version` is unchanged or strictly greater by semantic version. A lower version requires the `allowDowngrade` request flag, which only platform admins may set | `downgrade_not_allowed` |
| U3 | `redis.storageGb ≥ existing.redis.storageGb`, and `redis.storageClassName` unchanged | `storage_cannot_shrink`, `immutable_field` |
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

For Redis a config entry becomes a `redis.conf` line through the chart's `redis.config` map. An empty value is written as `""`, because Redis refuses to start if nothing follows the name of a setting. Other values are written as they are: some settings take several arguments. For Dragonfly it becomes the argument `--<key>=<value>` in `spec.args`.

**Key names.** Redis keys match `^[a-z][a-z0-9-]{0,63}$` and Dragonfly keys `^[a-z][a-z0-9_]{0,63}$`. Requiring lower case matters: Redis ignores the case of setting names, so `RequirePass` would otherwise slip past the deny-list. A `pattern` constraint has to match the whole value, whether or not it is written with anchors.

**Hard deny-list.** These keys are rejected by code even if an admin adds them to the catalog, because Nanaki manages them or because they would break the deployment:

- Redis: `requirepass`, `masterauth`, `masteruser`, `port`, `tls-*` (any key with that prefix), `bind`, `dir`, `dbfilename`, `replicaof`, `slaveof`, `rename-command`, `include`, `loadmodule`, `protected-mode`, `maxmemory`, `daemonize`, `pidfile`, `logfile`, `unixsocket`, `user`, `aclfile`, `min-replicas-to-write`, `min-replicas-max-lag` and their old names `min-slaves-*` (failovers rely on them, §8.7.4), and any key beginning with `sentinel`.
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

**The type `bool` is only for Dragonfly.** Its values are `true` and `false`, which Redis does not understand: a Redis setting of this kind has the type `enum` with the values `yes` and `no`. The Portal and a CHECK constraint refuse anything else.

**Every value the catalog accepts must be one the engine starts with.** `test/integration/settings_test.go` builds the `redis.conf` of an instance, and the arguments of Dragonfly, from the seed data and starts the real engines with the limits, every enum member and the empty text. A new seed row needs no test of its own, unless it is a `string`.

Dragonfly aborts on unknown flags. Before an admin adds a Dragonfly key, they must confirm the flag exists in every `active` catalog version; the admin UI shows this warning.

### 6.9 Instance status (Portal view)

`instances.status` is derived, never set directly by a handler. `instances.DeriveStatus(state)` in `internal/portal/instances/status.go` implements the table. The first matching row wins.

| # | Condition | Status |
|---|---|---|
| 1 | `deleted_at` is set | `deleted` |
| 2 | Managed, never observed, create change request is `declined`, `cancelled` or `failed` | `rejected` |
| 3 | Managed, never observed, create change request is `pending`, `pr_open` or `awaiting_approval` | `requested` |
| 4 | A delete change request is `merged`, or observed phase is `TERMINATING` | `deleting` |
| 5 | Managed, never observed: its create change request is `merged`, or its manifest was found in Git and there is none | `provisioning` |
| 6 | Managed, previously observed, Agent reported the resource removed, no merged delete change request | `missing` |
| 7 | Observed phase `PENDING` or `PROVISIONING` | `provisioning` |
| 8 | Observed phase `UPDATING` | `updating` |
| 9 | Observed phase `DEGRADED`, or one that this Portal does not know because the Agent is newer | `degraded` |
| 10 | Observed phase `FAILED` | `failed` |
| 11 | Observed phase `READY` | `ready` |

Staleness is orthogonal to status and is a property of the **cluster connection**, not of how recently an instance changed. The Agent sends an update only when something about an instance changes (§11.3), so a healthy, quiet instance can legitimately have an old `observedAt`. An instance is `stale` exactly when its cluster is not connected (`clusters.connected = false`, which the liveness sweeper sets once heartbeats stop for `agents.disconnectAfter`, §13.7.2). Read models expose `observedAt` (when the Portal last recorded a change for the instance), the cluster's `connected` flag and `lastHeartbeatAt`. The UI renders a "cluster disconnected since ..." badge instead of inventing an `unknown` status.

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
| `declined` | Pull request declined or deleted in Bitbucket, or rejected by an admin in the Portal. | ✓ |
| `cancelled` | Withdrawn by the requester or an admin before merge. | ✓ |
| `failed` | Unrecoverable error. `error` holds the reason as `<code>: <message>` (codes: §13.6.5). | ✓ |
| `superseded` | Merged, but a later `delete` of the same instance was applied before the cluster ever reported this change. | ✓ |

At most one change request in `pending`, `pr_open` or `awaiting_approval` may exist per instance (D-30), enforced by a partial unique index. Several may be `merged` at once; a `merged` change request becomes `applied` when the Agent reports its change ID or that of a later-merged change request of the same instance. When a later-merged `delete` is applied instead, the earlier `merged` change requests of that instance become `superseded`. Applying a `delete` also sets `instances.deleted_at` and the status `deleted` in the same transaction, which frees the name (§13.6.5).

### 6.11 Operation lifecycle

`queued` → `dispatched` → `running` → `succeeded` | `failed`. Also `timed_out` (deadline passed in any non-terminal state).

| Kind | Params | Applies to | Default deadline |
|---|---|---|---|
| `restart` | none | all | 30 min |
| `flush` | `db` (optional int 0 to 15; absent means all databases) | all | 2 min |
| `diagnostic` | `diagnostic` (see below), kind-specific params | all | 30 s |
| `reveal_credentials` | `recipientPublicKey` (set by the Portal, D-27) | all with a discoverable Secret | 15 s |
| `rotate_credentials` | none | managed only | 45 min |

Diagnostic kinds and engine support:

| `diagnostic` | Command(s) | Redis | Dragonfly |
|---|---|---|---|
| `info` | `INFO` (Redis: `INFO everything`; Dragonfly: `INFO ALL`) | ✓ | ✓ |
| `slowlog` | `SLOWLOG GET <count>` (count 1 to 128, default 50), `SLOWLOG LEN` | ✓ | ✓ |
| `latency` | `LATENCY LATEST`, `LATENCY DOCTOR`; with `event` param also `LATENCY HISTORY <event>` | ✓ | ✗ (Dragonfly has no `DOCTOR` or `HISTORY`, and its `LATEST` is always empty; UI points to `INFO LATENCYSTATS` in the info view) |
| `memory_stats` | `MEMORY STATS` | ✓ | ✓ (different, smaller field set) |
| `memory_doctor` | `MEMORY DOCTOR` | ✓ | ✗ |
| `client_list` | `CLIENT LIST` | ✓ | ✓ |
| `config` | `CONFIG GET *` with secret-bearing keys removed | ✓ | ✓ |
| `sentinel` | `SENTINEL MASTER`, `SENTINEL REPLICAS`, `SENTINEL SENTINELS` | ✓ | ✗ |
| `ping` | `PING` on every pod, with round-trip time | ✓ | ✓ |
| `events` | Kubernetes events for the instance's workloads and pods, newest first, last 60 minutes, at most 200 | ✓ | ✓ |
| `logs` | Tail of one container's log. Params: `pod` (required; any engine or proxy pod of the instance), `container` (default by pod: `redis` for a Redis engine pod, `dragonfly` for a Dragonfly pod, `haproxy` for a proxy pod; any other container of that pod, such as `sentinel`, `split-brain-fix` or the exporter, may be named), `tailLines` (1 to 1000, default 200), `previous` (bool) | ✓ | ✓ |

At most five diagnostics per instance may be unfinished at the same time; another one is refused with `409 operation_in_progress`. Otherwise one person could occupy the Agent for a whole cluster.

An unsupported combination is rejected by the Portal with `422 diagnostic_not_supported` before any command is dispatched. The support matrix lives in one place, `internal/engine/capabilities.go`, and is exposed by the API (`GET /capabilities`, §14.2) so the UI can hide unsupported tabs.

### 6.12 Environment settings

Each environment row carries a `settings` JSON document. It is the cluster-specific input to manifest rendering and validation. Defined in `internal/instancespec/environment_settings.go`; `ParseEnvironmentSettings` reads a document onto the defaults shown below, so any key may be left out; unknown keys are an error. (Defaults have to be applied while decoding: afterwards `"enabled": false` and a missing `enabled` look the same.) The optional sections `tls` and `keyVault` are absent by default, and take the defaults shown for whatever they leave out when present.

```jsonc
{
  "production": false,                       // UI badge; stricter confirmations
  "mergePolicy": "auto",                     // "auto" | "approval" (D-01)
  "networkPolicy": {
    "enabled": true,
    "monitoringNamespaces": ["monitoring"],  // may scrape exporter and metrics ports; [] = nobody (no rule is emitted)
    "monitoringPodSelector": {},             // optional labels; when set, only matching pods in those namespaces are allowed,
                                             // e.g. {"app.kubernetes.io/name": "prometheus"} (recommended for Dragonfly, §9.4)
    "nanakiNamespace": "nanaki-system",      // Controller and Agent
    "dragonflyOperatorNamespace": "dragonfly-operator-system"
  },
  "tls": {                                   // omit to make TLS unavailable in this environment
    "issuerKind": "ClusterIssuer",
    "issuerName": "internal-ca",
    "issuerGroup": "cert-manager.io",
    "duration": "8760h",
    "renewBefore": "720h",
    "clusterDomain": "cluster.local"         // DNS domain of the cluster, for the names in Dragonfly certificates;
                                             // the same as clusterDomain of the Controller and the Agent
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

**Validation.** `ValidateSettings` checks a document before it is stored; every problem has the code `invalid_setting` and the JSON path of the setting. It cannot know whether the namespaces, storage classes and issuers exist in the cluster. The limits of a disabled engine are not checked.

| Settings | Rule |
|---|---|
| `mergePolicy` | `auto` or `approval` |
| All namespaces | Valid DNS labels. The two engine namespaces differ, because each engine directory of the fleet repo holds a marker object with the same name (§10.4) |
| `networkPolicy.monitoringPodSelector` | Valid label keys and values |
| `tls` | `issuerName` and `issuerGroup` set; `issuerKind` is `ClusterIssuer` or `Issuer`; `duration` at least 1h; `renewBefore` positive and shorter than `duration`. Both use Go syntax (`8760h`, not `365d`). `clusterDomain` is a DNS name |
| `keyVault` | `vaultUrl` is an `https://….vault.…` address; `secretNamePrefix` starts with a letter, has only letters, digits and dashes, and is at most 87 characters (so that prefix and name fit Key Vault's 127); `deletionPolicy` is `Delete` or `Retain`. When it is saved, the Portal also refuses a prefix that overlaps with that of another environment, active or not, with the same vault: one begins with the other, whatever the case. Names are unique only within an environment, so two instances would have the same secret |
| Memory limits | `memoryStepMb` and `minMemoryMb` positive; `maxMemoryMb ≥ minMemoryMb` |
| Replicas | `allowedReplicas` not empty and containing `defaultReplicas`. Redis: odd, 3 to 7. Dragonfly: at least 1 |
| `storageClassName` | Set for an enabled engine; `tieringStorageClassName` and `maxTieringStorageGb ≥ 1` when tiering is enabled |
| `redis` | `storageFactor > 0`; `maxMemoryPercent` 10 to 95; `cpuRequestMillis > 0`; `cpuLimitMillis`, when set, not below the request; `proxyReplicas ≥ 2` |
| `dragonfly` | `maxShards ≥ 1`; `minMemoryPerShardMb ≥ 0`; `snapshotStorageFactor ≥ 1.2`, or default snapshot volumes would fail rule F5 |
| `grafanaUrlTemplate` | Empty, or an `http` or `https` address once `{{namespace}}` and `{{name}}` are filled in |

Changing environment settings never rewrites existing manifests. New values take effect the next time an instance in that environment is created or changed through the Portal (the renderer always uses current settings together with the stored InstanceSpec). Admins are told this in the settings UI.

---

## 7. Kubernetes API

Group `nanaki.jkratz55.github.io`, version `v1alpha1` (D-17). Types live in `api/v1alpha1`. controller-gen writes the raw CRDs to `api/crds/`; `tools/crdwrap` turns them into Helm templates for the cluster chart (§19.3). Both kinds are namespaced and have a `status` subresource.

`groupversion_info.go` **MUST** build its scheme with `k8s.io/apimachinery/pkg/runtime.NewSchemeBuilder` rather than controller-runtime's `scheme.Builder`, so the Portal can import the types without linking controller-runtime (§4.1).

The code in `api/v1alpha1` is authoritative; the listings below explain it. Its tests create, for every rule, a resource that breaks it on a real API server.

Validation uses CEL rules in the CRD schema (`+kubebuilder:validation:XValidation`) where a pattern or a range is not enough. The API server estimates the cost of every rule when a CRD is installed and refuses the whole CRD if one is too expensive, which happens quickly for rules over maps and strings without a maximum length. No admission webhooks are used in v1, which avoids webhook certificates and availability coupling.

### 7.1 RedisInstance

Short name `rdi`. Printer columns: `Version` (`.spec.version`), `Replicas` (`.spec.replicas`), `Ready` (`.status.readyReplicas`), `Phase` (`.status.phase`), `Master` (`.status.master.pod`), `Age`.

```go
// RedisInstanceSpec is the desired state of one Redis Sentinel HA deployment.
// Every cluster-specific value (image, storage class, issuer) is explicit so that
// the manifest in Git fully describes what will run.
type RedisInstanceSpec struct {
    // Image is the full Redis image reference in repository:tag form.
    // Digest references are not supported because the embedded chart composes
    // the image as "<repository>:<tag>". The tag is everything after the last
    // colon and may not contain "/", so a registry port ("localhost:5000/redis")
    // is never mistaken for a tag.
    // +kubebuilder:validation:Pattern=`^[^@\s]+:[^@:/\s]+$`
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
    // CEL: limits.memory is present and positive, and requests.memory, if set,
    // does not exceed it. Quantities may be numbers or strings in YAML, so the
    // rules convert them with string() first.
    Resources corev1.ResourceRequirements `json:"resources"`

    // MaxMemoryPercent is the share of the memory limit given to Redis as
    // maxmemory. The remainder is headroom for fork copy-on-write and buffers.
    // +kubebuilder:default=75
    // +kubebuilder:validation:Minimum=10
    // +kubebuilder:validation:Maximum=95
    MaxMemoryPercent int32 `json:"maxMemoryPercent,omitempty"`

    // Config holds additional redis.conf settings. Keys managed by Nanaki
    // (see SPEC §6.8 deny-list) are rejected by the Controller. Keys and values
    // are restricted here as well, because each entry becomes one line of
    // redis.conf and must not be able to start another line.
    // +optional
    // +kubebuilder:validation:MaxProperties=32
    // +kubebuilder:validation:XValidation:rule="self.all(k, k.matches('^[a-z][a-z0-9-]{0,63}$'))",message="config keys must be lower-case letters, digits and dashes"
    Config map[string]ConfigValue `json:"config,omitempty"`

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

// ConfigValue is a single line of at most 256 characters without control
// characters: YAML takes some of them for line breaks. It is a type of its
// own because only the type of a map's values can carry limits: the same check
// as a CEL rule over the map exceeds the API server's cost budget, and the CRD
// could not be installed at all.
// +kubebuilder:validation:MaxLength=256
// +kubebuilder:validation:Pattern=`^[^\x00-\x1f\x7f-\x9f\x{2028}\x{2029}]*$`
type ConfigValue string

type PersistenceSpec struct {
    // Size of each pod's data volume. May grow, never shrink.
    // +kubebuilder:validation:XValidation:rule="quantity(string(self)).compareTo(quantity(string(oldSelf))) >= 0",message="size cannot be reduced"
    Size resource.Quantity `json:"size"`

    // StorageClassName for the data volumes. Immutable.
    // +kubebuilder:validation:MinLength=1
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
    // Replicas of HAProxy. The Controller uses 3 when unset. (A default in the
    // schema would only apply when "proxy" itself is present.)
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
    // SecretName in the vault: up to 127 letters, digits and dashes, starting
    // with a letter.
    // +kubebuilder:validation:Pattern=`^[a-zA-Z][0-9a-zA-Z-]{0,126}$`
    SecretName string `json:"secretName"`
    // DeletionPolicy decides what happens to the vault secret when the
    // instance is deleted.
    // +kubebuilder:default=Delete
    // +kubebuilder:validation:Enum=Delete;Retain
    DeletionPolicy string `json:"deletionPolicy,omitempty"`
}

type NetworkPolicySpec struct {
    Enabled bool `json:"enabled"`
    // MonitoringNamespaces may reach exporter and HAProxy metrics ports. Empty
    // means no monitoring access: no rule is generated (SPEC §8.11).
    // +optional
    MonitoringNamespaces []string `json:"monitoringNamespaces,omitempty"`
    // MonitoringPodSelector, when set, narrows monitoring access to pods with
    // these labels inside MonitoringNamespaces.
    // +optional
    MonitoringPodSelector map[string]string `json:"monitoringPodSelector,omitempty"`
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

    // FirstAvailableAt is set once and never cleared, when clients could connect
    // for the first time. From then on the instance may hold data, also if it
    // never was completely ready. RedisInstance.MayHoldData evaluates both.
    // +optional
    FirstAvailableAt *metav1.Time `json:"firstAvailableAt,omitempty"`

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
    // StartedAt is when this rollout began. Used for duration metrics and display.
    StartedAt      metav1.Time  `json:"startedAt"`
    // StepStartedAt is reset whenever (Step, Pod) changes. Every timeout in the
    // rollout manager is measured from this, never from StartedAt.
    StepStartedAt  metav1.Time  `json:"stepStartedAt"`
}

type InventoryEntry struct {
    Group string `json:"group,omitempty"`
    Kind  string `json:"kind"`
    Name  string `json:"name"`
}
```

Example, as the Portal writes it to the fleet repo (there with all keys sorted; the exact text of such files is in `test/fixtures/manifests/`):

```yaml
# Managed by Nanaki. Changes made by hand will be overwritten by the next Portal change.
# Checksum: sha256:…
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
    nanaki.jkratz55.github.io/spec: '{"specVersion":1,"engine":"redis","name":"orders-cache","environment":"prod-eastus2","team":"payments","costCenter":"CC-4411","version":"8.12.2","memoryMb":4096,"replicas":3,"tls":true,"config":{"maxmemory-policy":"allkeys-lru"},"redis":{"storageGb":8,"storageClassName":"managed-csi-premium"}}'
spec:
  image: public.ecr.aws/docker/library/redis:8.12.2-alpine
  version: 8.12.2
  replicas: 3
  resources:
    requests: {cpu: 500m, memory: 4Gi}
    limits: {memory: 4Gi}
  maxMemoryPercent: 75
  config:
    maxmemory-policy: allkeys-lru
  persistence:
    size: 8Gi
    storageClassName: managed-csi-premium
  tls:
    issuerRef: {group: cert-manager.io, kind: ClusterIssuer, name: internal-ca}
    duration: 8760h0m0s
    renewBefore: 720h0m0s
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
    // Engine of the instance this credential belongs to. Immutable.
    // +kubebuilder:validation:Enum=redis;dragonfly
    // +kubebuilder:validation:XValidation:rule="self == oldSelf",message="engine is immutable"
    Engine string `json:"engine"`

    // InstanceName is the RedisInstance or Dragonfly resource in the same
    // namespace that consumes the password. Immutable.
    // +kubebuilder:validation:XValidation:rule="self == oldSelf",message="instanceName is immutable"
    InstanceName string `json:"instanceName"`

    // There is deliberately no field for the Secret's name. It is always
    // "<metadata.name>-credentials". A configurable name would let one
    // InstanceCredential in a shared namespace claim another instance's Secret.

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

    // PasswordVersion is the version of key `password` in the Secret. Starts at 1.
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
    // Applying:     the new password is being made valid on the engine.
    // DualPassword: both passwords are valid; waiting for the grace period (Redis only).
    // Finalizing:   the grace period has ended; Redis pods are being replaced so
    //               that the previous password stops working.
    // A new rotation is refused while Rotation is set.
    // +kubebuilder:validation:Enum=Applying;DualPassword;Finalizing
    Phase string `json:"phase"`
    // FinalizeAfter is when the grace period ends (Redis only).
    // +optional
    FinalizeAfter *metav1.Time `json:"finalizeAfter,omitempty"`
    Message string `json:"message,omitempty"`
}

type KeyVaultStatus struct {
    // VaultURL and SecretName record where the password was last written. A
    // change to either in spec triggers a new sync.
    VaultURL              string      `json:"vaultUrl"`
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
| `data.previous-password` | The password being replaced. Present only while a rotation is in progress; removed when the rotation completes (§8.9.2) |
| `data.next-password` | A new password that not every Redis server accepts yet. Only the Controller may use it (§8.9.2) |
| name | Always `<InstanceCredential name>-credentials` |
| annotation `nanaki.jkratz55.github.io/password-version` | Integer version of `data.password`. **The Secret is the source of truth for the password version**; `status.passwordVersion` is copied from it (§8.9.1) |
| annotation `nanaki.jkratz55.github.io/rotation-request` | The `rotate-requested-at` value that produced the newest password. Written in the same update as `next-password`, which makes generation crash-safe (§8.9.2) |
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
| Replicas | 2, with leader election (Lease `nanaki-controller` in the Controller's own namespace) |
| Own namespace | Read from the `POD_NAMESPACE` environment variable, which the chart sets through the Downward API. Used for the leader-election Lease and as the always-allowed admin namespace in NetworkPolicies (§8.11). Startup fails if it is empty. |
| Flags | `--config=<path>` (required), `--metrics-bind-address=:8080`, `--health-probe-bind-address=:8081`, `--leader-elect=true`, `--log-level=info`, `--log-format=json` |
| Cache scope | `watchNamespaces` from config. Empty means all namespaces. The Helm chart sets it to the two engine namespaces (`redis`, `dragonfly`) so that the Controller needs only namespaced RBAC there. It needs the Dragonfly namespace because it reconciles `InstanceCredential` resources for Dragonfly instances. |
| Reconcilers | `redisinstance.Reconciler` (max 4 concurrent), `credential.Reconciler` (max 4 concurrent), `tlssecret.Janitor` (max 1, §8.10) |
| Optional APIs | Whether the cert-manager and Prometheus Operator CRDs are installed is checked at startup and every 5 minutes. When the answer changes, the Controller exits cleanly and is restarted, so installing cert-manager later needs no manual step. |
| Resync | Every object is re-reconciled at least every 10 minutes. A `RedisInstance` is reconciled every minute while it is Ready and every 10 seconds while it is not: no Kubernetes event announces that Sentinel has elected another master, or that there is none, so `status.master` and `Available` are only as fresh as the last look. An invalid instance is still observed, because only changing it is suspended. A paused one is observed when it or one of its objects changes. |
| Restart on changed APIs | `chart.CapabilityMonitor` performs the check of "Optional APIs" in every replica, not only in the leader. An API server that does not answer counts as no change. |
| Cache contents | Secrets and the other owned types are cached only with the label `app.kubernetes.io/managed-by=nanaki`, pods only with the instance label. The memory of the Controller therefore never holds unrelated Secrets. |

**Watches of `redisinstance.Reconciler`**

| Source | Trigger |
|---|---|
| `RedisInstance` (primary) | Generation change, or change of annotation `nanaki.jkratz55.github.io/restart-requested-at`, or deletion timestamp set |
| Owned `StatefulSet`, `Deployment`, `Service`, `ConfigMap`, `ServiceAccount`, `PodDisruptionBudget`, `NetworkPolicy`, `Secret`, `InstanceCredential` | Any change (drift correction and status) |
| `Pod` with labels `nanaki.jkratz55.github.io/engine=redis` and `nanaki.jkratz55.github.io/instance` | Mapped to the instance named by the label (rollout progress) |
| `Secret` with label `nanaki.jkratz55.github.io/instance` and name suffix `-tls` | Mapped to the instance (certificate renewal) |
| `Certificate` (unstructured) owned by a `RedisInstance` | Registered only when the cert-manager CRD is installed (see "Optional APIs" above) |

**Watches of `credential.Reconciler`**: `InstanceCredential` (generation change or change of annotation `nanaki.jkratz55.github.io/rotate-requested-at`), owned `Secret`.

### 8.2 Configuration file

`internal/controller/config/controller_config.go` defines the type; unknown keys are an error. Values shown are defaults.

```yaml
clusterName: ""                    # required while keyVault.enabled: the identifier of the cluster in the Portal,
                                   # which tells apart the secrets of clusters that share a vault (§8.9.4)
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
  dualPasswordCheckInterval: 30s   # how often both passwords are re-asserted during the grace period

keyVault:
  enabled: true                    # false = ignore spec.keyVault and report KeyVaultSynced=False/Disabled
  requestTimeout: 15s

tls:
  extraCaFile: ""                  # PEM bundle added to the system roots for outbound HTTPS (Key Vault through an inspecting proxy)
```

The file is read by the shared loader `internal/configload` (§13.2), so the same environment-override and `*File` rules apply to all three server binaries. `HTTPS_PROXY`, `HTTP_PROXY` and `NO_PROXY` are honoured for outbound HTTPS.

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
| `builder.go` | `Builder` | The entry point: `Build(ctx, ValuesInput)` returns the complete object set of an instance (values, rendering and post-processing). `BuildCertificate` returns the `Certificate` alone, which has to be applied before the rest can be built (§8.4 step 8). |
| `values.go` | `ValuesInput`, `BuildValues(ValuesInput) (map[string]any, error)` | Pure mapping from instance + config to chart values (§8.5). |
| `renderer.go` | `Renderer` | Renders templates to `[]*unstructured.Unstructured`. |
| `postprocess.go` | `PostProcessor` | The pipeline of §8.6. |
| `haproxy_tls.go` | `PatchReadOnlyFrontendTLS` | The single text patch of §8.6 step 7. |
| `network_policies.go`, `certificate.go` | | The objects of §8.11 and §8.10. |
| `serving_certificate.go` | `ServingCertificate` | What cert-manager issued: its hash and the PEM file for HAProxy (§8.10). |
| `capabilities.go` | `Capabilities`, `DiscoverCapabilities` | Kubernetes version and API availability. The caller decides how long to keep them. |

```go
//go:embed all:embedded/redis-ha
var chartFS embed.FS
// The "all:" prefix is required. Without it go:embed skips files beginning
// with "_", which silently drops _helpers.tpl and _configs.tpl.
```

Rendering uses the Helm v4 SDK as a template library only. The package paths and function names below are those of v4.3.3.

1. **Load** (once): walk `chartFS` into `[]*archive.BufferedFile` with names relative to the chart root; call `loader.LoadFiles` (`helm.sh/helm/v4/pkg/chart/v2/loader`).
2. **Capabilities**: start from `common.DefaultCapabilities.Copy()`. Set `KubeVersion` from `common.ParseKubeVersion(<server version>)`; never leave the default, which under `go test` is v1.20 and changes rendered output. Set `APIVersions` to exactly `v1`, `apps/v1`, `policy/v1`, `networking.k8s.io/v1`, plus `monitoring.coreos.com/v1` only when service monitors are enabled. The server version and CRD presence are discovered at startup and refreshed hourly.
3. **Values**: `cutil.ToRenderValues(chart, values, common.ReleaseOptions{Name: instance.Name, Namespace: instance.Namespace, IsInstall: true, Revision: 1}, caps)` (`helm.sh/helm/v4/pkg/chart/common/util`).
4. **Render**: `engine.Engine{}.RenderWithContext(ctx, chart, renderValues)` (`helm.sh/helm/v4/pkg/engine`). The result is a map from template path to rendered text.
5. **Split**: delete keys ending in `NOTES.txt`; call `rutil.SortManifests(files, nil, rutil.InstallOrder)` (`helm.sh/helm/v4/pkg/release/v1/util`); discard the returned hooks (the chart's two test Pods); decode each manifest with `sigs.k8s.io/yaml` into `unstructured.Unstructured`; skip empty documents.

`action.Install` in dry-run mode is **not** used: it needs an `action.Configuration`, fake clients and release storage, and returns a concatenated string that has to be split again.

The chart's templates contain no `lookup`, no random generation, no `now`, and no dependence on `.Release.IsUpgrade` or `.Release.Revision`. Rendering is therefore a pure function of `(chart, values, name, namespace, capabilities)`. `TestChart_UsesNoImpureTemplateFunctions` keeps it that way when the chart is upgraded.

### 8.4 Reconcile algorithm (`RedisInstance`)

Each step either completes, or records a condition and returns (with or without requeue). All steps are idempotent; the reconciler holds no in-memory state between invocations.

| # | Step | On not-ready / failure |
|---|---|---|
| 1 | Fetch the instance. If not found, return. | |
| 2 | If `deletionTimestamp` is set, run finalization (§8.12) and return. | |
| 3 | Ensure finalizer `nanaki.jkratz55.github.io/redisinstance`. | |
| 4 | If `spec.paused`, set `Reconciled=False/Paused`, update status, return without requeue. | |
| 5 | **Validate** what admission may not have, with the functions the Portal uses: `metadata.name` with `naming.ValidateInstanceName` (a hand-written `RedisInstance` named `foo-haproxy` would otherwise fight over objects with the instance `foo`); every `spec.config` key with `instancespec.CheckConfigKey` (deny-list of §6.8 and allowed characters); every `spec.config` value with `instancespec.CheckConfigText` (a single line without control characters, at most 256 characters); `spec.image` splits into repository and tag at the last colon. The CRD's CEL rules cover most of this (§7.1), but the Controller repeats it: each config entry becomes one line of `redis.conf`, and a value that smuggled in a newline would add arbitrary directives such as `requirepass`. | `Reconciled=False/InvalidSpec`, phase `Failed`, one warning event. Nothing is applied until the spec changes; steps 7 to 15 are skipped, step 16 is not. |
| 6 | **Stale-volume guard**, on first reconcile only (no StatefulSet exists, `status.inventory` is empty, `status.firstReadyAt` is unset): if a PVC named `data-<name>-server-<i>` already exists and is older than this `RedisInstance`, stop. It belongs to an earlier instance of the same name whose clean-up did not finish, and starting pods would silently attach that instance's data, possibly another team's. | `VolumesReady=False/StaleVolumesFound`, phase `Failed`, warning event naming the PVCs. After an admin removes them the next reconcile proceeds. |
| 6a | **Name guard.** If `StatefulSet/<name>-server` exists and this `RedisInstance` does not control it, stop before anything is scaled, grown or applied. Every later apply has the same guard for each object (§8.6.1). A redis-ha release of the same name has exactly these objects: taking them over would replace the configuration and password of a server in use, and deleting the instance would then destroy the release's data. | `Reconciled=False/NameInUse`, phase `Failed`, warning event naming the object. If the owner is an earlier `RedisInstance` of the same name, Kubernetes is still deleting its objects: `WaitingForCleanUp`, not a failure. |
| 7 | Ensure the child `InstanceCredential` named like the instance (owner reference, `engine: redis`, `instanceName`, `keyVault` copied from `spec.credentials.keyVault`). | Wait for `SecretReady=True`: `Reconciled=False/WaitingForCredentials`. The `Owns` watch re-triggers. |
| 8 | **TLS prerequisites.** If `spec.tls` is set: build the `Certificate` (§8.10) and apply it now, ahead of everything else, so that issuance can start. Once its Secret exists, build the derived HAProxy PEM Secret. An instance that already serves TLS (its inventory lists `<name>-proxy-tls`) goes on with the certificate it has when the `Certificate` is not Ready: an issuer that is down must not block upgrades and password rotations. The same goes for a `Certificate` that cannot be applied, for example because cert-manager's webhook does not answer: everything else is applied, the message of `Reconciled` names the error, and one warning event `CertificateNotApplied` is emitted. `CertificateReady=False` and `Ready=False` still report the problem, the latter case with the reason `NotApplied`: the instance may go on with a certificate of another issuer than the spec asks for. If the cert-manager CRD is absent: `CertificateReady=False/CertManagerNotInstalled`. | Until the first certificate has been issued: `Reconciled=False/WaitingForCertificate`. Never serve plain text instead. |
| 9 | **Scale-down pre-step** (§8.7.6), when a pod with ordinal `≥ spec.replicas` exists. May perform one action and requeue. | Requeue after 5 s. |
| 10 | **Volume expansion** (§8.8). Runs after step 9 so that a combined scale-down and resize never removes the StatefulSet while the master is on a pod about to be deleted. | `VolumesReady=False/<reason>` |
| 11 | Build values (§8.5), render (§8.3.2), post-process (§8.6). The result is the complete desired object set: chart objects plus generated objects. | `Reconciled=False/RenderFailed`, phase `Failed`. |
| 12 | Apply the object set and prune (§8.6.1). The `Certificate` was applied in step 8 and is not applied again, but it is in the inventory. | `Reconciled=False/ApplyFailed`, requeue with backoff. |
| 13 | Run one step of the rollout manager (§8.7). | Requeue after 5 s while a rollout is in progress. |
| 14 | **Scale-down clean-up** (§8.7.6): for each ordinal `i ≥ spec.replicas` that no longer has a pod, delete `Service/<name>-announce-<i>` and PVC `data-<name>-server-<i>`; then reset stale Sentinel membership. | |
| 15 | **TLS leftovers.** If `spec.tls` is unset, delete the `Certificate`, `Secret/<name>-proxy-tls` and `Secret/<name>-tls` as far as they exist (§8.10). Runs directly after step 12. | |
| 16 | Compute status (§8.13) and patch the status subresource if it changed. | |

### 8.5 Values mapping

`BuildValues` is a pure function. Its input gathers everything it needs so it can be tested without a cluster:

```go
// ValuesInput is everything BuildValues needs. It is assembled by the reconciler
// from the RedisInstance, the ControllerConfig and observed cluster state.
type ValuesInput struct {
    Instance            *nanakiv1alpha1.RedisInstance
    Config              config.ControllerConfig
    CredentialsSecret   string // name of the Secret holding key "password"
    FinalizedCredVersion int64 // InstanceCredential.status.finalizedVersion; stamped on Redis pods
    AcceptedCredVersion  int64 // InstanceCredential.status.acceptedVersion; stamped on HAProxy pods (§8.6 step 6)
    Certificate          *ServingCertificate // what cert-manager issued; nil when TLS is off
    VolumeResizeNudge   string // "" normally; the new size when §8.8 needs pods restarted to finish a resize
    EffectiveStorage    resource.Quantity // see §8.8; may lag spec.persistence.size
    KubeVersion         string // of the API server; rendering depends on it
    ServiceMonitors     bool
}
```

| Chart value | Source | Notes |
|---|---|---|
| `fullnameOverride` | `metadata.name` | Gives the object names in §6.2. |
| `image.repository`, `image.tag` | `spec.image` split at the last `:` | |
| `replicas` | `spec.replicas` | |
| `labels` (pod labels) | not set | The chart writes these values without quotes, so a cost center `4411` would become a number, which Kubernetes refuses as a label. Post-processing sets the pod labels instead (§8.6 step 5). |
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
| `redis.startupProbe.override` | `/health/redis_liveness.sh` every 5 s, up to 24 times | The script is content if Redis answers `LOADING`. The chart's own probe waits until the pod is ready, and ends the container after 90 seconds. That is not enough to load some gigabytes or to copy them from the master (9 GB of small keys took 98 seconds on a fast computer), so a large instance could never start again. Whether a pod is ready is for the readiness probe. |
| `redis.podAnnotations` | `nanaki.jkratz55.github.io/restarted-at` (from the instance annotation, when present), `nanaki.jkratz55.github.io/credentials-version` (`FinalizedCredVersion`), `nanaki.jkratz55.github.io/volume-resize` (`VolumeResizeNudge`, when set) | Changing any of them creates a new StatefulSet revision. |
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
| `haproxy.deploymentStrategy` | with `haproxy.hardAntiAffinity`: `{type: RollingUpdate, rollingUpdate: {maxSurge: 0, maxUnavailable: 1}}` | The default of Kubernetes starts a fourth pod before it stops one of three. On a cluster with three nodes there is no room for it, and no update would ever finish (observed on kind): the instance would stay `Updating`, and its password could not be rotated again. |
| `haproxy.lifecycle` | `{preStop: {sleep: {seconds: 5}}}` | HAProxy stops listening at once when it is told to stop, but the nodes keep sending it new connections for about a second. Without the pause, every renewal and password rotation makes some clients see `connection refused` (observed on kind). |
| `haproxy.metrics.enabled` | config | |
| `haproxy.metrics.serviceMonitor.enabled` | `ServiceMonitors` | |
| `haproxy.tls.enabled` | `spec.tls` is set | D-21 |
| `haproxy.tls.secretName`, `.keyName`, `.certMountPath` | `<name>-proxy-tls`, `tls.pem`, `/etc/nanaki/tls/` | Not the chart default `/tmp/` (§8.10). |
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
| `haproxy.serviceAccount.create`, `.automountToken` | `true`, `false` | By default the chart mounts an API token into HAProxy, which never calls the API. |
| `networkPolicy.enabled`, `haproxy.networkPolicy.enabled` | `false` | Nanaki generates its own policies (§8.11). |
| `prometheusRule.enabled` | `false` | Alert rules are the platform team's responsibility. |

Everything not listed keeps the chart default. Helm silently ignores a value the chart does not know, so `TestBuildValues_UsesOnlyPathsTheChartHas` fails when `BuildValues` emits a path that is missing from the chart's defaults.

### 8.6 Post-processing pipeline

`PostProcessor.Process(objects, input ValuesInput)` runs these steps in order. Each step is a separate, individually tested function. Steps 1 to 8 operate on what the chart rendered; step 9 adds the objects Nanaki builds itself.

1. **Kind allow-list.** Allowed kinds: `StatefulSet`, `Deployment`, `Service`, `ConfigMap`, `ServiceAccount`, `PodDisruptionBudget`, `ServiceMonitor`. Any other kind is an error (`RenderFailed/UnexpectedObject`). This catches a values mistake or chart change that would make the chart emit Secrets, Roles or NetworkPolicies.
2. **Normalise.** Remove keys whose value is `null` and maps or lists that are empty after that, except `emptyDir: {}`, where the empty map is the setting. Elements of lists are never removed. (The chart emits bare `annotations:` in several templates, which server-side apply rejects or misreads.) Set `metadata.namespace`. This step is applied to chart output **only**. Generated objects (step 9) are never normalised this way: removing an empty `from` list from a NetworkPolicy rule would turn "no one" into "everyone" (§8.11).
3. **Object labels.** Add `app.kubernetes.io/managed-by=nanaki`, `nanaki.jkratz55.github.io/instance`, `nanaki.jkratz55.github.io/engine=redis` to every object's `metadata.labels`. Do **not** copy `app.kubernetes.io/instance` or any `argocd.argoproj.io/*` key from the parent; with Argo CD label tracking that would make Argo CD claim the children.
4. **Owner reference.** Set the `RedisInstance` as controller owner (`blockOwnerDeletion: true`) on every object.
5. **Pod labels.** Add `nanaki.jkratz55.github.io/instance`, `nanaki.jkratz55.github.io/engine=redis`, `nanaki.jkratz55.github.io/component` (`redis` or `proxy`), and the team and cost-center labels copied from the instance to the pod templates of the StatefulSet and the Deployment (§8.5 explains why the chart's `labels` value is not used; for HAProxy it has no working one).
6. **HAProxy pod annotations.** Add `nanaki.jkratz55.github.io/credentials-version = input.AcceptedCredVersion` and, when TLS is on, `nanaki.jkratz55.github.io/tls-cert-hash = input.Certificate.Hash()` to the Deployment's pod template. A change to either rolls the HAProxy Deployment (§8.9, §8.10).
7. **TLS on the read-only frontend** (only when TLS is on). The chart adds `ssl crt <path>` to the master frontend's `bind` lines but not to the read-only frontend's. `PatchReadOnlyFrontendTLS` edits the `haproxy.cfg` key of ConfigMap `<name>-configmap`: it locates the frontend block that binds port 6380, and appends to each `bind` line in that block the exact `ssl crt ...` suffix found on the master frontend's `bind` lines. It returns an error if it patches zero lines or finds no suffix to copy. Because the ConfigMap content changes, the chart's `checksum/config` annotation must be recomputed: the step also sets pod-template annotation `nanaki.jkratz55.github.io/haproxy-config-hash` to the SHA-256 of the patched file. The golden file of a TLS instance guards the structure of the block; HAProxy 3.5.0 accepted that file (`haproxy -c`).
   **Toggling TLS must not restart Redis.** The Redis StatefulSet's pod template carries the chart's `checksum/init-config` annotation. On the pinned chart it does not cover `haproxy.cfg`, so the pod template is the same with and without TLS; `TestBuilder_Build_TLSLeavesRedisPodsAlone` guards this. Should a chart upgrade change it, add a step that replaces the annotation with the SHA-256 of the ConfigMap keys the Redis pods actually consume: every key of `<name>-configmap` except `haproxy.cfg` and `haproxy_init.sh`.
8. **Split-brain script.** `PatchSplitBrainScript` edits the key `fix-split-brain.sh` of the same ConfigMap, always. The chart's sidecar takes a server that refuses its password for one that is not the master. During *Finalizing* (§8.9.2), that is what a pod that was not replaced yet sees of those that were, and it could promote its own server as a second master and point every Sentinel at it. The patch adds a function that asks all members, and makes the two functions that heal do nothing if one of them answers `NOAUTH` or `WRONGPASS`. It returns an error if the script does not have the expected functions, or knows about refused passwords already.
9. **Generated objects.** Append the objects Nanaki builds itself from typed structs: the NetworkPolicies of §8.11 (when enabled) and, when TLS is on, the `Certificate` and the derived HAProxy PEM Secret of §8.10. They receive the same labels and owner reference as chart objects (steps 3 and 4) and are recorded in the inventory, so switching a feature off prunes them. The kind allow-list of step 1 does not apply to them.

#### 8.6.1 Apply and prune

Package `internal/controller/apply`, type `Applier`.

- Apply each object with server-side apply: `client.Apply(ctx, client.ApplyConfigurationFromUnstructured(obj), client.FieldOwner("nanaki-controller"), client.ForceOwnership)`. (controller-runtime 0.25 deprecates the older `client.Patch(..., client.Apply)` form.)
- **Never take over a foreign object.** Before the first object is applied, each one that is not in `status.inventory` is looked up. If it exists and its controller is not this instance, or it has none, nothing is applied (`*apply.OwnedByOther`, reported as in step 6a). Objects in the inventory are not looked up, which saves as many requests as the apply itself. The same holds for the `InstanceCredential` and the `Certificate`.
- Apply order: Certificates, ServiceAccounts, ConfigMaps, Secrets, Services, NetworkPolicies, PodDisruptionBudgets, StatefulSet, Deployment, ServiceMonitors.
- **Inventory.** After a fully successful apply, write the list of applied objects to `status.inventory`. Objects present in the previous inventory but absent from the new one are deleted, **except**:
  - `PersistentVolumeClaim` is never pruned here (PVCs are not in the inventory at all; step 14 of §8.4 and §8.12 handle them).
  - `Service` objects named `<name>-announce-<i>` are never pruned here. Their ClusterIPs are written into Redis and Sentinel configuration, so they must never be recreated for a live ordinal, and after a scale-down they must outlive the pods being removed. Step 14 of §8.4 deletes the ones for ordinals `≥ spec.replicas` once those pods are gone (§8.7.6).
- If apply fails part-way, the inventory is not updated and nothing is pruned.
- `StatefulSet` immutable-field errors (HTTP 422 on `volumeClaimTemplates`) are expected only during §8.8 and are handled there; anywhere else they surface as `ApplyFailed`.

### 8.7 Rollout manager

Package `internal/controller/rollout`. Because the StatefulSet uses `OnDelete` (D-19), Kubernetes never replaces a Redis pod on its own when the pod template changes. The rollout manager replaces pods in an order that causes exactly one master hand-over.

#### 8.7.1 Design

The manager is a **pure decision function** plus a thin executor:

```go
// Snapshot is everything a decision depends on. It is built fresh on every
// reconcile from the API server and from Redis and Sentinel.
type Snapshot struct {
    Now                time.Time
    DesiredReplicas    int
    Generation         int64  // of the StatefulSet
    ObservedGeneration int64  // of the StatefulSet
    UpdateRevision     string // of the StatefulSet
    Pods               []Pod  // those that exist
    Elected            string // the pod most Sentinels take for the master, or ""
    Master             string // the pod that is the master beyond doubt, or ""
    MastersReported    int    // pods that call themselves master
    MayHoldData        bool   // status.firstAvailableAt or status.firstReadyAt is set
    Current            Step   // from status.rollout: name, pod, since when, stalled
}

type Pod struct {
    Name         string
    UID          types.UID
    Ordinal      int
    Revision     string // label controller-revision-hash
    Ready        bool
    UnreadySince time.Time
    Terminating  bool
    Replication  redisconn.Replication // role, link, offset; zero if the pod does not answer
}

// Decide returns the single next action. It never performs I/O.
func Decide(s Snapshot, limits Limits) Action
```

A pod is *in sync* when it is the master, or a replica whose link is up and whose first copy has finished.

`Action` is one of `None` (no rollout, or complete), `Wait`, `DeletePod` (with the UID as a precondition), `Failover` and `Stall`. Each except `None` names its step (`WaitingForStatefulSet`, `WaitingForPods`, `WaitingForPod`, `WaitingForSingleMaster`, `WaitingForMaster`, `WaitingForReplica`, `ReplacingPod`, `FailingOver`), the pod it concerns, and a message.

The executor performs the action and returns; the reconciler requeues after 5 seconds. Nothing but `status.rollout` (informational) is persisted, so a Controller restart at any point is safe: the next reconcile observes the cluster and decides again.

**Two timestamps.** `status.rollout.startedAt` is set once, when a rollout begins (the first decision other than `None` **with an outdated pod**; a new instance whose pods are still starting has no rollout), and is what the duration metric and the UI use. `status.rollout.stepStartedAt` is reset by the executor whenever the `(step, pod)` pair it is about to record differs from the stored one. Every timeout below is measured from `stepStartedAt`, **and applies only if the recorded step and pod are those now decided on**: otherwise a pod that took nine minutes to start would make the next step, with a limit of one minute, stall at once. Measuring them from the rollout start would stall a healthy five-pod rollout on its fourth pod.

#### 8.7.2 Decision rules

Evaluated top to bottom; the first match is returned. "Outdated" means `Revision != UpdateRevision`.

| # | Condition | Action |
|---|---|---|
| 0 | `ObservedGeneration < Generation`, or `UpdateRevision` is empty | `Wait{"statefulset controller has not observed the latest spec"}`. Without this rule, the reconcile that has just applied a new pod template still sees the previous `updateRevision`, finds no outdated pod, and would report the rollout complete before it began. |
| 1 | No pod is outdated, and either no rollout is recorded, or the right number of pods exists and all are Ready and in sync | `None`. The second half keeps the rollout open until the last pod is back. |
| 1a | The number of pods is not the desired one (some are missing, or there are too many while the StatefulSet is scaled down), none is `Terminating`, and an outdated pod is not Ready, and either no client was ever able to connect (`MayHoldData` is false; that not every HAProxy pod got ready does not count), or that pod is not (and is not taken for) the master and has been unready for a minute | `DeletePod` that pod. With `OrderedReady` Kubernetes creates no further pods while an earlier one is not Ready, and with `OnDelete` it never replaces that one. Without this rule, correcting a wrong image or too little memory on a new or growing instance would have no effect. |
| 2 | `len(Pods) != DesiredReplicas` (the StatefulSet is scaling, or a deleted pod has not been recreated yet) | `Wait{"waiting for pods"}`; becomes `Stall` once `Now - StepStartedAt > podReadyTimeout` |
| 3 | `MastersReported > 1` | `Wait{"more than one pod reports itself as master"}`; becomes `Stall` after `failoverTimeout`. Nothing is deleted while the instance may be split-brained, because one of those pods may hold the only copy of recent writes. The chart's split-brain sidecar resolves the condition and the rollout then resumes. |
| 4 | Any pod is `Terminating`, or any **up-to-date** pod is not Ready, or any up-to-date pod is not in sync (which includes one that does not answer) | `Wait{"pod <name> not ready"}`; becomes `Stall` once `Now - StepStartedAt > podReadyTimeout` |
| 5 | An outdated pod is not Ready, is neither `Master` nor `Elected`, and does not itself report role `master` | `DeletePod` that pod. If several, those not in sync first, then the highest ordinal. It is already not serving, so replacing it is the lowest-risk action, and it is what recovers a pod stuck on a bad earlier revision. If no Sentinel majority names a master and no pod reports itself as one, a pod whose container runs but does not say what it is counts as a possible master and is not deleted here. The master is excluded on purpose: a master that is only failing its readiness probe (a slow fork, probe jitter) is still accepting writes and must be handed over, not deleted. |
| 6 | `Master == nil` | `Wait{"no sentinel majority"}`; becomes `Stall` after `failoverTimeout` |
| 7 | At least one outdated pod is not the master | `DeletePod` one of them: those not in sync first, since they add no redundancy, then the highest ordinal |
| 8 | Only the master is outdated, and at least one replica is Ready and in sync | `Failover` away from it. If the last attempt failed, `Stall` until `stallRetryInterval` has passed since: every attempt makes writing clients wait. |
| 9 | Only the master is outdated, no replica is Ready and in sync | `Wait{"no replica can take over"}`; `Stall` after `podReadyTimeout` |

After a successful `Failover`, the old master is an outdated **non-master** pod, so rule 7 deletes it on the next pass. Rule 4 guarantees that at most one pod is unavailable at a time.

`Stall` sets `RolloutComplete=False/Stalled` with the reason, emits a warning event, and is re-evaluated every `stallRetryInterval`. A stall never takes destructive action; it waits for the condition to clear or for a human.

**Completion is observed, not inferred.**

- `RolloutComplete` becomes `True` only when `Decide` returns `None` through rule 1, which by rule 0 means the StatefulSet controller has observed the current generation, and every pod carries `controller-revision-hash == UpdateRevision` and is Ready.
- `status.observedRestartRequest` is set to the value of the `restart-requested-at` annotation only when `RolloutComplete` is `True` **and** every Redis pod's own `nanaki.jkratz55.github.io/restarted-at` annotation equals that value. The second condition is read from the pods. A restart can therefore never be reported as done on the strength of stale StatefulSet status.

#### 8.7.3 Building the snapshot

`internal/engine/sentinel` and `internal/engine/redisconn` provide the engine access. A connection is attempted once within the given timeout (go-redis makes five attempts by default, each with the full timeout, so a pod on a lost node would take 25 s to give up on instead of 5):

- **StatefulSet and pods** are read from the API server and not from the cache, in the same reconcile, after step 12 has applied the StatefulSet. A cached copy could still be the one from before the change, in which generation and observed generation agree and no pod is outdated.
- **Pods**: list pods with labels `nanaki.jkratz55.github.io/instance=<name>`, `nanaki.jkratz55.github.io/component=redis`. Ordinal from the pod name suffix.
- **Role, link, offset**: for each pod with an IP, connect to `<podIP>:6379` (plaintext, password from the credentials Secret; try `password`, then `previous-password`), run `INFO replication`. Per-pod timeout 2 seconds. An unreachable pod has `Role == ""`. `MastersReported` is the number of pods whose `Role` is `master`.
- **Master**: for each pod, connect to Sentinel at `<podIP>:26379` and run `SENTINEL GET-MASTER-ADDR-BY-NAME mymaster`. The returned IP is the ClusterIP of an announce Service; map it to an ordinal by listing Services `<name>-announce-<i>`. `Master` is set only when a strict majority of `DesiredReplicas` Sentinels return the same ordinal, **and** that pod reports `Role == "master"`, **and** `MastersReported == 1`.

#### 8.7.4 Coordinated failover

`sentinel.CoordinatedFailover(ctx, topology, cfg)`:

1. `CLIENT PAUSE <clientPauseMs> WRITE` on the old master. Writes block; reads continue.
2. Poll every 100 ms, up to `catchUpTimeout`, until the `slave_repl_offset` of some replica that may become the master (not one that is about to be removed, §8.7.6) equals the master's `master_repl_offset`. Proceed after the timeout even if not equal (the pause bounds the loss to in-flight replication).
3. Send `SENTINEL FAILOVER mymaster` to the Sentinel in a pod that is not the old master.
4. Poll every 250 ms, up to `failoverTimeout`, until a majority of Sentinels report a different master.
5. `REPLICAOF` the new master on the old one, **before** the pause ends. Sentinel demotes the old master only at its next check, up to ten seconds later. Without this step it would go on calling itself master, HAProxy would go on sending it clients, and writes it accepted would be lost; in practice `min-replicas-to-write` refused them, which made the outage ten seconds long.
6. `CLIENT UNPAUSE` on the old master. Best effort; errors are ignored because the node may already be a replica and the pause expires on its own.
7. `CLIENT UNPAUSE` also if no Sentinel accepts the failover in step 3. **Once one has, the pause is not ended early** if step 4 or 5 fails or the Controller stops: another server may be the master by then, and whatever the old one still accepts is lost. (With a Controller that stopped within the first second, up to 80 writes were lost in a test before this rule.) The pause runs out by itself. The Sentinels demote the old master only about ten seconds after that, because the pause also holds up what they use to watch it. In between, the chart's `min-replicas-to-write 1` with `min-replicas-max-lag 5` keeps it from accepting anything, since its replicas follow the new master by then. Nobody can change these two settings (§6.8). Measured with real servers: no write is confirmed and lost. On timeout in step 4, return an error. The rollout is recorded as stalled with the error, and rule 8 tries again after `stallRetryInterval`.

Clients connected through HAProxy cannot write for about four seconds (measured on kind: about one second of pause, then `READONLY` errors until HAProxy notices the new master) and are then routed to the new master. No acknowledged write was lost in that test. Clients still holding a connection to the old master are disconnected when that pod is deleted in the next step.

#### 8.7.5 What triggers a rollout

Any change to the StatefulSet pod template: image (version upgrade), resources (resize), the chart's `checksum/init-config` annotation (any `redis.conf`, `sentinel.conf` or script change, including a `replicas` change), `nanaki.jkratz55.github.io/restarted-at` (restart operation), `nanaki.jkratz55.github.io/credentials-version` (rotation finalised), pod labels (team or cost-center change).

The HAProxy Deployment uses the standard `RollingUpdate` strategy and is not managed by the rollout manager; it is stateless.

#### 8.7.6 Scale-down

Scale-down is the one change in which pods disappear without the rollout manager deleting them, so it has a pre-step and a clean-up of its own (steps 9 and 14 of §8.4).

**Pre-step, before anything is applied.** It works from the pods that exist, never from the StatefulSet's replica count, because the StatefulSet can be briefly absent during a volume expansion (§8.8). A pod is *doomed* when its ordinal is `≥ spec.replicas`.

1. On every doomed pod that answers, `CONFIG SET replica-priority 0`, so that Sentinel will not promote it.
2. If the current master is doomed, wait until every Sentinel lists those pods with priority 0 (`SENTINEL REPLICAS`). Sentinel asks the replicas only every ten seconds, and a failover before that could promote another doomed pod. Wait also until a pod that stays is a replica with `master_link_status:up`: Sentinel promotes the best of them even if all are behind, and the volumes of the pods with the data are then deleted. Then run a coordinated failover (§8.7.4) and requeue. Continue only once the master's ordinal is `< spec.replicas`. A failed attempt is repeated after `stallRetryInterval`.
3. If it is unclear which pod is the master, wait, unless the instance was never ready.

Meanwhile the instance reports `Reconciled=False/ScalingDown` and phase `Updating`. The pre-step is skipped once the StatefulSet has the lower replica count. While more pods exist than desired, majorities are counted against the pods that exist, because all their Sentinels still vote. If the scale-down is withdrawn during the pre-step, the pods keep priority 0 until their next restart.

Only then is the StatefulSet with fewer replicas applied. The replica-count change alters Sentinel configuration, so a full rollout of the remaining pods follows.

**Clean-up, after the doomed pods are gone.**

1. For each ordinal `i ≥ spec.replicas` that no longer has a pod, delete `Service/<name>-announce-<i>` and PVC `data-<name>-server-<i>`. Announce Services are deliberately **not** removed by the inventory prune in step 12: at that point the doomed pods can still be terminating, and their announce address must stay valid until they are gone.
2. **Reset stale Sentinel membership.** Sentinel never forgets a removed replica or Sentinel on its own, and keeps counting the removed ones toward the majority it needs to authorise a failover. Whenever the instance is otherwise stable (no rollout in progress, all pods Ready) and some Sentinel's `SENTINEL MASTER mymaster` reports `num-slaves` or `num-other-sentinels` greater than `spec.replicas - 1`, run `SENTINEL RESET mymaster` on that Sentinel. Reset one Sentinel per reconcile, none while a Sentinel is carrying out a failover (`flags` contains `failover_in_progress`) or while they name different masters, and none while any Sentinel reports fewer than `spec.replicas - 1` replicas or other Sentinels, because it is still finding them again; requeue after 5 seconds until all report exactly that. A Sentinel that is reset in the middle of its own failover names the old master for ever: it already has the new configuration epoch, so it ignores what the others tell it (observed with Redis 8.12). The check is stateless, so it also repairs membership left stale by anything other than a Nanaki scale-down.

Checked by hand on kind: after 5 → 3 with the master on pod 4, every remaining Sentinel reported two replicas and two other Sentinels, and the failover of the rollout that follows succeeded. The e2e suite repeats this.

### 8.8 Volume expansion

`volumeClaimTemplates` are immutable, so growing `spec.persistence.size` cannot be done by applying a new StatefulSet. Package `internal/controller/volume`, type `Expander`.

`EffectiveStorage` (input to §8.5) is the storage request currently in the live StatefulSet's claim template, or `spec.persistence.size` when the StatefulSet does not exist. Using it keeps normal applies valid while the volumes cannot grow.

In step 10 of §8.4, for every PVC `data-<name>-server-<i>` with `i < spec.replicas` that **requests** less than `spec.persistence.size` (PVCs of doomed ordinals are left alone; step 14 deletes them):

1. Read the StorageClass from the API server. If it does not exist or `allowVolumeExpansion` is not true: `VolumesReady=False/ExpansionNotSupported`.
2. Patch the PVC to request the new size. If the API server refuses (HTTP 403 or 422, for example because of a quota): `VolumesReady=False/ExpansionRefused` with its message. If the PVC is not bound yet, wait: `VolumesReady=False/Pending`.

**In all three cases the instance goes on at the old size, and everything else continues to reconcile.** It must not become an error of the whole reconcile: `spec.persistence.size` cannot be reduced again, so the instance could no longer be changed at all. A warning event is sent once per reason.

The PVCs are the trigger, not the claim template, so volumes also grow if the StatefulSet happened to be missing when the size changed.

If all PVCs request enough, but the StatefulSet's claim template is smaller than `spec.persistence.size`, the StatefulSet has to be replaced:

3. Render the complete object set (step 11 of §8.4) with `EffectiveStorage = spec.persistence.size`. If that fails, stop; the old StatefulSet stays.
4. Delete the StatefulSet with `propagationPolicy: Orphan` and wait, inside the same reconcile (poll for up to 30 seconds), until the API server returns `NotFound`. Pods and PVCs survive.
5. **In the same reconcile**, apply the objects (step 12), which creates the StatefulSet again with the new claim template. The window without a StatefulSet is seconds, not a reconcile interval. If the Controller dies inside that window, the next reconcile finds no StatefulSet and creates it; the stale-volume guard of step 6 does not fire because `status.inventory` is not empty.
6. `VolumesReady=False/Expanding` until every PVC with `i < spec.replicas` reports `status.capacity.storage ≥` the requested size. The message names the first volume that does not, and repeats the storage provider's error (conditions `ControllerResizeError`, `NodeResizeError`).

Notes:

- **Adoption.** The recreated StatefulSet adopts the orphaned pods and the orphaned `ControllerRevision` objects through its selector. With an unchanged pod template the revision hash is unchanged and no pod restarts. A StatefulSet without `status.updateRevision` says nothing about its pods, so it does not start a rollout.
- **Phase.** While `VolumesReady=False/Expanding` the phase is `Updating`, including during the seconds in which no StatefulSet exists (§8.13).
- **Offline file-system resize.** If a PVC has had the condition `FileSystemResizePending` for five minutes (`lastTransitionTime`) and `RolloutComplete` is True, the reconciler adds pod-template annotation `nanaki.jkratz55.github.io/volume-resize = <size>` (through `redis.podAnnotations`). That starts an ordinary rollout, which restarts the pods one at a time and lets the kubelet finish the resize. **The annotation then stays**, because removing it would restart every pod again: its value is taken from the live StatefulSet, or from the pods while there is none.
- **Ordering.** The volumes grow before the pod-template change of the same reconcile is applied, so a combined memory-and-storage change expands volumes first.

### 8.9 InstanceCredential reconciler

Package `internal/controller/credential`.

#### 8.9.1 State and steady state

**The Secret is the source of truth.** The password, its version (annotation `password-version`) and the rotation request that produced it (annotation `rotation-request`) are kept in the Secret, and a new password is written in the same update as the request it answers. `status` is derived from the Secret and from the engine and can always be rebuilt. A Controller crash between "wrote the Secret" and "wrote the status" therefore loses nothing and can never cause a second password to be generated for the same request.

Every reconcile:

| # | Step |
|---|---|
| 1 | Ensure finalizer `nanaki.jkratz55.github.io/instancecredential` when `spec.keyVault` is set with `deletionPolicy: Delete`. |
| 2 | Read `Secret/<name>-credentials`. **Absent,** and the instance has no server that runs or has run: generate a password and create the Secret with `password-version: "1"`, the standard labels and a controller owner reference. **Present but controlled by a different owner** (a controller owner reference with another UID), or not labelled `app.kubernetes.io/managed-by=nanaki`: set `SecretReady=False/SecretOwnedByOther` and stop. The reconciler never adopts, modifies or deletes a Secret it does not own. **Present and owned, but without a `password` key:** `SecretReady=False/SecretCorrupt`, warning event, stop; a replacement password is never invented, because the running engine still holds the lost one. **Absent although `status.passwordVersion > 0`, or although a server has started** (a container of a Redis or Dragonfly pod, not counting pods that are being deleted or are over for good, runs or has run; none can start without the Secret): the Secret was deleted, or the whole `InstanceCredential` and with it the Secret. For the same reason, `SecretReady=False/SecretMissing`, warning event, stop. **Present and owned, with labels or the version annotation missing:** repair the metadata. A Secret without a controller owner reference counts as owned if it carries the labels `managed-by=nanaki` and `instance=<instanceName>`; the reconciler then adds the reference. That is how an administrator puts a lost password back (from Key Vault, or from the environment of a running pod). **A version that is missing, or lower than `status.passwordVersion`,** because the Secret comes from a backup, is replaced by `status.passwordVersion`, and `rotation-request` by `status.observedRotationRequest`. Versions never go back: otherwise the next rotation would get a number that already counts as finalized, and end at once with the old password still valid. While `status.rotation` is set, the Secret gets the next version instead, because nobody can tell which password the servers and HAProxy have: it is then brought into use like a new one. Absence is confirmed with a read that bypasses the cache. While the Secret is refused, the reconciler looks again every 30 seconds, because nothing tells it when an administrator has acted. |
| 3 | Set `status.passwordVersion` from the Secret annotation. For a new credential (`acceptedVersion == 0`, version 1) also set `acceptedVersion = finalizedVersion = 1`: a new engine reads the password from the Secret at first start, so nothing needs applying. `SecretReady=True`. |
| 4 | Drive the rotation state machine (§8.9.2 for Redis, §8.9.3 for Dragonfly). |
| 5 | Key Vault sync (§8.9.4). |
| 6 | `Ready=True` when `SecretReady`, `acceptedVersion == passwordVersion`, and `KeyVaultSynced` (when a vault is configured). |

The reconciler returns an explicit `RequeueAfter` whenever it is waiting on time or on a retry; the values are given per phase below. It never relies on the periodic resync to make progress.

#### 8.9.2 Rotation for Redis

**Trigger.** Annotation `nanaki.jkratz55.github.io/rotate-requested-at` on the `InstanceCredential` (value *R*) differs from annotation `rotation-request` on the Secret, and `status.rotation` is nil. If the Secret has no such annotation, because an administrator put a lost one back, `status.observedRotationRequest` takes its place.

**Preconditions.** The `RedisInstance` exists, is not paused, has observed its current generation, and has `RolloutComplete=True` and `Available=True`. Its volumes are not being changed: `VolumesReady` is True, or False only because the storage class cannot expand them. `Ready` is not asked for, because it also depends on things that have nothing to do with passwords, such as a failed renewal of the certificate, and a password that has leaked must be replaceable all the same. While they do not hold, nothing is generated: `Applied=False/WaitingForInstance` explains why, and the reconciler requeues after 30 seconds. The request stays pending and is honoured once the instance is idle. This is what prevents a rotation from interleaving with an upgrade or resize rollout.

A request that arrives while `status.rotation` is set is likewise left pending (warning event `RotationAlreadyInProgress`, once per request value) and starts by itself when the current rotation completes.

Redis supports several valid passwords for the `default` user at once, which allows a grace period in which both the old and the new password work.

**The rule behind the order of the steps: key `password` of the Secret always holds a password that every running server accepts.** Pods and containers can restart at any moment, and they start with what the Secret holds. If the other servers refused that password, the chart's init script on pod 0 would conclude that no other member exists and start as a second master; HAProxy would then send writes to both. A new password is therefore first stored under `next-password`, which no pod reads, and only becomes `password` once every server accepts it.

| Phase | Actions | Leaves when |
|---|---|---|
| **Generate** | One `Update` of the Secret, guarded by its `resourceVersion`: `next-password` ← new; `rotation-request` ← *R*. | Immediately. If the Controller dies after the Secret update, the next reconcile sees `rotation-request == R` on the Secret, so the trigger no longer matches and no second password is generated; it resumes in `Applying` because `next-password` exists. |
| **Applying** (resume condition: `next-password` exists, or `acceptedVersion < passwordVersion`) | (1) On every Redis pod: `ACL SETUSER default ><next>`, which adds a second valid password. (2) When every pod has succeeded, one `Update` of the Secret: `previous-password` ← `password`; `password` ← `next-password`; `next-password` removed; `password-version` ← N+1. Then `passwordVersion = N+1`. (3) On every Redis pod (connect with the new password, falling back to the previous one): add both passwords again, for pods that restarted in between, then `CONFIG SET masterauth <new>`. On every Sentinel: `SENTINEL SET mymaster auth-pass <new>`. Every command is idempotent. | Every pod and Sentinel has succeeded, and as many pods exist as `spec.replicas` says. Then `acceptedVersion = passwordVersion`, `lastRotatedAt = now`, `rotation = {phase: DualPassword, finalizeAfter: now + rotationGracePeriod}`. On partial failure: `Applied=False/PartiallyApplied` naming the pods, `RequeueAfter` 30 s; the step is repeated. |
| **DualPassword** | Both passwords are accepted. HAProxy is rolled onto the new password at once (post-processing step 6 follows `acceptedVersion`). **Keep both valid:** every `dualPasswordCheckInterval` (30 s) add both passwords on each Redis pod with `ACL SETUSER default ><password>` and set `masterauth`. This is needed because a pod that restarts during the grace period reads the Secret and comes up with the new password only, and a container that restarts inside its pod comes up with the pod's old configuration. Sentinels write the password to their configuration and need no check. `RequeueAfter` is `min(dualPasswordCheckInterval, time.Until(finalizeAfter))`. | `now ≥ finalizeAfter`, **and HAProxy uses the new password**: at least one HAProxy pod with `credentials-version == passwordVersion` is Ready, and none with an older one is left, except pods that are being deleted or have failed. Until then both passwords stay valid, and `status.rotation.message` says why. An old HAProxy pod would lose every server but stay Ready, and the instance could not be reached. |
| **Finalizing** | Set `finalizedVersion = passwordVersion` and `rotation.phase = Finalizing`. The `RedisInstance` reconciler sees `finalizedVersion` change, stamps `nanaki.jkratz55.github.io/credentials-version` on the Redis pod template, and the rollout manager replaces every pod; each comes back accepting the new password only. The previous password is no longer re-added, but the new one is, for containers that restart in a pod that has not been replaced yet. `RequeueAfter` 15 s. | Every Redis pod of the instance carries pod annotation `credentials-version == passwordVersion` and is Ready (read from the pods themselves). Then remove `previous-password` from the Secret and set `rotation = nil`. |

The phase is **derived** from the versions and the keys of the Secret on every reconcile, never read back from `status.rotation.phase`. If `status` is lost, it is rebuilt: with `previous-password` present, `acceptedVersion = finalizedVersion = passwordVersion - 1`, so the last rotation runs again from step 3 without a new password; without it, all three are equal. The Secret is read from the API server, never from the cache.

`status.rotation` stays set, and blocks any further rotation, from `Generate` until the final rollout has replaced every pod. A second rotation started earlier would overwrite `previous-password` while some pods still accept only the original password, and neither the Controller nor the Agent could authenticate to them again.

**Limit of the grace period.** A Redis pod that restarts during `DualPassword` accepts only the new password until the next keep-both check, at most `dualPasswordCheckInterval` later. A client still using the previous password that connects to that pod in that window is rejected. The grace period is therefore best-effort across pod restarts, and the Portal's rotation dialog says so.

> **Checked by hand on kind** with chart 4.52.0 and Redis 8.12.2, and to be repeated by the e2e rotation test: (a) `ACL SETUSER default ><new>` coexists with the chart's `requirepass`-based configuration, also after Sentinel has made Redis rewrite its configuration file; (b) a pod restarted during the grace period replicates from a master that has both passwords, and regains the previous password within one check interval; (c) after the final rollout the old password is rejected; (d) a client with the new password sees no failed write except during the failover of the final rollout; (e) the chart's split-brain sidecar in pods that have not restarted reports nothing; (f) a Redis container that crashes inside its pod during the grace period comes back with the old password only, is not Ready, and recovers within one check interval.

#### 8.9.3 Rotation for Dragonfly

Under the operator, replication and the Agent use the unauthenticated admin port, so only client connections are affected by a password change. Dragonfly rotation is a hard cut-over with the same crash-safe structure. A Dragonfly server accepts only one password, so there is nothing to introduce beforehand: `next-password` is stored and promoted in immediate succession, and a pod that restarts reads the new one.

**Preconditions.** The `Dragonfly` resource exists and its `status.phase` is `Ready` (not `RollingUpdate`). Otherwise `Applied=False/WaitingForInstance`, requeue 30 s.

| Phase | Actions | Leaves when |
|---|---|---|
| **Generate** | Identical to Redis, followed at once by the promotion of `next-password` (step 2 above). | Immediately |
| **Applying** (resume condition: `acceptedVersion < passwordVersion`) | On every pod of the instance (`<podIP>:9999`, no auth): `CONFIG SET requirepass <new>`. Idempotent. | Every pod has succeeded. Then `acceptedVersion = finalizedVersion = passwordVersion`, `lastRotatedAt = now`, remove `previous-password`, `rotation = nil`. On partial failure: `Applied=False/PartiallyApplied`, `RequeueAfter` 30 s; pods not yet reached keep accepting the old password until the retry succeeds. |

Existing client connections stay authenticated; new connections must use the new password. The pod environment variable `DFLY_requirepass` still holds the old value until the pod next restarts, at which point it reads the updated Secret. No restart is forced. The Portal UI states that Dragonfly rotation takes effect immediately for new connections.

#### 8.9.4 Key Vault sync

Package `internal/controller/keyvault`, type `Client`. Its consumer, `controller/credential`, declares the interface `SecretStore` with `Set` and `Delete`, so tests use a fake.

- Credential: `azidentity.NewWorkloadIdentityCredential`, created at first use. A cluster without an Azure identity can run the Controller; only its attempts to publish fail (`AuthenticationFailed`). One `azsecrets.Client` per vault, cached.
- **When it runs.** The triple `(spec.keyVault.vaultUrl, spec.keyVault.secretName, passwordVersion)` is compared with `(status.keyVault.vaultUrl, status.keyVault.secretName, status.keyVault.syncedPasswordVersion)`. A sync runs only when they differ. It never runs otherwise, because every `SetSecret` creates a new secret version in the vault. **Vault and secret names are compared without regard to case** and without a final slash, as Azure does: otherwise a change of case would count as a relocation, whose last step would delete the secret just written.
- **Only a usable password is published**: a sync waits until `acceptedVersion == passwordVersion`. The rest of the status is saved before the vault is called, because the `RedisInstance` waits for it.
- **Relocation.** If the vault URL or secret name changed, the password is written to the new location first; the secret at the old location is then deleted when `deletionPolicy` is `Delete` (best effort: one attempt, with a warning event `KeyVaultCleanupSkipped` on failure). If `spec.keyVault` was removed, the old secret is handled the same way and `status.keyVault` is cleared. The policy is gone from the spec by then; the presence of the finalizer says that it was `Delete`.
- `SetSecret(name, {Value: password, ContentType: "text/plain", Tags})`. Tags: `managed-by=nanaki`, `cluster`, `instance`, `engine`, `namespace`, `host` (the primary client host from §6.2), `port`, `password-version`.
- **Writing checks the cluster first**: if the secret exists, it is replaced only if its tags `managed-by` and `cluster` are those of this Controller (`clusterName` of §8.2). Otherwise it belongs to an instance of the same name in another cluster, or to somebody else: `KeyVaultSynced=False/SecretOwnedByOther`, and it stays as it is. Within a cluster names are unique, so the secret of an earlier instance may be replaced, whatever its engine was. The Portal prevents such environments (§6.12); this check is for what it cannot see.
- **Deleting checks the owner first**: a secret is deleted only if its tags `managed-by`, `cluster`, `namespace`, `engine` and `instance` name this instance. Two instances may have exchanged their secret names, and one must not delete what the other has just written.
- HTTP 409 on set means the name is soft-deleted (an earlier instance with the same name was deleted). `RecoverDeletedSecret` is called and `KeyVaultSynced=False/RestoringDeletedSecret` is set; a later attempt succeeds once Azure has restored the secret. Answers 404 and 409 to the recovery mean that Azure is still deleting or already restoring it.
- **No call waits or polls.** Each request is limited by `keyVault.requestTimeout`. The SDK itself repeats a request at most twice, and only after a connection error or a status 500, 502, 503 or 504. Everything else is left to the next attempt, so that a slow vault does not occupy the workers that other instances' rotations need.
- A failed sync is retried after 5, 10, 20, … seconds, up to 10 minutes, whatever else causes a reconcile in between. A changed spec or a new password is tried at once.
- Reasons of `KeyVaultSynced=False`: `SecretOwnedByOther`, `Pending`, `Disabled` (§8.2), `RestoringDeletedSecret`, `Forbidden` (HTTP 403: the identity lacks Key Vault Secrets Officer on the vault, or the vault's firewall refuses the cluster), `AuthenticationFailed` (HTTP 401, or Entra ID refuses the identity, or there is none), `Throttled` (HTTP 429), `RequestFailed`. The first failure of a sync also emits the warning event `KeyVaultSyncFailed`.
- Key Vault failures never block instance readiness. They surface only through `KeyVaultSynced` and `Ready` of the `InstanceCredential`, which the Agent reports and the Portal shows.
- Secret names must match `^[a-zA-Z][0-9a-zA-Z-]{0,126}$`. The Portal generates `<secretNamePrefix><instance-name>`.
- Outbound HTTP honours `HTTPS_PROXY` and `NO_PROXY`, trusts the extra CA bundle of §8.2, for clusters that reach Azure through an inspecting proxy, and never follows a redirect. An unreadable bundle stops the Controller at start.

> **VERIFY** against a real vault: (a) publishing with a federated workload identity; (b) deleting an instance and creating it again with the same name; (c) the message shown when the role is missing. So far these were checked on kind against a stand-in for Entra ID and Key Vault written from Microsoft's documentation.

### 8.10 TLS certificate (Redis)

When `spec.tls` is set the reconciler builds a cert-manager `Certificate` through `internal/foreignapi`:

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
  commonName: <name>-haproxy.<namespace>.svc   # left out when longer than 64 characters, the X.509 limit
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

**Derived HAProxy Secret.** HAProxy needs certificate and key in one PEM file. Rather than depend on cert-manager's `additionalOutputFormats`, the reconciler derives a second Secret `<name>-proxy-tls` with one key `tls.pem`: the bytes of `tls.crt`, a newline if `tls.crt` does not already end with one, then the bytes of `tls.key`. (Joining the two without that newline produces a file HAProxy rejects.) It is rewritten whenever the source Secret changes. `nanaki.jkratz55.github.io/tls-cert-hash` (SHA-256 of `tls.crt`) is stamped on the HAProxy pod template, so a renewal rolls HAProxy and nothing else.

The Secret is mounted at `/etc/nanaki/tls/` (`haproxy.tls.certMountPath`), not at the chart's default `/tmp/`, which would cover the container's temporary directory with a read-only volume. The chart uses `certMountPath` for both the volume mount and the `ssl crt` path.

**Both objects are generated objects** (§8.6 step 9): they are applied through the Applier and recorded in the inventory. Turning TLS off therefore removes them through the normal prune.

**The Secret cert-manager writes is cleaned up explicitly.** cert-manager does not delete `Secret/<name>-tls` when its `Certificate` is deleted (unless it runs with `--enable-certificate-owner-ref`, which Nanaki does not require). Left alone, a private key would outlive the instance and could be picked up by a later instance of the same name. So:

- When `spec.tls` is unset (step 15 of §8.4) and during finalization (§8.12), the reconciler deletes the `Certificate`, then the derived Secret and `Secret/<name>-tls`. It does not rely on the inventory for the first two: if TLS is turned off while the instance still waits for its first certificate, the inventory does not list them yet. `Secret/<name>-tls` is only deleted if it carries the label `nanaki.jkratz55.github.io/instance=<name>` that `secretTemplate` put there.
- **TLS secret janitor.** `tlssecret.Janitor` (package `internal/controller/tlssecret`) is a small third reconciler. It watches Secrets of type `kubernetes.io/tls` labelled `app.kubernetes.io/managed-by=nanaki`. When such a Secret has no owner reference and the `Certificate` named by its `cert-manager.io/certificate-name` annotation has been absent from the namespace for two minutes, it deletes the Secret. This is what cleans up after **Dragonfly** instances, whose `Certificate` is pruned by Argo CD with no Nanaki reconciler involved (§9.2), and it is a backstop for Redis. Two rules keep it from deleting a key that is in use. It looks for the `Certificate` with a **list** request to the API server, and does nothing if that fails: when cert-manager itself is uninstalled, every `Certificate` disappears, and a `get` would answer "not found" for each. And it keeps a Secret that a pod of the instance mounts, and looks again two minutes later. It only runs when cert-manager is installed (§8.1, "Optional APIs").

**Toggling TLS on an existing instance** changes only the HAProxy configuration and Deployment. Redis pods are not restarted (guarded by a test, §8.6 step 7).

### 8.11 Network policies (Redis)

Generated when `spec.networkPolicy.enabled`. Both have `policyTypes: [Ingress]`; egress is unrestricted.

> **An ingress rule is emitted only when its peer list is not empty.** In Kubernetes, a rule whose `from` is empty or missing allows **every** source. An empty configuration list such as `monitoringNamespaces: []` must therefore produce no rule at all, never a rule with an empty `from`. The policies are built from typed structs by a function that skips a rule when it has no peers, and they are never passed through the "remove empty lists" normalisation of §8.6 step 2. A unit test renders the policies with `monitoringNamespaces: []` and `adminNamespaces: []` and asserts that no rule has an empty or absent `from`.

A monitoring peer is a namespace selector on `kubernetes.io/metadata.name` for each entry of `monitoringNamespaces`, combined in the same peer with a `podSelector` on `monitoringPodSelector` when that is set.

**`<name>-redis`** selects pods `nanaki.jkratz55.github.io/instance=<name>, nanaki.jkratz55.github.io/component=redis`:

| From | Ports |
|---|---|
| Pods with `nanaki.jkratz55.github.io/instance=<name>` in the same namespace (peers and HAProxy) | 6379, 26379 |
| Namespaces in `adminNamespaces` plus the Controller's own namespace (selected by `kubernetes.io/metadata.name`). Never empty, since the Controller's namespace is always present | 6379, 26379 |
| Monitoring peers (rule omitted when there are none) | 9121 |

**`<name>-proxy`** selects pods `nanaki.jkratz55.github.io/instance=<name>, nanaki.jkratz55.github.io/component=proxy`:

| From | Ports |
|---|---|
| Any namespace, stated explicitly as `from: [{namespaceSelector: {}}]` | 6379, 6380 |
| Monitoring peers (rule omitted when there are none) | 9101 |

This is what makes D-21 acceptable: application namespaces can reach only HAProxy, which speaks TLS when enabled; the plaintext Redis and Sentinel ports are reachable only from inside the instance and from Nanaki's own namespace.

### 8.12 Deletion

`RedisInstance` finalizer, in this order:

1. Delete the StatefulSet and Deployment (foreground) and wait until no pod with `nanaki.jkratz55.github.io/instance=<name>` remains. If the StatefulSet is gone already but Redis pods are left (it was deleted with `--cascade=orphan`), nobody else would delete them, so the Controller does. While it waits for something, in this step or a later one, `Ready=False/Terminating` says for what.
2. Delete all PVCs matching `data-<name>-server-*` and **wait until they are gone**, except those the stale-volume guard (§8.4 step 6) refuses: an instance that never had objects of its own does not delete volumes older than itself. The rule is evaluated here again and does not rely on the guard having run, since a paused or invalid instance never reaches it. Nor does it delete any volume if it was refused because of its name (§8.4 step 6a) and never had objects, or if there still is a `StatefulSet/<name>-server`, which then is not its own. Instance data is destroyed here; the Portal has already required typed confirmation and, in `approval` environments, an approval.
3. Delete the child `InstanceCredential` and **wait until it is gone**. Its own finalizer removes the Key Vault secret first. The `RedisInstance` still exists during this wait, so the Agent keeps reporting the instance (as `TERMINATING`) and the Portal does not free the name. Without the wait, a new instance of the same name could be created while the old credential was still being torn down, and the old finalizer could delete the new instance's vault secret.
4. Delete the `Certificate`, `Secret/<name>-proxy-tls` and `Secret/<name>-tls` (the last only if it carries this instance's label, §8.10).
5. Delete this instance's metric series (§8.14).
6. Remove the finalizer. Remaining children (Services, ConfigMaps, ServiceAccounts, NetworkPolicies) are garbage-collected through owner references.

`InstanceCredential` finalizer: if `spec.keyVault.deletionPolicy == Delete`, delete the secret at the location in the spec and, if different, at the one in `status.keyVault` (§8.9.4; a soft delete; 404 is success), then remove the finalizer. While that fails, `KeyVaultSynced` says why. A Key Vault that cannot be reached blocks finalization for at most 10 minutes, measured from `metadata.deletionTimestamp`; after that the finalizer is removed with a warning event `KeyVaultCleanupSkipped`, so that a vault outage cannot wedge deletion. The same event is emitted, without waiting, if `keyVault.enabled` has been turned off meanwhile.

For **Dragonfly** there is no Nanaki finalizer on the primary resource: Argo CD prunes the `Dragonfly` resource and its sibling `InstanceCredential` together. The equivalent guarantee is provided by the Agent, which keeps reporting a Dragonfly instance as `TERMINATING` until both are gone (§11.5.2).

### 8.13 Status, conditions, phase

| Condition | `True` when | `False` reasons |
|---|---|---|
| `Reconciled` | All objects for `metadata.generation` were applied | `Paused`, `InvalidSpec`, `RenderFailed`, `ApplyFailed`, `WaitingForCredentials`, `WaitingForCertificate`, `ScalingDown`, `NameInUse`, `WaitingForCleanUp` |
| `CredentialsReady` | The `InstanceCredential` has `SecretReady=True` | `Pending`, `SecretOwnedByOther`, `SecretCorrupt`, `SecretMissing`. (Still `True` during a rotation, with `RotationInProgress` in the message.) |
| `CertificateReady` | TLS is off (reason `NotRequired`) or the Certificate is Ready | `Issuing`, `CertManagerNotInstalled`, `NotApplied` (cert-manager has refused the Certificate that the spec asks for, or could not be asked; an instance that already serves TLS goes on with the one it has, §8.4 step 8), `Failed` (the last attempt failed: the Certificate's condition `Issuing` is `False`). While a certificate is still valid a failed renewal leaves the condition `True`, with the cause in its message |
| `VolumesReady` | Every PVC is Bound at the requested size | `Pending`, `Expanding`, `ExpansionNotSupported`, `ExpansionRefused`, `StaleVolumesFound` |
| `RolloutComplete` | The StatefulSet controller has observed the current generation, and every pod is at the update revision and Ready (§8.7.2) | `InProgress`, `Stalled`, `PodsNotReady` (it was complete for this `metadata.generation`, no rollout is recorded and no pod is outdated, but a pod is missing or not Ready: it was lost) |
| `Available` | A master is known and at least one HAProxy pod is Ready | `NoMaster`, `ProxyUnavailable` |
| `Ready` | All of the above are True, `readyReplicas == spec.replicas`, and all HAProxy replicas are Ready | The reason of the first failing condition |

**Unschedulable pods are named.** When a pod of the instance has `PodScheduled=False`, the messages of `Ready` and `Available` name the pod and repeat the scheduler's message, for example an anti-affinity conflict on a cluster with fewer nodes than replicas. The phase does not change, but the cause is visible in `kubectl`, Argo CD and the Portal instead of an instance that simply appears to hang in `Provisioning`.

Phase, first match wins:

| Phase | When |
|---|---|
| `Terminating` | Deletion timestamp set |
| `Failed` | `Reconciled=False` with reason `InvalidSpec`, `RenderFailed` or `NameInUse`, or `VolumesReady=False/StaleVolumesFound` |
| `Updating` | `VolumesReady=False/Expanding`. Checked before `Pending`, because the StatefulSet is absent for a few seconds during an expansion (§8.8) |
| `Pending` | No StatefulSet exists yet |
| `Provisioning` | `firstReadyAt` is unset and `Ready` is not True |
| `Updating` | `RolloutComplete=False/InProgress`, or `Reconciled=False/ScalingDown`, or the HAProxy Deployment is mid-rollout (its `status.observedGeneration` is behind its generation, or `updatedReplicas != replicas`, or `availableReplicas != replicas` although the phase was not `Ready` or `Degraded` for this `metadata.generation` before) |
| `Degraded` | `firstReadyAt` is set and `Ready` is not True (includes a stalled rollout, and a lost Redis or HAProxy pod until it is back) |
| `Ready` | `Ready=True` |

`observedGeneration` is set to `metadata.generation` only when `Reconciled=True`. `status.observedRestartRequest` follows the rule in §8.7.2: it is set only once every Redis pod carries the requested `restarted-at` value.

### 8.14 Events and metrics

Kubernetes events (reason): `RolloutStarted`, `PodReplaced`, `FailoverStarted`, `FailoverCompleted`, `FailoverFailed` (warning), `RolloutCompleted`, `RolloutStalled` (warning), `VolumeExpansionStarted`, `VolumeExpansionNotSupported` (warning), `VolumeExpansionRefused` (warning), `CredentialsRotated`, `RotationFinalized`, `RotationAlreadyInProgress` (warning), `KeyVaultSyncFailed` (warning), `KeyVaultCleanupSkipped` (warning), `InvalidSpec` (warning).

Prometheus metrics, in addition to controller-runtime's defaults:

| Metric | Type | Labels |
|---|---|---|
| `nanaki_redisinstance_phase` | gauge (1 for the current phase). Exactly one series exists per instance: on every phase change the reconciler deletes the previous label set (`DeleteLabelValues`), and finalization deletes all of the instance's series. Otherwise stale `phase="..."` series would accumulate for ever. | `instance_namespace` (not `namespace`, §18.2), `name`, `phase` |
| `nanaki_controller_rollout_duration_seconds` | histogram; completed rollouts only, stalled ones are visible as a phase and an event | none |
| `nanaki_controller_failovers_total` | counter | `result`: `succeeded`, `failed` |
| `nanaki_controller_keyvault_not_synced` | gauge (1). One series for every `InstanceCredential` with `KeyVaultSynced=False`, none for the others. The alert uses it and not the failed requests, because a secret that belongs to somebody else or a missing identity causes none | `instance_namespace`, `name`, `reason` |
| `nanaki_controller_keyvault_requests_total` | counter | `operation`: `get`, `set`, `delete`, `recover`; `result`: `succeeded`, `declined` (HTTP 404 or 409, which are part of normal operation), `failed` |
| `nanaki_controller_chart_info` | gauge (always 1) | `chart_version` |

### 8.15 RBAC

In each watched namespace (Role when `watchNamespaces` is set, ClusterRole otherwise):

| API group | Resources | Verbs |
|---|---|---|
| `nanaki.jkratz55.github.io` | `redisinstances` | get, list, watch, update, patch |
| `nanaki.jkratz55.github.io` | `instancecredentials` | get, list, watch, create, update, patch, delete (§8.4 step 7, §8.12) |
| `nanaki.jkratz55.github.io` | `redisinstances/status`, `instancecredentials/status`, `*/finalizers` | get, update, patch |
| `""` | `services`, `configmaps`, `serviceaccounts`, `secrets` | get, list, watch, create, update, patch, delete |
| `""` | `pods` | get, list, watch, delete |
| `""` | `persistentvolumeclaims` | get, list, watch, update, patch, delete |
| `events.k8s.io` | `events` | create, patch |
| `apps` | `statefulsets`, `deployments` | get, list, watch, create, update, patch, delete |
| `policy` | `poddisruptionbudgets` | get, list, watch, create, update, patch, delete |
| `networking.k8s.io` | `networkpolicies` | get, list, watch, create, update, patch, delete |
| `cert-manager.io` | `certificates` | get, list, watch, create, update, patch, delete |
| `monitoring.coreos.com` | `servicemonitors` | get, list, watch, create, update, patch, delete |
| `dragonflydb.io` | `dragonflies` | get, list, watch (to find pods for §8.9.3) |

Cluster-scoped: `storage.k8s.io/storageclasses` get. Which APIs are installed is found out through Kubernetes' discovery, for which everybody has permission. In its own namespace: `coordination.k8s.io/leases` for leader election.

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

`manifest.Render` (§10.2) produces the bundle. All four documents get the standard labels of §6.3.

| `Dragonfly` field | Value |
|---|---|
| `metadata.name`, `.namespace` | `spec.name`, `env.dragonfly.namespace` (the Redis renderer uses `env.redis.namespace`) |
| `spec.image` | `version.image` from the catalog |
| `spec.replicas` | `spec.replicas` (total pods including the master) |
| `spec.resources.requests` = `.limits` | `cpu: "<shards>"`, `memory: "<memoryMb>Mi"` |
| `spec.args` | `--proactor_threads=<shards>`; then, when a snapshot volume exists, `--dbfilename=snapshot`; then one `--<key>=<value>` per `config` entry in ascending key order |
| `spec.podMetadata.labels` | `nanaki.jkratz55.github.io/instance`, `nanaki.jkratz55.github.io/engine=dragonfly`, `nanaki.jkratz55.github.io/team`, `nanaki.jkratz55.github.io/cost-center` |
| `spec.ownedObjectsMetadata.labels` | `nanaki.jkratz55.github.io/instance`, `nanaki.jkratz55.github.io/engine=dragonfly`. **Not** `app.kubernetes.io/managed-by`: the operator (1.9.0) sets that label itself and stops with an error, creating nothing, if the resource gives it another value. The CRD does not say so, and `status` stays empty |
| `spec.authentication.passwordFromSecret` | `{name: <name>-credentials, key: password}` |
| `spec.tlsSecretRef.name` | `<name>-tls` when `tls` |
| `spec.snapshot.cron` | `dragonfly.snapshot.cron`; omitted when empty |
| `spec.snapshot.persistentVolumeClaimSpec` | `accessModes: [ReadWriteOnce]`, `storageClassName: <snapshot.storageClassName>` (pinned in the InstanceSpec at creation from `env.dragonfly.storageClassName`, §6.4), `resources.requests.storage: <snapshot.storageGb>Gi`; present iff `dragonfly.snapshot` is set |
| `spec.tiering.persistentVolumeClaimSpec` | Same shape with `<tiering.storageClassName>` (pinned at creation from `env.dragonfly.tieringStorageClassName`) and `<tiering.storageGb>Gi`; present iff `dragonfly.tiering` is set. The operator mounts it at `/dragonfly/tiering` and adds `--tiered_prefix` itself |
| `spec.persistentVolumeClaimRetentionPolicy` | `{whenDeleted: Delete, whenScaled: Delete}`. Deleting the instance removes its volumes, and so does scaling it down, which matches Redis (§8.7.6). No snapshot or tiering volume can outlive the pod it belonged to and be mounted by a later instance of the same name. A replica that is scaled back up starts empty and syncs from the master, which it would do in any case. Checked with operator 1.9.0; **VERIFY** in e2e: scale 3 → 1, delete the instance, and assert that no PVC named `df-<name>-*` or `tiering-<name>-*` remains |
| `spec.terminationGracePeriodSeconds` | `300` when a snapshot volume exists (Dragonfly writes a snapshot on shutdown); omitted otherwise |
| `spec.topologySpreadConstraints` | One soft constraint: `maxSkew: 1`, `topologyKey: kubernetes.io/hostname`, `whenUnsatisfiable: ScheduleAnyway`, `labelSelector.matchLabels: {app: <name>}` |
| `spec.nodeSelector`, `spec.tolerations` | `env.scheduling` |

Fields deliberately **not** emitted: `networkPolicyEnabled` (removed in operator 1.7; emitting it fails strict validation), `labels` and `annotations` (deprecated in favour of `podMetadata`), `serviceSpec` (defaults give a ClusterIP Service named after the instance).

`--dbfilename=snapshot` is set because Dragonfly never prunes snapshots; the default timestamped file name fills the volume.

The `Certificate` has `secretName: <name>-tls`, a `secretTemplate` carrying the standard labels (which lets the TLS secret janitor of §8.10 delete the Secret once the instance and its Certificate are gone; cert-manager itself would leave the private key behind), DNS names `<name>`, `<name>.<ns>`, `<name>.<ns>.svc`, `<name>.<ns>.svc.<clusterDomain>` (`env.tls.clusterDomain`; the common name is `<name>.<ns>.svc`, left out when longer than 64 characters), `usages: [server auth]`, RSA 2048 with `rotationPolicy: Always`, and duration, renewal window and issuer from `env.tls`.

The `InstanceCredential` has `engine: dragonfly`, `instanceName: <name>`, and `keyVault` from `env.keyVault` (`secretName = <prefix><name>`).

### 9.3 Example

For reading, not to the letter: in the file all keys are sorted, see `test/fixtures/manifests/dragonfly-full.yaml`.

```yaml
# Managed by Nanaki. Changes made by hand will be overwritten by the next Portal change.
# Checksum: sha256:…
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
  secretTemplate:
    labels: {app.kubernetes.io/managed-by: nanaki, nanaki.jkratz55.github.io/engine: dragonfly, nanaki.jkratz55.github.io/instance: session-store}
  commonName: session-store.dragonfly.svc
  dnsNames:
    - session-store
    - session-store.dragonfly
    - session-store.dragonfly.svc
    - session-store.dragonfly.svc.cluster.local
  usages: [server auth]
  privateKey: {algorithm: RSA, size: 2048, rotationPolicy: Always}
  duration: 8760h0m0s
  renewBefore: 720h0m0s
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
    nanaki.jkratz55.github.io/spec: '{"specVersion":1,"engine":"dragonfly","name":"session-store","environment":"prod-eastus2","team":"identity","costCenter":"CC-2207","version":"2.2.1","memoryMb":8192,"replicas":2,"tls":true,"config":{"cache_mode":"true"},"dragonfly":{"shards":4,"snapshot":{"cron":"0 */6 * * *","storageGb":16,"storageClassName":"managed-csi-premium"}}}'
spec:
  image: docker.dragonflydb.io/dragonflydb/dragonfly:v2.2.1
  replicas: 2
  resources:
    requests: {cpu: "4", memory: 8Gi}
    limits: {cpu: "4", memory: 8Gi}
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
  persistentVolumeClaimRetentionPolicy: {whenDeleted: Delete, whenScaled: Delete}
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

Two rules apply to how the Portal renders this policy:

1. **A rule is emitted only when its peer list is not empty**, exactly as for Redis (§8.11). With `monitoringNamespaces: []` there is simply no monitoring peer. A rule for port 9999 with an empty `from` would hand unauthenticated administrative access to the whole cluster, so the renderer has a test for precisely that input.
2. **Monitoring access can and should be narrowed to the scraper.** Because metrics are served on the admin port, allowing a monitoring *namespace* lets every pod in it (dashboards, alerting, ad-hoc tools) administer every Dragonfly instance. When the environment sets `networkPolicy.monitoringPodSelector`, the monitoring peer combines the namespace selector with that pod selector, so only the Prometheus pods qualify. The environment editor recommends setting it whenever Dragonfly is enabled.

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
    version instancespec.VersionRef, meta RenderMeta) ([]byte, error)

// Parse reads a file previously produced by Render (or edited by hand) and
// recovers the Nanaki metadata from its primary resource.
func Parse(data []byte) (Parsed, error)

type Parsed struct {
    Engine      instancespec.Engine
    Name        string
    Namespace   string
    InstanceID  string                     // as written: may be empty or not a UUID
    ChangeID    string                     // likewise
    RequestedBy string                     // annotation requested-by; needed to re-render byte-for-byte
    Spec        *instancespec.InstanceSpec // nil if the annotation is missing or invalid; not validated
    SpecError   error                      // why Spec is nil
    Labels      map[string]string          // nanaki.jkratz55.github.io/* labels of the primary resource
}

// Meta returns the RenderMeta that reproduces this file.
func (p Parsed) Meta() RenderMeta

// IsUntouched reports whether a file is as some release has written it, by its checksum.
func IsUntouched(data []byte) bool

// IsCanonical reports whether a file has the objects that Render makes of the other arguments.
func IsCanonical(data []byte, spec instancespec.InstanceSpec, env instancespec.EnvironmentSettings,
    version instancespec.VersionRef, meta RenderMeta) bool
```

`Render` does not validate, but refuses inputs that do not fit together: options of the wrong engine, a `VersionRef` of another version, TLS in an environment without an issuer.

`Parse` finds the one document whose kind is `RedisInstance` or `Dragonfly`, whatever the order of the documents and the version of their API. It fails if the file is not YAML, or has no such document, more than one, or one without a name. `SpecError` is set if the annotation is missing, has a key that InstanceSpec does not (a misspelled key would otherwise be lost silently), or is about another engine or name than the resource.

`Render` takes `instancespec.VersionRef` (§6.4), not a Portal catalog type: `internal/manifest` is shared code and must not import `internal/portal` (§4.1). The Portal converts its catalog row to a `VersionRef` at the call site.

Determinism rules:

1. First line is the comment `# Managed by Nanaki. Changes made by hand will be overwritten by the next Portal change.` The second is `# Checksum: sha256:<hex>`, the SHA-256 of everything after it.
2. Each document is marshalled with `sigs.k8s.io/yaml` from typed structs (which emits map keys in sorted order). Documents are joined with `---\n`. The file ends with a single newline. Line endings are LF.
3. `nanaki.jkratz55.github.io/spec` is exactly `instancespec.CanonicalJSON(spec)` (§6.4): struct field order, sorted map keys, **no HTML escaping**. Plain `json.Marshal` is not equivalent, because it escapes `<`, `>` and `&`.
4. Lists whose order is not semantically meaningful are sorted (Dragonfly config args by key, DNS names in the order given in §8.10 and §9.2).
5. No timestamps, no random values.
6. Quantities and durations have the canonical form of Kubernetes: `8Gi` and not `8192Mi`, `8760h0m0s` and not `8760h`. cert-manager writes durations back like this, and Argo CD would otherwise show a difference forever.

Every object has the annotation `argocd.argoproj.io/sync-options: Delete=false`. Deleting an Argo CD Application also deletes what it has deployed, unless that says otherwise, and here that would be every instance of a cluster with its data. The annotation does not prevent pruning: removing the file still deletes the instance (§10.5).

The YAML library wraps long texts at spaces, so the annotation of an instance with a snapshot schedule takes two lines.

**Out-of-band edit detection.** A file is as the Portal wrote it if its checksum is right (`IsUntouched`). That needs neither the database nor the code that wrote the file. A release may therefore change how files are written, for example add a label, or update the YAML library; the difference then goes into the next change of each instance. The checksum is no protection against somebody who calculates it anew: whoever can push to the fleet repository decides anyway (§17.6).

If the checksum is not right, somebody has edited the file, but perhaps consistently. `IsCanonical` renders the file's own spec again and compares everything except the checksum. Environment settings and catalog entries can change after a file was written, so the indexer (§13.6.7) tries, in this order, until the file is canonical:

1. `instances.render_inputs`: what the instance's file was rendered from the last time.
2. If the file's `change-id` is a Portal change request of this instance: that change request's `render_inputs`.
3. The environment's **current** settings and the catalog entry for the `version` named in the file's own spec. This is what a file that was made by hand should match.

The inputs that fit are stored in `instances.render_inputs`; if none do, the stored ones stay as they are. `manifest_drift` is true if none fit and the checksum is not right either. A consistent hand edit (spec annotation and manifest changed together, under the settings of any of the three) is therefore **not** drift, whatever its checksum.

Golden files under `test/fixtures/manifests/` (`{redis,dragonfly}-{minimal,full}.yaml`) cover instances with nothing and with everything optional. `go test ./internal/manifest -update` rewrites them. Another test creates the same objects on a test API server with the CRDs of `api/crds` and `test/fixtures/crds`, which refuses unknown fields. That does not replace trying them with the real operators, which check more than their CRDs say.

### 10.3 Commits, branches and pull requests

| Item | Format |
|---|---|
| Branch | `nanaki/<change-id>` |
| Commits per branch | Exactly one |
| Commit author and committer | `gitops.author.name` / `gitops.author.email` from Portal config. Must be the name and e-mail of the Bitbucket service user (Bitbucket requires a valid user e-mail to merge). |
| Commit subject | `nanaki: <create\|update\|delete> <engine> <name> in <environment>` |
| Commit trailers | `Change-Id: <uuid>`, `Instance-Id: <uuid>`, `Requested-By: <email>` |
| PR title | Same as the commit subject |
| PR description | Markdown: a link to the change request in the Portal, the requester, a table of changed InstanceSpec fields (`field`, `from`, `to`), and the consequences of an update (§14.4). For create: the full spec as a table. For delete: a warning that data will be destroyed. |
| PR target | `gitops.branch` (default: the repository's default branch) |
| PR reviewers | `gitops.defaultReviewers` (list of Bitbucket user names, as used for signing in; Bitbucket's API does not take slugs here), only for `approval` environments |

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
| `Delete=false` on every object (written by the Portal, §10.2) | Deleting the Application in Argo CD, on its page or with `argocd app delete`, would otherwise delete every instance with its data. With it, the instances stay and go on working; a new Application takes them over again. |
| **Never** `Replace=true` | It would overwrite the Agent's annotations and trigger a second rollout. |
| Annotation-based resource tracking (Argo CD default) | With label tracking, do not let children inherit `app.kubernetes.io/instance`. Nanaki's Controller never copies it (§8.6 step 3). |

**Health checks** for `argocd-cm` (keys `resource.customizations.health.nanaki.jkratz55.github.io_RedisInstance`, `...nanaki.jkratz55.github.io_InstanceCredential`, `...dragonflydb.io_Dragonfly`). For the two Nanaki kinds: `Progressing` while `status.observedGeneration != metadata.generation` or `Ready` is absent; `Healthy` when the `Ready` condition is `True`; `Degraded` when `status.phase == "Failed"` or `Ready` is `False` with `phase` in `Degraded`, `Failed`; otherwise `Progressing`. An invalid specification is never processed, so with `phase == "Failed"` an outdated `observedGeneration` is `Degraded` too. An `InstanceCredential` has no phase: `Ready=False` is `Degraded` for the reasons `Forbidden`, `AuthenticationFailed` and `RequestFailed`, and `Progressing` otherwise. For `Dragonfly`: `Healthy` when `status.phase` is `Ready` or `ready`; `Degraded` when `NotReady`; otherwise `Progressing`. The Lua sources are in `deploy/argocd/health/`; `test/integration/argocd_test.go` runs them with the interpreter that Argo CD uses.

**Sync latency.** Argo CD polls Git every two to three minutes by default. To make Portal changes apply within seconds, configure a Bitbucket webhook for `repo:refs_changed` to Argo CD's `/api/webhook` endpoint with `webhook.bitbucketserver.secret` set. The Portal does not trigger Argo CD itself.

### 10.6 Hand edits to the fleet repo

Git is the source of truth, so humans can edit Nanaki's files. The Portal handles each case deterministically (implemented by the indexer, §13.6.7). The GitOps worker does not rely on the indexer having seen an edit: before it overwrites a file it checks the file in the same way (§13.6.5).

| What changed in Git outside the Portal | Portal behaviour |
|---|---|
| Fields of the manifest, without updating `nanaki.jkratz55.github.io/spec` | `manifest_drift = true`. UI shows "Edited outside Nanaki". The next Portal update must pass `overwriteManualEdits: true` (the UI asks for confirmation), otherwise `409 manifest_drift`. |
| `nanaki.jkratz55.github.io/spec` and the manifest consistently | Treated as a normal change: `desired_spec` is updated from Git. A synthetic change request (`source = git`, status `merged`) records it in history. |
| File deleted | Synthetic delete change request (`source = git`, `merged`). The instance becomes `deleting`, then `deleted` when the Agent confirms. |
| File restored before the instance is gone | Synthetic `create` change request; the merged deletion becomes `superseded`. Once the instance is `deleted`, its ID cannot be used again: indexer warning. |
| File renamed or moved within the directories of its cluster | `git_path` follows. Not a change. |
| Copy of a file, with the `instance-id` of an instance that exists (another name, namespace or cluster, or a second file) | Indexer warning. The copy is ignored until it has an ID of its own. |
| New file with a valid `nanaki.jkratz55.github.io/spec` and an unknown `instance-id` | A managed instance row is created (this is also the database rebuild path, §13.11). If an unmanaged instance has that name and kind, it becomes this managed one, and what was observed stays. If the team or cost center does not resolve, the row is created with a null team and an indexer warning. Until it is fixed only platform admins can see the instance. An admin fixes it with a normal `PUT /instances/{id}` that sets a valid team and cost center, which goes through Git like any other change (the database-only assignment endpoint is for unmanaged instances). |
| File that does not parse, lacks a primary resource, an `instance-id` (a UUID in its usual form) or a namespace, or is for an unknown cluster or environment | Indexer warning recorded and shown on the admin "Fleet repo" page. No instance is changed. |
| Spec with an unsupported `specVersion`, an invalid name, or options that do not fit the engine | Likewise. |
| Spec that breaks any other rule, for example a disabled version or a size above the limit | It is adopted, because Argo CD applies it whatever the Portal thinks, **and** there is an indexer warning. For a file that is new to the Portal, only the rules that hold for every spec count, since it may be older than the current limits. |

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
| Ports | `:8081` `/healthz`, `/readyz`, `/metrics` and `/loglevel` (§4.2.7 rule 8), served by the same `internal/ops` as the Portal's. No inbound application ports. |

Configuration file (`--config`), defaults shown:

```yaml
clusterName: ""                       # required; must equal clusters.name in the Portal
portal:
  address: ""                         # required; host:port of the agent hub
  tokenFile: /var/run/secrets/nanaki/agent-token
  tls:
    enabled: true
    caFile: ""                        # PEM bundle trusted instead of the system roots; empty = system roots
    serverName: ""                    # empty = derived from address
ops:
  address: ":8081"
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
  resultCacheSize: 1000               # finished command results kept for de-duplication, by count
  resultCacheMaxBytes: 16777216       # and by total size (16 MiB); the oldest entries are evicted first
log: {level: info, format: json}
```

The file is read by the shared loader `internal/configload` (§13.2), so environment overrides and `*File` keys work as they do for the Portal. `HTTPS_PROXY` and `NO_PROXY` are honoured for the connection to the Portal.

Intervals (heartbeat, metric sampling) are not local configuration; the Portal sends them in `Welcome` so they can be tuned centrally.

`/readyz` is true once informers have synced and all instances have been built. Only then does the Agent connect: a snapshot sent earlier would make the Portal take the missing instances for removed. Readiness does not depend on the Portal connection, so a Portal outage does not restart Agents.

### 11.2 Stream lifecycle

Package `internal/agent/stream`. A `Client` stays connected for as long as the process runs; each stream it opens is a `session`.

1. **Dial** with TLS, bearer token and `caFile` read again on every (re)connect, and keepalive `ClientParameters{Time: 30s, Timeout: 10s, PermitWithoutStream: true}`.
2. Give up if there is no connection within 20 seconds. Send `Hello`. Wait up to 10 seconds for `Welcome`; on `Goodbye` or timeout, close and retry.
3. Send a full snapshot: `SnapshotBegin`, one `InstanceUpdate` per instance, `SnapshotEnd`.
4. Enter the steady state: send deltas, metric batches, heartbeats and command traffic; receive commands.
5. On any stream error: close, wait, reconnect from step 1. Backoff starts at 1 second, doubles to a maximum of 60 seconds, with ±20 % jitter, and resets after a session has lasted for 60 seconds, and after `Goodbye{SHUTTING_DOWN}`, because another replica is waiting. After `Goodbye{SUPERSEDED}` it does not: two Agents configured for the same cluster replace each other, and the growing pauses are what keeps them from doing so every second.

**Outbox.** A single writer goroutine owns `stream.Send`. Everything else enqueues into the outbox. The outbox belongs to the Agent **process**, not to one `Session`, so what is queued survives a reconnect. It has three lanes drained in priority order:

| Lane | Content | Bound and overflow policy |
|---|---|---|
| Control | `CommandAck`, `CommandProgress`, `CommandResult` | FIFO, 1024 entries; when full, the producer blocks (back-pressure on command execution) |
| State | `InstanceUpdate`, `InstanceRemoved` | Coalescing, keyed by kind, namespace, name and UID: only the latest pending message per instance is kept, in the place of the one it replaces. The UID keeps the removal of an instance and the creation of its successor apart. Cannot overflow. |
| Metrics | `MetricsBatch` | Ring buffer of 64 batches; when full the **oldest** batch is dropped and `nanaki_agent_metrics_dropped_total` is incremented |

A message leaves the outbox once `stream.Send` has taken it. If the stream breaks first, it is sent again on the next one. What gRPC had taken but not delivered is lost, though, and nobody can tell. That does not matter for state (the snapshot tells all), metrics, or a `CommandAck` (the Portal redelivers, §13.8). A lost `CommandResult` would leave its operation running until the deadline. After every `Welcome` but the first, the command dispatcher therefore queues again all results since one minute before the last heartbeat that the Portal has acknowledged: a connection may have been dead for some time before the Agent notices, and what it sent meanwhile is lost; the Portal ignores a result for an operation that is already finished.

**Heartbeat.** The writer makes heartbeats itself. They do not go through the outbox, where they would pile up while there is no connection. The Agent sends `Heartbeat` every `Welcome.heartbeat_interval` (default 15 s). The Portal answers each with `HeartbeatAck`. If the Agent receives nothing for three intervals it closes the stream and reconnects. HTTP/2 keepalive pings are hop-by-hop and do not reset a proxy's idle-stream timer; the application heartbeat does.

**Snapshot framing.** A snapshot is written by the writer goroutine as one uninterrupted sequence: `SnapshotBegin`, then one `InstanceUpdate` for every instance in a point-in-time copy of the inventory, then `SnapshotEnd` with the count. While it is being written the State and Metrics lanes are **not drained**, and neither is the Control lane. Only heartbeats are sent in between. Changes that occur meanwhile stay queued in the State lane and are sent as ordinary deltas after `SnapshotEnd`. This is what makes §12.2 rule 5 hold; sending the frame markers through one lane and the updates through another would let `SnapshotEnd` overtake them.

**Reconnects.** After a reconnect the order is: `Hello`, `Welcome`, the snapshot, then the Control lane. A `CommandResult` produced while the stream was down is therefore delivered on the next session (§13.8 accepts it from whichever replica the Agent reaches). Pending State-lane entries are discarded when a snapshot starts, since the snapshot supersedes them. They are discarded *before* the inventory is copied, and the inventory shows a change before it queues it, so a change in between is sent twice rather than not at all.

**Resync.** On `ResyncRequest` the Agent sends a fresh full snapshot on the existing stream, framed the same way.

### 11.3 Inventory

Package `internal/agent/inventory`, type `Inventory`. It maintains informers, turns Kubernetes objects into `agentpb.Instance` messages, and emits a message to the State lane whenever the built message differs from the previous one for that key.

**Informers** (each only if the resource exists in the cluster; presence is checked at startup and every 5 minutes, and the Agent exits with code 0 to be restarted when the set of available CRDs changes. `foreignapi.CapabilityMonitor` does this for the Controller too):

| Resource | Selector |
|---|---|
| `nanaki.jkratz55.github.io/v1alpha1` `RedisInstance`, `InstanceCredential` | all |
| `dragonflydb.io/v1alpha1` `Dragonfly` (unstructured, via `internal/foreignapi`) | all |
| `apps/v1` `StatefulSet` | all in watched namespaces; filtered in code |
| `v1` `Pod` | Three label-selected caches: (1) `nanaki.jkratz55.github.io/instance` exists; (2) that label does not exist and `app in (<appLabelValues>, <each appLabelValue>-haproxy)`, since the chart labels HAProxy pods `app=redis-ha-haproxy`; (3) that label does not exist and `app.kubernetes.io/name=dragonfly`. A controller-runtime cache takes one selector per type, hence three; excluding the first label from the others keeps a pod from being in two |
| `v1` `Service` | all in watched namespaces; filtered in code |
| `cert-manager.io/v1` `Certificate` (unstructured, via `internal/foreignapi`) | all in watched namespaces. Read-only. Provides `status.notAfter` and `status.revision`, and its changes are what trigger certificate handling (§11.9) without the Agent watching Secrets |

Deployments and PersistentVolumeClaims are not watched, because nothing in an `Instance` message needs them.

Secrets and ConfigMaps are **not** cached. Passwords are read on demand by the access resolver (§11.6), so secret values are held in memory only for the duration of a command or sample. Two details that are not secret are read once and remembered (`detailReader`): the CA and expiry date of a certificate (of `ca.crt` only the certificates that can be parsed are passed on, encoded anew: whoever may write the Secret decides what is in it), read again when its Certificate's `status.revision` changes, or every 5 minutes if no Certificate belongs to the Secret; and the Sentinel group of a redis-ha release, read again when the StatefulSet's `generation` changes. After a failure the next attempt is a minute later, and the previous certificate details stay in use until then.

**Change detection.** One second after an informer event or a changed role, **all** instances are built anew from the caches, and also every 5 minutes, because some phases depend on an instance's age. That is simpler than finding out which instance an object belongs to, and cheap: it takes no requests, and events that arrive in the meantime share one rebuild. Each message is compared with the previous one (`proto.Equal`, ignoring `observed_at`); identical messages are not resent. If the object behind an instance has another `uid` than before, `InstanceRemoved` for the old one is sent first. A `Dragonfly` resource that this version of the Agent cannot decode keeps its last message and is logged as an error; it is not reported as removed.

**Roles** of `RedisInstance` and `Dragonfly` pods are known from `status.master` and the pods' `role` label. The pods of redis-ha releases have no such label: the sampler (§11.7) asks them and their Sentinels in every round and passes the roles to the inventory with `SetRoles`.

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
| `phase` | `status.phase`, mapped one to one; `TERMINATING` when `deletionTimestamp` is set, and `PENDING` while the Controller has written no status |
| `message` | Message of the `Ready` condition |
| `conditions` | Copied |
| `generation`, `observed_generation` | `metadata.generation`, `status.observedGeneration` |
| `version`, `image` | `spec.version`, `spec.image` |
| `desired_replicas`, `ready_replicas` | `spec.replicas`, `status.readyReplicas` |
| `memory_bytes`, `cpu_millis` | `spec.resources.limits.memory`, `spec.resources.requests.cpu` |
| `storage_bytes` | `spec.persistence.size` |
| `pods` | Pods labelled `nanaki.jkratz55.github.io/instance=<name>`; `component` from `nanaki.jkratz55.github.io/component`. A pod is up to date if it has the StatefulSet's `status.updateRevision`, or, for HAProxy, the `pod-template-hash` of the youngest HAProxy pod. `status.master` is the master; other pods are replicas if they are Ready. For every kind, `waiting_reason` is the waiting reason of the pod's first non-ready container, or `Unschedulable` (with the scheduler's message appended to the instance `message`) when the pod has `PodScheduled=False` |
| `endpoints` | `status.endpoints`. When TLS is on: `certificate_not_after` from `Certificate/<name>-tls` `status.notAfter`, and `ca_pem` from `Secret/<name>-tls` key `ca.crt` if that key exists (read when the Certificate's `status.revision` changes, not on every rebuild) |
| `credentials` | From the child `InstanceCredential` status (§12.3) |
| `rollout` | `status.rollout` |

#### 11.5.2 `DRAGONFLY`

The operator's status is only a phase string, so health is derived. First match wins:

| # | Condition | `phase` |
|---|---|---|
| 1 | `deletionTimestamp` set, **or** the `Dragonfly` resource does not exist and an `InstanceCredential` with the same name and `engine: dragonfly` is being deleted. (One that is not being deleted belongs to an instance about to be created.) | `TERMINATING` |
| 2 | No StatefulSet named like the resource | `PENDING` |
| 3 | Every pod has a container waiting with reason `CrashLoopBackOff`, `ImagePullBackOff` or `ErrImagePull` (the last two alternate) | `FAILED` |
| 4 | Any pod's `controller-revision-hash` differs from the StatefulSet's `status.updateRevision`, or `status.phase == "RollingUpdate"` | `UPDATING` |
| 5 | Ready pods `== spec.replicas`, exactly one pod has `role=master`, and `status.phase` is `Ready` or `ready` | `READY` |
| 6 | The resource is younger than 10 minutes and the Agent has not seen it `READY`, or no pod has ever been Ready (ready count 0 and no pod carries a `role` label) | `PROVISIONING` |
| 7 | Otherwise | `DEGRADED`, with a message such as `2/3 pods ready` or `no master elected` |

The operator does not record whether an instance has ever been ready, and pods get their role before replication is set up. Without the limit of 10 minutes, every new instance would be `DEGRADED` for a while. The Agent remembers, until it is restarted, which instances it has seen `READY`, so that a pod lost in the first 10 minutes shows as `DEGRADED` too.

**Deletion is reported only when everything is gone.** Argo CD prunes a managed Dragonfly instance's `Dragonfly` resource and its `InstanceCredential` at the same time, but the credential can remain in `Terminating` for minutes while its finalizer removes the Key Vault secret (§8.12). The Agent therefore keeps the instance in its inventory, with phase `TERMINATING` and the last known `uid`, until **both** objects are gone, and only then sends `InstanceRemoved`. The Portal consequently does not free the name while clean-up is still running.

| Field | Source |
|---|---|
| `generation` | `metadata.generation`. `observed_generation` is left 0 (the operator does not report one). |
| `version` | Image tag with a leading `v` removed; `image` is `spec.image` |
| `desired_replicas`, `ready_replicas` | `spec.replicas`, count of Ready pods |
| `memory_bytes`, `cpu_millis` | `spec.resources.limits` |
| `shards` | Value of `--proactor_threads=` in `spec.args`; else CPU limit rounded up |
| `pods` | Pods labelled `app=<name>, app.kubernetes.io/name=dragonfly`; `role` from the pod's `role` label |
| `endpoints` | Host `<serviceName>.<ns>.svc.<clusterDomain>` (service name from `spec.serviceSpec.name`, default the resource name), port 6379, `tls = spec.tlsSecretRef != nil`. When TLS is on: `certificate_not_after` from the `Certificate` whose `spec.secretName` equals `spec.tlsSecretRef.name` (its `status.notAfter`), or, when no such Certificate exists, parsed from `tls.crt`, which is read every 5 minutes (§11.3); `ca_pem` from that Secret's `ca.crt` if present |
| `snapshot_cron`, `storage_bytes` | `spec.snapshot.cron` and the size of its volume |
| `tiering`, `tiering_storage_bytes` | `spec.tiering != nil` and the size of its volume |
| `credentials` | `secret_name` and key from `spec.authentication.passwordFromSecret`; versions from an `InstanceCredential` with the same name if one exists |

#### 11.5.3 `REDIS_HA_RELEASE`

| # | Condition | `phase` |
|---|---|---|
| 1 | StatefulSet `deletionTimestamp` set | `TERMINATING` |
| 2 | Any pod's `controller-revision-hash` differs from `status.updateRevision`, or `status.observedGeneration != metadata.generation` | `UPDATING` |
| 3 | `spec.replicas` is 0 | `DEGRADED` |
| 4 | At least `spec.replicas` pods are Ready, a master is known or no pod could be asked for its role, and a HAProxy pod is Ready unless there is no `Service/<name>-haproxy` | `READY` |
| 5 | The StatefulSet is younger than 10 minutes and the Agent has not seen the release `READY` | `PROVISIONING` |
| 6 | Otherwise | `DEGRADED` |

Row 2 looks at the pods because `status.currentRevision` never catches up with the update strategy `OnDelete`. Row 4 does not hold it against a release if the Agent cannot talk to its pods, since the reason may be a network policy or one of the limitations in §11.6.

| Field | Source |
|---|---|
| `version`, `image` | Tag and reference of the container named `redis` |
| `memory_bytes`, `cpu_millis` | That container's limits and requests |
| `pods` | StatefulSet pods (`component = ENGINE`), plus the pods with the labels `app=<app>-haproxy` and the same `release` (`component = PROXY`) |
| `endpoints` | If `Service/<name>-haproxy` exists: its DNS name with the ports named `tcp-haproxy` and `tcp-haproxyreadonly` (the names in chart 4.52.0; fall back to port numbers 6379 and 6380 if no port carries those names). Without HAProxy, `primary_host` is empty and clients use Sentinel. Always: `sentinel_host = <name>.<ns>.svc.<clusterDomain>`, `sentinel_port = 26379`, `sentinel_master_group` |
| `credentials.secret_name`, `.secret_key` | From the `redis` container's `AUTH` environment variable `valueFrom.secretKeyRef`. Absent means no auth. (The variable name is that of chart 4.52.0.) |

### 11.6 Access resolver

Package `internal/agent/access`, type `Resolver`. It answers one question for the sampler and every command: how do I connect to this instance's pods right now?

```go
type Access struct {
    Kind            agentpb.ResourceKind
    Pods            []PodTarget        // engine pods with an IP
    Replicas        int                // how many there should be
    Port            int                // 6379 for Redis, 9999 (admin) for Dragonfly
    Password        secret.Value       // empty for Dragonfly admin port
    PreviousPassword secret.Value      // tried second; set during a rotation
    SentinelPort    int                // 26379 for Redis, 0 for Dragonfly
    MasterGroup     string             // Sentinel master group name
    Hosts           map[string]int     // every address by which a Sentinel may know a pod, to its ordinal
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
| `REDIS_INSTANCE` | pod IP : 6379, plaintext | `Secret/<name>-credentials` keys `password`, `previous-password` | Sentinel majority (same procedure as §8.7.3), and nothing else: if the Sentinels do not answer, a pod that calls itself master may be cut off from the others, which have another one by now. Operations then end with `NO_MASTER` |
| `REDIS_HA_RELEASE` | pod IP : 6379, plaintext | Secret discovered per §11.5.3 | Sentinel majority, or the only pod that calls itself master if no Sentinel answers (see below); master group from `MASTER_GROUP="<group>"` in `init.sh` of `ConfigMap/<name>-configmap` (the chart writes `sentinel monitor` only when a pod starts), else from `sentinel monitor <group>` in its `sentinel.conf`, else `mymaster` |
| `DRAGONFLY` | pod IP : 9999, plaintext | none | Pod label `role=master` |

`secret.Value` (package `internal/secret`) wraps a string, redacts itself as `[REDACTED]` in every formatting and encoding path (§4.2.7 rule 9), and exposes the value only through `Reveal()`.

**The servers are not trusted.** With the default `watchNamespaces`, whoever may create a StatefulSet in any namespace can make something that looks like a release, and the sampler connects to it unasked. `redisconn.NewDialer`, which every connection to a server or a Sentinel uses, reads along with the replies: more than 1 MiB (16 MiB for a diagnostic), 131,072 elements or 16,384 lists on one connection end it with `ErrOversizedReply`. The client library allocates what a reply announces before it has arrived, so that `*90000000000000` would otherwise end the process, and with it the connection of the whole cluster. `Hosts` covers at most 100 pods, whatever `spec.replicas` claims.

Connections are opened per use and closed afterwards. No pooling: the Dragonfly operator kills client connections on master changes, and operation volume is low.

**Limitations for unmanaged redis-ha releases (v1).** The resolver supports the chart's default shape, which the owner confirmed is what exists today (§22.1 item 8). Three non-default shapes are reported but not operable; status still comes from Kubernetes objects:

| Release configuration | Effect | Error returned by operations |
|---|---|---|
| Redis served only over TLS (`redis.port: 0`) | Cannot connect | `ENGINE_UNREACHABLE` |
| Sentinel password enabled (`sentinel.auth: true`) | The master cannot be resolved through Sentinel; the resolver falls back to asking each pod for its `ROLE` and uses the result only if exactly one pod reports `master` | `NO_MASTER` if the fallback is inconclusive |
| Sentinel announces pod IPs or hostnames instead of announce Services | Handled: an address returned by Sentinel is matched first against announce Service ClusterIPs, then against pod IPs, then against pod DNS names | none |

### 11.7 Sampler

Package `internal/agent/sampler`, type `Sampler`. Every `Welcome.metrics_interval` (30 s until the first `Welcome`) it samples every instance. At most `sampler.concurrency` instances are sampled at a time, and the pods of one instance are asked in parallel. Sampling goes on while the Agent is disconnected; the outbox keeps the newest batches (§11.2).

**Rounds** happen at whole multiples of the interval on the clock, and every sample of a round carries that exact time. So a bucket of the length of the interval (§13.9) always holds one sample. The first round, at start, only learns the counters and the roles and sends nothing: a sample whose rates are all 0 would look like an instance without traffic.

Per instance:

1. Resolve access. For each engine pod run `INFO` (default sections, which suffice for both engines). `podTimeout` covers everything for one pod, including a second attempt with the previous password.
2. Parse into `redisconn.Info` (a map of section to key/value, plus typed accessors). The parser is tolerant: unknown keys are kept, missing keys read as zero. Fixture files of real `INFO` output for Redis 7.2, Redis 8.12 and Dragonfly 2.2 live in `test/fixtures/info/`.
3. For redis-ha releases, also ask the Sentinels, and pass the roles of the pods to the inventory (§11.3), which reports a change at once.
4. Find the master: the one pod whose `INFO` says `role:master`. If several say so, for example during a failover, it is the one that the resource's status, or the majority of a release's Sentinels, names. If that does not settle it either, the instance has no master in this round.
5. Compute per-pod counter deltas, then aggregate into one `MetricSample` (§12.3) using the table below. **Deltas are taken per pod, before any summing.** The sampler keeps the previous counters keyed by pod name and the server's `run_id`, which also tells a restarted container from its predecessor in the same pod. For each counter and each pod it computes `max(0, current − previous)` and divides it by the time between the two answers of that pod; a pod with no previous entry (new, restarted, or unreachable last time) contributes 0 for this interval. Only then are the per-pod rates added up. Summing the raw counters first and differencing the totals would make one pod restart or one unreachable pod drag the whole instance's rate to zero or below.
6. Append to the current `MetricsBatch`; flush when it holds 200 samples or the sampling round ends.

| Metric | Aggregation |
|---|---|
| `used_memory_bytes`, `rss_bytes`, `max_memory_bytes`, `keys`, `mem_fragmentation_ratio` | From the master (`keys` = sum of `keys=` over all `dbN` lines) |
| `connected_clients`, `blocked_clients` | Sum over pods. Includes Sentinels, HAProxy's checks and the Agent itself |
| `ops_per_sec` | Sum of `instantaneous_ops_per_sec` over pods. Replicas count the writes they repeat, so a write counts once per pod |
| `hit_rate` | `ΣΔhits / (ΣΔhits + ΣΔmisses)`, where each Δ is a per-pod delta; `-1` when the denominator is 0 |
| `evicted_keys_per_sec`, `expired_keys_per_sec`, `rejected_connections_per_sec` | Per-pod delta of the current master, divided by elapsed seconds (0 in the interval in which the master changed) |
| `net_input_bytes_per_sec`, `net_output_bytes_per_sec` | Sum of per-pod deltas of `total_net_input_bytes` / `total_net_output_bytes`, divided by elapsed seconds. Redis includes the replication in these counters and Dragonfly does not, so `total_net_repl_input_bytes` / `total_net_repl_output_bytes` are subtracted: the metrics tell what clients send and receive |
| `cpu_cores_used` | Sum of per-pod deltas of `used_cpu_sys + used_cpu_user`, divided by elapsed seconds |
| `connected_replicas` | Master's `connected_slaves` |
| `max_replication_lag_bytes` | Max over replicas with `state=online` of `master_repl_offset − offset` from the master's `slaveN:` lines; `-1` if unknown. A replica that is still copying the data has no meaningful offset |
| `reachable` | True if the master answered |

A per-pod counter that goes backwards yields 0 for that pod in that interval, never a negative number. Counters of servers that did not answer in a round are forgotten. Sample timestamps are the Agent's clock in UTC; the Portal discards samples whose timestamp is implausible (§13.7.5).

**Failures.** An instance without a master still yields a sample, with `reachable = false`, and counts in `nanaki_agent_sample_failures_total`. Why pods did not answer is logged when it changes, not in every round.

**Dragonfly differs** (`INFO` of 2.2.1, see the fixtures). `mem_fragmentation_ratio` is missing: compute it as `used_memory_rss / used_memory`. `rejected_connections` is `-1`: treat negative counters as 0. The master reports no offsets, and its `slaveN:` lines have `lag`, a number of journal entries and not bytes: `max_replication_lag_bytes` is `-1`. Section headings are capitalised differently (`# Cpu`), which the parser evens out. A new catalog version needs new fixtures.

### 11.8 Command executors

Package `internal/agent/commands`. `Dispatcher` receives `Command` messages, sends `CommandAck`, runs the matching executor on a worker pool (`commands.concurrency`), and sends `CommandResult`. One executor per file. Commands that only watch something for a long time (`restart`, `rotate_credentials`) occupy no worker: a few slow restarts would otherwise block every flush and diagnostic in the cluster, and the rule of one mutating command per instance already limits them. Diagnostics occupy at most all workers but one, so that slow ones never keep a password from being revealed or an instance from being flushed.

Cross-cutting rules:

- **Deadline.** The executor's context expires at `Command.deadline`. Expiry yields `TIMED_OUT`. For a restart the message says how far it had come.
- **Stopping.** When the Agent stops, running commands are abandoned without a result. What they had begun may go on, and only the Portal can say so (§13.8, Agent restarts).
- **Idempotency.** The Dispatcher keeps an LRU of finished command IDs with their results, bounded both by count (`resultCacheSize`) and by total size (`resultCacheMaxBytes`, 16 MiB; a single `logs` result can be 256 KiB). When an entry is evicted for size only its result body is dropped: the ID and final status are kept, so a redelivery is still recognised and answered with the status and `error_message = "result no longer cached"`. A redelivered command ID returns the cached result without re-executing. A command ID that is currently running is acknowledged again and otherwise ignored.
- **Mutual exclusion.** At most one mutating command (`restart`, `flush`, `rotate_credentials`) runs per instance. A second one is rejected with `REJECTED / BUSY`. Diagnostics and reveal are not serialised.
- **Not found.** If the target does not exist (by kind, namespace, name **and** uid): `REJECTED / NOT_FOUND`.
- **Results** are JSON objects carried as `google.protobuf.Struct`. Shapes are specified per command below and mirrored as TypeScript types generated from the OpenAPI document (§14.6). The tests validate the results of real servers against that document. A result above 3 MiB is `FAILED / INTERNAL` instead of being sent: a message above the limit of 4 MiB (§12) would end the connection, and clients can influence the size, for example with a long client name.

#### 11.8.1 `restart`

| Kind | Action | Complete when |
|---|---|---|
| `REDIS_INSTANCE` | Merge-patch `metadata.annotations["nanaki.jkratz55.github.io/restart-requested-at"] = <now RFC 3339>` on the `RedisInstance` | `status.observedRestartRequest` equals the value written (the Controller sets it after the last pod, §8.7.2) |
| `DRAGONFLY` | Merge-patch `spec.podMetadata.annotations["nanaki.jkratz55.github.io/restarted-at"] = <now>` on the `Dragonfly` resource, field manager `nanaki-agent` | Every pod carries the annotation value, is Ready, and the resource's `status.phase` is `Ready` |
| `REDIS_HA_RELEASE` | If `updateStrategy.type` is `OnDelete`, or `rollingUpdate.partition` is above 0, Kubernetes would not replace all pods: `REJECTED / UNSUPPORTED`. Otherwise merge-patch `spec.template.metadata.annotations["kubectl.kubernetes.io/restartedAt"] = <now>` on the StatefulSet (the same key `kubectl rollout restart` and Argo CD's restart action use) | `observedGeneration` is at least the StatefulSet's generation (before that, the status speaks of the previous template), `updatedReplicas == readyReplicas == spec.replicas`, `currentRevision == updateRevision`, and every pod carries the annotation value and is Ready |

The executor polls every 2 seconds, past the informers' caches. If the annotation it has written disappears or changes, because somebody else restarts the instance or Argo CD reverts the change, the pods would never carry its value: the command fails with `KUBERNETES_ERROR` and says that some pods may have been restarted.

While waiting, the executor sends `CommandProgress` whenever the count of updated pods changes (`"2/3 pods restarted"`), and for `REDIS_INSTANCE` whenever `status.rollout.step` changes. Result: `{"podsRestarted": 3, "durationSeconds": 142}`.

#### 11.8.2 `flush`

1. Validate `db` when present: an integer from 0 to 15. Anything else: `REJECTED / INVALID_ARGUMENT`. Resolve the master. No master: `FAILED / NO_MASTER`.
2. Open **one dedicated connection** to the master for the whole command. For a single database, open it with that database selected (`redis.Options{DB: db}` on a client limited to one connection, or an explicit `Conn()`), so that `SELECT` and the flush are guaranteed to run on the same connection. They **MUST NOT** be issued as separate commands on a pooled client: the flush could then run on a connection that is still on database 0 and wipe the wrong database.
3. **Make sure that the connection leads to the right server.** The address comes from the inventory, which may be a moment behind: if the pod was just replaced, another instance may have got its address, and Dragonfly's admin port accepts anybody. So, once connected, read the resource and the pod from the API server, past the caches. If the resource is gone or has another `uid`: `FAILED / NOT_FOUND`. If the pod is gone, being deleted, has another address or, for Dragonfly, is no longer labelled as the master: `FAILED / NO_MASTER`. Because the connection exists before the check, a pod that still has the address then is the one at its other end.
4. Read `DBSIZE` (for the selected database, or summed over `INFO keyspace` for all).
5. `FLUSHALL ASYNC`, or `FLUSHDB ASYNC` on the selected database. Both engines accept the same command. An out-of-range database reported by the engine: `FAILED / INVALID_ARGUMENT`.
6. An `unknown command` reply (the instance has flush commands disabled, which is the redis-ha chart default for unmanaged releases): `FAILED / COMMAND_DISABLED`.

Result: `{"masterPod": "...", "db": null | n, "keysBefore": 123456}`.

#### 11.8.3 `diagnostic`

Each kind returns `{"kind": "<kind>", "collectedAt": "...", "pod": "<target pod or null>", "data": <kind-specific>}`. Unless stated, the command runs on the master; the optional `pod` parameter selects another engine pod, which works without a master too. `sentinel`, `ping` and `events` concern the whole instance and take no `pod`; `pod` in the result of `sentinel` is the one whose Sentinel has answered. A pod that does not belong to the instance, a proxy where a server is needed, and a parameter that is unknown or out of range are `REJECTED / INVALID_ARGUMENT`; a kind that the engine does not have is `REJECTED / UNSUPPORTED`.

Each kind is answered by one source: the server (all commands on a connection), the Sentinels, all pods (`ping`), the Kubernetes events, or a container's log. Results pass through JSON in the Agent, which replaces bytes that are not valid text (keys and arguments are arbitrary bytes, and Protobuf refuses them).

| Kind | `data` shape |
|---|---|
| `info` | `{"sections": {"<section>": {"<key>": "<value>"}}, "raw": "<text>"}` |
| `slowlog` | `{"length": n, "entries": [{"id", "timestamp", "durationMicros", "command": ["..."], "clientAddr", "clientName"}]}`. Command arguments longer than 128 bytes are truncated with a marker. **Credentials are redacted:** for entries whose command is `AUTH`, `HELLO`, `ACL`, `MIGRATE`, or `CONFIG SET` of a secret-bearing key (the patterns of the `config` row), every argument after the command name and subcommand is replaced with `[REDACTED]`. Recent Redis versions redact some of these themselves; Dragonfly and older unmanaged Redis may not. Entries of commands that Redis' own modules have run have no `clientAddr`. |
| `latency` | `{"latest": [{"event", "timestamp", "latestMs", "maxMs"}], "doctor": "<text>", "history": [{"timestamp", "ms"}] \| null}` |
| `memory_stats` | `{"stats": {"<key>": <number or nested object>}}` (flat for Dragonfly). RESP 2 carries fractions as text; they become numbers, except those JSON does not have (`nan`, `inf`). |
| `memory_doctor` | `{"report": "<text>"}` |
| `client_list` | `{"clients": [{"id", "addr", "name", "ageSeconds", "idleSeconds", "db", "cmd", "flags", ...}], "total": n}`. Parsed tolerantly as `key=value` pairs; at most 1000 entries returned, sorted by idle time ascending. |
| `config` | `{"config": {"<key>": "<value>"}}` with secret-bearing keys removed: any key matching, case-insensitively, `requirepass`, `masterauth`, `masteruser`, `*pass*`, `*secret*`, `*auth*`, `*token*` or `*key-file-pass*` |
| `sentinel` | `{"master": {...}, "replicas": [{...}], "sentinels": [{...}], "quorumOk": bool}`. Runs against the Sentinel of the first reachable pod, each of which gets 5 seconds. `quorumOk` is the answer to `SENTINEL CKQUORUM`. A Sentinel that wants a password: `FAILED / AUTH_FAILED`. |
| `ping` | `{"pods": [{"pod", "role", "reachable", "latencyMicros"}]}` for every engine pod, all asked at once with 5 seconds each. The time is that of a `PING` on a connection that exists already. A pod that does not run or does not answer is not reachable, has no role and no latency; that is not a failure of the diagnostic. |
| `events` | `{"events": [{"type", "reason", "message", "object", "count", "firstSeen", "lastSeen"}]}`. Events are not cached by an informer; the executor lists them from the Kubernetes API on demand. It first builds the exact set of object UIDs that belong to the instance (the primary resource, its StatefulSet and Deployment, its pods, its PVCs, and for managed instances its `InstanceCredential` and `Certificate`), then lists the namespace's events and keeps only those whose `involvedObject.uid` is in that set. Filtering by name prefix is not allowed: in a shared namespace it would leak a sibling instance's events. The set also has the controllers of the pods, because only the ReplicaSet of the proxies says why it cannot create one. Whether a Dragonfly resource is managed is decided by Nanaki's instance label: for others, a `Certificate` of the derived name could be somebody else's. Kubernetes has two forms of events; `count`, `firstSeen` and `lastSeen` are taken from whichever fields are filled (`series`, `eventTime`). |
| `logs` | `{"pod", "container", "lines": ["..."], "truncated": bool}` from the Kubernetes API. The pod must be one of the instance's engine or proxy pods and the container must exist in that pod's spec (defaults in §6.11); otherwise `REJECTED / INVALID_ARGUMENT`. Total size capped at 256 KiB, of which the end is kept: the API server's own limit would keep the oldest lines. `truncated` says that this has happened. A container that has not started, or has no previous run: `FAILED / KUBERNETES_ERROR` with the reason, as after 20 s without a log, which the API server fetches from the pod's node. |

A reply of `unknown command` or `unknown subcommand` (`redisconn.IsUnsupported`) maps to `FAILED / UNSUPPORTED` (defence in depth; the Portal already filters by §6.11). Dragonfly 2.2.1 accepts `SELECT`, `DBSIZE`, `FLUSHDB`, `FLUSHALL`, `SLOWLOG`, `CLIENT LIST`, `CONFIG GET` and `MEMORY STATS` on its admin port; the tests of `engine/dragonfly` check this against a real server.

#### 11.8.4 `reveal_credentials`

1. Read the credential Secret named in the instance's `credentials` (§11.5). None: `FAILED / NO_CREDENTIALS`. `passwordVersion` comes from the Secret's annotation `password-version` and is 0 for a Secret that Nanaki does not manage.
2. Build the plaintext JSON `{"username": "default", "password": "<value>", "passwordVersion": n}`.
3. Seal it with `box.SealAnonymous` (`golang.org/x/crypto/nacl/box`) to `Command.reveal.recipient_public_key` (32 bytes, X25519).
4. Return the ciphertext in `CommandResult.sealed`. `result` contains only `{"passwordVersion": n}`.

Steps 2 and 3 are `internal/sealing`, which the Portal uses to open the box. A key of another size is `REJECTED / INVALID_ARGUMENT`.

The Agent never logs the plaintext and zeroes the buffer after sealing.

#### 11.8.5 `rotate_credentials`

Managed instances only (an `InstanceCredential` named like the instance, for its engine, must exist; otherwise `REJECTED / UNSUPPORTED`).

1. Merge-patch `metadata.annotations["nanaki.jkratz55.github.io/rotate-requested-at"] = <now>`, with nanoseconds, so that two requests never look the same.
2. Wait until `status.observedRotationRequest` has that value, `status.rotation.phase` is not `Applying`, and `status.acceptedVersion` has reached `status.passwordVersion`. It is not enough that `acceptedVersion` has increased: that could be the password of an earlier rotation that was still going on.
3. If `spec.keyVault` is set, wait until `KeyVaultSynced=True`. If its reason is `Disabled`, nobody is going to publish the password, and the command succeeds with `keyVaultSynced: false`.

If the annotation has another value before the Controller has seen this one, or the resource is gone, the command fails. Progress messages relay `status.rotation.phase`, and the message of the `Applied` condition while the Controller is holding the request back (`WaitingForInstance`: the instance is paused or mid-rollout; `RotationAlreadyInProgress`: an earlier rotation has not finished, §8.9.2). A request that is still held back at the deadline ends `TIMED_OUT`; the annotation stays in place and the Controller performs the rotation when the instance becomes idle, which the result message states.

Result: `{"passwordVersion": n, "finalizeAfter": "<RFC 3339 or null>", "keyVaultSynced": bool}`. The command completes as soon as the new password is usable; it does not wait for the Redis grace period or the final rollout.

### 11.9 Dragonfly certificate reload

Dragonfly does not pick up a renewed certificate by itself. For **managed** Dragonfly instances with `tlsSecretRef` set, the Agent reloads it. Package `internal/agent/inventory`, type `certificateReloader`. It runs in a goroutine of its own, so that pods that do not answer keep nobody else waiting. A managed instance is one with the label `nanaki.jkratz55.github.io/instance`.

**What triggers a check.** The Agent does not watch Secrets (§11.10), so a renewal has to be noticed another way. There are two triggers, and either is sufficient:

1. **The `Certificate` informer** (§11.3). cert-manager increments `status.revision` and updates `status.notAfter` on every issuance. An update event for the Certificate whose `spec.secretName` is the instance's TLS Secret schedules a check.
2. **A periodic check every 5 minutes** for every managed Dragonfly instance with TLS. It covers clusters where the Certificate is managed some other way, and any missed event.

**The check** (one instance at a time; an instance is never checked concurrently with itself):

1. Read `Secret/<tlsSecretRef.name>` with a single `get` and compute the SHA-256 of `tls.crt`. Also parse the leaf certificate's `NotAfter` for the instance's `certificate_not_after` when no `Certificate` provides it, and take `ca.crt` for `ca_pem` (§11.5.2).
2. Compare with `metadata.annotations["nanaki.jkratz55.github.io/tls-reloaded-hash"]` on the `Dragonfly` resource. Equal: done.
3. Annotation absent: treated like a different one. The pods of a new instance started with this certificate, but nobody can tell a new instance from one whose certificate was renewed while the Agent was away, and to reload the same certificate does no harm.
4. Different: wait until 120 seconds have passed since the difference was first seen, because the kubelet needs time to project the new Secret into the running pods. The "first seen" time is held in memory, and starts again if the certificate changes once more; after an Agent restart the wait simply starts again.
5. Run `CONFIG SET tls true` on **every** pod of the instance through the admin port.
6. Open a TLS connection to port 6379 of every pod and compare the certificate that it presents with the one in the Secret. Dragonfly answers `OK` in step 5 also if the kubelet had not written the new files yet, and then goes on with the old certificate.
7. **Only if every pod succeeded** and presents the new certificate, merge-patch the annotation to the new hash. (A metadata-only annotation does not trigger an operator rollout.) If any pod failed, the annotation is left unchanged, a warning is logged with the failing pods, and the next trigger retries all pods; the command is idempotent. Pods without an address and pods that are being deleted are left out: they read the present files when they start, or never.

After a successful reload the Agent rebuilds the instance message, so `certificate_not_after` in the Portal reflects the renewed certificate.

Redis needs no equivalent: its certificate is used only by HAProxy, which the Controller rolls on renewal (§8.10).

> Checked by hand against 2.2.1: after the files changed, the server went on serving the old certificate; `CONFIG SET tls true` on the admin port made it serve the new one at once. The command is refused by a server that was started without TLS.
>
> **VERIFY** in the e2e Dragonfly TLS suite (§20.4): force a renewal, then assert that the certificate served on port 6379 changes serial number within the expected window without any pod restarting.

### 11.10 RBAC

Cluster-wide when `watchNamespaces` is empty, otherwise a Role per namespace.

| API group | Resources | Verbs | Why |
|---|---|---|---|
| `nanaki.jkratz55.github.io` | `redisinstances`, `instancecredentials` | get, list, watch, patch | Inventory; restart and rotate annotations |
| `dragonflydb.io` | `dragonflies` | get, list, watch, patch | Inventory; restart annotation; TLS reload marker |
| `apps` | `statefulsets` | get, list, watch, patch | Inventory; restart of unmanaged redis-ha |
| `apps` | `deployments` | get | `events` diagnostic (UID of the proxy's Deployment) |
| `""` | `pods`, `services` | get, list, watch | Inventory |
| `""` | `configmaps`, `events` | get, list | Sentinel group of a release; diagnostics |
| `""` | `persistentvolumeclaims` | get | `events` diagnostic (UIDs of the pods' claims) |
| `""` | `pods/log` | get | `logs` diagnostic |
| `""` | `secrets` | get | Access resolver, reveal. **No** list or watch. |
| `cert-manager.io` | `certificates` | get, list, watch | Certificate expiry, and noticing renewals without watching Secrets (§11.9) |

**RBAC cannot limit `patch` to annotations.** With it alone, the Agent's ServiceAccount could change the image, the volumes and the ServiceAccount of every StatefulSet that it may patch, which amounts to control of the cluster. The chart therefore also has a `ValidatingAdmissionPolicy` with its binding (`agent.admissionPolicy.enabled`, on by default; stable since Kubernetes 1.30, which the chart needs anyway). It applies to updates by this ServiceAccount only and refuses all but these changes: the annotations `restart-requested-at`, `rotate-requested-at` and `tls-reloaded-hash` of the resources, `kubectl.kubernetes.io/restartedAt` in the pod template of a StatefulSet, and `restarted-at` in `spec.podMetadata` of a Dragonfly. `TestClusterChart_LetsTheAgentChangeOnlyItsAnnotations` tries it with a real API server.

`get` on Secrets across all watched namespaces is the most sensitive grant in the system. §17.4 discusses it and how `watchNamespaces` narrows it.

### 11.11 Agent metrics

`nanaki_agent_connected` (gauge 0/1), `nanaki_agent_reconnects_total`, `nanaki_agent_instances` (gauge by `kind`), `nanaki_agent_sample_duration_seconds` (histogram, per instance and round), `nanaki_agent_sample_failures_total` (by `kind`; samples of instances whose master did not answer), `nanaki_agent_commands_total` (by `type`, `status`), `nanaki_agent_command_duration_seconds` (histogram by `type`), `nanaki_agent_metrics_dropped_total`, `nanaki_agent_outbox_depth` (gauge by `lane`).

---

## 12. Agent to Portal protocol

File `proto/nanaki/agent/v1/agent.proto`, Go package `internal/agentpb`. `buf lint` (STANDARD, except the three rules about service, request and response names, which do not suit one bidirectional stream; see `buf.yaml`) and `buf breaking` (FILE, against `main`) run in CI as part of `make lint`. Enum values carry their enum's name as a prefix in the file, as the rules require: `PHASE_READY`, `RESOURCE_KIND_REDIS_INSTANCE`, `ERROR_CODE_NO_MASTER`. The rest of this document leaves the prefix out (`READY`, `REDIS_INSTANCE`, `NO_MASTER`). After the first release, changes **MUST** be backward compatible: add fields and enum values, never renumber or repurpose.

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
5. After `Welcome`, the Agent sends a full snapshot. Between `SnapshotBegin` and `SnapshotEnd` it sends only `InstanceUpdate` messages for that snapshot (and heartbeats). The Agent's writer enforces this by not draining its other queues while a snapshot is being written (§11.2).
6. On `SnapshotEnd`, the Portal treats every instance of that cluster not updated during the snapshot as removed.
7. `AgentMessage.seq` starts at 1 per session and increases by 1 per message. The Portal logs a warning on a gap; it does not reject (gaps cannot occur on an ordered stream and indicate a bug).
8. The Agent replaces text that is not UTF-8 before it sends a message, and logs that. gRPC cannot encode such a message and ends the stream, so that a single instance would cut off all others of its cluster for good.
9. A `Command` may be redelivered after a reconnect; the Agent deduplicates by ID (§11.8).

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
  // Namespaces the Agent watches. Empty means all namespaces. The Portal uses
  // it to warn when an environment's engine namespace is not being watched.
  repeated string watch_namespaces = 4;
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
    REASON_SUPERSEDED = 1;            // a newer session for this cluster connected
    REASON_UNSUPPORTED_PROTOCOL = 2;
    REASON_SHUTTING_DOWN = 3;         // this Portal replica is draining; reconnect now
    REASON_TOKEN_REVOKED = 4;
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
  RESOURCE_KIND_REDIS_INSTANCE = 1;     // nanaki.jkratz55.github.io RedisInstance
  RESOURCE_KIND_REDIS_HA_RELEASE = 2;   // unmanaged redis-ha Helm release
  RESOURCE_KIND_DRAGONFLY = 3;          // dragonflydb.io Dragonfly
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
  PHASE_PENDING = 1;
  PHASE_PROVISIONING = 2;
  PHASE_READY = 3;
  PHASE_UPDATING = 4;
  PHASE_DEGRADED = 5;
  PHASE_FAILED = 6;
  PHASE_TERMINATING = 7;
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
  int64 storage_bytes = 17;        // data or snapshot volume per pod; 0 if none (tiering: see field 25)
  int32 shards = 18;               // Dragonfly only
  string snapshot_cron = 19;       // Dragonfly only
  bool tiering = 20;               // Dragonfly only

  repeated PodInfo pods = 21;
  Endpoints endpoints = 22;
  CredentialsInfo credentials = 23;
  RolloutInfo rollout = 24;
  int64 tiering_storage_bytes = 25;   // Dragonfly only; tiering volume per pod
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
  COMPONENT_ENGINE = 1;                      // Redis or Dragonfly server pod
  COMPONENT_PROXY = 2;                       // HAProxy pod
}

enum Role {
  ROLE_UNSPECIFIED = 0;            // proxies, or not yet observed
  ROLE_MASTER = 1;
  ROLE_REPLICA = 2;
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
  string waiting_reason = 12;      // e.g. CrashLoopBackOff, or Unschedulable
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
    STATUS_SUCCEEDED = 1;
    STATUS_FAILED = 2;
    STATUS_TIMED_OUT = 3;
    STATUS_REJECTED = 4;                          // not attempted
  }
  enum ErrorCode {
    ERROR_CODE_UNSPECIFIED = 0;
    ERROR_CODE_NOT_FOUND = 1;                         // target instance does not exist
    ERROR_CODE_BUSY = 2;                              // another mutating command is running
    ERROR_CODE_UNSUPPORTED = 3;                       // not possible for this kind or engine
    ERROR_CODE_NO_MASTER = 4;
    ERROR_CODE_ENGINE_UNREACHABLE = 5;
    ERROR_CODE_AUTH_FAILED = 6;
    ERROR_CODE_COMMAND_DISABLED = 7;                  // engine has the command disabled or renamed
    ERROR_CODE_NO_CREDENTIALS = 8;
    ERROR_CODE_KUBERNETES_ERROR = 9;
    ERROR_CODE_INTERNAL = 10;
    ERROR_CODE_INVALID_ARGUMENT = 11;                 // a parameter was out of range or named something outside the instance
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
| `portal catalog export [--file f \| --directory d [--keep 30]]` | Write teams, cost centers, versions, config keys, clusters (without tokens), environments and admins as YAML, to standard output by default. The file is replaced only once the new one is complete. With `--directory`, every export is a file of its own, `catalog-<UTC time>.yaml`, and only the newest `--keep` stay. An export without teams, clusters, environments and cost centers is refused (exit code 1, nothing is written or removed) if the newest file that has any says otherwise: that is what an export looks like after the database was lost, and it must not replace the backups. |
| `portal catalog import --file f` | Upsert the same from YAML (idempotent; never deletes). `-` reads standard input. |
| `portal reindex` | Read the whole fleet repo again (§13.11) and print the number of instances and all warnings. It does the work itself, with a temporary clone in `gitops.workDir`, and needs the complete configuration. If the Portal is running, it waits for that one's indexer. |

**Catalog file format** (`portal catalog export` and `import`). One YAML document. Every list is matched on a natural key, shown in the comments; import inserts missing entries and updates existing ones, and never deletes. References between sections use natural keys, never IDs, so a file exported from one database imports into an empty one.

```yaml
formatVersion: 1
costCenters:                       # key: code
  - {code: CC-4411, name: Payments Platform, active: true}
teams:                             # key: slug
  - slug: payments
    name: Payments
    defaultCostCenter: CC-4411     # cost center code, optional
    active: true
    members:                       # key: email; a user who has never signed in is created as a placeholder (§13.3.3)
      - {email: lead@example.com, role: owner}
      - {email: dev@example.com, role: member}
versions:                          # key: (engine, version)
  - {engine: redis, version: 8.12.2, image: "public.ecr.aws/docker/library/redis:8.12.2-alpine",
     status: active, default: true, notes: "", licenseNote: "", countsTowardVcpuLimit: false}
configKeys:                        # key: (engine, key)
  - {engine: redis, key: maxmemory-policy, valueType: enum, enumValues: [noeviction, allkeys-lru], status: active, description: ""}
clusters:                          # key: name; connection state and tokens are never exported
  - {name: prod-eastus2, displayName: Production East US 2, description: ""}
environments:                      # key: name
  - name: prod-eastus2
    displayName: Production (East US 2)
    cluster: prod-eastus2          # cluster name
    active: true
    sortOrder: 10
    settings: { }                  # the document of §6.12
admins:                            # key: email; sets users.is_admin
  - admin@example.com
```

Import applies the file in one transaction, in the order shown, with the same functions and rules as the admin API. Any error aborts with nothing changed. It carries on after an entry with a problem, so that one run reports everything that is wrong, each with its path (`teams[2].members[0].role`); an entry that only fails because it refers to another entry with a problem is not reported. Unknown keys, and entries with the same natural key twice, are errors.

- A property that an entry leaves out stays as it is, or gets its default if the entry is new. `null` clears `defaultCostCenter`, `min`, `max` and `pattern`; the export writes these nulls, so that a limit which the other database has does not survive an import.
- A member listed in the file is added or has their role updated; members absent from the file are left alone. The rule about a team's last owner (§14.8) does not apply. `admins` works the same way: it appoints and never demotes.
- What changes is audited like a change through the API, with the actor `system` and the user agent `portal catalog import`. An entry that changes nothing writes nothing.
- "Empty" databases contain the versions and config keys that the migrations insert. The import changes those like any others.

Both commands need only the sections `db` and `log` of the configuration, and refuse to run while migrations are pending.

**Startup order.** Load and validate config → start the ops listener (`/healthz` answers, `/readyz` says `starting`) → open the database pool → apply migrations under advisory lock `nanaki:migrate` (when `db.autoMigrate`; otherwise stop with an error if there are pending ones) → OIDC discovery → start the `LISTEN` connection → start background jobs → start the gRPC and HTTP listeners → report ready. The ops listener comes first because a migration can take longer than the liveness probe waits. Migrations of a newer Portal that the database already has are no error: during an upgrade and after a rollback the database is ahead.

**Shutdown** on SIGTERM: report not ready; then, side by side, send `Goodbye{SHUTTING_DOWN}` on every agent stream and close them (cut off after 10 seconds), stop accepting HTTP and drain in-flight HTTP for up to 30 seconds (SSE connections are closed, and requests with `wait` answered with the current state, immediately), and stop the jobs; close the pool; stop the ops listener.

**Replica identity.** Each process generates `replicaID = <hostname>-<8 random hex>` at start. It appears in `clusters.connected_replica`, `operations.dispatched_by` and `change_requests.locked_by`, and as `application_name` of the replica's database connections.

### 13.2 Configuration

`internal/portal/config` declares the settings; the shared package `internal/configload` loads them. The Controller and the Agent use the same loader, so these rules hold for all three server binaries:

1. **Sources, later wins:** built-in defaults, then the YAML file (`--config`), then environment variables.
2. **Environment variable names.** `NANAKI_`, then the key path with every segment upper-cased and the segments joined by a double underscore. No underscore is inserted inside a segment, and matching against the known keys is case-insensitive: `auth.oidc.clientSecret` is `NANAKI_AUTH__OIDC__CLIENTSECRET`, `db.url` is `NANAKI_DB__URL`. List values are comma-separated. A `NANAKI_` variable that matches no known key is a startup error, because it is nearly always a typo. The exception is the variables Kubernetes injects for each Service in a pod's namespace: the chart's own Service `nanaki-portal-http` produces `NANAKI_PORTAL_HTTP_SERVICE_HOST` and others, which are recognised by their pattern and ignored. Maps and Kubernetes API types can only be set in the file.
3. **`xFile` keys.** Every secret-bearing key `x` also accepts `xFile`, a path whose contents are used with surrounding whitespace removed (`strings.TrimSpace`; mounted secret files usually end in a newline). Setting both `x` and `xFile` is a startup error. Files are read once at startup, except the Agent's token file, which is re-read on every connect.
4. **Unknown keys** in the YAML file are a startup error, and key matching is case-sensitive there.
5. **Merging.** Sections merge key by key. Lists, maps and Kubernetes API types are replaced whole by a later source. A key set to `null`, including an empty section, counts as absent and keeps its default.
6. **Durations** need a unit (`30s`, `12h`). A bare number is an error rather than a count of nanoseconds.

The Helm charts mount secrets as files and set the `xFile` keys. Defaults shown.

```yaml
devMode: false                     # development only: allows the local Git provider, http:// URLs and an insecure cookie
http:
  address: ":8080"
  publicUrl: ""                    # required, e.g. https://nanaki.example.com (redirect URIs, PR links); no path, no slash at the end
  trustedProxyCidrs: []            # peers allowed to set X-Forwarded-For
grpc:
  address: ":9090"
  tls: {certFile: "", keyFile: ""} # both empty = plaintext HTTP/2 behind a TLS-terminating gateway
ops:
  address: ":8081"
db:
  url: ""                          # required (or urlFile)
  maxConns: 20                     # at least 10, see below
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
  provider: bitbucket-datacenter   # or local, with devMode (§19.6)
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
  local: {repository: ""}          # path of a bare repository, for the local provider
  branch: ""                       # empty = repository default branch
  basePath: clusters
  author: {name: Nanaki, email: ""}  # e-mail required; must be the service user's e-mail
  defaultReviewers: []             # Bitbucket user names (not slugs) added to PRs in approval environments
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
operations:
  ackTimeout: 15s                  # a dispatched command the Agent has not acknowledged in this time is re-queued (§13.8)
tls:
  extraCaFile: ""                  # PEM bundle added to the system roots for every outbound HTTPS call
log: {level: info, format: json}
```

**Validation.** All problems are reported together, by key and never with the value. Outside `devMode`, `http.publicUrl`, `auth.oidc.issuerUrl` and `gitops.bitbucket.baseUrl` must use `https`, and `auth.session.secureCookie` must be true. `portal migrate` only needs the sections `db` and `log`, so that a migration Job does not have to mount the other secrets. `db.maxConns` must be at least 10: a running singleton job holds one connection for its lock and needs another to work with (§13.12), so a pool no larger than the number of such jobs could block itself.

**Private certificate authorities and proxies.** Self-hosted Keycloak and Bitbucket are normally served with certificates from an internal CA, and the Portal image contains only public roots. `tls.extraCaFile` is appended to the system pool, and the resulting pool is used by **every** outbound TLS client the Portal creates: OIDC discovery and token exchange (through the `http.Client` passed in `oidc.ClientContext`), the Bitbucket REST client, and go-git's HTTPS transport (installed once at startup with a client built on the same pool). PostgreSQL uses its own setting: add `sslmode=verify-full&sslrootcert=<path>` to `db.url`. All HTTP clients honour `HTTPS_PROXY`, `HTTP_PROXY` and `NO_PROXY`. Startup fails with a clear message if `extraCaFile` is set but unreadable or contains no certificate. `internal/outbound` makes this client for the Portal and the Controller. It does not follow redirects, because the requests carry secrets.

### 13.3 Authentication

Package `internal/portal/auth`.

#### 13.3.1 Browser sessions (D-25)

| Route | Behaviour |
|---|---|
| `GET /auth/login?returnTo=<path>` | Validate `returnTo` with `auth.SafeReturnTo` (rules below; anything that fails becomes `/`). Generate `state`, `nonce` and a PKCE verifier (32 random bytes each). Insert a `login_states` row (expires in 10 minutes). Set the login cookie (below). Redirect to the authorization endpoint with `response_type=code`, `code_challenge_method=S256`. |
| `GET /auth/callback?code&state` | Refuse if the browser does not have the login cookie for `state`. Load and delete the `login_states` row (missing or expired: redirect to `/auth/login` with the same `returnTo`). Exchange the code with the verifier. Verify the ID token (issuer, audience = `clientId`, expiry, nonce). Require claims `sub` and `email`. Resolve the user (13.3.3). Create a session. Set the cookie. Redirect to `returnTo`. A login that fails shows a small static page that says why and links to `/auth/login`; it never starts again by itself, which could go round in circles. |
| `POST /auth/logout` | Requires a valid session **and** the `X-CSRF-Token` header, exactly like an API mutation (the route is outside `/api/v1`, so this is stated explicitly). Delete the session row, clear the cookie, close the session's event streams (§13.13), respond `{"logoutUrl": "<end_session_endpoint>?id_token_hint=...&post_logout_redirect_uri=<publicUrl>/signed-out"}`. The SPA navigates there. If the session row is gone already, `client_id` replaces `id_token_hint`. A bearer token cannot sign out (`401`). |

**`/signed-out`.** The post-logout redirect goes to `/signed-out`, a route of the SPA that renders without a session and without calling the API: a "You have signed out" message and a "Sign in" button. Redirecting to `/` instead would make the SPA call `/api/v1/me`, receive `401` and start a new login at once; where Keycloak brokers to a corporate identity provider with a live session, the user would be signed straight back in and could never sign out.

**Login cookie.** `state` alone does not protect against login CSRF, because the `login_states` row is not tied to a browser: an attacker could start a login, stop before the callback, and send that callback URL to somebody else, who would then work in the attacker's account. `/auth/login` therefore also sets the cookie `<cookieName>_login_<first 12 characters of state>` with `state` as its value (`HttpOnly; Secure; SameSite=Lax; Path=/auth`, 1 hour), and the callback compares the two in constant time. One cookie per login lets several tabs sign in at the same time. It lives longer than the row, so that somebody who was too slow is recognised and sent to the provider again.

**`returnTo` rules** (`auth.SafeReturnTo`, table-tested). The value is accepted only if all of these hold: it starts with exactly one `/`; its second character is neither `/` nor `\`; it contains no backslash and no control character anywhere; `url.Parse` yields an empty scheme and an empty host; it is at most 2,048 bytes long; and it is not below `/auth/`. Browsers treat `\` as `/`, so `/\evil.example` is as dangerous as `//evil.example`.

**Provider endpoints.** `end_session_endpoint` and, for the CLI, `device_authorization_endpoint` are not fields of `go-oidc`'s `Provider`. They are read once at startup from the discovery document with `provider.Claims(&struct{...})`. Startup fails if `end_session_endpoint` is missing or the issuer is a different one. If the provider does not answer, the Portal tries again every 2 seconds for a minute before it gives up, because after an outage everything starts at the same time.

Session cookie: value is 32 random bytes, base64url. Attributes `HttpOnly; Secure; SameSite=Lax; Path=/`. The database stores only `SHA-256(value)` as `sessions.id_hash`, so a database leak does not yield usable sessions. A request is authenticated when the row exists, `expires_at > now()` and `last_seen_at > now() - idleTtl`. `last_seen_at` is refreshed at most once per minute per session.

**CSRF.** Each session has a random `csrf_token`, returned by `GET /api/v1/me`. Every cookie-authenticated request with method `POST`, `PUT`, `PATCH` or `DELETE` **MUST** carry header `X-CSRF-Token` with that value (constant-time comparison); otherwise `403 csrf_failed`. Bearer-authenticated requests are exempt.

#### 13.3.2 Bearer tokens (CLI)

`Authorization: Bearer <access token>` is verified with `go-oidc`: `provider.Verifier(&oidc.Config{ClientID: cfg.Audience})`, which checks signature (JWKS cached and rotated by the library), issuer, audience and expiry. Required claims: `sub`, `email`. `name` or `preferred_username` is used for display. ID tokens are refused although their audience may match (by default the Portal's client ID is the audience of both): a token with `typ: ID` (Keycloak) or with `azp` equal to the Portal's own `clientId` is no credential, because signing out puts such a token into a URL. The user is resolved exactly as for the browser flow.

If both a session cookie and a bearer token are present, the bearer token wins, even if it is invalid.

#### 13.3.3 User resolution

0. **The token must carry `email_verified: true`.** Otherwise the login is refused, whether the user exists or not: the page says that the address is not verified, an audit row `login` with `outcome = denied` is written, and a bearer token gets `401`. A missing claim counts as not verified. People are added to teams and made administrators by their e-mail address, so somebody who could enter a colleague's address would get what is meant for the colleague, now or later. The rows of `users` therefore have only verified addresses, and placeholders. Nanaki needs an identity provider that sends this claim.
1. Find by `subject`. If found, update `email` and `display_name` if they changed. If another user has the new e-mail address, the old one stays, and a warning is logged.
2. Else find by `email` where `subject IS NULL` (a user pre-provisioned by adding them to a team before their first login); set `subject`.
3. Else insert a new user. If the e-mail address belongs to another user, the login is refused: the page says to ask the platform team, an audit row `login` with `outcome = denied` is written, and a bearer token gets `401`.
4. If the e-mail is in `auth.bootstrapAdmins` (case-insensitive), set `is_admin = true`. This is evaluated at every resolution, so the list is authoritative for the users it names. Being absent from the list takes nothing away, because admins are also appointed in the Portal: to demote a bootstrap admin, remove them from the list **and** revoke the role in the Portal. Granting the role this way writes an audit row `user.update` by `system`.
5. Set `last_login_at`.

**Write throttling.** A browser login resolves the user once, in the callback. A bearer-authenticated request resolves the user on every request, so it must not write on every request: the `users` row is updated only when `subject`, `email`, `display_name` or `is_admin` actually changes, and `last_login_at` is refreshed at most once every 5 minutes per user. Otherwise it is a read.

Each authenticated request loads an `auth.Identity`:

```go
type Identity struct {
    UserID  string
    Email   string
    Name    string
    IsAdmin bool
    Teams   map[string]TeamRole // team ID → "member" | "owner"
    Via     Method              // "session" | "bearer"
}
```

It is loaded with one query per request and stored, as part of `auth.Caller` (which adds the CSRF token), in the request's `context.Context` under a private key; `auth.CallerFrom(ctx)` returns it. The Echo context would not do: the generated strict handlers receive only the request's context. There is no cache, so membership changes take effect immediately.

### 13.4 Authorisation

Package `internal/portal/authz`. A single function decides everything; handlers never inspect roles themselves.

```go
// Authorize returns nil if the identity may perform the action on the resource,
// ErrForbidden otherwise. It performs no I/O. An unknown action is forbidden.
func (p Policy) Authorize(caller auth.Identity, action Action, resource Resource) error

func NewPolicy(allowSelfApproval bool) Policy // gitops.allowSelfApproval

type Resource struct {
    TeamID      string // owning team of the instance, or the team itself; "" if none
    RequesterID string // for change requests; "" if it came from Git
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
| `change.retry` (a `failed` change request) | ✓ | ✓ | ✓ | ✗ |
| `team.read` | ✓ | ✓ | ✓ | ✗ |
| `team.manage_members` | ✗ | ✓ | ✓ | ✗ |
| `team.manage` (create, rename, deactivate) | ✗ | ✗ | ✓ | ✗ |
| `catalog.read` (versions, environments, cost centers, config keys) | any authenticated user | | | |
| `catalog.manage`, `cluster.manage`, `fleet.manage` (status, re-index and warnings of the fleet repo), `user.manage`, `audit.read` | ✗ | ✗ | ✓ | ✗ |

An instance with no team is visible and operable by platform admins only. That covers an unmanaged instance not yet assigned, and a managed instance indexed from Git whose team label did not resolve (§10.6). List endpoints filter in SQL by the caller's team IDs; they never fetch and then filter.

A denied request returns `403 forbidden` and writes an audit row with `outcome = denied`. That row is written on the connection pool, outside any transaction the request may be rolling back (§13.14). A request for an instance the caller cannot read returns `404 not_found`, so that instance names are not disclosed across teams.

### 13.5 Database

PostgreSQL through `pgx/v5` (`pgxpool`). Queries are written in SQL under `internal/portal/db/queries/` and compiled by sqlc into `internal/portal/db/dbgen`. Migrations are goose SQL files under `internal/portal/db/migrations/`, embedded with `go:embed` and applied by `portal migrate` or at startup.

Rules:

- All timestamps are `timestamptz`, written and read as UTC (pgx returns local time unless told otherwise).
- UUIDs are Go strings, like everywhere else in Nanaki. Rows seeded by a migration use `gen_random_uuid()`, because `uuidv7()` needs PostgreSQL 18.
- `db.Store` holds the pool and every query. Multi-statement changes use `store.WithTx(ctx, func(tx *db.Tx) error)`. `Tx` is a type of its own so that a function can demand to be part of the caller's transaction (`audit.Record`, `events.Publish`).
- JSON columns hold documents whose Go types are defined once (`instancespec.InstanceSpec`, `instancespec.EnvironmentSettings`, protojson of `agentpb.Instance`).
- Settings of environments, also those in `render_inputs`, are decoded onto the defaults (`EnvironmentSettings.UnmarshalJSON`): a setting that a later release adds has its default in existing environments, not zero. Unknown settings are ignored there, because a newer release may have written them before it was rolled back; `ParseEnvironmentSettings` still refuses them in what people write.
- A database host that disappears without closing its connections must be noticed, on both sides. Connections use TCP keepalives (15 s, 5 s, three times), and a connection that is taken from the pool after a pause is tried for at most 5 seconds. Opening one may take 10 seconds, unless the URL has a `connect_timeout`, and the settings below another 5: the pool goes on with that after the caller has given up, so attempts that wait for a host that is gone would otherwise take all places in the pool, also after the database is back. Each connection also asks PostgreSQL to do the same with `tcp_keepalives_*` and `tcp_user_timeout`, and sets `idle_in_transaction_session_timeout` to 2 minutes. Otherwise the advisory locks of a Portal whose node is gone would be held for hours.
- Enumerations are `text` with `CHECK` constraints (cheaper to evolve than PostgreSQL enum types).
- Free-text columns are bounded by the API (§14.1 "Input limits"), not by column types; the schema uses `text` throughout.
- Rows that hang off an instance (`change_requests`, `operations`) reference it with `ON DELETE CASCADE`, so the retention job can remove an old instance in one statement whatever the relative retention periods are (§13.12). `audit_log.instance_id` is deliberately not a foreign key: audit rows outlive the instance they describe.
- A state transition is always a **guarded update**: `UPDATE ... WHERE id = $1 AND status = $expected` (plus `AND locked_by = $replica` for the GitOps worker). The caller checks the affected-row count and treats zero as "someone else got there first". No code path holds a database transaction open across a call to Bitbucket, Git, Keycloak or an Agent.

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
  session_id         text,                      -- Hello.session_id: the Agent process
  connection_id      uuid,                      -- the current stream (§13.7.2)
  connected_replica  text,
  connected_from     inet,                      -- address of the Agent, for the audit log (§17.2)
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
  foreign_observed   jsonb,               -- like observed: what has the name of a managed instance but is not its own (§13.7.4)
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
  instance_id            uuid NOT NULL REFERENCES instances(id) ON DELETE CASCADE,
  type                   text NOT NULL CHECK (type IN ('create', 'update', 'delete')),
  source                 text NOT NULL DEFAULT 'portal' CHECK (source IN ('portal', 'git')),
  status                 text NOT NULL CHECK (status IN ('pending', 'pr_open', 'awaiting_approval',
                           'merged', 'applied', 'declined', 'cancelled', 'failed', 'superseded')),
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
  -- A cancel or reject asked for through the API. The worker carries it out (§13.6.6);
  -- API handlers never call Bitbucket themselves.
  requested_action       text CHECK (requested_action IN ('cancel', 'reject')),
  requested_action_at    timestamptz,
  -- worker bookkeeping
  attempts               integer NOT NULL DEFAULT 0,   -- transient errors in a row
  conflicts              integer NOT NULL DEFAULT 0,   -- pull requests given up (§13.6.5)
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
  indexed_commit            text,
  indexed_at                timestamptz,
  head                      text,          -- of the target branch, when the indexer last saw it
  last_error                text,
  last_successful_push_at   timestamptz,   -- set by the worker after each successful branch push
  last_webhook_at           timestamptz,   -- set by the webhook endpoint on each verified delivery
  last_veto_reason          text,          -- most recent merge-check veto from Bitbucket
  last_veto_at              timestamptz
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
  instance_id   uuid NOT NULL REFERENCES instances(id) ON DELETE CASCADE,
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
  dispatched_by text,                    -- Portal replica that sent the command
  agent_session_id text,                 -- Hello.session_id of the Agent process it was sent to (§13.8)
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

Migration `0004_cluster_connection.sql` adds `clusters.connection_id`, `0005_change_request_conflicts.sql` adds `change_requests.conflicts`, `0006_fleet_head.sql` adds `git_state.head`, `0007_sealed_results.sql` adds the partial index `operations_sealed_idx`, `0008_cluster_address.sql` adds `clusters.connected_from`, `0009_redis_yes_no.sql` turns Redis settings of the type `bool` into enums and forbids new ones (§6.8), `0010_environment_version.sql` adds `environments.version`, which counts the changes (§14.9.1), `0011_open_operations.sql` adds the partial index `operations_open_idx`, with which the jobs that run every 5 seconds do not read finished operations, and `0012_foreign_resources.sql` adds `instances.foreign_observed`.

| Engine | Version | Image | Default | Counts toward vCPU limit |
|---|---|---|---|---|
| redis | 8.12.2 | `public.ecr.aws/docker/library/redis:8.12.2-alpine` | yes | no |
| redis | 8.10.5 | `public.ecr.aws/docker/library/redis:8.10.5-alpine` | no | no |
| dragonfly | 2.2.1 | `docker.dragonflydb.io/dragonflydb/dragonfly:v2.2.1` | yes | yes |

Two Redis versions are seeded so that the upgrade path can be exercised from the first day. The Redis rows carry `license_note = 'Redis 8 is licensed under RSALv2, SSPLv1 or AGPLv3.'` and the Dragonfly row carries `license_note = 'Free in production up to 100 vCPUs in aggregate.'`. **VERIFY** before release that each image tag exists and that the pinned redis-ha chart starts cleanly with both Redis images.

### 13.6 GitOps engine

Package `internal/portal/gitops`. It owns the desired-state plane: turning change requests into merged pull requests, and keeping the database's cache of desired state in step with Git.

#### 13.6.1 Provider interfaces

Declared in `internal/portal/gitops` (the consumer), implemented in `gitops/gitrepo` and `gitops/bitbucketdc`. Tests use in-memory fakes of both. A commit that is not in the clone, for example because somebody rewrote the history of the branch, gives `gitops.ErrUnknownCommit`; the indexer then does a full scan (§13.6.7). A pull request that does not exist, or no longer, gives `gitops.ErrUnknownPullRequest`.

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
    // It fails if the branch exists.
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

type FileChange struct {
    Path    string
    Deleted bool          // the file is not in the later commit
}

// PullRequests is the Git host's pull request API.
type PullRequests interface {
    Open(ctx context.Context, req OpenRequest) (PullRequest, error)
    Get(ctx context.Context, id int64) (PullRequest, error)
    FindOpenByBranch(ctx context.Context, branch string) (*PullRequest, error)
    Mergeability(ctx context.Context, id int64) (Mergeability, error)
    // Merge fails with ErrOutOfDate if the pull request has changed since version.
    Merge(ctx context.Context, id int64, version int, message string) (PullRequest, error)
    Decline(ctx context.Context, id int64, version int, comment string) error
    Comment(ctx context.Context, id int64, text string) error
}

type PullRequest struct {
    ID          int64
    Version     int      // optimistic-locking version
    State       PullRequestState // OPEN | MERGED | DECLINED
    URL         string
    Head        string   // commit of the source branch, to which anybody may have pushed
    MergeCommit string   // empty unless merged
    Approvers   []Reviewer // reviewers and participants with status APPROVED
    NeedsWork   []Reviewer // reviewers and participants with status NEEDS_WORK
}

// Reviewer identifies a person on the Git host. Email is what the Portal
// uses to decide whether an approval counts (§13.6.6).
type Reviewer struct {
    Slug  string
    Email string
}

type Mergeability struct {
    Mergeable  bool
    Conflicted bool
    Vetoes     []string // human-readable merge-check failures
}
```

#### 13.6.2 `gitrepo` (go-git)

- One on-disk clone per replica, in `fleet.git` inside `gitops.workDir`, of the target branch only and without tags. Without `gitops.branch`, that is the branch which `HEAD` of the remote repository names. Access to the clone is serialised within the process; whoever waits for it gives up when their context ends. An operation may take a minute, and cloning ten.
- **The clone has no worktree.** Commits are written straight into its object store: the trees along the path of each edit are replaced, everything else is shared with the base commit. So there is no checkout and no index that a crash could leave half done, the size of the rest of the repository hardly matters, and a symbolic link in the repository cannot lead a write or a read elsewhere (links count as absent).
- **The clone is disposable.** `workDir` is an `emptyDir`, which survives a container restart inside the same pod, and a crash can leave damaged files behind. `gitrepo` therefore deletes the clone and makes a new one when it is first used in a process, and whenever an operation fails for a reason that may lie in the clone (then it repeats the operation once). go-git has many different errors for damaged files, so every error counts as such unless it is known to come from the remote repository or from the request itself; otherwise an unreachable Git host would cause a new clone every few seconds. Only `fleet.git` is ever deleted, never `workDir`, which can be a mount point.
- `RemoteBranchHead` asks the remote directly (`Remote.List`, the equivalent of `git ls-remote`); it does not depend on what the single-branch clone has fetched. `DeleteRemoteBranch` pushes an empty source refspec (`:refs/heads/<branch>`) and treats "branch does not exist" as success. Neither uses the Git host's REST API, which keeps `Repo` host-agnostic.
- `Sync` fetches the target branch, also if its history was rewritten, and returns its head. The other methods work on the commit they are given; whoever needs current data calls `Sync` first.
- `PushBranch`: write the commit on top of `Base` with the configured author and committer, check that the remote repository does not have the branch (Git itself would move it forward, and it would have two commits), and push. **Only the new objects are sent**: the commit, the changed files and the directories around them, which the tree editor has noted while it wrote them. go-git's own `Push` finds out what is missing by walking through the whole history, and keeps it in memory: 490 MB and 9 seconds with 60,000 commits, compared with 2 MB and 50 ms. It refuses edits that change nothing or delete a file that does not exist. Whether the branch exists is seen in the same exchange that creates it. Neither it nor `DeleteRemoteBranch` accepts the target branch, so nothing is ever pushed there directly.
- Authentication: `gitAuth: bearer` uses `http.TokenAuth{Token}` (sends `Authorization: Bearer`); `gitAuth: basic` uses `http.BasicAuth{Username, Password: token}`. Both are documented by Atlassian for personal tokens; `bearer` is the default. `gitrepo.InstallTransport` makes go-git use the HTTP client of `internal/outbound` (§13.2); go-git keeps its transports in a global variable, so `cmd/portal` calls it once.
- Not shallow by default. go-git speaks pack protocol v1 and shallow pushes have server-side caveats; correctness is preferred over clone size. Every replica keeps the whole history on disk, so `docs/install.md` recommends a repository only for Nanaki.
- The tests run against the program `git`, also as an HTTPS server with both kinds of authentication. **VERIFY** in a contract test against a real Bitbucket Data Center (or the `atlassian/bitbucket` container in CI where licensing allows; otherwise a manual pre-release check): clone, branch push, file delete, branch delete.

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
| `Open` | `POST R/pull-requests` with `title`, `description`, `fromRef{id, repository{slug, project{key}}}`, `toRef{...}`, `reviewers[{user{name}}]` | `409` with an existing open PR for the branch: fall back to `FindOpenByBranch`. `name` is the user name and not the slug; the two differ when a name contains `@`, for example. |
| `Get` | `GET R/pull-requests/{id}` | Reads `id`, `version`, `state`, `fromRef.latestCommit`, `links.self[0].href`, and from both `reviewers[]` and `participants[]`: `user.slug`, `user.emailAddress`, `status`. A status other than `APPROVED` and `UNAPPROVED` counts as `NEEDS_WORK`: Bitbucket has two names for it already. |
| `FindOpenByBranch` | `GET R/pull-requests?at=refs/heads/<branch>&direction=OUTGOING&state=OPEN` | Paged; follow `nextPageStart`. Only a pull request into the target branch counts. |
| `Mergeability` | `GET R/pull-requests/{id}/merge` | `Mergeable = canMerge` when the field is present, else `!conflicted && len(vetoes) == 0`. `Vetoes` from `vetoes[].summaryMessage`. |
| `Merge` | `POST R/pull-requests/{id}/merge?version=<v>` with `{"version": v, "message": ..., "strategyId": <if configured>}` | Returns the PR with `state: MERGED`. Merge commit from `properties.mergeCommit.id` when present, else from a follow-up `Get`. |
| `Decline` | `POST R/pull-requests/{id}/decline?version=<v>` with `{"version": v, "comment": ...}` | |
| `Comment` | `POST R/pull-requests/{id}/comments` with `{"text": ...}` | |
| `Check` | `GET R`, `GET R/default-branch` | At startup. The admin status page shows what the indexer and the worker have met with, and makes no calls of its own. Without `gitops.branch`, the default branch is asked for once and then kept. |

Client behaviour:

- **Rate limiting.** A `golang.org/x/time/rate` limiter at `requestsPerSecond` (default 4; Bitbucket's default bucket refills at 5 per second per user). On `429`: honour `Retry-After` if present, else exponential backoff with jitter starting at 1 second, up to 5 attempts and 30 seconds of waiting in all. Beyond that the caller gets the error: the worker holds a change request for two minutes only, and tries again anyway.
- **Optimistic locking.** A `409` caused by a stale `version` (exception `PullRequestOutOfDateException`) on decline: re-`Get` and retry, at most 3 times. On **merge** it is returned as `gitops.ErrOutOfDate` and **not** retried. Whatever has changed, a new commit or a reviewer's objection, the worker has not seen it yet, so it starts over with `Get`.
- **Errors.** Decode `{"errors": [{"message", "exceptionName"}]}` into `bitbucketdc.Error{Status, Messages}`. `401` from Bitbucket also covers "authenticated but not permitted"; surface it as a configuration error on the admin status page. An answer without this structure comes from something in between, such as a proxy, so a `404` alone does not mean that a pull request is gone.
- **Timeouts.** 20 seconds per request.
- **VERIFY** against a real Bitbucket Data Center with `TestBitbucketServer` in `test/integration`, which also covers the contract test of §13.6.2. It is skipped unless `NANAKI_TEST_BITBUCKET_URL`, `_PROJECT`, `_REPOSITORY`, `_USERNAME`, `_EMAIL` and `_TOKEN` are set (and `_CA_FILE`, if needed). It pushes to and merges into the repository, so give it one that nobody needs. The fixtures in `test/fixtures/bitbucket` follow Atlassian's documentation and were not recorded, so run this before the first production use. Among other things, it finds out whether a push to the source branch changes the pull request's `version`.

#### 13.6.5 Worker

`gitops.Worker` runs in every replica. It is woken by `NOTIFY nanaki_changes` and by a 5-second ticker. **The worker is the only code that talks to Bitbucket or pushes to Git on behalf of a change request.** API handlers record what the user asked for and wake the worker (§13.6.6); they never call the provider themselves.

**Claiming.** In one statement, select one row with status in (`pending`, `pr_open`, `awaiting_approval`, `merged`), `next_attempt_at <= now()` and (`locked_until IS NULL OR locked_until < now()`), `FOR UPDATE SKIP LOCKED`, rows with a `requested_action` first and then by `next_attempt_at`, and set `locked_by = replicaID`, `locked_until = now() + 2 minutes`. The claiming transaction commits immediately. The row is then handled once, with a deadline of 100 seconds and no transaction open while the worker talks to Git or Bitbucket, and finally unlocked with a new `next_attempt_at`. The worker goes on until no row is due. It claims one row at a time because the lease of a row that waits behind a slow one would run out. Whoever makes a claimed row due earlier (a webhook, an Agent's report, a decision) sets `next_attempt_at`; unlocking never postpones that.

The first `Sync` of a process clones the repository, which can take longer than a lease. It therefore happens before anything is claimed. If it fails, it is tried again at most once a minute, and change requests are handled (and fail with a transient error) meanwhile, so that people see why nothing happens.

**Every write is guarded.** Each status change the worker makes is `UPDATE change_requests SET ... WHERE id = $1 AND status = $expected AND locked_by = $replicaID`. If no row is updated, the row changed underneath the worker: its lease expired and another replica took over, or an API handler cancelled a still-unclaimed request. If the change request is closed by then, the worker **undoes what it just did externally**: it declines the pull request and deletes the branch. If another replica is carrying on with it, the worker leaves everything as it is: the branch and the pull request are that replica's now, which finds them by the name of the branch. In both cases it makes no further change to the row.

**Requested actions come first.** At the start of every handler the worker looks at `requested_action`, and once more immediately before it merges:

- `cancel`: decline the pull request if one is open (comment "Cancelled in Nanaki by <email>"), delete the branch, → `cancelled`.
- `reject`: decline the pull request (comment "Rejected in Nanaki by <email>: <decision_comment>"), delete the branch, → `declined`.
- If the pull request was merged before it could be declined, that is final: → `merged`, as if nothing had been requested.

A cancel that arrives while the worker is in the middle of pushing and opening the pull request is therefore honoured as soon as that step finishes, and a cancelled change request can never reach `pr_open` and be merged.

**Handlers by status**

`pending`:
1. If `branch` is set, an earlier attempt was interrupted. If `FindOpenByBranch(branch)` returns a pull request whose head is `commit_sha`, adopt it and go to step 8. Otherwise decline it, if there is one, and delete the branch; the branch name contains the change request ID, so anything on it is a leftover of this same request.
2. `Sync`, and read the instance's file at head (it may be absent). If the repository is **already as requested**, there is nothing to do: a `delete` whose file is absent, or a file that carries this change request's ID (somebody merged the pull request before the Portal had recorded it). → `merged` with `merge_commit = head` (the transition rules below apply), and audit `change_request.nothing_to_do`.
3. **Base check.** For a `create`, the file must not exist: → `failed`, error `file_exists`. Nor may the cluster have something else of that name (`instances.foreign_observed` is set, §13.7.4): → `failed`, error `name_in_use`, because Argo CD would apply the manifest over it. For an `update` or a `delete`, parse the file at head and compare its instance ID with that of the instance, and its spec with `spec_before`. If they differ, if the file is gone, or if it cannot be parsed, Git has moved since the request was made. → `failed`, error `stale_base`. The user re-opens the edit form, which shows the current state as soon as the indexer has adopted it. Without this check the change would silently revert whatever landed in between.
4. `update` without `overwrite_manual_edits`: if `instances.manifest_drift`, or if somebody has edited the file (its checksum is wrong, and it is not what `manifest.Render` makes of its own spec with `instances.render_inputs`, §10.2) → `failed`, error `manifest_drift`, and `instances.manifest_drift = true`, so that the UI asks for the confirmation next time.
5. `create`/`update`: `manifest.Render` with `RenderMeta{InstanceID, ChangeID: cr.id, RequestedBy}`, the current settings of the environment and the current catalog entry of the version. An error → `failed`, error `render_failed`. So does an environment that uses another namespace for the engine now than the one the instance is in: Argo CD would delete the instance with its data and create an empty one. Store `branch`, `base_commit` and `render_inputs` **before** pushing, so that step 1 finds the branch after a crash.
6. `PushBranch` with the file edit (content, or delete), plus the marker file of §10.4 if the engine directory lacks it. Record `git_state.last_successful_push_at`. Store `commit_sha` before the pull request is opened: step 1 needs it to tell the Portal's commit from anybody else's.
7. `Open` the pull request (reviewers only for `approval`).
8. → `pr_open` (policy `auto`) or `awaiting_approval` (policy `approval`), by guarded update, with `pr_id`, `pr_url` and `pr_version`. Audit `change_request.pr_opened`.

`pr_open`:
1. `Get` the PR. `MERGED` → `merged` (someone merged it in Bitbucket). `DECLINED` → `declined` with `error = "pull_request_declined: …"`; a pull request that does not exist any more likewise, with `pull_request_deleted`.
2. If `Head` is not `commit_sha`, somebody has pushed to the branch, and merging would apply what nobody has approved. Treat it like a conflict (step 3), with the comment "The branch was changed outside Nanaki".
   If it is a `create` and the cluster has something else of that name by now (step 3 of `pending`), decline the pull request, delete the branch, → `failed`, error `name_in_use`.
   Otherwise `Mergeability`. Mergeable → check that nobody has cancelled the change request meanwhile, `Merge` with the version from step 1 (if that is out of date, look again a second later), delete the branch, → `merged` with `merge_commit`, `merged_at`; wake the indexer.
3. Conflicted → clear `commit_sha`, `Decline` with a comment, delete the branch, clear the other Git fields, `conflicts++`, → `pending` (re-render on the new head), audit `change_request.reopened`. The third time → `failed`, error `merge_conflict`. `commit_sha` goes first because it says what is intended: if the Portal stops after it has declined the pull request, the next attempt finds a declined or missing pull request without a `commit_sha`, and goes on with the replacement instead of taking it for somebody else's decision.
4. Vetoed → stay; store the joined vetoes in `merge_blocked_reason` and in `git_state.last_veto_reason`; retry in `pollInterval`. The reason disappears when it no longer applies, and when the change request is closed.

`awaiting_approval`:
1. As for `pr_open`, before anything about approvals: a branch that others have changed is given up even if the pull request is approved. `MERGED` → `merged` with `approval_source = bitbucket`, `bitbucket_approver` = the slug of the first approver, if any (unless it was approved in the Portal).
2. Decide whether it is approved, using `gitops.Approved` (§13.6.6). Not approved → retry in `pollInterval`.
3. Approved → same as `pr_open` steps 2 to 4. Record `approval_source` and `bitbucket_approver` when the approval came from Bitbucket.
4. A conflict in step 3 re-opens the change as a new pull request. A **Portal approval is kept** (`approved_at` stays set): the approver approved the requested change, which has not changed. **Bitbucket approvals are not carried over**: they belong to the declined pull request, and reviewers must approve the new one.

`merged`:
1. Evidence check.
   - `create`/`update`: `instances.observed_change_id` equals this change request's ID, or the ID of a later-merged change request of the same instance; and, for `resource_kind = redis_instance`, the observed `observed_generation == generation`.
   - `create`/`update` with `source = git`: the observed `nanaki.jkratz55.github.io/spec` equals `spec_after`, and the same generation check. People who edit a file, or revert a commit, leave an old change request ID in it, so the ID proves nothing.
   - Either of them has also arrived if a change request of the same instance that was merged later is `applied`: after a revert, the ID of the reverted one never appears in the cluster.
   - `delete`: the file is absent (`instances.git_present = false`, which the transition to `merged` sets) **and** the instance has no observed resource.
2. Evidence present → `applied`, `applied_at`, `closed_at`, audit `change_request.applied`. **For a `delete`, the same transaction also** sets `instances.deleted_at = now()` and `status = 'deleted'` (which frees the name), and sets every other `merged` change request of that instance to `superseded`.
3. Otherwise retry in 10 seconds. (The hub also issues `NOTIFY nanaki_changes` when it ingests an update for an instance with a `merged` change request, so this is normally immediate.) There is no timeout; the UI shows a warning after `applyWarningAfter`.

**The transition to `merged` updates the instance.** Whenever a change request becomes `merged`, by any path (the Portal merged it, a human merged it in Bitbucket, or step 2 of `pending`), the same guarded transaction writes to `instances`: `desired_spec = spec_after` (unchanged for a `delete`), `render_inputs`, `git_commit = merge_commit`, `git_path`, `git_present` (false for a `delete`), `manifest_drift = false`, and the denormalised `version`, `memory_mb`, `replicas`, `vcpus`, `team_id`, `cost_center_id`. The cache of desired state is therefore current the moment a merge is recorded, and the next `PUT /instances/{id}` builds on it. Waiting for the indexer to copy it from Git would leave a window in which a second change is computed from the stale spec and silently reverts the first. The indexer later sees the same commit and finds nothing to change; `NOTIFY nanaki_fleet` wakes it. `merged_at` is `clock_timestamp()`, taken after the row of the instance is locked, and not the start of the transaction: the indexer relies on it (§13.6.7).

**Errors and retries.** Transient failures (network errors, HTTP 5xx, 429, Git transport errors) leave the status unchanged, store the message in `error`, increment `attempts` (which a success resets), and set `next_attempt_at` by exponential backoff from 5 seconds to a 5-minute cap. They never transition to `failed`; the UI shows the stored error. Only the deterministic failures named above produce `failed`. An attempt that is interrupted because the Portal stops counts as none.

Every transition updates `updated_at`, writes an audit row, re-derives the instance status, and publishes a `change_request.updated` event (§13.13).

#### 13.6.6 Approvals (D-16)

**API handlers record intent; the worker acts.** Approve, reject and cancel each run one short transaction containing a guarded update, write the audit row, `NOTIFY nanaki_changes`, and return the change request as it now stands. No handler calls Bitbucket, so a slow Bitbucket can neither hold a database connection nor fail the request. The worker normally completes the action within a second or two, and the UI follows through the event stream.

| Endpoint | Guarded update | Then |
|---|---|---|
| Approve | `SET approved_by, approved_at = now(), approval_source = 'portal' WHERE status = 'awaiting_approval' AND approved_at IS NULL AND requested_action IS NULL` | The worker merges on its next pass and posts the PR comment "Approved in Nanaki by <email>". |
| Reject (comment required) | `SET requested_action = 'reject', requested_action_at, decided_by, decision_comment WHERE status = 'awaiting_approval' AND requested_action IS NULL` | The worker declines the PR and deletes the branch → `declined`. |
| Cancel | If the row is `pending` and not leased (`locked_until IS NULL OR locked_until < now()`): `SET status = 'cancelled'` directly, since nothing exists in Git yet. Otherwise `SET requested_action = 'cancel', requested_action_at, decided_by WHERE status IN ('pending', 'pr_open', 'awaiting_approval') AND requested_action IS NULL` | The worker declines the PR, if any, and deletes the branch → `cancelled`. |

An update that matches no row returns `409 invalid_state` with the change request's current status. While `requested_action` is set and the worker has not yet acted, the API reports it as `pendingAction` (§14.7) and the UI shows "Cancelling…" or "Rejecting…".

Events that originate in Bitbucket are discovered by the worker (webhook hint or polling): a reviewer approving, anyone with rights merging the pull request (→ `merged`), anyone declining it (→ `declined`).

**When is a change request approved?** `gitops.Approved(change, pull, mayApprove)` is a pure function with a table test:

1. If `pr.NeedsWork` is not empty → **not approved**, whatever else is true. One reviewer asking for changes blocks the merge until they withdraw it, including a merge that a Portal approval would otherwise allow. The reason is stored in `merge_blocked_reason`.
2. If `approved_at` is set (a Portal approval) → approved. The `change.approve` rule of §13.4 has already ensured the approver is a platform admin and, unless `allowSelfApproval`, not the requester.
3. Otherwise, approved if at least one entry of `pr.Approvers` is **authorised**: its e-mail (case-insensitive) belongs to a Portal user to whom `authz.Policy` grants `change.approve` for this change request: a platform admin who, unless `allowSelfApproval`, is not the requester. `mayApprove` answers this for an e-mail address.
4. Otherwise not approved. An approval in Bitbucket by anyone else is ignored and noted in `merge_blocked_reason` ("approved by <slug>, who may not approve this change in Nanaki").

Rule 3 matters because in Bitbucket anyone who can read the repository can click Approve, including the developer who requested the change. Counting any approval would let a requester approve their own production change and bypass both the admin-only rule and the self-approval rule. The same people are authorised in both places.

**What this does not cover.** Someone with write access to the fleet branch can merge a pull request, or push to the branch, directly in Bitbucket. That is inherent in Git being the source of truth, and the Portal records it (§10.6) but cannot prevent it. Branch permissions on the fleet repository **MUST** therefore restrict merging and pushing to the Nanaki service user and the platform team (§19.5).

**Interaction with Bitbucket merge checks.** The fleet repository is **Portal-gated** (D-16): its target branch **MUST NOT** have a "minimum approvals" merge check. Because of constraint 3 in 13.6.3, such a check could never be satisfied by a Portal approval. Without it, a Portal approval is sufficient, and an authorised reviewer approving in Bitbucket works as well. Other merge checks (required builds, for example) are compatible: while one is failing the change request shows `merge_blocked_reason` and the worker keeps retrying.

If a minimum-approvals check is enabled anyway, nothing breaks, but approval must then be given in Bitbucket: a Portal approval is recorded and the merge stays vetoed, visibly, until a Bitbucket reviewer approves. `GET /admin/gitops/status` includes the most recent veto reason so this misconfiguration is easy to spot.

An admin cannot approve their own change request in the Portal unless `gitops.allowSelfApproval` is true.

#### 13.6.7 Indexer

`gitops.Indexer` keeps `instances.desired_spec` equal to what is in Git. It is the singleton job `git-indexer` (§13.12), triggered by: the worker after a merge, the `repo:refs_changed` webhook for the target branch, and a `pollInterval` ticker.

A pass:

1. Read `git_state` and the time of the database, then `Sync`, and store the head in `git_state.head`.
2. Collect the paths to look at. If `indexed_commit` is null or unknown to the clone: everything in `ListFiles(head, basePath)`, plus the `git_path` of every managed instance whose file should be there and is not. Otherwise `ChangedFiles(indexed_commit, head, basePath)`. In both cases also the files of instances for which a Portal change request was recorded as merged since `indexed_at`: somebody may have edited the file on top of that merge before the worker recorded it, and the worker then wrote the older state. And also the files that have an unresolved warning, because the reason may not have been in the file: a missing team, a name that was taken.
3. If files are gone and **nothing at all** is left below `basePath`, the pass fails. Then the settings are wrong or somebody has made a mistake, and Argo CD does not delete everything in that case either (§10.4).
4. For every path matching `<basePath>/<cluster>/(redis|dragonfly)/<name>.yaml` (others are ignored; the marker file is ignored), those present at head first, so that a renamed file is not taken for a deleted one:
   - **Present at head:** `manifest.Parse`, resolve the cluster by the directory and the environment by the spec, and apply the rules of §10.6:
     - Known `InstanceID`: update `desired_spec`, `git_path`, `git_present = true`, team and cost center from the spec, the denormalised columns, and `manifest_drift` with `render_inputs` (§10.2). `git_commit` is the head if anything of this changes. When the worker has already recorded this commit for the instance (§13.6.5, "The transition to `merged` updates the instance"), there is nothing to change and nothing is written.
     - If the environment uses another namespace for the engine than the file does, the instance is adopted with a warning. It cannot be changed until an administrator has corrected the environment (`409 invalid_state`).
     - If the spec differs from the cached one, insert a synthetic change request (`source = git`, `status = merged`, `spec_before`, `spec_after`, `merge_commit = head`) and audit `change_request.found_in_git`. The exception is a file whose `ChangeID` is a Portal change request of this instance that is still open and has the same `spec_after`: somebody has merged it on the Git host, and the worker is about to notice. That the `ChangeID` is known is not enough, because hand edits and reverts keep it.
     - Unknown `InstanceID` with a valid spec: insert the instance (`managed = true`, `status` derived, `created_by = NULL`) and a synthetic `create` change request. The cluster's row is locked meanwhile, which keeps its Agent from reporting the instance. What the Agent has reported under that name becomes the observed state only if it carries this ID, and `foreign_observed` otherwise.
     - Unknown `InstanceID` in the file of a managed instance: a warning, because it may be a mistake. If the cluster also has a resource with the new ID (`foreign_observed`), the old instance was deleted and another one got its name since the backup from which the database was restored. Then the old one is dealt with as if its file were gone and becomes `deleted`, and the new one is inserted.
   - **Absent at head:** if a managed instance has this `git_path`: `git_present = false`; unless a Portal `delete` change request is open or merged for it, insert a synthetic `delete` change request.
   - What is wrong with the file becomes an `indexer_warnings` row. There is at most one unresolved warning for each path. It is resolved when the file is read again and is in order, or gone.
5. Set `git_state.indexed_commit = head`, `indexed_at` = the time of step 1, `last_error = NULL`. If somebody has requested a re-index since step 1 (which sets `indexed_commit` to null), it stays null.

If a pass fails, `last_error` says why, and the next one starts from the same `indexed_commit`.

**Each file has a transaction of its own**, which also publishes `instance.updated` and does `NOTIFY nanaki_changes`. One transaction for the whole pass would hold the locks of every instance for as long as a full scan takes, and could deadlock with the Agents' reports. A pass that is interrupted is repeated from its beginning, which changes nothing for the files that were done.

**The worker runs at the same time.** What it merges after step 1 may not be in the head that the indexer has. After locking the row of an instance, the indexer therefore leaves the instance alone if a Portal change request of it has `merged_at` at or after the time of step 1. The next pass, for which the worker has sent `NOTIFY nanaki_fleet`, looks at the file again (step 2).

After changing `gitops.branch` or `gitops.basePath`, request a re-index: the indexer only looks at what has changed since `indexed_commit`.

#### 13.6.8 Webhook endpoint

`POST /webhooks/bitbucket` (enabled only when `webhookSecret` is set).

1. Read the raw body (limit 1 MiB). Verify `X-Hub-Signature: sha256=<hex>` as HMAC-SHA256 of the raw body with the secret, in constant time. Missing or wrong → `401`. A verified delivery updates `git_state.last_webhook_at`.
2. Dispatch on `X-Event-Key`:
   - `diagnostics:ping` (the button "Test connection") → `200`. Bitbucket seems not to sign it (**VERIFY**; its documentation does not say), so it is also accepted without a signature, and then counts for nothing. A wrong signature gets `401` here too.
   - `pr:merged`, `pr:declined`, `pr:deleted`, `pr:reviewer:approved`, `pr:reviewer:unapproved`, `pr:reviewer:needs_work`, `pr:reviewer:changes_requested`, `pr:from_ref_updated`: find the change request by `pullRequest.id`; if found, set `next_attempt_at = now()` and `NOTIFY nanaki_changes`.
   - `repo:refs_changed`: if any `changes[].ref.id` equals the target branch ref, `NOTIFY nanaki_fleet`, which wakes the indexer on every replica. Without `gitops.branch` the endpoint does not know the default branch, so every branch counts that does not start with `nanaki/`; a needless wake-up costs one `Sync`.
   - Anything else → `200`, ignored.
3. Always respond within a second (the transaction has that time limit); do no provider calls in the handler. Bitbucket skips a webhook that has failed five times, at first for 10 seconds and in the end for up to 10 hours.

Webhooks are **hints**. Bitbucket does not redeliver failed webhooks, so every state change is also discovered by polling. The system is correct with webhooks disabled, only slower (up to `pollInterval`).

### 13.7 Agent hub

Package `internal/portal/hub`. Implements `AgentHub.Connect`.

#### 13.7.1 Cluster tokens

An admin registers a cluster (`POST /api/v1/admin/clusters`) and creates a token (`POST .../tokens`). The token is generated as `nnk_` + base64url(32 random bytes), returned **once** in the response, and stored only as `SHA-256(token)`. A cluster may have several active tokens so they can be rotated without downtime; revoking sets `revoked_at` and, if a live session was authenticated with that token, closes it with `Goodbye{TOKEN_REVOKED}`.

`Connect` begins by reading the `authorization` metadata, hashing the token, and loading the non-revoked `cluster_tokens` row and its cluster. Failure → `Unauthenticated`, without saying what is wrong with the token. If the database does not answer → `Unavailable`. `last_used_at` is updated at most once per minute, also while a session lasts.

#### 13.7.2 Session registry

Each replica keeps a registry of the sessions whose streams it holds. The database, not the registry, says which session is a cluster's current one.

**Sessions are told apart by `clusters.connection_id`**, a UUID that the hub makes up for every stream. `Hello.session_id` is not enough: an Agent keeps it when it reconnects, and often does so before the Portal has noticed that the old stream is dead. The late end of the old stream would then mark the cluster as disconnected although the new one is up.

- **Accept.** After validating `Hello` (§12.2), in one transaction: `UPDATE clusters SET connected = true, connection_id, session_id, connected_replica = replicaID, connected_from, connected_at = now(), last_heartbeat_at = now(), agent_version, kubernetes_version, capabilities`, and publish `cluster.updated`. Send `Welcome`.
- **Check.** A session asks the database whether it is still the current one and whether its token is still good. If there is a newer one, it sends `Goodbye{SUPERSEDED}` and closes the stream; if the token was revoked or the cluster deleted, `Goodbye{TOKEN_REVOKED}`. Otherwise it sets `last_heartbeat_at = now()` and `connected = true`, guarded by `connection_id`. A session checks:
  - when it has just been accepted, since its token may have been revoked meanwhile;
  - on every `cluster.updated` event about its cluster. Accepting a session on any replica publishes one, and so does revoking a token, so no notification channel of its own is needed;
  - after a `LISTEN` reconnect (§13.13), since such an event may have been lost;
  - on a `Heartbeat`, at most every 10 seconds. This is the backstop: without it, a superseded session that missed the event would keep refreshing the heartbeat, and two replicas could each believe they hold the cluster.

  If the database does not answer, the session goes on: ending it would not help anybody.
- **Heartbeat.** Reply `HeartbeatAck`, then check as above. An Agent that sends nothing at all for `disconnectAfter`, or no `Hello` within 10 seconds, is cut off with `DeadlineExceeded`.
- **Close.** `UPDATE clusters SET connected = false, disconnected_at = now() WHERE id = $1 AND connection_id = $2`. The guard stops a late close from clobbering a newer session.
- **Liveness sweeper** (singleton job, every 15 seconds): clusters with `connected = true` and `last_heartbeat_at < now() - disconnectAfter` are set to `connected = false`. This covers a replica that died without closing its streams. If the session is alive after all, for instance because only the database was away, its next check sets `connected = true` again.
- **Agent restarts.** `Hello.session_id` identifies an Agent *process*. When a cluster's new session carries a different `session_id` from the one recorded on in-flight operations, that Agent process has restarted and lost whatever it was executing; §13.8 describes what happens to those operations.
- **Watched namespaces.** `capabilities.watch_namespaces` is stored with the cluster. If it is not empty and does not include an environment's engine namespace, the cluster and environment admin pages show a warning: instances provisioned there would never be reported.

Every connection-state change publishes `cluster.updated`.

#### 13.7.3 Snapshot ingest

Between `SnapshotBegin` and `SnapshotEnd` the session records the `(kind, namespace, name)` of every `InstanceUpdate`, which is stored at once like any other. On `SnapshotEnd`, in one transaction, every instance row of that cluster that has an observed resource and was not in the set is processed as if `InstanceRemoved` had been received. `clusters.last_snapshot_at` is set. A snapshot whose `instance_count` does not match the number received is discarded and a `ResyncRequest` is sent; after three consecutive mismatches the hub closes the stream with `DataLoss` instead, so that a framing bug cannot turn into a tight resync loop.

**Only the current session writes.** Every transaction of §13.7.3 and §13.7.4 first locks the cluster's row (`FOR SHARE`) and compares `connection_id`. If another session has taken over, this one ends as superseded; late messages of an old Agent cannot overwrite newer ones.

**Errors.** If PostgreSQL refuses the data of one instance (error classes 22 and 23), that instance is logged and skipped, because it would be refused again. Any other error ends the session, so that the Agent reconnects and sends a snapshot.

#### 13.7.4 Instance upsert

**What `managed` means.** An instance is managed when it was created through the Portal (`POST /instances` inserts the row with `managed = true` before anything exists in Git) or when the indexer found its manifest in Git (§13.6.7). The hub never sets or clears `managed`; nothing an Agent reports can turn an unmanaged instance into a managed one or the reverse.

For each `InstanceUpdate`:

1. **Locate the row.** Rows with status `deleted` or `rejected` are never candidates.
   a. If annotation `nanaki.jkratz55.github.io/instance-id` is a UUID and a live row with that ID exists **in this cluster with the same namespace and name**: use it.
   b. Else the live row with `(cluster_id, namespace, name)`. If it is managed, step 3 says whether the resource belongs to it.
   c. Else insert a new row: `managed = false`, `engine` and `resource_kind` from the message, `environment_id` = the cluster's environment if one exists, team from label `nanaki.jkratz55.github.io/team` if it resolves to an active team (`team_source = label`). An unknown instance that is already `TERMINATING` is not inserted.
   An `instance-id` annotation that points to a row in another cluster, or with a different name, is ignored and logged: a copied manifest must not hijack another instance.
2. **Tombstones.** If the `instance-id` annotation names a row that is `deleted`, the update is **dropped** (logged at debug): it describes a resource that Argo CD is in the middle of pruning, or one it briefly created from an intermediate commit. It must neither revive the deleted row nor appear as a new unmanaged instance. The matching `InstanceRemoved` is ignored in the same way.
3. **Kind change.** If the located row's `resource_kind` differs from the message's (for example an unmanaged redis-ha release was replaced by a managed `RedisInstance` of the same name), and the row is unmanaged, mark it `deleted` and continue from 1c. If the row is managed:

   **Foreign resources.** A resource belongs to a managed row only if it has its `resource_kind` and carries its ID, or is the one last seen as such (`observed_uid`), from which somebody has removed the ID. Anybody who may write to the namespace can use a name, also while a request waits for its approval, and the team of the row must not be able to reveal the password of, flush or restart what belongs to others. Anything else is stored in `foreign_observed` and otherwise ignored; if it is of the row's kind, what was observed before is gone and is cleared. The first time, a warning is logged and the worker is woken, so that a `create` fails before it is merged (§13.6.5). `foreign_observed` is cleared by the matching `InstanceRemoved`, by a snapshot without the resource, and when the instance's own resource of that kind is reported. When the row becomes `rejected` or `deleted`, the foreign resource is recorded as an unmanaged instance, because the Agent does not repeat its report.

   **Successors.** If the row is unmanaged, of the same kind, and `observed_uid` is another one, the old resource was deleted while the Agent was not connected. Mark the row `deleted` and continue from 1c: its owner, metrics and diagnostics are not those of the new one.
4. **Write** `observed` (protojson), `observed_uid`, `observed_at`, `observed_change_id` (from annotation `nanaki.jkratz55.github.io/change-id`), `first_ready_at` (set once when phase first becomes `READY`). For unmanaged rows also write the denormalised `version`, `memory_mb`, `replicas`, `vcpus` from the message, and the team from its label: the assignment follows the label, and ends with it, unless an administrator has assigned the instance.
5. **Derive status** (§6.9).
6. If nothing differs from the stored row, which is usual during a snapshot, stop: nothing is written, not even `observed_at`. Otherwise write the row and publish `instance.updated`, also to a team that has just lost the instance. If the instance has a change request in status `merged`, `NOTIFY nanaki_changes`.

`InstanceRemoved` is ignored if its `uid` is not `observed_uid`. Otherwise clear `observed`. Unmanaged → `status = deleted`, `deleted_at = now()`. Managed → derive status: `deleting` when a delete change request is merged, in which case the worker's evidence check (§13.6.5) then marks the change request `applied` and the instance `deleted`; otherwise `missing`.

`observed_at` records when the Portal last stored a **change** for the instance. The Agent does not resend unchanged instances, so this timestamp is not a liveness signal and is never compared with the clock; liveness comes from the cluster's heartbeat (§6.9).

**Environments.** An environment that is created for a cluster adopts the unmanaged instances already found there (`environment_id`).

#### 13.7.5 Metrics ingest

`metrics.Recorder` stores a `MetricsBatch` with one statement, which joins the samples to the live `instances` rows of the cluster by namespace, name and observed UID. This needs no cache of instance IDs. Samples for unknown references, for example of an instance that was just deleted, are dropped and counted with `reason="unknown"`.

**Timestamps are checked before insertion.** A sample whose `at` is earlier than `now() - retention.metrics` or later than `now() + 5 minutes` is dropped and counted in `nanaki_portal_metric_samples_rejected_total{reason="timestamp"}`. A single sample outside every existing partition would otherwise make PostgreSQL reject the whole batch.

**Unknown values are stored as null:** every number of a sample with `reachable = false`, a `hit_rate` or replication lag of `-1`, a fragmentation ratio of 0, and numbers that are not finite or do not fit the column.

Rows are inserted with `ON CONFLICT (instance_id, at) DO NOTHING`. If the insert still fails with "no partition of relation found" (the partition job has not yet created today's partition after a long outage), the recorder creates the missing partitions (§13.9) and retries once. Any other failure is logged and the samples are lost; the session goes on, because state and commands matter more than a gap in a chart.

### 13.8 Operations

Package `internal/portal/operations`.

**Create** (`POST /api/v1/instances/{id}/operations`), in one transaction:

1. Authorise (`instance.operate`, or `instance.rotate_credentials` for a rotation).
2. Validate kind, parameters and engine support (§6.11). `rotate_credentials` requires a managed instance.
3. The instance must have an observed resource and its cluster must be `connected`; otherwise `409 cluster_offline`.
   A diagnostic is refused with `409 operation_in_progress` if five others of the instance have not ended yet (§6.11).
4. Insert the row with `status = queued` and `deadline = now() + default` (§6.11). A unique-index violation on `operations_one_mutating_per_instance` → `409 operation_in_progress`.
5. Write the audit row. `NOTIFY nanaki_ops` with the cluster ID.

A parameter that does not belong to the kind of operation or diagnostic is refused too, rather than ignored. The rules for the parameters of diagnostics are in `internal/engine/diagnostic_params.go`, which the Portal and the Agent share.

**Dispatch.** Each session of the hub hands out the operations of its own cluster, in the goroutine that also handles the Agent's messages. It looks for them when it begins, when `NOTIFY nanaki_ops` names its cluster (or none, after the listener was away), and every 2 seconds. In one statement (`ClaimOperations`) it locks the `clusters` row `FOR SHARE`, checks that its `connection_id` is still the present one, takes the 10 oldest `queued` operations before their deadline with `FOR UPDATE SKIP LOCKED`, and sets `status = 'dispatched'`, `dispatched_by`, `agent_session_id` and `dispatched_at`. If it finds 10 it looks again at once.

Each returned row becomes a `Command` (§12.3) sent on the stream. If the send fails, that row and those after it are set back to `queued`, without an `agent_session_id`.

**Redelivery.** A command can be lost between "marked `dispatched`" and "received by the Agent": the stream drops, or the replica dies. Left alone, a lost `restart` would sit in `dispatched` until its 30-minute deadline and, through the one-mutating-operation rule, block every other operation on the instance for that long. A singleton sweeper (`ops-redelivery`, every 5 seconds) therefore sets an operation back to `queued` when it is `dispatched` and either

- no `CommandAck` has arrived within `operations.ackTimeout` (15 s) of `dispatched_at`, or
- its `dispatched_by` replica is no longer the cluster's `connected_replica`.

Such an operation keeps its `agent_session_id`, because the Agent may have received it after all: it is only ever sent again to the same process.

Redelivery is safe because the Agent de-duplicates by command ID (§11.8): if the first delivery did arrive, the second is acknowledged and answered from the Agent's result cache without running again.

**Agent restarts.** An operation that is `dispatched` or `running`, or `queued` again after a lost acknowledgement, was handed to a particular Agent process, recorded in `agent_session_id`. When the cluster's Agent connects with a different `Hello.session_id`, that process is gone, along with its de-duplication cache and whatever it was waiting for. Such operations are **not** redelivered, because re-running a mutating command could repeat its effect (a second restart). They are set to `failed` with `error_code = agent_restarted` and a message saying the outcome is unknown and the instance's state should be checked. Diagnostics, which have no side effects, are set back to `queued` instead.

**Results.** `CommandAck` → `running`, `started_at`. `CommandProgress` → append to `progress` (keep the newest 50). `CommandResult` → terminal status mapped from `Status` (`SUCCEEDED` → `succeeded`; `FAILED`, `REJECTED` → `failed`; `TIMED_OUT` → `timed_out`), with `error_code`, `error_message`, `result`, `sealed_result`, `finished_at`. Results are accepted for any non-terminal operation of the session's cluster, regardless of which replica dispatched it (an Agent may deliver a result after reconnecting to a different replica). Each update publishes `operation.updated`.

A result that the database does not work for ends the session, so that the Agent sends it again. One that the database refuses is logged and ignored. The end of each operation is audited as `operation.succeeded`, `operation.failed` or `operation.timed_out` with the actor `system`; the request is audited as `operation.<kind>`.

**Sweepers** (singleton jobs): every 5 seconds, non-terminal operations past `deadline` → `timed_out` (a `running` one 10 seconds later, so that the Agent can first say how far it has come); every 15 seconds, `sealed_result` is nulled on rows finished more than 60 seconds ago.

**Reveal credentials (D-27).** Reveal is a synchronous endpoint, `POST /api/v1/instances/{id}/credentials/reveal`, because the decryption key exists only in the memory of the replica handling the request:

1. Authorise `instance.reveal_credentials`. Write the audit row (`credentials.reveal`) before doing anything else, so an attempt is recorded even if it fails.
2. Generate an X25519 key pair (`box.GenerateKey`). Create a `reveal_credentials` operation with `params.recipientPublicKey` = base64 of the public key and a 15-second deadline.
3. Wait for the operation to finish (subscribed to `operation.updated` through the event broker; no polling). Timeout → `504 operation_timed_out`.
4. If the operation failed, map the Agent's error code to a response (table below) and stop.
5. Atomically read and clear `sealed_result` (`TakeSealedResult`; it is stored for this kind of operation only, and only if it succeeded). Open it with `box.OpenAnonymous`. Discard the private key.
6. Respond `200` with `{"username", "password", "passwordVersion"}` and headers `Cache-Control: no-store`, `Pragma: no-cache`.

| Situation | Response |
|---|---|
| Cluster not connected, or the instance has no observed resource | `409 cluster_offline` (returned before an operation is created) |
| Agent error `NO_CREDENTIALS` (the instance has no auth Secret the Agent can find) | `422 no_credentials` |
| Agent error `NOT_FOUND` (the instance disappeared) | `409 invalid_state` |
| Any other Agent error (`KUBERNETES_ERROR`, `INTERNAL`, `agent_restarted`) | `502 agent_operation_failed`, with the Agent's error code in `error.agentErrorCode` |
| No result within the deadline | `504 operation_timed_out` |

The audit row written in step 1 is on the pool, not in a transaction, and is updated with the outcome afterwards, so that a failed or abandoned attempt is still on record (§13.14).

A reveal leaves three audit rows: `credentials.reveal` with the user and the outcome, `operation.reveal_credentials` for the request to the Agent, and the end of that operation. What shows people the activity of an instance (WP-53) shows the first only. `POST /instances/{id}/operations` does not accept this kind.

The plaintext exists only in the Agent's memory, in the handling replica's memory, and in the TLS-protected HTTP response. It is never logged, never audited, never stored.

### 13.9 Metric storage and queries

Package `internal/portal/metrics`.

- **Partitions.** A singleton job runs hourly: create daily partitions, with boundaries at 00:00 UTC, for today and the next two days if missing (`CREATE TABLE IF NOT EXISTS metric_samples_YYYYMMDD PARTITION OF metric_samples FOR VALUES FROM (...) TO (...)`); drop partitions entirely older than `retention.metrics`. The first run happens at startup, and samples that arrive before it create the partitions they need (§13.7.5). Changes of the partitions exclude each other with a `SHARE UPDATE EXCLUSIVE` lock on `metric_samples`, under which samples are still read and written, and give up after waiting 3 s for a lock so that they never hold up the ingest. (An advisory lock would not do: the job runner already holds one named after the job.)
- **Query.** `GET /api/v1/instances/{id}/metrics?range=<r>` (§14.5). Bucketing is done in SQL with `date_bin`:

| `range` | Bucket | Points |
|---|---|---|
| `1h` | 30 s, that is, one bucket per sample | 120 |
| `6h` | 2 min | 180 |
| `24h` | 5 min | 288 |
| `7d` | 30 min | 336 |

Per bucket: `avg` for every numeric column, and additionally `max` for `used_memory_bytes`, `connected_clients` and `max_replication_lag_bytes`. No bucket is shorter than `agents.metricsInterval`, in any range; a longer interval gives longer and fewer buckets. Buckets without samples are returned as null so charts show gaps rather than interpolating. `date_bin` with `GROUP BY` only returns buckets that contain rows, so the query starts from `generate_series` over all bucket start times and joins the samples to it. `from` and `to` are aligned down to a multiple of the step so that successive calls produce the same bucket boundaries, and so the bucket still being filled is left out.

### 13.10 Dragonfly licence accounting (D-29)

`instances.vcpus` holds `shards × replicas` for every live Dragonfly instance (desired values when managed, observed otherwise). The licensed total is the sum over instances whose catalog version has `counts_toward_vcpu_limit = true`; an unmanaged instance whose version is not in the catalog counts if its version is ≥ 2.1.0.

- `GET /api/v1/admin/dragonfly-license` returns `{"limit", "used", "reserved", "enforced", "instances": [{"id", "name", "cluster", "version", "vcpus", "managed"}]}`. `instances` has only those that count, the largest first, so that their `vcpus` add up to `used`. The numbers come from the function that the check below uses (`instances.ReadLicenceUsage`), so the page and a refusal cannot disagree. With `licenseVcpuLimit: 0` usage is still reported, with `limit: 0` and `enforced: false`.
- On create or update of a Dragonfly instance, the Portal computes the total after the change. If it exceeds `licenseVcpuLimit`, the request fails with `422 dragonfly_vcpu_limit_exceeded`; the message states the limit, current use and what the change would add. Enforcement is the default (D-29). A change that lowers or does not raise the total is always allowed, even when the total is already over the limit.
- Unmanaged instances count toward the total but cannot be blocked, since Nanaki does not control them. If they alone push the total over the limit, the admin page highlights it and further managed provisioning is refused.
- After buying a licence an admin raises `licenseVcpuLimit`. Setting `enforceLicenseLimit: false` turns the rejection into a `warnings` entry on the response instead.

**The check is race-free and counts what is already promised.** Two things would otherwise let the total pass the limit: concurrent requests each reading the same total, and several unmerged resize requests each approved against the same headroom. So the create and update transactions:

1. Take `pg_advisory_xact_lock(hashtextextended('nanaki:dragonfly-vcpus', 0))` before reading anything. Only one Dragonfly create or update is evaluated at a time; the lock is released at commit or rollback.
2. Compute `committed + pending + this change`, where `committed` is the sum of `instances.vcpus` over live counted instances, and `pending` is the sum, over change requests in `pending`, `pr_open` or `awaiting_approval`, of the vCPUs each would add (`max(0, vcpus(spec_after) − vcpus(spec_before))`, with `spec_before` empty for a create).

A change request that is later declined, cancelled or failed simply stops being counted. `GET /admin/dragonfly-license` reports `used` (committed) and `reserved` (pending) separately.

This is an operational aid, not legal advice; §22.1 lists licence review as an open item.

### 13.11 Rebuilding after database loss

If the database is restored from an old backup, or started empty:

1. `portal catalog import --file catalog.yaml` (from the most recent file of `catalog export --directory`, which the Helm chart can run as a CronJob writing to a persistent volume, §19.2; suspend the CronJob meanwhile) restores teams, cost centers, versions, config keys, clusters and environments. **A backup that an older release has written can always be imported**, because it may be the only one. What that release allowed and this one refuses is converted (Redis settings of the type `bool`, §6.8) or accepted with a warning (environments that share a Key Vault with overlapping prefixes; the Controller refuses to overwrite the secrets of another cluster anyway, §8.9.4). The same holds within one release for what was retired after it was put to use: a team may have a default cost center that is not active any more. Whoever makes a rule stricter has to extend the import.
2. Cluster tokens are not in the export. Create new tokens and update the Agents' Secrets (the Agent re-reads the token file on every connect).
3. Starting the Portal scans the fleet repo, because `git_state.indexed_commit` is null; `portal reindex` does the same without a running Portal. (A restored backup knows which commit was indexed when it was made, so the next pass brings it up to date.) This recreates every managed instance from its manifest: ID from `nanaki.jkratz55.github.io/instance-id`, spec from `nanaki.jkratz55.github.io/spec`, team and cost center from the spec. If this happens before step 1, there are only warnings; repeat it afterwards.
4. Agents connect and send snapshots, restoring observed state and re-discovering unmanaged instances.

Not recoverable without a backup: audit history, operation history, change request history (Git history and Bitbucket PRs remain as the record), metric samples, team memberships beyond what the catalog export holds (the export includes memberships by e-mail), admin-assigned teams of unmanaged instances.

### 13.12 Background jobs

Package `internal/portal/jobs`. `jobs.Runner` runs each job on its schedule. **Singleton** jobs take a session-level advisory lock for the duration of one run and skip the run if the lock is held elsewhere:

1. Acquire a connection from the pool and run `SELECT pg_try_advisory_lock(hashtextextended('nanaki:' || $name, 0))` (the 64-bit hash; 32-bit `hashtext` collides too easily to share a lock space). False: release the connection and skip this run.
2. Run the job. Its own queries may use other pool connections; the lock lives on this one.
3. Always, including after a panic, run `SELECT pg_advisory_unlock(...)` on the same connection and check that it returned true.
4. If the unlock fails or returns false, **destroy the connection** (close the underlying `pgx.Conn` before releasing it) instead of returning it to the pool. A pooled connection that still holds the lock would block that job on every replica until the connection happened to be closed.

`db.Locker` implements this, and migrations use it too. A job's interval is the time between the end of one run and the start of the next, and the first run starts at once. A job woken while it runs, runs once more. A panic in a job is logged and counted as a failure; the job stays on its schedule.

**Every run has a time limit**, after which its context ends and it counts as failed: 1 minute, but 15 minutes for the two Git jobs (the first one clones), 10 minutes for `metric-partitions` and 1 hour for `retention`. Without it, one request that never gets an answer would stop a job for good, while the Portal reports itself healthy. `NanakiJobNotSucceeding` (§18.5) tells people.

| Job | Every | Singleton | Does |
|---|---|---|---|
| `gitops-worker` | wake-up + 5 s | no (row claims) | §13.6.5 |
| `git-indexer` | wake-up + `pollInterval` | yes | §13.6.7 |
| `ops-deadline-sweeper` | 5 s | yes | Time out overdue operations |
| `ops-redelivery` | 5 s | yes | Re-queue dispatched commands that were never acknowledged (§13.8) |
| `sealed-result-scrubber` | 15 s | yes | Null stale `sealed_result` |
| `cluster-liveness-sweeper` | 15 s | yes | §13.7.2 |
| `metric-partitions` | 1 h | yes | §13.9 |
| `session-cleanup` | 5 min | yes | Delete expired `sessions` and `login_states` |
| `retention` | 24 h | yes | (in `portal/jobs`; every other job lives in the package it belongs to) Delete terminal `operations` older than `retention.operations` and `audit_log` rows older than `retention.audit`. Delete `deleted` and `rejected` instances older than `retention.audit`; their change requests and operations go with them through `ON DELETE CASCADE` (§13.5), so the job cannot fail on a foreign key whichever retention period is longer |

### 13.13 Events and server-sent events

Package `internal/portal/events`.

**Publishing.** `events.Publish(ctx, tx, Event)` takes a `*db.Tx` and issues `pg_notify('nanaki_events', <json>)` inside the caller's transaction, so an event is delivered only if the change commits. Payload (well under PostgreSQL's 8000-byte limit):

```json
{"type": "instance.updated", "id": "<uuid>", "teamId": "<uuid or empty>", "clusterId": "<uuid or empty>"}
```

Event types: `instance.updated`, `change_request.updated`, `operation.updated`, `cluster.updated`, and `session.ended`, which is only for the Portal itself (below).

**Listening.** Each replica holds one dedicated connection (not from the pool) that `LISTEN`s on `nanaki_events`, `nanaki_changes`, `nanaki_fleet` and `nanaki_ops` and reads with `conn.WaitForNotification`. If the connection drops it reconnects with backoff and, once back, emits a synthetic `resync` event to all subscribers (notifications may have been missed) and wakes every local worker once, by calling its handler with an empty payload. A connection can also die without either end noticing (a firewall that forgets it), and one that only waits would then wait forever. After 30 seconds of silence the listener therefore sends a query over it, and reconnects if there is no answer within 10 seconds.

**Broker.** `events.Broker` fans events out to in-process subscribers (SSE connections, the reveal handler). Each subscriber has a buffered channel of 64. A subscriber that falls behind is disconnected rather than blocking the broker.

**SSE endpoint.** `GET /api/v1/events`, `Content-Type: text/event-stream` (`httpapi/events_handler.go`). The stream begins with the comment `: connected`, so that the client knows at once that it works. The handler forwards events the caller may see: admins get everything; others get events whose `teamId` is one of their teams, and every `cluster.updated`: instances show whether their cluster is connected (§6.9), and `/catalog/environments` tells everybody anyway. Events carry identifiers only, never data: the client reacts by invalidating its query cache for that entity. `resync` tells the client to invalidate everything.

**Authorisation is not checked once and then assumed.** A stream can stay open for hours, during which the user may sign out, lose a team membership or lose the admin role.

- Every 20 seconds the handler re-validates the credential (the session row still exists and has not expired, or the bearer token has not expired) and reloads the caller's `Identity`. If the credential is no longer valid, or the database cannot say, the stream is closed. If nothing has changed, it writes the comment `: keepalive`.
- If the caller's teams, their roles in them or the admin flag have changed, the new ones are used for filtering from then on, and the client gets a `resync`: it was not told what happened in a team before the user joined it, and it still shows what belongs to a team that they have left. Both take effect within 20 seconds.
- This check is `Authenticator.Recheck`, which does **not** refresh `last_seen_at`. If it did, a forgotten browser tab would keep its user signed in and `idleTtl` would mean nothing. For the same reason the web application sends no requests from a tab that nobody can see (§15.8). A tab that stays visible, on a second screen for example, does fetch what has changed, which counts as use; `absoluteTtl` ends such a session.
- `POST /auth/logout` publishes `session.ended` with the key of the session, in the transaction that deletes it. The replica that holds the session's streams closes them at once, whichever replica the logout went to. Other sessions of the user go on. A notification can get lost, so the credential is also re-validated on every `resync`.
- The handler subscribes first and authenticates once more afterwards, so that a logout in between is not missed.

**Slow and vanished clients.** Every write has 10 seconds. A client that does not read for that long, or for which 64 events are waiting, is disconnected; it starts afresh and re-reads everything. When the replica stops, it closes its streams first, so that they do not hold up the shutdown.

**On the way.** The response has `X-Accel-Buffering: no`. Gateways must not limit how long a request may take on this path (§19.2). Browsers open at most six connections to a host over HTTP/1.1, and every tab needs one for its stream, so the Portal should be reachable over HTTP/2, as gateways with TLS offer it.

### 13.14 Audit

Package `internal/portal/audit`. **How a row is written depends on the outcome**, and the types enforce it:

- `success`: `audit.Record(ctx, tx, Entry)` takes a `*db.Tx`: the row is written in the same transaction as the change it describes, so the record exists exactly when the change does.
- The end of something that takes long (an operation, a change request): `audit.RecordEnd(ctx, tx, Entry, Outcome)`. That it failed is a change like any other and is committed with it, with the outcome `error`.
- `denied` and `error` of a request: `audit.RecordFailure(ctx, store, Entry, Outcome)` takes the `*db.Store` and writes **outside** the request's transaction. That transaction is about to be rolled back, and an audit row written inside it would vanish with it. The write does not depend on the request's context either: a client that hangs up must not be able to prevent it.
- Attempts that are recorded before the outcome is known (a credentials reveal): `audit.Begin(ctx, store, Entry)` writes the row with outcome `error` and the detail `pending: true`; `audit.Finish(ctx, store, id, Outcome)` sets the outcome and removes `pending`.

PostgreSQL refuses NUL and invalid UTF-8 in text. Both are replaced before writing, because a client could otherwise keep its actions out of the log, for instance with a crafted `User-Agent`. The `User-Agent` is cut at 512 bytes.

Audited: every successful or denied state-changing API call, also if the answer is `404` because the caller may not know that the target exists; every credentials reveal; every change request transition; every operation creation and completion; login; cluster token creation and revocation; an Agent taking the place of another one (§17.2); catalog changes; team membership changes.

`details` holds request parameters and before/after values with secrets removed. Details are built one by one with `audit.Value(key, value)` and `audit.Change(key, before, after)`, which accept only plain types (strings, numbers, booleans, lists of strings); there is deliberately no way to pass a struct, a map, a `secret.Value` or an arbitrary request body.

### 13.15 HTTP server

Package `internal/portal/httpapi`.

- **Routing.** Server interface and request/response types are generated by oapi-codegen (`echo5-server`, `strict-server`) from `api/openapi/portal.yaml` into `httpapi/apigen` (generated). The type `api` implements the strict interface; each resource group's handlers live in their own file with their own type (`teamsHandler`, `clustersHandler`, ...) embedded in `api`, so no type's methods span files (§4.2.1). `registerAPI` adds a route for **every** operation of the contract. The contract test calls each of them and insists on an answer that matches the contract.
- **Middleware order:** request ID and request-scoped logger (a zap child with `request_id` stored in the context, §4.2.7 rule 4) → tracing (§18.4) → request logger and metrics (§18.2) → recover → body limit 1 MiB → secure headers → static assets → IP rate limit (`/auth/*` only, §17.7) → authentication and CSRF (one middleware, `Authenticator.Middleware`, so that no route can have one without the other) → per-identity rate limit (keyed by session or, for bearer tokens, by user ID; `429 rate_limited` with `Retry-After`) → OpenAPI request validation → handler.
- **Time limits.** The server closes connections on which nothing happens: 5 seconds for the header of a request, 30 for all of it, 90 for the answer, 2 minutes between two requests. A handler has 1 minute, after which its context ends. Event streams are exempt from all but the first.
- **Request log.** One zap entry per request with method, path, route, status, size, duration, client address and user ID. It contains neither headers nor bodies nor the query string, in which the identity provider passes the authorization code to `/auth/callback`. Requests for the web application are logged at debug level. The logger is outside of `recover`, so that a panic is logged and counted as the 500 that it becomes. The metric label `route` is the route's pattern, `web` or `none`, never a path. An event stream is logged and counted when it ends, but not timed, because hours-long streams would hide how fast the Portal answers.
- **Permissions.** Handlers call `access.toRead` or `access.toChange` before anything else. `toChange` writes the `denied` audit entry (§13.14), with the instance, cluster and team that it is about, so that refused attempts are found by the same filters as successful ones. Both answer `404 not_found` instead of `403` for a team that the caller may not see. `toChange` **must not be called inside a transaction**: it records a refusal with a connection of its own (§13.14), and requests that hold one connection while they wait for a second could block the whole pool. `toChange` records the attempt first: handlers therefore load the target without looking at whether the caller may see it, and leave that decision to `toChange`.
- **Public API routes.** Exactly one route under `/api/v1` is exempt from authentication: `GET /api/v1/auth/config`, which the CLI needs before it can sign in. It is registered explicitly without the authentication middleware; there is no prefix-based exemption.
- **Non-API routes** registered by hand: `/auth/*`, `/webhooks/bitbucket`, `/api/v1/events` (SSE; behind the same authentication and rate limit as the generated routes, but excluded from request validation and timeouts), static SPA with HTML5 fallback for every path not starting with `/api/`, `/auth/` or `/webhooks/` (this is what serves the SPA's own unauthenticated `/signed-out` page). `POST /auth/logout` goes through the authentication and CSRF middleware like an API mutation (§13.3.1).
- **Static assets.** A Go file cannot embed a path outside its own directory (`go:embed` rejects `..`), so the embedding lives next to the assets, in the `web/` directory:

  ```go
  // web/embed.go
  //go:build embedweb

  package web

  import "embed"

  //go:embed all:dist
  var Dist embed.FS
  ```

  ```go
  // web/embed_stub.go
  //go:build !embedweb

  package web

  import "embed"

  // Dist is empty in builds without the embedweb tag. The Portal then serves
  // no UI, and developers run the Vite dev server instead (§19.6).
  var Dist embed.FS
  ```

  `httpapi` serves `fs.Sub(web.Dist, "dist")`. `make build` and `build/portal.Dockerfile` pass `-tags embedweb` after building the web bundle; `go test ./...` and `go run` without the tag need no web build. Hashed asset files are served with `Cache-Control: public, max-age=31536000, immutable`; `index.html` and `init-color-scheme.js` with `no-cache`. A file missing under `/assets/` is a 404 and not the index page, which a browser with an outdated page would take for a broken script. Everything under `/api/`, `/auth/` and `/webhooks/` is `no-store`.
- **Security headers:** `Content-Security-Policy: default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; connect-src 'self'; frame-ancestors 'none'`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: same-origin`, `Strict-Transport-Security` when `secureCookie` is true. (`'unsafe-inline'` for styles is required by Emotion, MUI's styling engine.) Scripts fall under `default-src 'self'`: **no inline script is allowed anywhere**, which is why the colour-scheme bootstrap is a same-origin file and not MUI's inline `InitColorSchemeScript` (§15.3).
- **Request validation.** The middleware gets the document from `openapi.Document()`. It sets `SilenceServersWarning` (the document's only server is the relative `/api/v1`) and a no-op `AuthenticationFunc`, because authentication has already run. Its `ErrorHandler` turns every refusal into `400 bad_request` in the envelope of §14.1, and names the property that is wrong. Query parameters with NUL or invalid UTF-8 are refused as well, because PostgreSQL would fail on them. The middleware does not check `format: uuid`; malformed IDs are refused with a 400 by the generated decoding, and that error must take the same path through the error handler.
- **Errors.** One error handler maps domain errors to the envelope of §14.1. It uses `echo.StatusCode(err)` for framework errors (§5.4 item 3). Internal errors are logged with the request ID and returned as `500 internal` with no detail.

---

## 14. REST API reference

The contract is `api/openapi/portal.yaml`, written by hand and reviewed like code. It is authored in **OpenAPI 3.0.3**, not 3.1: the request-validation middleware and parts of the Go code generator are built on a 3.0 schema model, and 3.1-only constructs (`type: [string, "null"]`, JSON Schema 2020-12 keywords) are where they diverge. Nullable fields are written `nullable: true`. WP-04 proved the choice with a small pilot document that went through all three generators and the validation middleware. A nullable reference is written `nullable: true` with a one-element `allOf`, since 3.0 ignores everything next to a `$ref`. Server stubs (Go), the CLI client (Go) and the web client (TypeScript) are all generated from it. This section defines what that document **MUST** contain; where they differ, fix the OpenAPI document to match this section.

### 14.1 Conventions

| Topic | Rule |
|---|---|
| Base path | `/api/v1` |
| Format | JSON, UTF-8. Property names are camelCase. |
| IDs | UUID strings |
| Time | RFC 3339 UTC strings (`2026-12-21T15:04:05Z`). Durations in responses are integer seconds. |
| Auth | Session cookie (+ `X-CSRF-Token` on unsafe methods) or `Authorization: Bearer` (§13.3). The only unauthenticated route is `GET /auth/config`. |
| Lists | **Every** endpoint that returns a list uses the same envelope: `{"items": [...], "page": 1, "pageSize": 25, "total": 137}`. No endpoint returns a bare array. Request parameters `?page=1&pageSize=25` (`pageSize` 1 to 100, default 25). Small reference lists (the catalog endpoints of §14.3, and `GET /teams`) ignore paging parameters and return everything in one page, with `pageSize` equal to `total`. |
| Sorting | `?sort=name` ascending, `?sort=-name` descending. Each list endpoint documents its sortable fields. |
| Asynchronous work | Endpoints that start a change request or operation return `202 Accepted` with the created resource. |
| Request bodies | Only `POST`, `PUT` and `PATCH` carry a body. No `DELETE` endpoint takes one (proxies, gateways and client generators handle `DELETE` bodies inconsistently); a delete that needs parameters is a `POST` to an action path. |
| Omitted versus null | In `PUT` and `PATCH` bodies an **omitted** property means "leave unchanged". `null` is accepted only where a property is documented as clearable, and means "clear it". A property sent with a value replaces the stored value entirely; maps and lists are never merged. |
| Concurrency | `PUT /instances/{id}` requires `If-Match` with the `desiredSpecEtag` from the last read. |
| Warnings | Where a response has `warnings`, it is a list of `{"code": "<machine-readable>", "message": "<for display>"}`. It is always present and may be empty. |
| Operation IDs | `<verb><Resource>` in lowerCamelCase (`listInstances`, `createInstance`, `revealInstanceCredentials`). They become function names in generated clients. |
| Request IDs | Every response has `X-Request-Id`. A client-supplied `X-Request-Id` is honoured if it is a UUID. |

**Input limits.** Enforced by the OpenAPI schema (`maxLength`, `maxProperties`, `maxItems`) and therefore by the validation middleware before any handler runs. Two cannot be expressed in OpenAPI 3.0 and are checked by the handlers: the length of `config` keys and the size of the `settings` document.

| Field | Limit |
|---|---|
| Any `reason` | 500 characters |
| Any `comment` (approve, reject) | 1,000 characters |
| `description` (clusters, tokens, config keys) | 500 characters |
| `displayName`, `name` of catalog entities | 100 characters |
| `notes`, `licenseNote` (versions) | 2,000 characters |
| `config` | 32 entries; keys 64 characters; values 256 characters, single line without control characters |
| Environment `settings` document | 16 KiB |
| Any request body | 1 MiB |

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

The codes of `fields` are those of §6.5, and for teams and the catalog also `required`, `invalid_value`, `too_long`, `duplicate` and `unknown_cluster`.

`fields` is present only for `validation_failed`. `message` is safe to show to users. `error.agentErrorCode` is present only for `agent_operation_failed`.

| HTTP | `code` | When |
|---|---|---|
| 400 | `bad_request` | Malformed JSON, schema violation |
| 401 | `unauthenticated` | No valid session or token |
| 403 | `forbidden`, `csrf_failed` | Authenticated but not allowed |
| 404 | `not_found` | Missing, or not visible to the caller |
| 409 | `name_taken`, `change_in_progress`, `operation_in_progress`, `cluster_offline`, `manifest_drift`, `invalid_state` | State conflicts. `invalid_state` carries the resource's current status in `message`. |
| 412 | `precondition_failed` | `If-Match` does not match |
| 413 | `bad_request` | The body is larger than 1 MiB |
| 422 | `validation_failed`, `confirmation_mismatch`, `diagnostic_not_supported`, `not_managed`, `no_credentials`, `dragonfly_vcpu_limit_exceeded` | Semantically invalid |
| 428 | `precondition_required` | `If-Match` missing where required |
| 429 | `rate_limited` | A rate limit of §17.7 was exceeded. `Retry-After` gives the wait in seconds. Applies to session and bearer callers alike. |
| 500 | `internal` | Unexpected error (no detail) |
| 502 | `agent_operation_failed` | A synchronous Agent operation (credentials reveal) failed in the cluster |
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
  "cluster": {"id": "…", "name": "prod-eastus2", "connected": true, "lastHeartbeatAt": "…", "disconnectedAt": null},
  "namespace": "redis",
  "team": {"id": "…", "slug": "payments", "name": "Payments"},       // null if unassigned
  "costCenter": {"id": "…", "code": "CC-4411", "name": "Payments Platform"}, // null if unknown
  "version": "8.12.2", "memoryMb": 4096, "replicas": 3, "readyReplicas": 3, "tls": true,
  "observedAt": "2026-12-21T15:04:05Z",       // when the Portal last recorded a CHANGE for this instance; not a liveness signal
  "stale": false,                             // true exactly when the cluster is not connected (§6.9)
  "manifestDrift": false,
  "openChangeRequest": {"id": "…", "type": "update", "status": "awaiting_approval"}, // or null; see below
  "createdAt": "…"
}
```

`openChangeRequest` is the instance's change request that is still awaiting merge (`pending`, `pr_open` or `awaiting_approval`; there is at most one, D-30). If there is none, it is the most recently merged change request that is still `merged` (awaiting evidence from the cluster), if any. Otherwise null.

`InstanceDetail` = `InstanceSummary` plus:

```jsonc
{
  "desiredSpec": { /* InstanceSpec, managed only */ },
  "desiredSpecEtag": "\"9f2c…\"",             // SHA-256 of CanonicalJSON(desiredSpec)
  "gitPath": "clusters/prod-eastus2/redis/orders-cache.yaml",
  "firstReadyAt": "2026-12-21T14:10:00Z",     // null until the instance has been ready once; the UI shows the provisioning timeline while null
  "activeOperation": {"id": "…", "kind": "restart", "status": "running", "createdAt": "…"}, // the mutating operation in flight, or null
  "connection": {
    "primary":  {"host": "orders-cache-haproxy.redis.svc.cluster.local", "port": 6379}, // null for an unmanaged redis-ha release without HAProxy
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
  "links": {
    "grafana": "https://…",                    // null when the environment has no template
    "pullRequest": "https://…",                // PR of openChangeRequest, or null
    "gitFile": "https://bitbucket.example.com/projects/OPS/repos/fleet/browse/clusters/prod-eastus2/redis/orders-cache.yaml" // managed and present in Git, else null
  }
}
```

`permissions` is computed for the caller, combining authorisation with what the instance supports and its current status (unmanaged instances have `update`, `delete`, `rotateCredentials` false; so does an instance whose status does not allow the action, per the table below). The UI uses it to show or hide actions; the server still enforces every rule.

**Endpoints**

| Method and path | Description |
|---|---|
| `GET /instances` | List. Filters: `engine`, `environmentId`, `environment` (exact environment name), `clusterId`, `teamId`, `status` (repeatable), `managed` (bool), `name` (**exact** name match), `q` (case-insensitive substring of name), `includeDeleted` (default false; also hides `rejected`). Sort: `name` (default), `createdAt`, `status`, `memoryMb`, `version`. `name` together with `environment` identifies at most one managed instance, which is what the CLI uses to resolve `<environment>/<name>`. |
| `POST /instances/validate` | Dry run of a create. Body: the create body. Always `200` with `{"valid", "fields": [...], "derived": {...}, "warnings": [...]}`. What a real request answers with an error of its own is an entry of `fields` here: `name` with `name_taken`, and `dragonfly.shards` with `dragonfly_vcpu_limit_exceeded`. Needs the same permission as the create. |
| `POST /instances/{id}/validate` | Dry run of an update. Body: the update body. Same response; `derived` describes the instance as it would be after the change, and includes `changes` (below). It does not insist on `overwriteManualEdits`, `acknowledgeTlsChange` and `acknowledgeDataLoss`, but names the consequences. `409` as for the `PUT` if no change is possible at all. |
| `POST /instances` | Provision. `202` with `{"instance": InstanceDetail, "changeRequest": ChangeRequest, "warnings": [...]}`. |
| `GET /instances/{id}` | `InstanceDetail`. |
| `PUT /instances/{id}` | Change a managed instance. Requires `If-Match`. `202` with `{"instance", "changeRequest", "warnings"}`. |
| `POST /instances/{id}/delete` | Delete a managed instance. Body `{"confirmName": "<name>", "reason": "…"}`. `202` with `{"changeRequest"}`. (A `POST`, because `DELETE` carries no body, §14.1.) |
| `PUT /instances/{id}/assignment` | Admin: set team and cost center of an **unmanaged** instance. Body `{"teamId", "costCenterId"}` (either may be null to clear, or omitted to leave it unchanged). `200` `InstanceDetail`. A managed instance is rejected with `409 invalid_state`: its ownership lives in Git and is changed with `PUT /instances/{id}`, including when an admin is fixing an instance whose team did not resolve at indexing (§10.6). |
| `POST /instances/{id}/credentials/reveal` | §13.8. `200` `{"username", "password", "passwordVersion"}`. Error responses are listed in §13.8. |
| `GET /instances/{id}/metrics?range=1h\|6h\|24h\|7d` | §14.5. |
| `GET /instances/{id}/activity` | Paged, newest first, timeline for the instance: `{"type": "change_request"\|"operation"\|"audit", "at", "actor": {email, name}, "summary", "ref": {id}}`. Each real-world event appears **once**: every change request and every operation is one entry (its latest state), and `audit` entries are included only for actions that are neither, namely credential reveals and team or cost-center assignments. Audit rows that merely record a change request or operation transition are left out; they are visible in the admin audit log. A reveal is an operation too, but only its audit entry is shown, because that knows whether the user got the password. Refused attempts are left out. `at` is when it was requested, so entries keep their place while their state changes. `summary` is a short English text such as "Change waiting for approval", "Flush of database 3 failed" or "Password revealed". For a change made in the fleet repository, the actor has the name `Git` and no e-mail. |

**Locks.** The transaction of every create takes `FOR SHARE` locks on the rows of the environment and the team before it reads them. The changes that depend on there being no instances (an engine's namespace, deactivating a team) lock the same rows `FOR UPDATE`, so neither can overlook the other. A create or update also takes the advisory lock `nanaki:versions` in shared mode before it reads the version, for the same reason (§14.9.1, `image`). To rule out deadlocks, every request takes what it needs in this order: Dragonfly licence (§13.10), versions, instance, environment, team.

**Which statuses allow which action.** Checked by the handlers and reflected in `permissions`. Anything else returns `409 invalid_state`.

| Instance status | `PUT` (update) | `POST …/delete` | Operations |
|---|---|---|---|
| `requested` | No. Cancel the pending change request and submit again. | No. Cancel the pending change request instead. | No (nothing exists yet) |
| `provisioning`, `ready`, `updating`, `degraded`, `failed` | Yes | Yes | Yes, when observed |
| `missing` | Yes | Yes | No |
| `deleting`, `deleted`, `rejected` | No | No | No |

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
    "snapshot": {                        // omit, or null, for no snapshot volume
      "cron": "0 */6 * * *",             // "" = volume without a schedule (snapshot on shutdown only)
      "storageGb": null                  // null or omitted = derived default (§6.6)
    },
    "tieringStorageGb": null             // null or omitted = tiering off
  },
  "reason": ""                           // optional note shown on the change request and PR
}
```

The server builds the InstanceSpec: it resolves names from IDs, derives `redis.storageGb` or the snapshot volume size (§6.6), and runs `instancespec.Validate`. It then checks name availability (`409 name_taken`), the Dragonfly licence budget (§13.10), and creates the instance and change request (§3.4.1).

Update body. All properties are optional and follow the omitted-versus-null rule of §14.1:

```jsonc
{
  "version": "8.12.2", "memoryMb": 8192, "replicas": 5, "tls": true,
  "config": {"maxmemory-policy": "allkeys-lfu"},   // replaces the whole map; {} clears it; omitted leaves it unchanged
  "teamId": "…", "costCenterId": "…",
  "dragonfly": {
    "shards": 8,
    "snapshotCron": "0 3 * * *"          // "" pauses the schedule and keeps the volume; omitted leaves it unchanged.
                                         // Rejected (immutable_field) when the instance has no snapshot volume.
  },
  "allowDowngrade": false,              // admin only
  "renderAgain": false,                 // admin only: write the manifests anew even if nothing else changes
  "overwriteManualEdits": false,        // required true when manifestDrift
  "acknowledgeTlsChange": false,        // required true when tls changes
  "acknowledgeDataLoss": false,         // required true when data_loss is among the consequences
  "reason": ""
}
```

No property of the update body is clearable with `null`; sending `null` is a `400`.

Giving an instance to another team (`teamId`) additionally needs `instance.create` for that team: nobody can hand over an instance to people for whom they could not create one. `allowDowngrade` from somebody who is not an administrator is ignored, so the answer is the `validation_failed` of a downgrade. `overwriteManualEdits` on an instance with `manifestDrift` is a change by itself, even if no field changes: it restores the file.

A request is checked in this order: existence and visibility (`404`), permission (`403`, or `404` for a target team that the caller may not see; audited as `denied`), managed (`422 not_managed`), status (`409 invalid_state`), another change in progress (`409 change_in_progress`), `If-Match` (`428`, then `412`), hand edits (`409 manifest_drift`), and the values.

Update outcomes: `409 change_in_progress` if a change request is awaiting merge; `409 manifest_drift`; `409 invalid_state` (status table above); `412`; `422 not_managed`; `422 validation_failed`; an update that changes nothing returns `200` with the unchanged instance and no change request.

With `renderAgain`, such an update is a change request all the same. New settings of an environment (§6.12), such as network policies, reach an existing instance only when its manifests are written; without this, an administrator would have to change something else about it. It is ignored if the caller is not an administrator.

`derived` in both validate responses (used by the form's summary panel and by the edit dialog):

```jsonc
{"cpuMillis": 4000, "memoryMb": 8192, "maxMemoryMb": 6553, "storageGbPerPod": 16, "tieringStorageGbPerPod": null,
 "totalPods": 2, "proxyPods": 0, "vcpus": 8, "mergePolicy": "approval", "namespace": "dragonfly",
 "keyVaultSecretName": "nanaki-session-store",   // null when the environment has no Key Vault
 "endpoints": {"primary": "session-store.dragonfly.svc.cluster.local:6379", "readOnly": null},
 "changes": [                                     // update validation only: one entry per consequence
   {"code": "rolling_restart", "message": "Pods will be replaced one at a time."},
   {"code": "storage_expansion", "message": "Storage will be expanded from 8 GiB to 16 GiB per pod."}
 ]}
```

`changes` is computed by the server because only the server knows the inputs (the storage factor, for instance, is not exposed to clients). Codes: `rolling_restart`, `storage_expansion`, `tls_protocol_change`, `manual_edits_overwritten`, `downtime_single_replica`, `ownership_restart`, `settings_applied`, `data_loss`.

**`data_loss`.** A Dragonfly instance with one pod and no snapshot volume has its data only in the memory of that pod. Everything that replaces the pod deletes all of it: any change but a second replica, also of the team only, and, depending on what is new, applying the settings of the environment or overwriting manual edits. That must not look like a short interruption. The `PUT` insists on `acknowledgeDataLoss` (`422` for that field), the forms and the CLI ask for it separately, and the restart in the web application and the CLI says the same.

**Change requests carry their consequences** (`consequences`, for updates), computed from `spec_before`, `spec_after` and `overwrite_manual_edits`. Whoever approves has not seen the form: the page of the change request, the dialog to approve it, `nanaki change get` and the description of the pull request show them. The audit entry `instance.update` has `overwritesManualEdits` and `losesData`.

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
    "cpuCoresUsed": [...], "maxReplicationLagBytes": [...], "maxReplicationLagBytesMax": [...],
    "connectedReplicas": [...],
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

`params` by kind: `flush` → `{"db": <0 to 15>}` or `{}` for all databases; `diagnostic` → `{"diagnostic": "<kind>", "pod": "<optional>", …kind-specific (count, event, container, tailLines, previous)}`; others `{}`.

### 14.7 Change requests

`ChangeRequest`:

```jsonc
{
  "id": "…", "instance": {"id": "…", "name": "orders-cache", "engine": "redis"},
  "type": "update", "source": "portal", "mergePolicy": "approval",
  "status": "awaiting_approval",                // pending | pr_open | awaiting_approval | merged | applied | declined | cancelled | failed | superseded
  "pendingAction": null,                        // "cancel" | "reject" while the worker has not yet carried it out (§13.6.6)
  "requestedBy": {"id": "…", "email": "…", "name": "…"}, "reason": "",
  "diff": [{"field": "memoryMb", "from": 4096, "to": 8192}],     // for create: every field with from = null; empty for delete
  "consequences": [{"code": "rolling_restart", "message": "Pods will be replaced one at a time."}], // of an update (above); else empty
  "specBefore": { /* InstanceSpec or null */ }, "specAfter": { /* InstanceSpec or null */ },
  "pullRequest": {"id": 412, "url": "https://bitbucket.example.com/projects/OPS/repos/fleet/pull-requests/412"}, // or null
  "approval": {"source": "portal", "by": "admin@example.com", "at": "…"},   // or null; "bitbucket": by is the slug, at the time of the merge
  "mergeBlockedReason": null, "error": null,
  "applyDelayed": false,                        // merged for longer than gitops.applyWarningAfter without evidence
  "permissions": {"approve": true, "reject": true, "cancel": true, "retry": false},
  "createdAt": "…", "updatedAt": "…", "mergedAt": null, "appliedAt": null
}
```

| Method and path | Description |
|---|---|
| `GET /change-requests` | Paged. Filters: `status` (repeatable), `instanceId`, `teamId`, `environmentId`, `requestedByMe` (bool), `needsApproval` (bool). Sort: `-createdAt` (default). `needsApproval=true` returns exactly the change requests **the caller could approve right now**: status `awaiting_approval`, not yet approved, no pending action, and, unless `allowSelfApproval`, not requested by the caller. The navigation badge counts this list, so it never shows items the user cannot act on. |
| `GET /change-requests/{id}` | One change request. |
| `POST /change-requests/{id}/approve` | Admin. Body `{"comment": ""}`. `200` with the change request, which is still `awaiting_approval` with `approval` set; the worker merges it moments later (§13.6.6). `409 invalid_state` unless it is `awaiting_approval` and not already approved. |
| `POST /change-requests/{id}/reject` | Admin. Body `{"comment": "<required>"}`. `200` with `pendingAction: "reject"`; it becomes `declined` when the worker has declined the pull request. |
| `POST /change-requests/{id}/cancel` | Requester, team owner or admin; only before merge. `200`: already `cancelled` if nothing had been pushed yet, otherwise `pendingAction: "cancel"`. |
| `POST /change-requests/{id}/retry` | For a `failed` change request, by a member of the owning team (`change.retry`). Creates a **new** change request of the same type against current state and returns it with `202`. For a `create` it submits a **new instance** with `specAfter`, because the old one is `rejected`. For an `update` it submits only what the failed request was going to change, on top of the current spec; re-submitting `specAfter` as a whole would revert what others have changed since. For a `delete` it submits a new delete. Everything is validated again, the TLS acknowledgement carries over, a downgrade needs an administrator, and another team needs what the `PUT` needs. It fails with `409 name_taken` if a failed create's name has since been taken, with `409 change_in_progress` if the instance already has a change request awaiting merge, and with `409 invalid_state` if the change request has not failed, if the instance's status no longer allows the action (§14.4), or if nothing is left to change. |

`permissions` combines what the caller may do (§13.4) with what the status allows now. Who may not see an instance gets `404` for its change requests.

Approve, reject and cancel never wait for Bitbucket and never return `502`: they record the decision and return (§13.6.6). Clients follow the outcome through the event stream or by re-reading the change request.

### 14.8 Teams

| Method and path | Auth | Description |
|---|---|---|
| `GET /teams` | any | Teams the caller belongs to; admins get all (`?all=true` is implied for admins). Each: `id`, `slug`, `name`, `defaultCostCenter`, `active`, `memberCount`, `instanceCount`, `myRole`. |
| `POST /teams` | admin | Body `{"slug", "name", "defaultCostCenterId"}`. |
| `GET /teams/{id}` | member | Team with `members: [{"userId", "email", "name", "role", "pending"}]`. `pending` is true for a user who has never logged in. |
| `PATCH /teams/{id}` | admin | `name`, `defaultCostCenterId`, `active`. The slug is immutable (it is a pod label). |
| `POST /teams/{id}/members` | owner, admin | Body `{"email", "role"}`. Creates a placeholder user if the e-mail is unknown (§13.3.3). Idempotent. |
| `PATCH /teams/{id}/members/{userId}` | owner, admin | Body `{"role"}`. |
| `DELETE /teams/{id}/members/{userId}` | owner, admin | A team's last owner can be removed only by an admin (`409 invalid_state` otherwise). The same goes for making them a member. |

A team with live instances cannot be deactivated (`409 invalid_state`). A new `defaultCostCenterId` must be an active cost center; one that the team already has may be retired.

### 14.9 Administration

All under `/admin`, all require platform admin.

| Resource | Endpoints | Notes |
|---|---|---|
| Clusters | `GET /admin/clusters`, `POST`, `GET /{id}`, `PATCH /{id}`, `DELETE /{id}` | Includes connection state, agent and Kubernetes versions, capabilities, instance counts. Delete is refused while the cluster has an environment or live managed instances. |
| Cluster tokens | `GET /admin/clusters/{id}/tokens`, `POST`, `DELETE /{tokenId}` | `POST` body `{"description"}`; the response is the **only** time `token` is returned. `DELETE` revokes. |
| Environments | `GET /admin/environments`, `POST`, `GET /{id}`, `PUT /{id}` | Full `settings` document (§6.12), validated server-side. `PUT` needs `If-Match` with the `etag` of the environment that the change is based on (`428` without it, `412` if somebody has changed the environment since): `settings` is replaced as a whole, so a form that was open meanwhile would undo the other change, for example that production needs approval. `portal catalog import` does not check this. An environment cannot be deleted, only set inactive (existing instances keep working; new provisioning is blocked). |
| Versions | `GET /admin/versions`, `POST`, `PATCH /{id}` | Includes `image` and `countsTowardVcpuLimit`. Versions are never deleted; set `disabled`. Setting `isDefault` clears it on the engine's other versions in the same transaction. |
| Cost centers | `GET /admin/cost-centers`, `POST`, `PATCH /{id}` | Code is immutable. |
| Config keys | `GET /admin/config-keys`, `POST`, `PATCH /{id}` | A key on the hard deny-list (§6.8) is rejected with `422`. |
| Users | `GET /admin/users`, `PATCH /admin/users/{id}` | `PATCH` body `{"isAdmin"}`. An admin cannot remove their own admin flag. |
| Audit | `GET /admin/audit` | Paged. Filters: `actor` (e-mail substring), `action`, `targetType`, `instanceId`, `teamId`, `outcome`, `from` (inclusive), `to` (exclusive). `action` and `targetType` must match exactly. |
| Fleet repo | `GET /admin/gitops/status` | `{"provider", "repository", "branch", "head", "indexedCommit", "indexedAt", "lastError", "lastSuccessfulPushAt", "webhookEnabled", "lastWebhookAt", "lastVetoReason", "lastVetoAt"}` and the unresolved indexer `warnings`. Everything comes from the `git_state` row (§13.5) and the configuration. `branch` is empty for the default branch; `head` is the last commit that the indexer has seen, `indexedCommit` the one that is completely indexed. |
| Fleet repo | `POST /admin/gitops/reindex`, `POST /admin/gitops/warnings/{id}/resolve` | `202`: the indexer reads every file as soon as it can. Resolving a warning only dismisses it (`204`, also if it was resolved already): it comes back if the file is read again and still is not in order. |
| Dragonfly licence | `GET /admin/dragonfly-license` | §13.10. |

#### 14.9.1 Admin resource fields

The table above lists the endpoints; this one fixes their contracts. "Create" marks properties required when creating. "Mutable" says whether `PATCH`/`PUT` may change the property afterwards; sending a different value for an immutable property is `422 validation_failed` with field code `immutable_field`. The update bodies in the contract therefore accept the immutable properties of this table; the strict bodies elsewhere answer an unknown or immutable property with 400. Every list uses the envelope of §14.1.

| Resource | Property | Create | Mutable | Notes |
|---|---|---|---|---|
| Cluster | `name` | required | no | DNS label; it is the fleet repo directory name and the Agent's `clusterName` |
| | `displayName` | required | yes | |
| | `description` | optional | yes | |
| | `connected`, `lastHeartbeatAt`, `connectedAt`, `disconnectedAt`, `agentVersion`, `kubernetesVersion`, `capabilities`, `instanceCounts`, `warnings` | read-only | | `warnings` includes `namespace_not_watched` for each enabled engine whose namespace the Agent does not watch (§13.7.2). `capabilities` is null until an Agent has connected. Sort: `name`. Filter: `connected`. |
| Cluster token | `description` | required | no | A token is `nnk_` and 32 random bytes in base64url; the database has its SHA-256. Response to create: `{"id", "token", "createdAt"}`; `token` appears only here. List items: `id`, `description`, `createdBy`, `createdAt`, `lastUsedAt`, `revokedAt` |
| Environment | `name` | required | no | It is a pod label value and part of the fleet repo history |
| | `clusterId` | required | no | A cluster backs at most one environment (`409 invalid_state` if taken) |
| | `displayName`, `active`, `sortOrder` | required, optional, optional | yes | Sort: `sortOrder`, then `name` |
| | `etag` | read-only | | Changes with every change of the environment |
| | `settings` | required | yes, with two exceptions | Validated as a whole against §6.12. **`settings.redis.namespace` and `settings.dragonfly.namespace` cannot change while the environment has a live managed instance of that engine in another namespace than the new one** (`409 invalid_state`): existing instances would be left behind in the old namespace while the Portal rendered them into the new one. All other settings may change at any time and apply to future renders only; values that Kubernetes treats as immutable for an existing instance (storage classes) are pinned in each instance's InstanceSpec at creation and are not re-read (§6.4) |
| Version | `engine`, `version` | required | no | `version` is a semantic version without `v` and without build metadata |
| | `image` | required | while unused | Immutable while a live managed instance or an open change request has the version: changing it would silently alter what those instances run on their next render, so add a new version instead. Before that it can change, so that a company that mirrors images can correct the versions the migrations insert |
| | `status`, `isDefault`, `notes`, `licenseNote`, `countsTowardVcpuLimit` | optional | yes | Only an `active` version can be the default. Sort: `engine`, then version descending (semantic) |
| Cost center | `code` | required | no | Pod label value |
| | `name`, `active` | required, optional | yes | |
| Config key | `engine`, `key`, `valueType` | required | no | Rejected if on the hard deny-list (§6.8) |
| | `enumValues`, `min`, `max`, `pattern`, `description`, `status` | by type | yes | `enumValues` only and always for `enum`, `min` and `max` only for `int`, `pattern` only for `string`. `bool` is only for Dragonfly (§6.8). `status` is `active` or `disabled`. Tightening a constraint does not invalidate values already in use (rule V8) |
| User | `isAdmin` | n/a | yes | List items: `id`, `email`, `name`, `isAdmin`, `pending` (never signed in), `lastLoginAt`, `teamCount`. Filter: `q` (e-mail or name substring), `isAdmin`. Users are created by signing in or by being added to a team, never through this API |
| Audit entry | all | read-only | | `id`, `at`, `actor {id, email}`, `action`, `targetType`, `targetId`, `targetName`, `instanceId`, `teamId`, `clusterId`, `outcome`, `details`, `requestId`, `sourceIp`. Sort: `-at` only |

### 14.10 Event stream

`GET /api/v1/events` (§13.13). Each message:

```
event: instance.updated
data: {"id":"0195f2c4-79ff-7d21-8a44-51b7e0c3d210"}
```

`resync` has an empty `id`. Lines that begin with a colon are comments. The stream answers `401` like every other request.

---

## 15. Portal frontend

### 15.1 Stack and build

React 19 + TypeScript 6 + Vite 8 + MUI 9 (PROJECT.md style items 1 to 3), with the versions pinned in §5.3.

- `web/` is a standalone npm project. `npm run dev` starts Vite on port 5173 with a proxy for `/api`, `/auth` and `/webhooks` to `http://localhost:8080`, so cookies are same-origin in development.
- `npm run build` runs `tsc --noEmit` then `vite build` into `web/dist`, which the Portal binary embeds (§13.15). `assetsInlineLimit` is 0: Vite would otherwise put small fonts into `data:` URLs, which the Content-Security-Policy forbids.
- `npm run generate` runs `@hey-api/openapi-ts` against `../api/openapi/portal.yaml` into `src/api/generated/`. Generated code is committed and checked by `make verify-generate`.
- TypeScript: `strict`, `noUncheckedIndexedAccess`, `exactOptionalPropertyTypes`, `verbatimModuleSyntax`. Path alias `@/*` → `src/*` (`resolve.tsconfigPaths` in Vite).

### 15.2 Project structure

```
web/src/
├── main.tsx                     Fonts, API client, App and Router
├── app/
│   ├── App.tsx                  Providers that every page needs: Theme, ErrorBoundary, QueryClient, Notifier
│   ├── SignedInApp.tsx          Session, EventStream and AppShell: around every page but /signed-out
│   ├── router.tsx               Route table, lazy route modules
│   ├── AppShell.tsx             Top bar, navigation drawer, <Outlet/>; with Navigation.tsx, UserMenu.tsx, ...
│   ├── queryClient.ts           TanStack Query defaults
│   ├── theme/                   theme.ts, palettes.ts, ColorModeToggle.tsx
│   ├── session/                 SessionProvider.tsx, useSession.ts, RequireAdmin.tsx, login.ts, logout.ts,
│   │                            leavePage.ts, SignedOutPage.tsx
│   ├── events/                  EventStreamProvider.tsx, followEvents.ts (the stream), invalidation.ts
│   │                            (which event makes which queries outdated)
│   └── errors/                  ErrorBoundary.tsx, RouteErrorPage.tsx, NotFoundPage.tsx
├── api/
│   ├── generated/               @hey-api/openapi-ts output (never edited by hand)
│   ├── client.ts                Fetch configuration: credentials, CSRF header, error mapping
│   ├── ApiError.ts              Every request that fails throws one
│   ├── queryKeys.ts             Central query-key factory
│   ├── eventStream.ts           Whether the Portal reports changes at the moment
│   ├── catalogQueries.ts        What can be chosen from, for useQuery and useQueries
│   └── hooks/                   useEnvironments.ts, useTeams.ts, useCapabilities.ts: queries that several
│                                features need
├── features/
│   ├── instances/
│   │   ├── list/                InstancesPage.tsx, InstancesTable.tsx, InstanceFilters.tsx, NoInstances.tsx,
│   │   │                        listView.ts (what the address says about the list)
│   │   ├── form/                What provisioning and editing share: instanceValues.ts (the values, and the
│   │   │                        requests made of them), instanceSchema.ts, fitValues.ts, serverErrors.ts,
│   │   │                        useValidation.ts, SizingFields.tsx, DurabilityFields.tsx,
│   │   │                        SecurityFields.tsx, OwnerFields.tsx, ConfigEditor.tsx, ...
│   │   ├── provision/           ProvisionPage.tsx, ProvisionForm.tsx, EnginePicker.tsx, BasicsFields.tsx,
│   │   │                        ProvisionSummary.tsx
│   │   ├── detail/              InstanceDetailPage.tsx, InstanceHeader.tsx, tabs/{Overview,Metrics,Diagnostics,
│   │   │                        Configuration,Activity}Tab.tsx, InstanceBanners.tsx, StatusCard.tsx,
│   │   │                        ProvisioningCard.tsx, ConnectionCard.tsx, CredentialsCard.tsx,
│   │   │                        ResourcesCard.tsx, TopologyCard.tsx, InstanceMenu.tsx,
│   │   │                        DeleteInstanceDialog.tsx, metrics/ (charts.ts, ranges.ts, MetricCard.tsx)
│   │   ├── edit/                EditButton.tsx, EditInstanceDialog.tsx, EditInstanceForm.tsx, Consequences.tsx
│   │   └── hooks/               useInstance.ts, useInstances.ts, useCreation.ts, useInstanceMetrics.ts, ...
│   ├── operations/              OperationActions.tsx (Restart and Flush), RestartDialog.tsx, FlushDialog.tsx,
│   │   │                        RotateDialog.tsx, StartOperationDialog.tsx (what the three share),
│   │   │                        ActiveOperationButton.tsx, OperationDialog.tsx, OperationProgress.tsx,
│   │   │                        hooks/{useStartOperation,useOperation,useDiagnosticHistory}.ts
│   │   └── diagnostics/         Diagnostics.tsx, DiagnosticList.tsx, DiagnosticForm.tsx, diagnosticParams.ts,
│   │                            DiagnosticOutcome.tsx, HistoryDrawer.tsx, {Info,Slowlog,Latency,Memory,
│   │                            Clients,Config,Sentinel,Ping,Events,Logs}View.tsx
│   ├── changes/                 ChangeRequestsPage.tsx, ChangeRequestPage.tsx, SpecDiff.tsx, ApprovalActions.tsx,
│   │                            changesView.ts (what the address says about the list), changeSteps.ts,
│   │                            ChangeDecision.tsx (approve or reject, for the instance's page)
│   ├── teams/                   TeamsPage.tsx, TeamPage.tsx, TeamDialog.tsx (create and edit), MembersCard.tsx,
│   │                            {AddMember,ChangeRole,RemoveMember}Dialog.tsx
│   └── admin/                   One folder per page: clusters/, versions/, costCenters/, configKeys/, users/,
│       │                        audit/, fleetRepo/, license/, and
│       └── environments/        EnvironmentsPage.tsx, NewEnvironmentPage.tsx, EnvironmentPage.tsx,
│                                EnvironmentForm.tsx (both of them), JsonSettings.tsx, one component per group of
│                                settings, settingsDocument.ts (the document of §6.12), environmentValues.ts (the
│                                same as the form has it), environmentSchema.ts, defaultSettings.json
├── components/                  Shared presentational components (15.5)
│   └── form/                    The fields and dialogs of all forms (15.9)
├── lib/                         format.ts, cron.ts, time.ts, addressParams.ts, useAddress.ts, useDialog.ts,
│                                fieldRules.ts, changedFields.ts, personName.ts, ...
└── test/                        setup.ts, server.ts (MSW), handlers/, renderWithProviders.tsx, record.ts (what a
                                 form sends), FakeEventSource.ts, fixtures/
```

The browser suite (§15.11) is next to it, in `web/e2e/`.

Conventions:

1. One React component per file; the file is named after the component (`InstancesTable.tsx`). A component with logic has a colocated `InstancesTable.test.tsx`. Hooks are `useThing.ts` with `useThing.test.ts`.
2. Named exports only. Route modules (`*Page.tsx`) are the exception: they default-export for `lazy`. ESLint enforces it.
3. Feature folders do not import from each other except through a feature's `index.ts`. `components/` and `lib/` import from no feature.
4. Components are function components with explicit prop types. No `any`; `unknown` plus narrowing at boundaries.
5. Server state lives only in TanStack Query. Its `networkMode` is `always`: by default, a mutation that is confirmed while the browser is offline waits without a word and is carried out whenever the connection returns, and nobody may still want a flush then. There is no global client-state library; UI state is local, URL state lives in the URL (filters, tabs, ranges).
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
| `success.main` | `#256B2A` | `#81C784` |
| `info.main` | `#01579B` | `#64B5F6` |
| `warning.main` | `#8F4700` | `#FFB74D` |
| `error.main` | `#B71C1C` | `#EF9A9A` |
| `text.primary` | `#14171F` | `#ECEEF2` |
| `text.secondary` | `#565D6B` | `#A4ABB8` |
| `divider` | `rgba(15,17,21,0.10)` | `rgba(255,255,255,0.10)` |
| `chart.first` | `#3D5AFE` | `#6E84F5` |
| `chart.second` | `#00897B` | `#26A69A` |

MUI's own status colours are too light to read as text on white. `theme.test.ts` checks that every colour that is used for text has a contrast of at least 4.5 on both backgrounds. `contrastThreshold` is 4.5 as well, so MUI chooses readable text for filled buttons and alerts. The two chart colours can be told apart with any kind of colour vision; next to every line there is its name, and a limit is a dashed grey line.

- Fonts: `@fontsource-variable/inter` for UI text, `@fontsource-variable/jetbrains-mono` for hosts, ports, commands and code (self-hosted; the CSP forbids external fonts).
- Type scale: page title `h5` 600; card title `subtitle1` 600; body `body2`; table cells `body2`; captions `caption` with `text.secondary`.
- Spacing unit 8 px. Page gutters 24 px (16 px below `md`). Content max width 1440 px.
- Component defaults: `Card` `variant="outlined"`; `Button` `disableElevation`, `textTransform: 'none'`; `TextField` `size="small"`, `variant="outlined"`; `Chip` `size="small"`; `Tooltip` `arrow`; `Dialog` `fullWidth`, `maxWidth="sm"`.
- Colour mode: a toggle in the top bar using `useColorScheme()`, default `system`. To avoid a flash of the wrong scheme, the scheme class must be on `<html>` before React renders. MUI's `InitColorSchemeScript` does this with an **inline** script, which the Portal's Content-Security-Policy forbids (§13.15). Nanaki instead ships `web/public/init-color-scheme.js`, loaded synchronously from `<head>` with `<script src="/init-color-scheme.js"></script>`. It reads the mode MUI stores in `localStorage` (key `mui-mode`), falls back to `prefers-color-scheme`, and sets the `light` or `dark` class on `document.documentElement`, matching `colorSchemeSelector: 'class'`. A component test asserts that `index.html` contains no inline `<script>` and no inline event handler.

**Status colours** (one mapping in `components/statuses.ts`, which `StatusChip` uses everywhere):

| Instance status | Colour | Icon |
|---|---|---|
| `ready` | success | check circle |
| `requested`, `provisioning`, `updating`, `deleting` | info | progress spinner |
| `degraded`, `missing` | warning | warning |
| `failed`, `rejected` | error | error |
| `deleted` | default | block |

Change requests: `pending`, `pr_open`, `merged` ("Being applied") info; `awaiting_approval` warning; `applied` success; `declined`, `failed` error; `cancelled`, `superseded` default. Operations: `queued`, `dispatched`, `running` info; `succeeded` success; `failed`, `timed_out` error.

Status is never conveyed by colour alone: every chip has an icon and a text label.

### 15.4 Routes

Every route except `/signed-out` requires a session. `SessionProvider` wraps those routes and calls `GET /api/v1/me`; on `401` it redirects the browser to `/auth/login?returnTo=<current path and query>`. It fetches the session again whenever the user returns to the tab: after a login in another tab, this one needs the new CSRF token, and if somebody else has signed in there, the page reloads. Whoever returns to the application with the browser's back button after a login or logout gets a fresh page, not the one the browser remembers (`leavePage.ts`). `/signed-out` sits outside the provider so that arriving there after logout does not immediately start a new login.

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
| `/admin/environments`, `/admin/environments/new`, `/admin/environments/:id` | Environments. `new?cluster=<id>` begins with that cluster | admin |
| `/admin/versions`, `/admin/cost-centers`, `/admin/config-keys`, `/admin/users` | Catalog and users | admin |
| `/admin/audit` | Audit log | admin |
| `/admin/fleet-repo` | GitOps status and indexer warnings | admin |
| `/admin/license` | Dragonfly licence usage | admin |
| `/signed-out` | "You have signed out", with a "Sign in" button. Rendered **outside** `SessionProvider`: it makes no API call and needs no session (§13.3.1) | public |
| `*` | Not found | |

Navigation drawer (permanent ≥ `lg`, temporary below): **Instances**, **Changes** (badge: count needing the caller's approval, admins only), **Teams**; an **Administration** group visible to admins. Top bar: product name, global "Provision" button, colour-mode toggle, user menu (name, e-mail, sign out).

### 15.5 Shared components

| Component | Purpose |
|---|---|
| `PageHeader` | Title, optional breadcrumbs, right-aligned actions |
| `StatusChip` | The status of anything: instances, change requests and operations (15.3), catalog entries, tokens, the connection of a cluster, and the outcome in the audit log |
| `EngineIcon`, `EngineLabel` | Redis and Dragonfly marks with accessible names |
| `ManagedBadge` | "Unmanaged" outlined chip with an explanatory tooltip |
| `StaleBadge` | Shown when `stale` is true, which means the instance's cluster is not connected: "Cluster disconnected since <cluster.disconnectedAt>; showing last known state". It is never derived from `observedAt`, which legitimately grows old on a healthy, unchanging instance (§6.9) |
| `CopyField` | Read-only monospace value with a copy button and "Copied" feedback. Long values wrap, so that the port of an address is always visible |
| `SecretField` | Masked value with reveal, copy and auto-hide after 30 seconds |
| `CopyButton` | Copies a text, for `CopyField`, `SecretField` and `CodeBlock` |
| `ConfirmDialog` | Simple confirmation. It cannot be closed or confirmed twice while the action is running |
| `TypedConfirmDialog` | Confirmation of something serious: the action button is enabled only when the user types the instance name |
| `ConfirmRequestDialog` | One of the two around a single request. It closes when the request has succeeded, and stays open to say why it failed |
| `FormDialog` | Creates or changes something with a form (15.9) |
| `DetailCard` | A titled part of a detail page |
| `KeyValueGrid` | Definition-list layout for detail cards |
| `EnvironmentChip` | The environment's display name; production is filled and says "PROD" |
| `SearchField`, `SelectField`, `StatusFilter` | Filters above a table: a text that is passed on 300 ms after the last key, one of several values or "All", and any number of statuses |
| `ProgressSteps` | What has happened, what is happening and what is still to come, each with its time: for provisioning and for change requests |
| `RelativeTime` | "3 minutes ago" with the absolute UTC time in a tooltip |
| `EmptyState` | Icon, message and optional call to action |
| `ErrorState` | What went wrong and a "Try again" button. For a 5xx it includes the request ID |
| `QueryBoundary` | Renders loading skeleton, error state with retry, or children for a query. If a refresh fails, it keeps showing what was loaded before, unless the answer is 403 or 404 |
| `LoadingPage` | Fills the window until the session is known |
| `CodeBlock` | Monospace block with copy, optional wrapping. Prose, such as what the doctors of Redis write, is wrapped from the start |
| `DataTable` | Thin wrapper over the community `DataGrid` configured for server-side pagination and sorting. The grid must get the same `sortModel` object until the order changes: it goes to the first page for every new one, which would happen at every live update |
| `PagedTable` | A `DataTable` with the page of a list that a query returns, its loading and its errors |
| `PlainTable` | A short table that is there as a whole, such as the members of a team |
| `TimeSeriesChart` | Wrapper over MUI X `LineChart` with shared axis formatting, null gaps and a common tooltip. An axis for bytes has its lines at powers of two, one for a number of things at whole numbers. A measurement without neighbours is a dot, because a line needs two points. Times are in UTC, like everywhere in the UI, and a range longer than a day has one label per day |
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
- **Address**: `q`, `engine`, `environment` and `team` (IDs), `status` (repeated), `unmanaged=hide`, `deleted=show`, `sort`, `page`, `pageSize`; whatever is as usual is left out, and what makes no sense is ignored. Changing a filter goes to the first page and replaces the entry in the browser's history, so that the back button leads out of the list. "Show deleted" also shows instances whose creation was rejected, and only then can those statuses be chosen.
- An instance on a cluster without an environment shows the name of the cluster in the Environment column.

#### 15.7.2 Provision (`/instances/new`)

A single page with the form on the left (8 of 12 columns) and a sticky summary on the right (4 columns).

1. **Engine**: two selectable cards, Redis ("Sentinel high availability, primary on 6379, read replicas on 6380") and Dragonfly ("Multi-threaded, Redis-compatible"). `?engine=` preselects.
2. **Basics**: Name (helper text states the rules; validated on blur and by the server), Environment (select; preselected when there is exactly one; production is marked with "PROD"; without the chosen engine it cannot be chosen; shows the merge policy as helper text: "Changes are applied automatically" or "Changes need approval by Platform Engineering"), Team (select of the caller's teams; preselected when there is exactly one), Cost Center (select; follows the team's default until the user chooses another).
3. **Sizing**: Version (select; default preselected; deprecated versions are not offered; `licenseNote` shown as helper text), Memory (numeric input in MiB with bounds and step from the environment, and a slider that goes through the usual amounts, which are powers of two and the middle between them: on a linear one, all but the largest would be next to each other), Replicas (toggle button group of the environment's allowed values). Dragonfly also: Shards (numeric stepper 1 to `maxShards`; helper text "CPU cores and threads per pod"; an inline error when memory is below the per-shard minimum).
4. **Durability** (Dragonfly only):
   - **Snapshots** switch. Off: no snapshot volume; helper text "Snapshots cannot be enabled later without recreating the instance". On: the instance gets a snapshot volume, and two more fields appear.
   - *Schedule* (shown when Snapshots is on): presets "On shutdown only" (no schedule; the default), Hourly, Every 6 hours, Daily at 03:00, and Custom (a text field for a cron expression with a human-readable preview such as "Every 6 hours"). "On shutdown only" sends `cron: ""`: the volume exists, Dragonfly saves when a pod stops and loads when it starts, and a schedule can be added later.
   - *Snapshot storage (GiB)* (shown when Snapshots is on): empty, with the derived default from the validate response as its placeholder; helper text "Leave it empty for 2 GiB. Cannot be changed later". It is sent only if the user enters something. A prefilled number would no longer fit once the memory is changed.
   - **Tiering** switch (shown only when the environment enables it) with a Tiering storage (GiB) field that works the same way and defaults to four times memory, within the environment's limit.
5. **Security**: TLS switch (disabled with an explanation when the environment has no issuer). Read-only note: "A password is generated automatically" and, when the validate response has `derived.keyVaultSecretName`, "and published to Azure Key Vault as `<that name>`". The name comes from the server; the form does not know the environment's prefix.
6. **Advanced configuration** (collapsed): `ConfigEditor`, a list of rows, each a key chosen from the allow-list (autocomplete with descriptions) and a typed value control (select for enum, switch for bool, number field with min and max for int, text field with pattern for string). A key can be added once.
7. **Reason** (optional multi-line text): "Shown to reviewers".

**Summary panel**: derived values from `POST /instances/validate` (debounced 400 ms after any change): pods, CPU, memory per pod, `maxmemory` (Redis), storage per pod, total footprint (pods × resources), the endpoints clients will use, and what happens next ("A pull request will be opened and merged automatically" or "…and must be approved before it is applied"). Warnings from the server appear here.

Choosing another engine or environment keeps what is still possible and replaces the rest: version, memory, replicas, shards, TLS and tiering. Settings that the other engine does not know are dropped.

A field shows its error once the user has left it or has submitted the form, not while they are entering it for the first time.

**Submit** ("Provision instance") is disabled while the last validation reports errors. On `202`, navigate to the instance detail page, where the provisioning timeline is visible. Field errors from the server are mapped onto fields by their `field` path; errors without a matching field appear in an alert above the button.

#### 15.7.3 Instance detail (`/instances/:id`)

**Header**: engine icon, name, `StatusChip`, `StaleBadge`, environment chip, team, `ManagedBadge`. Actions on the right, each shown only when `permissions` allows: **Restart**, **Flush**, **Edit** (managed), overflow menu ("More actions") with **Rotate password** (managed), **Assign team** (unmanaged, platform admins), **Apply environment settings** (managed, platform admins: sends `renderAgain`, §14.4, after a confirmation), **Open in Grafana** (when linked), **Delete** (managed). Edit, Apply environment settings and Delete are disabled, and say why, while another change is not merged: until then the server refuses a second one (§14.4).

While a restart, flush or rotation is in progress, the other two are disabled as well: the Portal would refuse them (§6.11).

**Banners** (below the header, most important first, at most two shown):

- Open change request: its type and status, a link to it, the PR link, and for admins the Approve/Reject buttons.
- `manifestDrift`: "This instance's manifest was edited outside Nanaki. The next change made here will overwrite those edits."
- Rollout stalled: the stall message.
- `missing`: "The resource is in Git but not in the cluster. Argo CD should recreate it."
- Password rotation grace period: "The previous password stops working after <time>."

**Tabs** (`?tab=`; Overview if there is none)

*Overview*
- **Status card**: status, message, conditions (each with status icon, reason, message, relative transition time), observed-at time.
- **Provisioning timeline** (shown while `firstReadyAt` is null): steps Requested → Pull request opened → Approved (approval environments) → Merged → Synced to the cluster → Pods started → Ready, each with a state and, where one is recorded, a time. They come from the change request that created the instance (the oldest one) and the instance itself. A manifest that was added in Git begins with "Added to the fleet repository" instead of the first four. A later step proves the earlier ones, because the Agent may report the instance before the Portal has seen the merge. The current step says why it takes long or has failed. Unmanaged instances have no timeline: they were there before.
- **Connection card**: primary endpoint and (Redis) read-only endpoint as `CopyField`s; TLS state with certificate expiry and a "Download CA certificate" button when `caPem` is present; Key Vault secret name and sync state; a ready-to-paste `redis-cli` command (with `--askpass`, because a password on the command line would stay in the shell's history, and `--cacert` with the name of the downloaded file) and a connection URL template with the password shown as `<password>`. Unmanaged redis-ha releases also show the Sentinel address and the master group, and only those if they have no HAProxy.
- **Credentials card**: `SecretField` for the password. "Reveal" calls the reveal endpoint, holds the value in component state only (never in the query cache), and clears it after 30 seconds or on unmount. Text: "Reveals are recorded in the audit log." Shows password version and last rotation time.
- **Topology card**: a table of pods grouped by component: name, role chip (master highlighted), ready, restarts, node, age, up-to-date, waiting reason. During a rollout a progress line shows the current step.
- **Resources card**: version, memory per pod, replicas, storage, shards, snapshot schedule and tiering (Dragonfly), and where the instance belongs: cluster, namespace, cost center. `maxmemory` is not shown: it depends on the environment's settings, which the API does not return with an instance.

*Metrics*
- Range toggle (1h, 6h, 24h, 7d; `range` in the URL). Auto-refresh every 30 seconds for 1h, every 5 minutes otherwise.
- A responsive grid of `TimeSeriesChart`s: Memory (used, RSS, limit line), Operations per second, Connected clients, Hit rate (%), Keys, Evictions and expirations per second, Network in/out, CPU cores used, Replication lag (bytes), Rejected connections per second. Gaps are shown as gaps. Unreachability is shown by a dedicated **Availability** chart at the top of the grid: a step line of the `reachable` series (0 to 100 %) on the same time axis. The community `LineChart` has no built-in shaded reference area, and a separate chart conveys the same information without custom SVG overlays.
- "Open in Grafana" when linked. Empty state for instances with no samples yet. Only complete steps are shown (§13.9), so for a long range it says how long a new instance is missing.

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
- What an instance, a memory report or a configuration says is sorted by name: the Portal's database (`jsonb`) does not keep the order of the server.
- The URL names the diagnostic and the operation whose result is shown (`diagnostic`, `operation`), so a result survives a reload and can be sent to a colleague. Results are kept for the session in the query cache keyed by operation ID; a "History" drawer lists the latest 50 diagnostics of the instance, no matter who has run them.

*Configuration* (managed only; for unmanaged instances the tab explains that the instance is read-only here and where its definition lives if known)
- Read-only rendering of the desired spec, grouped as in the provision form, with an **Edit** button opening `EditInstanceDialog`.
- `EditInstanceDialog`: the provision form's Sizing, Durability, Security, Advanced and Reason sections plus Team and Cost Center, prefilled; what cannot be changed is shown as text or disabled, with the reason (§6.7). Only newer versions are offered; a downgrade is possible only through the API. What the instance has stays selectable even if the catalog no longer offers it, and limits are checked only for what the user changes. The request contains only that, too, so nobody else's change is undone. If the instance changes while the dialog is open, the dialog keeps what the user has entered. A "What will happen" panel lists the consequences returned as `derived.changes` by `POST /instances/{id}/validate`, called (debounced) on every edit: "Pods will be replaced one at a time", "Storage will be expanded from 8 GiB to 16 GiB", "Clients must switch to TLS" (with a required acknowledgement checkbox), "Manual edits will be overwritten" (required checkbox when `manifestDrift`). Submitting is possible only when the server has answered about exactly this change. The consequences are not computed in the browser: they depend on inputs, such as the environment's storage factor, that the client is deliberately not given. Submit sends `PUT` with `If-Match`; on `412` the dialog offers to reload.
- Fleet repo path, and a link to the file in Bitbucket from `links.gitFile` (hidden when null).

*Activity*
- Paged timeline from `/instances/{id}/activity`: icon by type, summary, actor, relative time; change requests and operations link to their detail.

**Dialogs**

| Dialog | Content | Confirmation |
|---|---|---|
| Restart | What will happen for this engine and replica count (rolling, one failover; downtime with one replica; and a warning that all data will be lost if that is a Dragonfly instance without a snapshot volume) | Simple confirm; typed name in production |
| Flush | Scope: all databases, or a database index. Warning that data is permanently removed. | Typed name, always |
| Rotate password | Engine-specific explanation (§8.9). Redis: both passwords work for the grace period, then pods are replaced and the old one stops working; the grace period is best-effort if a pod restarts during it. Dragonfly: immediate cut-over for new connections. Key Vault note. If the instance is mid-rollout, the dialog says the rotation will start when the rollout finishes. | Typed name |
| Assign team | Team and cost center, or nobody. Offers the active teams and suggests the usual cost center of the team. Only the Portal keeps this (`PUT /instances/{id}/assignment`), so nothing happens in the cluster. Without it, only administrators would see an instance that Nanaki does not manage and that has no team label. Without a team, the label of the instance decides again | None |
| Delete | Data and volumes are destroyed; the name becomes available again; in approval environments the delete needs approval. | Typed name |

After confirmation, mutating dialogs switch to `OperationProgress`: status, progress messages as they arrive, elapsed time, and the final result or error with its code. The dialog can be closed while the operation continues; the header shows a small "Restart in progress" indicator linked to it. The indicator is driven by `activeOperation` in the instance detail, so it is still there after a page reload or for a colleague who opens the page.

#### 15.7.4 Change requests (`/changes`, `/changes/:id`)

- List: filters Status, Environment, Team, "Requested by me", and for admins "Needs approval" (default on when the admin has pending items). The address contains the filters: `status`, `environment`, `team`, `mine=only`, `approval=needed`, `sort`, `page`, `pageSize`. An address without any means the default; `approval=any` says that the admin wants to see everything. Columns: Instance, Type, Status, Environment, Requested by, Created, Pull request (external link).
- Detail: header (type, instance link, status); `SpecDiff` (a table of changed fields with before and after; whole spec for create; a destructive warning for delete), and the consequences; the dialog to approve shows them again; the timeline (Requested → Pull request opened → Approved, in approval environments → Merged → Applied; a change that was made in Git has only "Changed in Git" and Applied; one that was declined, cancelled, superseded or has failed ends there); the PR link; `mergeBlockedReason` and `error` in alerts; a warning when `applyDelayed`; `ApprovalActions` (Approve with optional comment; Reject with required comment; Cancel; Retry) according to `permissions`.

#### 15.7.5 Teams

- List of the caller's teams (all teams for admins) with member and instance counts; admins can create a team.
- Team page: details, members table (name, e-mail, role, pending), add member by e-mail with role, change role, remove. Owners and admins see the controls. Only admins edit the team itself. Whoever has never signed in has no name yet; the UI shows their e-mail address instead.
- Whoever takes a role away from themselves is told what they lose. The add dialog refuses somebody who is in the team already, because the API would change their role (§14.8).

#### 15.7.6 Administration

Plain CRUD pages built from the same pieces (table, create/edit dialog, zod-validated form):

- **Clusters**: table with connection state (connected chip, last heartbeat, agent version, Kubernetes version, capabilities), instance counts. Detail: tokens table (description, created, last used, revoked) and "Create token", which shows the token once in a dialog with a copy button, the exact command for the Agent, `kubectl -n nanaki-system create secret generic nanaki-agent-token --from-literal=token=<token>` (namespace, Secret name and key are the `nanaki-cluster` chart's defaults, §19.3), and an explicit "I have stored this token" confirmation before it closes; neither the Escape key nor a click next to it closes it. The token exists only in the state of the component: like a revealed password (§15.8), it goes into no cache. "Delete", which asks for the cluster's name, is offered only while the cluster has no environment and no managed instances. The cluster page also shows the warnings of §14.9.1, for example an engine namespace the Agent does not watch.
- **Environments**: table (name, cluster, merge policy, production). Editor: a structured form covering every field of §6.12 grouped into General, Network policy, TLS, Key Vault, Scheduling, Redis, Dragonfly; plus an "Edit the settings as JSON" toggle for the whole settings document. The fields and the JSON are two views of the same values: whatever is valid JSON of the right shape goes into the form at once, and what is not can neither be saved nor left. Both begin with the defaults of §6.12 in `defaultSettings.json`; a Go test compares that file with the Portal's. While it saves, the form takes no input: it begins again with what was saved, and whatever was entered in between would be lost. If somebody else changes the environment meanwhile, the page says so and offers to load it again. The Portal refuses to save what is based on an older version (§14.9), also if the page has not noticed yet. The limits of an engine that is not offered are hidden and not checked. A notice explains that changes apply to future renders only; "Apply environment settings" on the page of an instance (§15.7.3) renders it again. The two engine namespace fields are read-only while the environment has managed instances of that engine (§14.9.1). The Network policy group recommends setting a monitoring pod selector whenever Dragonfly is enabled, and explains why (§9.4). It warns when network policies are off.
- **Versions**: per engine; status, default, image, licence note, "counts toward vCPU limit".
- **Cost centers**, **Config keys** (with the Dragonfly flag warning of §6.8, which has to be confirmed before a flag is allowed), **Users** (search by name or e-mail; admin toggle with a confirmation, disabled for oneself).
- **Audit**: filterable table; a row expands to show `details` as formatted JSON, the IDs, the request ID and the address of the client, with links to the instance, team and cluster. The address contains the filters: `actor`, `action`, `about` (the target's type), `outcome`, `team`, `instance`, and the days `from` and `until` in UTC, both included. The community grid has no detail rows, so this is a plain MUI table.
- **Fleet repo**: status card from `/admin/gitops/status`, which no event reports, so it is fetched every 30 s, and every 3 s while the Portal reads the whole repository; "Re-index now", indexer warnings with Resolve.
- **Licence**: used and reserved versus limit as a progress bar, and the table of contributing instances.

### 15.8 Data fetching

- **Query keys** come only from `api/queryKeys.ts` (`queryKeys.instances.list(filters)`, `queryKeys.instances.detail(id)`, `queryKeys.changes.detail(id)`, ...).
- **Defaults**: `staleTime` 30 s, `gcTime` 5 min, `retry` once if there was no answer or a 5xx (anything else would only fail again), `refetchOnWindowFocus` true. Catalog queries use `staleTime` 5 min.
- **Live updates**: `EventStreamProvider` opens one `EventSource('/api/v1/events')` for the app. On `instance.updated` it invalidates that instance's detail query and all instance list queries; likewise for `change_request.updated`, `operation.updated`, `cluster.updated`. Because instances show their open change and timelines the latest state of changes and operations, `change_request.updated` also invalidates the instance lists, instance details and timelines, and `operation.updated` the instance details and timelines (the events do not name the instance, but only what is on the screen is fetched). `cluster.updated` also invalidates the instance lists and details, which show whether the cluster is connected. On `resync` or on reconnect it invalidates everything. Events within 500 ms are handled together: one change often causes several, and each would cancel the requests of the one before. While the stream is disconnected, the provider invalidates everything that events keep up to date every 15 s, so that no page has to think of it. **A tab that nobody can see sends no requests:** what has changed is only marked as outdated and fetched when the tab becomes visible. Requests count as a use of the session (§13.13). An `EventSource` reconnects by itself when a stream ends, but gives up for good when the answer is an error (`readyState` is `CLOSED`), for example during an outage. The provider then opens a new one after 5 s, doubling up to 60 s. It cannot see the status, so it fetches `/me` at once: if the session has ended, for example because the user signed out in another tab, that answers `401`, which starts the login.
- **Operations**: after creating one, the UI watches `queryKeys.operations.detail(id)`, refreshed by events, with `GET /operations/{id}?wait=20` as a fallback loop when the stream is down. The answer to the creation goes into the cache, but marked as outdated: a short operation may have ended, and its event may have arrived, before that answer.
- **Metrics** have a key of their own outside `instances`: no event tells about new samples, so they are refreshed by time.
- **Mutations** invalidate the affected keys on success and show a toast. There are no optimistic updates: state changes here are asynchronous and the server is the authority.
- **API client** (`api/client.ts`): `credentials: 'same-origin'`; adds `X-CSRF-Token` from the session context on unsafe methods; turns non-2xx responses into `ApiError { status, code, message, fields, requestId }`, with the code `unreachable` if there was no answer and `unexpected` if it was not one of the Portal's, such as a gateway's error page; on `401` triggers the login redirect once.
- **Secrets**: the reveal response is never placed in a cache. `SecretField` keeps it in its own state for 30 seconds. The mutation that fetches it returns nothing, because TanStack Query remembers the results of mutations too.

### 15.9 Forms and validation

`react-hook-form` with `zod` resolvers. `components/form/` has what all forms share: the fields (`TextInput`, `NumberField`, `ChoiceField`, `SwitchField`, `CheckboxField`), which find their value and their error by name; `useValues` (the form and its current values), `useSubmission` (sends it and maps the errors), `assignErrors` (assigns the API's field errors to fields; what no field can show is listed at the end) and `FormDialog`. A `FormDialog` trims all texts, sends only what the user has changed when it edits something (compared with the values with which it was opened: if somebody else changes another field meanwhile, that change stays), has nothing to save until something has changed, and is closed only by its buttons.

`form/instanceSchema.ts` builds the schema for both forms from the selected environment's bounds and the config-key catalog, mirroring §6.5 so most errors appear instantly. `zod` must run with `jitless: true` (set in `main.tsx`): otherwise it compiles its checks with `new Function`, which the Content-Security-Policy forbids (§13.15). The server remains authoritative: `POST /instances/validate` runs on every debounced change, and its field errors override client results. Error text is rendered next to the field and linked with `aria-describedby`.

### 15.10 Accessibility and responsiveness

- WCAG 2.1 AA: text contrast ≥ 4.5:1 in both colour schemes (checked for the palette in 15.3), visible focus rings, full keyboard operation including dialogs, tabs and the data grid, labelled icon buttons, `aria-live="polite"` for toasts and operation progress.
- Layout targets ≥ 1280 px wide and remains usable down to 768 px: the provision summary moves below the form, detail cards stack, tables scroll horizontally.
- User-visible text is English and lives next to the component that renders it. No internationalisation framework in v1.

### 15.11 Frontend testing

- **Unit and component** (Vitest + Testing Library + MSW): every form (validation, server-error mapping, submit payload), `StatusChip` mapping, `SpecDiff`, `TypedConfirmDialog`, `SecretField` auto-hide, each diagnostics view with fixture results, `EventStreamProvider` invalidation logic.
- **End to end** (Playwright, run by `make test-ui-e2e` against the stack of §20.4): sign in; provision Redis and reach ready; reveal credentials; run a diagnostic; edit memory and see the change request; approve as admin; restart; delete with typed confirmation. The suite switches the environment's `mergePolicy` as it needs it and restores it afterwards. Each run uses an instance name of its own. It also empties the instance, watches a restart from the window of a second user, and waits until the charts have something to show. A second file goes through the administration: a team and its members, a cluster whose token is shown exactly once, an environment in both views, and the audit log.
- `npm run lint` (ESLint flat config with `typescript-eslint` strict type-checked rules, `react-hooks`, `react-refresh`) and `npm run typecheck` run in `make lint`.

---

## 16. CLI

Binary `nanaki`, built from `cmd/cli`, implemented in `internal/cli` with cobra (D-14). It is a thin client over the REST API with the same permissions as the user in the UI.

### 16.1 Authentication and configuration

- `nanaki login --server https://nanaki.example.com`: fetches `GET /api/v1/auth/config`, runs the OAuth 2.0 device authorization flow against Keycloak with the public client `cliClientId` (`oauth2.Config.DeviceAuth`, then `DeviceAccessToken`), prints the verification URL and code, and stores the tokens after `GET /me` has shown that the Portal accepts them. The context is called like the server's host unless `--context` gives it a name, and becomes the current one. Without `--server`, the login is for the context that is in use.
- The addresses of the Portal and of the identity provider must use `https`, except on the same machine: tokens are sent there. The client follows no redirects.
- Tokens are refreshed automatically with the refresh token (`oauth2.TokenSource`), 20 seconds before they expire. Many providers accept a refresh token only once, so commands that run at the same time must not all use it: whoever renews the session locks `credentials.lock` first, reads the stored tokens again, and uses them if another command has just renewed them. Everything else that changes `credentials.json` takes the same lock. The operating system releases it when a command ends in any way. When refresh fails the CLI says `Session expired. Run "nanaki login".` and exits with code 4.
- Files (created with mode `0600` in a `0700` directory): `$XDG_CONFIG_HOME/nanaki/config.yaml` (`currentContext`, `contexts: [{name, server}]`) and `$XDG_CONFIG_HOME/nanaki/credentials.json` (tokens per context). Defaults to `~/.config/nanaki`.
- Environment overrides: `NANAKI_SERVER`, `NANAKI_TOKEN` (a pre-obtained access token, for CI), `NANAKI_CONTEXT`. The global flag `--context` wins over the last. With `NANAKI_SERVER`, only the stored tokens for that very server are used: a token never goes to another one.
- The API client is generated by oapi-codegen (`client: true`, `models: true`) from `api/openapi/portal.yaml` into `internal/cli/apiclient` (generated).

### 16.2 Commands

Instances are addressed as `<environment>/<name>` or by ID. `<name>` alone is accepted when it is unique among the caller's visible instances.

**Resolving references.** `<environment>/<name>` is resolved with `GET /instances?environment=<environment>&name=<name>`, both **exact** matches (§14.4), which returns at most one managed instance and at most a handful of unmanaged ones (an unmanaged name can repeat across namespaces; the CLI then lists them and asks for the ID). A bare `<name>` uses `GET /instances?name=<name>`. The same goes for a managed and an unmanaged instance with the same name. The substring filter `q` is never used for resolution. `--team` and `--cost-center` take the team **slug** and the cost-center **code**, and `--env` the environment **name**; the CLI maps them to IDs through the catalog list endpoints and reports an unknown value as a usage error.

| Command | Description |
|---|---|
| `nanaki login`, `logout`, `whoami` | Session management; `whoami` prints user, teams and roles. `logout` deletes the stored tokens for the current context and, best effort, revokes the refresh token at the provider's revocation endpoint (a failure there is reported as a warning; the local tokens are gone either way). |
| `nanaki context list`, `nanaki context use <name>` | Switch between Portal servers. |
| `nanaki env list` | Environments with merge policy and per-engine bounds. |
| `nanaki version list [--engine]` | Selectable versions. (`nanaki --version` prints the CLI build.) |
| `nanaki instance list [--engine] [--env] [--team] [--status] [--unmanaged]` | Table of instances. Alias `nanaki ls`. |
| `nanaki instance get <ref>` | Detail: status, endpoints, pods, conditions, pending change. |
| `nanaki instance create redis --name --env --team --cost-center --version --memory 4Gi --replicas 3 [--tls] [--config k=v ...] [--reason] [--wait]` | Provision Redis. `--memory` accepts `Mi`/`Gi` suffixes. |
| `nanaki instance create dragonfly ... --shards 4 [--snapshots] [--snapshot-cron "0 */6 * * *"] [--snapshot-storage 16Gi] [--tiering-storage 64Gi]` | Provision Dragonfly. `--snapshots` alone creates a snapshot volume with no schedule (save on shutdown only). `--snapshot-cron` implies `--snapshots`. `--snapshot-storage` overrides the derived volume size and requires snapshots. |
| `nanaki instance update <ref> [--version] [--memory] [--replicas] [--tls=true\|false] [--config k=v] [--unset-config k] [--shards] [--snapshot-cron] [--team] [--cost-center] [--reason] [--allow-downgrade] [--overwrite-manual-edits] [--acknowledge-tls-change] [--acknowledge-data-loss] [--yes] [--wait]` | Change spec. Reads the current spec, applies the flags, calls the update-validate endpoint to print the diff and the consequences (`derived.changes`), then sends `PUT` with `If-Match`. `--snapshot-cron ""` pauses the schedule. The four acknowledgement flags map one-to-one onto the API's `allowDowngrade`, `overwriteManualEdits`, `acknowledgeTlsChange` and `acknowledgeDataLoss`; **`--yes` skips only the interactive confirmation and never implies any of them**, so a script cannot switch an instance's protocol, overwrite hand edits or delete the data by accident. If the consequences need one that is missing, the command names the flag and exits with code 5 before it asks. `--config` and `--unset-config` change single settings, although the API replaces all of them. Prints the diff and asks for confirmation unless `--yes`. |
| `nanaki instance delete <ref> [--reason] [--yes] [--wait]` | Asks the user to type the name unless `--yes`. |
| `nanaki instance restart <ref> [--yes] [--wait]` | Asks for confirmation, by typing the name in a production environment, or if all data is lost with the only pod (`data_loss`, §14.4). |
| `nanaki instance flush <ref> [--db N] [--yes]` | Typed confirmation unless `--yes`. Waits for the result. |
| `nanaki instance rotate-password <ref> [--yes] [--wait]` | Typed confirmation unless `--yes`. |
| `nanaki instance credentials <ref> [--field password\|username\|url]` | Reveals credentials. Prints only the requested field when `--field` is given, for use in scripts. `url` is `<scheme>://default:<password>@<primary host>:<port>`, where the scheme is `rediss` when the instance has TLS and `redis` otherwise, and the password is percent-encoded (generated passwords are alphanumeric, but an unmanaged instance's password can contain anything). The Portal's connection card shows the same form with `<password>` as a placeholder. An instance without a primary endpoint (unmanaged, Sentinel only) has no `url`; the command says so and exits with code 1. |
| `nanaki instance diagnose <ref> <kind> [--pod] [--count] [--event] [--container] [--tail] [--previous]` | Runs a diagnostic and prints a formatted result (`-o json` for raw). The kinds are written with hyphens (`memory-stats`); underscores work too. |
| `nanaki instance metrics <ref> [--range 1h]` | Latest values and min/avg/max over the range per metric. |
| `nanaki change list [--status] [--mine] [--limit 50]`, `nanaki change get <id>`, `nanaki change cancel <id>` | Change requests. |
| `nanaki operation get <id> [--wait]` | Operation status and result. |
| `nanaki completion bash\|zsh\|fish\|powershell` | Shell completion. |

### 16.3 Behaviour

- **Output**: `-o table` (default, aligned columns, colour only on a TTY and unless `--no-color` or `NO_COLOR`), `-o json`, `-o yaml`. JSON and YAML print the API response objects unchanged, including properties that this version of the CLI does not know. Lists are read to the end and printed as one page; `change list` stops at `--limit` and says so. Only results go to stdout; questions, warnings and progress go to stderr. In tables, control characters are made visible: names of clients, slow commands and logs come from others and must not control the terminal.
- **`--wait`** follows the created change request and instance until `ready` (create, update), `deleted` (delete) or a terminal operation status, printing one progress line per state change. `--timeout` (default 20 m). Without `--wait` the command prints the change request or operation ID, and nothing else on stdout, and exits. With it, the result is the object at the end: the instance, the deleting change request or the operation. While the Portal cannot be reached or answers with a 5xx, the command goes on trying. The Dragonfly operator does not say whether it has noticed a change, so an updated Dragonfly instance has to be `ready` for 20 seconds, or to have been something else meanwhile. (The Controller does say so, which the Portal takes into account, §13.6.5.) When the change request enters `awaiting_approval`, `--wait` prints the pull request URL and `Waiting for approval by Platform Engineering` at once, so the user is not left watching a silent prompt; it then keeps waiting until the timeout. A change request that ends `declined`, `cancelled`, `failed` or `superseded` ends the wait with exit code 7.
- **Exit codes**: 0 success; 1 generic error; 2 usage error; 3 not found; 4 authentication or authorisation failure (including a login that was declined or not completed in time); 5 validation failed (any `400` or `422` except `no_credentials`; field errors printed one per line); 6 wait timed out; 7 the awaited change or operation failed.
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
- **A compromised Agent** can read Secrets in its watched namespaces, restart workloads through the annotation patches, and send false status. It cannot write Secrets, change specs, or write to Git. That it cannot change specs is due to the admission policy of §11.10; without it, a compromised Agent controls the cluster.
- **A compromised Controller** can read and write Secrets and workloads in its watched namespaces and write to the configured Key Vault.
- **A stolen agent token** lets an attacker connect as that cluster. The legitimate Agent is superseded and logs it; the Portal shows the session change in the audit log (`cluster.session_replaced` with both session IDs and addresses). An entry is written when a session takes over from another Agent process that still counts as connected; an Agent that merely reconnects keeps its session ID and causes none. The address is that of the peer or, behind one of `http.trustedProxyCidrs`, what the gateway says in `x-forwarded-for`. Tokens can be revoked individually.

### 17.3 Where secrets live

| Secret | Stored | Never stored |
|---|---|---|
| Instance password | Kubernetes Secret `<name>-credentials`; Azure Key Vault (if configured) | Git, PostgreSQL, logs, audit, events |
| Tokens of the CLI | `credentials.json` of the user (mode `0600`, §16.1) | Command output, `--debug` logs |
| Revealed password in transit | Sealed box in `operations.sealed_result` for at most 60 seconds; plaintext only in Agent memory, one Portal replica's memory, and the HTTPS response | Browser storage, query cache |
| TLS private keys | Kubernetes Secrets (`<name>-tls`, `<name>-proxy-tls`) | Anywhere else |
| Agent token | Kubernetes Secret in `nanaki-system`; SHA-256 in `cluster_tokens` | Portal logs; plaintext in the database |
| Session cookie value | Browser cookie; SHA-256 in `sessions` | Plaintext in the database |
| OIDC client secret, Bitbucket token, webhook secret, DB URL | Kubernetes Secret mounted as files into the Portal | ConfigMaps, logs |

Types holding secret values redact themselves as `[REDACTED]` in every formatting and encoding path (§4.2.7 rule 9). A unit test per such type asserts that the value appears in none of: `fmt.Sprintf("%v %+v %#v %s", v, v, v, v)`, `json.Marshal(v)`, and the output of a zap logger (captured with `zaptest/observer` and with a JSON encoder writing to a buffer) given `zap.Any`, `zap.Stringer` and `zap.Reflect` fields holding it. The tests are called `Test<Type>_HidesSecrets` and use `secrettest.AssertHidden` (`internal/testutil/secrettest`); `test/integration/secrets_test.go` finds every struct with a `secret.Value` and fails if one has no such test. Plain strings remain only where a secret crosses a boundary: rows of the database (`dbgen`), bodies of the API (`apigen`), the CLI's credentials file and the inside of a sealed box. Such values are passed on at once and never logged.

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
- Config values are restricted by the allow-list's types and patterns and by the hard deny-list; values may not contain control characters, U+2028 or U+2029 (rejected for every key regardless of its pattern), which blocks `redis.conf` line injection. Checking for `\n` and `\r` alone is not enough: the file is also written as YAML on its way, for which U+0085, U+2028 and U+2029 are line breaks too. The rule is enforced in three places, because a `RedisInstance` can also be written by hand in Git or with `kubectl`, bypassing the Portal: the Portal validator (§6.5 V8), the CRD (a pattern on the type of the values, §7.1), and the Controller before it renders (§8.4 step 5).
- Events returned by the `events` diagnostic are filtered by object UID, never by name prefix, so one team cannot read a neighbouring instance's events in the shared namespace (§11.8.3).
- An `InstanceCredential` cannot be pointed at another instance's Secret: the Secret name is derived, not configurable, and the Controller refuses to touch a Secret controlled by a different owner (§8.9.1).
- NetworkPolicy rules are never emitted with an empty peer list, which Kubernetes would read as "allow everyone" (§8.11, §9.4).
- Diagnostic parameters are validated in the Portal (schema) and again in the Agent (ranges, pod must belong to the instance). `logs` can only read containers of pods that belong to the target instance.
- Commands sent to engines are built with the client library's argument API, never by concatenating strings.

### 17.6 Fleet repo and Argo CD

The Bitbucket service user can merge to the fleet repo. To bound what that implies, the Argo CD `AppProject` used by the Nanaki applications **SHOULD** allow only: destination namespaces = the two engine namespaces; namespaced kinds `RedisInstance`, `InstanceCredential` (`nanaki.jkratz55.github.io`), `Dragonfly` (`dragonflydb.io`), `Certificate` (`cert-manager.io`), `NetworkPolicy` (`networking.k8s.io`), `ConfigMap` (core, for the marker); no cluster-scoped kinds; source repo = the fleet repo. An example is in `deploy/argocd/fleet.appproject.example.yaml`.

**Who can change the fleet repo decides who can change production.** Two rules keep the Portal's approval model from being bypassed through Bitbucket:

1. An approval given in Bitbucket counts only when the approver is a platform admin in the Portal and, unless self-approval is enabled, is not the requester; and any reviewer marking the pull request "needs work" blocks the merge (§13.6.6). Bitbucket lets anyone with read access click Approve, so "someone approved" is not sufficient.
2. Merging to, or pushing to, the fleet branch directly in Bitbucket is outside the Portal's control by design. Branch permissions on the fleet repository **MUST** limit both to the Nanaki service user and the platform team (§19.5). The Portal detects and records such changes (§10.6) but cannot veto them.

### 17.7 Web application

- Session cookie: `HttpOnly; Secure; SameSite=Lax`. Tokens never reach JavaScript (D-25).
- CSRF: synchroniser token on unsafe methods (§13.3.1), including `POST /auth/logout`.
- Content Security Policy and other headers per §13.15. No third-party scripts, fonts or analytics, and no inline scripts (the colour-scheme bootstrap is a same-origin file, §15.3).
- Open-redirect protection on `returnTo`, including the backslash and control-character forms (§13.3.1).
- Long-lived event streams re-validate the caller every 20 seconds and are closed on logout (§13.13), so access does not outlive a session, a team membership or an admin role.
- Sign-out lands on an unauthenticated page (`/signed-out`) so that a still-active identity-provider session cannot sign the user straight back in.
- Diagnostics redact credentials in both `config` and `slowlog` output before it leaves the cluster (§11.8.3).
- Rate limits (Echo `RateLimiter`, in-memory per replica): `/auth/*` 10 requests per minute per IP, which may come at once; credentials reveal 10 per minute per user; the API as a whole 50 requests per second per session with a burst of 100. Limits exist to blunt abuse, not for fairness, so per-replica accounting is acceptable.
- Agents are not limited by rate: whoever has no valid token is refused after one indexed query.
- `e.IPExtractor` (`internal/portal/clientip`, also used by the hub) trusts `X-Forwarded-For` only from `http.trustedProxyCidrs`. Whoever has such an address can claim any other, so the range must not contain users. Other pods are usually in it, and `networkPolicy` of the chart keeps them from connecting (§19.2).

### 17.8 Transport

| Hop | Protection |
|---|---|
| Browser/CLI ↔ Portal, Portal ↔ Keycloak, Portal ↔ Bitbucket, Controller ↔ Key Vault | TLS |
| Agent ↔ Portal | TLS (mandatory outside development) + bearer token |
| App ↔ Redis HAProxy, App ↔ Dragonfly | TLS when the instance enables it; password always |
| HAProxy ↔ Redis, Redis ↔ Redis, Sentinel | Plaintext inside the Redis namespace, restricted by NetworkPolicy (D-21) |
| Agent/Controller ↔ Redis pods | Plaintext with password, pod IPs, same restriction |
| Agent/Controller/operator ↔ Dragonfly admin port | Plaintext, unauthenticated, restricted by NetworkPolicy (§9.4). The metrics endpoint is on the same port, so monitoring access is administrative access: set `networkPolicy.monitoringPodSelector` so that only the Prometheus pods, not everything in the monitoring namespace, can reach it |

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

- A request that fails because its client has gone away is no error of the Portal: it is logged at `debug`, and the request line and the metrics have the status 499.
- HTTP: one line per request with method, route template (not the raw path), status, duration, bytes, user ID. Bodies and credential headers are never logged.
- gRPC hub: session refusal, accept and close (with the reason, such as superseded, and the duration), snapshot summaries. Individual instance updates are logged at `debug`.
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
| `nanaki_portal_instances` | gauge | `engine`, `status`, `managed`. Counted every 30 seconds by every replica: take the maximum of the replicas, not the sum. Deleted and rejected ones are left out |
| `nanaki_portal_change_requests` | gauge | `status` |
| `nanaki_portal_change_request_transitions_total` | counter | `from`, `to` |
| `nanaki_portal_change_request_merge_seconds` | histogram | `policy` (creation to merge) |
| `nanaki_portal_change_request_apply_seconds` | histogram | (merge to applied) |
| `nanaki_portal_operations_total` | counter | `kind`, `status` |
| `nanaki_portal_operation_duration_seconds` | histogram | `kind` |
| `nanaki_portal_git_requests_total` | counter | `operation`, `result` |
| `nanaki_portal_bitbucket_requests_total` | counter | `operation`, `status` |
| `nanaki_portal_indexer_last_success_timestamp_seconds` | gauge | Set by the replica that ran the job, also if there was nothing to do; alert on the maximum of all replicas |
| `nanaki_portal_metric_samples_ingested_total` | counter | |
| `nanaki_portal_metric_samples_rejected_total` | counter | `reason` (`timestamp`, `unknown`; §13.7.5) |
| `nanaki_portal_sse_subscribers` | gauge | |
| `nanaki_portal_job_runs_total`, `nanaki_portal_job_duration_seconds` | counter, histogram | `name`, `result` (`succeeded`, `failed`, `skipped`; skipped runs have no duration) |
| `nanaki_portal_job_last_success_timestamp_seconds` | gauge | `name`. The start of the replica until the job has succeeded for the first time. Take the maximum of all replicas |
| `nanaki_portal_job_interval_seconds` | gauge | `name`. With it, one alert is enough for jobs that run every few seconds and those that run once a day |
| `nanaki_portal_dragonfly_vcpus` | gauge | `kind` (`used`, `limit`). Counted like the instances, as in §13.10. Missing if `dragonfly.licenseVcpuLimit` is 0 |

No label may be called `job`, `instance`, `namespace`, `pod`, `container`, `service`, `endpoint` or `node`: Prometheus adds these to say where a metric comes from, and would rename ours, so that rules would look at the wrong ones. A test checks it.

Label cardinality rule: no label may carry an instance name, user, or free-form string. Per-instance engine metrics belong to the existing Prometheus stack (redis_exporter, Dragonfly's `/metrics`), not to Nanaki's own metrics.

### 18.3 Health

| Component | `/healthz` (liveness) | `/readyz` (readiness) |
|---|---|---|
| Portal | Process is running | Startup complete (which includes migrations and OIDC discovery) and not shutting down, database reachable within 2 s, `LISTEN` connection up. The response names what is missing |
| Controller | controller-runtime `healthz.Ping` | Caches synced. A replica that is not the leader has none to wait for |
| Agent | Process is running | Informers synced (independent of the Portal connection) |

### 18.4 Tracing

Optional OpenTelemetry tracing in the Portal (`internal/portal/tracing`), off unless `OTEL_EXPORTER_OTLP_ENDPOINT` is set. Spans are sent as OTLP over HTTP (`http/protobuf`); another `OTEL_EXPORTER_OTLP_PROTOCOL` is a startup error. The other standard variables work too, such as `OTEL_TRACES_SAMPLER` and `OTEL_EXPORTER_OTLP_HEADERS`; the chart passes them on with `extraEnv`. The tracer is injected, and there is no global one.

| Span | When |
|---|---|
| `GET /api/v1/instances/:id` (method and route) | Every request to the API, for signing in, and of webhooks. It continues the trace of a `traceparent` header and carries `nanaki.request_id`. Not for files of the web application, nor for event streams, which last for hours |
| `db GetInstance` (name of the query) | Every query that belongs to a span. Background jobs have none, because they look into the database every few seconds |
| `bitbucket merge` (endpoint) | Every request to Bitbucket. Bitbucket is not sent a `traceparent` |

Spans contain neither SQL, arguments, query strings nor what PostgreSQL says about an error, only its code. Cross-process propagation to Agents is out of scope for v1.

### 18.5 Suggested alerts (documentation deliverable)

No Portal, or no Controller in a cluster, for 5 minutes; an Agent is not connected for 5 minutes; a background job has missed two runs in a row; a change request has been `merged` without evidence for 15 minutes; indexer has not succeeded for 10 minutes; Bitbucket error rate above 20 % for 10 minutes, including refused credentials; pushes to the fleet repository fail and none succeeds; a `RedisInstance` has `RolloutComplete=False/Stalled`; `KeyVaultSynced=False` for 15 minutes; Agent metrics dropped; Dragonfly vCPUs above the limit. They are `PrometheusRule` objects in `deploy/prometheus`: one for every cluster, and one for where the Portal runs, because an alert about something that is absent would always fire elsewhere. `docs/runbooks.md` says what to do about each. `make lint` tests them with `promtool` and the series in `alerts_test.yaml`: that they fire when they should, and are silent when all is well. A stalled rollout is visible as the phase `Degraded`. `test/integration/runbooks_test.go` checks that every metric and phase in the rules exists, that every alert has a test and a runbook, that the runbooks name jobs that exist, and that §8.14, §11.11 and §18.2 list exactly the metrics of the code.

---

## 19. Packaging and deployment

### 19.1 Images

Three images, built by multi-stage Dockerfiles under `build/` (`build/portal.Dockerfile` and so on): a Go builder stage (`CGO_ENABLED=0`, `-trimpath`, `-ldflags "-s -w -X .../buildinfo.Version=..."`), for the Portal a Node builder stage for `web/dist`, and a `gcr.io/distroless/static:nonroot` final stage. Tags are the Git tag; Helm values accept a digest. Releases have every image for amd64 and arm64. The builder stages run on the processor of the machine that builds and compile for the other one, which is much faster than emulating it.

### 19.2 Chart `nanaki-portal`

| Object | Notes |
|---|---|
| `Deployment` | 2 replicas by default, rolling update `maxUnavailable: 0`, topology spread across nodes, `terminationGracePeriodSeconds: 45` |
| `Service` `<release>-http` | Port 80 → 8080 |
| `Service` `<release>-grpc` | Port 9090, `appProtocol: kubernetes.io/h2c` (or `https` when the Portal terminates TLS itself) |
| `HTTPRoute` + `GRPCRoute` | The default (`gateway.enabled: true`): `parentRefs`, a hostname for the UI/API (by default that of `publicUrl`) and a separate hostname for agents. `/api/v1/events` has a rule of its own with `timeouts.request: 0s`, because event streams stay open for hours and some gateways end requests after 15 seconds by default. The stream shows a sign of life every 20 seconds, which the idle timeout must exceed |
| `Ingress` (two) | Alternative, off by default (`ingress.enabled`): one for HTTP, one for gRPC with controller-specific backend-protocol annotations supplied through values |
| `ConfigMap` | The config file of §13.2, rendered from values |
| `Secret` references | `existingSecret` names for the database URL, OIDC client secret, Bitbucket token, webhook secret; mounted as files |
| `PodDisruptionBudget` | `minAvailable: 1` |
| `NetworkPolicy` | Optional (`networkPolicy.enabled`): only the peers in `networkPolicy.gateway`, which is required then, reach the ports for people and Agents, and only `networkPolicy.monitoringNamespaces` the metrics. Recommended with `trustedProxyCidrs` (§17.7) |
| `ServiceMonitor` | Optional, with a Service of its own: the port also serves `/loglevel` and must not be reachable from outside |
| `CronJob` `catalog-export` | Optional: runs `portal catalog export --directory /export --keep 30` nightly into a PVC (`catalogExport.persistence`, `catalogExport.keep`). It writes to a volume only: the Portal has no Kubernetes client and mounts no ServiceAccount token (§4.1, §17.9), so it cannot write a ConfigMap. Include the PVC in the cluster's backups |
| Extra CA bundle | `extraCa.configMapName` / `extraCa.key`: mounts a PEM bundle and sets `tls.extraCaFile` (§13.2). Needed when Keycloak or Bitbucket use an internal CA |
| Proxy | `proxy.httpsProxy`, `proxy.httpProxy`, `proxy.noProxy` set the standard environment variables on the pod |
| `Job` `migrate` | Pre-install and pre-upgrade hook running `portal migrate`, when `config.db.autoMigrate` is false. It gets the database URL through the environment, because the ConfigMap does not exist yet when it runs |
| `extraObjects` | Further manifests, in which templates work, for what only one gateway knows |

Exposing the agent hub: the gateway terminates TLS and forwards HTTP/2 to the backend. Whatever gateway is used, its **stream idle timeout for the gRPC route must exceed the heartbeat interval** (15 s) with margin; the application heartbeat keeps the stream active. It must not limit the duration of the whole request either, for which a `GRPCRoute` has no field. Checked with Envoy Gateway 1.10: its default limit of 15 seconds begins when the client has finished sending, which never happens on this stream, so nothing has to be set. Event streams are ordinary requests and do need the `0s` above. Where a gateway cannot carry long-lived streams, set `grpc.tls` and expose port 9090 through a TLS-passthrough route or a `LoadBalancer` Service.

### 19.3 Chart `nanaki-cluster`

Installed in every target cluster, normally through Argo CD.

| Object | Notes |
|---|---|
| CRDs | `RedisInstance`, `InstanceCredential`, as Helm **templates** under `templates/crds/`, behind `crds.enabled`, each annotated `helm.sh/resource-policy: keep` and, because Argo CD does not promise to honour that, `argocd.argoproj.io/sync-options: Prune=false,Delete=false`, so that chart upgrades update them and uninstall does not delete instances. The chart has **no** top-level `crds/` directory: Helm installs files there once and never upgrades them, and having both would install each CRD twice. The templates are generated, not hand-written: `tools/crdwrap` (run by `make generate`) reads each file in `api/crds/`, wraps it in `{{- if .Values.crds.enabled }}` … `{{- end }}`, adds the two annotations, and escapes any `{{` in descriptions |
| Controller `Deployment` | 2 replicas, leader election; ServiceAccount annotated for Azure Workload Identity (`azure.workload.identity/client-id` from values) and pods labelled `azure.workload.identity/use: "true"`. `POD_NAMESPACE` is set from the Downward API (§8.1). `extraCa.*` and `proxy.*` values as in the Portal chart, for clusters that reach Azure Key Vault through an inspecting proxy |
| Controller `ConfigMap` | §8.2 from values. `clusterName` comes from `agent.clusterName`, which is therefore required even if only the Controller is installed |
| Agent `Deployment` | 1 replica, `Recreate` |
| Agent `ConfigMap` | §11.1 from values |
| Agent token | `agent.tokenSecretName` (default `nanaki-agent-token`; an existing Secret with key `token`); never created from plain values. The Portal's "Create token" dialog prints the matching `kubectl` command (§15.7.6) |
| Agent connectivity | `agent.extraCa.*` for a Portal gateway certificate from an internal CA (sets `portal.tls.caFile`), and `agent.proxy.*` |
| RBAC | §8.15 and §11.10; ClusterRoles or per-namespace Roles. Each of the two components has `watchAllNamespaces` and `extraNamespaces`, from which the chart makes `watchNamespaces`. By default the Controller has only the two engine namespaces, and the Agent all, because it discovers unmanaged instances |
| Engine namespaces | `namespaces.redis` and `namespaces.dragonfly`, each with `name` (defaults `redis`, `dragonfly`) and `create` (default true). They carry the same two annotations as the CRDs: with the namespace, all instances in it would be deleted. Created namespaces are labelled `pod-security.kubernetes.io/enforce: baseline`; the redis-ha and Dragonfly pods are expected to satisfy `baseline`. The names must match the environment's settings in the Portal (§6.12). |
| `NetworkPolicy` for `nanaki-system` | Optional: allow egress to the API server, DNS, the Portal, Key Vault and the namespaces with instances, and ingress to the metrics from `networkPolicy.monitoringNamespaces` (empty means nobody). A gateway in the same cluster needs a rule in `networkPolicy.extraEgress`, because a policy sees the port of its pods |
| `ServiceMonitor`s | Optional |

`controller.enabled` and `agent.enabled` allow installing either alone. All objects have fixed names, because the chart exists once per cluster, and the federated credential in Azure names the ServiceAccount.

**Common to both charts**

- **Configuration files** are not modelled value by value. `config` (for the cluster chart `controller.config` and `agent.config`) is the file of §13.2, §8.2 or §11.1 itself, as far as it differs from the defaults, and the chart adds what it knows better, such as the paths of mounted Secrets. Setting such a key by hand, and any secret in `config`, fails the installation.
- `values.schema.json` refuses values that the chart does not know, so that a typo is an error.
- With a proxy, the API server and all names inside of the cluster are exceptions: the Kubernetes clients honour `HTTPS_PROXY` too.
- Pods satisfy the Pod Security level `restricted`, and restart when their configuration file changes. The Portal waits 5 seconds before it stops, until the gateway knows.
- `make dev-up` installs `nanaki-cluster`, so the development cluster always has the permissions of a real one.
- Tests (`test/integration/charts_test.go`) render both charts with the files in `ci/`, let a real API server check every object and every pod, load the configuration files with the loaders of the three programs, and check that the Agent may only `get` Secrets.

### 19.4 PostgreSQL

Any PostgreSQL ≥ 15 works; the reference deployment is a CloudNativePG `Cluster` (as in `img.png`) with three instances, the `citext` extension available, a database `nanaki` owned by role `nanaki`, and scheduled base backups plus WAL archiving to object storage. `deploy/postgres/cluster.example.yaml` is provided as documentation. The Portal needs only a connection URL. It must lead to the server itself or to a pooler in session mode: `LISTEN` and advisory locks belong to a connection and do not work through PgBouncer in transaction mode. Sizing guide: metric samples dominate; 200 instances at a 30-second interval for 7 days is about 4 million rows, roughly 1 GB including indexes.

### 19.5 External prerequisites (documentation deliverable: `docs/install.md`)

**Keycloak**
1. Confidential client `nanaki-portal`: standard flow on, redirect URI `<publicUrl>/auth/callback`, post-logout redirect `<publicUrl>/signed-out` (§13.3.1), PKCE S256 required.
2. Public client `nanaki-cli`: OAuth 2.0 device authorization grant on; an audience mapper adding `nanaki-portal` to access tokens; the `email` and `profile` scopes as defaults. The client session idle time of this client decides how long somebody can leave the CLI alone before they have to sign in again.
3. No group or role mappers are needed (D-08).

**Bitbucket Data Center**
1. A dedicated, licensed user (for example `svc-nanaki`) with a real e-mail address and **write** permission on the fleet repo.
2. A **personal** HTTP access token for that user with repository write. Project and repository tokens do not work (§13.6.3).
3. Do **not** enable a "minimum approvals" merge check or a merge queue on the fleet branch: the repository is Portal-gated (§13.6.6). Other merge checks, such as required builds, are fine.
4. **Branch permissions** on the fleet branch: allow merging and direct pushes only for the Nanaki service user and the platform team. Anyone else who could merge there could change production without the Portal's approval (§17.6). Allow pushes to branches matching `nanaki/*` only for the service user, so that nobody can add to a change request; the Portal refuses to merge such a branch, but this keeps it from happening. Developers may keep read access; their approvals in Bitbucket do not count unless they are platform admins in the Portal.
5. If Bitbucket's certificate comes from an internal CA, supply it through the Portal chart's `extraCa` values (§19.2).
6. Optional but recommended: a repository webhook to `<publicUrl>/webhooks/bitbucket` with a secret and events `repo:refs_changed`, `pr:merged`, `pr:declined`, `pr:deleted`, `pr:reviewer:approved`, `pr:reviewer:unapproved`, `pr:reviewer:changes_requested`, `pr:from_ref_updated`.
7. Recommended: a second webhook (`repo:refs_changed`) to Argo CD's `/api/webhook`.
8. Ask the Bitbucket administrator to exempt the service user from rate limiting, or keep `requestsPerSecond` at 4.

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

- **`gitops.provider: local`** (`internal/portal/gitops/localprovider`): `Repo` is `gitrepo` with a bare Git repository on the local filesystem. `PullRequests` merges with a merge commit in that repository, like Bitbucket does by default, so two pull requests that were opened from the same commit can both be merged unless they conflict. It needs the program `git` (2.38 or later), which the Portal's image does not have. The pull requests are kept in `nanaki-pull-requests.json` inside the repository: after a restart their numbers would otherwise start again at 1, and stored change requests would refer to somebody else's. What people do on the pages of a Git host goes through a dev-only endpoint without sign-in: `GET /dev/pull-requests`, `GET /dev/pull-requests/{id}` (the `url` of the pull request), and `POST /dev/pull-requests/{id}/{action}` with the actions `approve` and `needs-work` (both with `?user=<e-mail>`), `merge` and `decline`.
- **`tools/devsync`**: a small Go program that stands in for Argo CD. It watches the bare repository's target branch and, for one cluster directory, applies every manifest with server-side apply and prunes what has disappeared. It uses the kubeconfig that `make dev-up` writes to `.dev/kubeconfig`, and **not** the current context of `kubectl`, which may well be a cluster that matters. It does **not** shell out to `kubectl apply --prune`: that mode needs different flags in different `kubectl` versions and cannot prune across the two engine namespaces in one invocation. It applies with the Controller's `internal/controller/apply` package, and keeps an inventory in a ConfigMap `devsync-inventory` in `nanaki-system`. It behaves like Argo CD with the recommended settings: it never touches fields that only others set; undoes manual changes, every 30 seconds; changes nothing while a file cannot be read; applies the other files if one is refused, but then deletes nothing; and refuses to delete the last object (§10.4).
- **`make dev-services`**: starts only PostgreSQL and Keycloak in containers (`deploy/dev/compose.yaml`, on `127.0.0.1:15432` and `127.0.0.1:18080`) with the seeded realm described below, and returns when both are ready. It needs no Kubernetes cluster, so the Portal can be developed and its login tested from the first Portal work package (WP-20). `make dev-services-down` stops them and keeps the database. The Portal's configuration for these services is `deploy/dev/portal.yaml`; it is in the repository because nothing in it differs between machines.
- **`make dev-up`**: runs `dev-services`, then `deploy/dev/cluster/up.sh`, which can be run again at any time and brings everything up to date. It
  1. creates the kind cluster `nanaki-dev` (three workers, so anti-affinity is satisfiable). kind's built-in `kindnet` enforces NetworkPolicy (checked with kind 0.33), so the policies of §8.11 and §9.4 are exercised without another CNI. The developer's own kubeconfig is neither read nor changed;
  2. installs cert-manager with a self-signed CA `ClusterIssuer` `internal-ca`, and the Dragonfly operator;
  3. initialises the bare fleet repository `.dev/fleet.git`;
  4. migrates the Portal's database and imports `deploy/dev/cluster/catalog.yaml`: a cost center, a team, the cluster `dev` and its environment;
  5. builds the images of the Controller and the Agent and installs both **in the cluster** with the chart `nanaki-cluster`. They have to talk to pods, and from a Mac the addresses of a kind cluster's pods cannot be reached. The Agent gets a token, whose hash the script writes to the Portal's database, and connects to the Portal on the developer's machine.

  `make dev-down` deletes the cluster and stops the services, but keeps the database and the fleet repository.
- The seeded Keycloak realm has `admin@example.com` as bootstrap admin and `dev@example.com` as a regular user, both with verified e-mail addresses (a bootstrap admin needs `email_verified: true`, §13.3.3); passwords are in `deploy/dev/README.md`. Their user IDs are fixed in the realm file: Keycloak would otherwise invent new ones each time its container is created, and a returning user would no longer match the `users` row of the database, which is kept.
- Then `go run ./cmd/portal serve --config deploy/dev/portal.yaml`, `go run ./tools/devsync`, and `npm run dev` in `web/`. The environment `dev` has no `keyVault` section, so nothing is published to a Key Vault.

### 19.7 Versioning and upgrades

- One product version (semantic versioning) for all binaries and both charts. `make publish-images package-charts package-cli VERSION=v1.2.3` builds a release: the charts then use the images with that tag. On GitHub, `.github/workflows/release.yaml` does it when the tag is pushed, and prepares a release with the archives of the CLI, which is how users get it.
- **Upgrade order**: Portal first, then `nanaki-cluster` per environment. The Portal therefore must accept Agents of the previous minor version; the protocol rules in §12 guarantee that additions are compatible, and `make lint` compares the protocol with that of the last release (§4.5).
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
| `logging` | JSON output has the keys and time format of §4.2.7 rule 7 and no sampling; level parsing and the `/loglevel` handler; `FromContext` returns the context logger, else the fallback; each bridge subpackage (`kubelog`, `echolog`, `grpclog`) delivers entries to the same core, asserted with `zaptest/observer` in that subpackage's own test file; field helpers emit the documented keys |
| `naming` | Valid and invalid names (length bounds, reserved suffixes, numeric suffix), derived object names, label-value safety |
| `instancespec` | Every rule in §6.5 has at least one passing and one failing case; sizing formulas at boundaries; `ParseEnvironmentSettings` and `ValidateSettings` (every row of the table in §6.12); JSON round-trip stability (marshal → unmarshal → marshal is byte-identical) |
| `manifest` | Golden files (§10.2); `Parse(Render(x))` recovers the spec; `IsUntouched` and `IsCanonical` detect a one-character edit, and `IsUntouched` accepts a file that another release would have written; every object is kept when the Argo CD Application is deleted; rendered objects are accepted by a test API server with the vendored CRDs; no policy rule for the admin port is ever open to everyone; no label that the Dragonfly operator reserves |
| `controller/chart` | Golden renders for: minimal, TLS, 5 replicas, custom config, service monitors on/off; values-path existence test; forbidden-template-function test; kind allow-list; null normalisation; HAProxy TLS patch (positive, and failure when the anchor is missing); every built object is accepted by the test API server, and applying it twice changes nothing; accepted instance names keep the selectors intact |
| `controller/rollout` | `Decide` table covering every rule in §8.7.2, including: nothing outdated; scaling; one replica outdated; master outdated only; outdated pod not ready; no sentinel majority; stall timeouts; full simulated rollout sequence for 3 and 5 replicas asserting exactly one `Failover` |
| `controller/credential` | Password generator (length, alphabet, uniform sampling); state transitions of §8.9.2 and §8.9.3 against a fake engine; Key Vault 409 recovery path against a fake store; no password is invented for a server that runs; the previous password stays valid while an HAProxy pod uses it |
| `controller/volume` | Expansion sequence; not-supported and refused paths; no-op when sizes match; the restart annotation is not removed again |
| `engine/redisconn` | `INFO` parser against fixtures (Redis 7.2, 8.12, Dragonfly 2.2); `CLIENT LIST` and `SLOWLOG` decoding; secret redaction |
| `engine/sentinel` | Majority computation; announce-IP to ordinal mapping; coordinated failover against a fake |
| `agent/inventory` | Each builder's phase table (§11.5) row by row; discovery rules (§11.4); change detection suppresses identical messages |
| `agent/stream` | Outbox lane priorities, coalescing, metrics overflow; reconnect backoff with a fake clock; a message with invalid text does not end the stream |
| `agent/commands` | Dedup by command ID; mutual exclusion; deadline handling; each executor against fakes; result shapes; a flush does nothing if the pod has been replaced since the inventory saw it |
| `cli` | Every command against a stand-in Portal that checks each request and each answer against the OpenAPI contract: what is sent, tables, confirmations, exit codes, waiting (every step, giving up, an outage); device flow, renewal and revocation against a stand-in identity provider; the stored files are private; a token never goes to another server |
| `portal/authz` | The full matrix of §13.4 as a table |
| `portal/instances` | `DeriveStatus` rows of §6.9; spec building from create and update bodies; diff computation |
| `portal/gitops` | Worker handlers per status with fake `Repo` and `PullRequests`: happy paths for both policies, external merge, external decline, conflict retry, veto, transient error backoff, idempotent re-push; indexer rules of §10.6 |
| `portal/gitops/bitbucketdc` | Request and response shapes against an `httptest` server using fixture JSON; mergeability fallback when `canMerge` is absent; a stale version is retried on decline but not on merge; 429 backoff; webhook signature verification (valid, invalid, missing) |
| `sealing` | Round trip; wrong key; changed box; nothing readable in errors |
| `portal/operations` | `sealed_result` cleared after read and after 60 seconds; dispatch claim semantics |
| `portal/catalog`, `portal/teams` | Every rule of §14.8 and §14.9.1; one default version per engine and one remaining owner under concurrent requests; a change that changes nothing writes no audit row; no token in the audit log; an outdated environment form is refused; no two environments can have the same Key Vault secret |
| `portal/catalogfile` | Export → import → export is identical, also over differing defaults; importing twice changes nothing; every problem of a file is reported and nothing is applied; an empty catalog never joins or replaces backups that are not empty |
| `portal/auth` | `returnTo` validation; session expiry rules; CSRF enforcement; user resolution steps; an address that is not verified is refused in every case |
| `tools/filelint` | Each check with positive and negative fixtures |

**Regression cases from the design review.** Each of these guards a specific failure that the first draft of this specification would have allowed (§22.5). They are in addition to the table above and are required for the named package.

| Package | Case | The failure it prevents |
|---|---|---|
| `controller/rollout` | `Decide` returns `Wait` when `ObservedGeneration < Generation` although no pod looks outdated | A restart or upgrade reported complete before the StatefulSet controller had seen the change |
| `controller/rollout` | A healthy five-pod rollout taking four minutes per pod never stalls; `stepStartedAt` resets on each `(step, pod)` change | False stalls from measuring step timeouts against the rollout start |
| `controller/rollout` | An outdated master that is not Ready is **not** deleted by rule 5; with two pods reporting `master`, nothing is deleted | An uncoordinated master deletion, or a deletion during split-brain |
| `controller/redisinstance` | `observedRestartRequest` is not set until every pod carries the requested annotation | A restart operation succeeding with no pod restarted |
| `controller/redisinstance` | Turning TLS off removes the `Certificate`, the proxy PEM Secret and `Secret/<name>-tls` | Private keys outliving the feature or the instance |
| `controller/redisinstance` | First reconcile with a pre-existing, older `data-<name>-server-0` PVC stops with `StaleVolumesFound` | A new instance mounting an earlier instance's data |
| `controller/redisinstance` | A Helm release with the same object names stops the instance with `NameInUse`; the release is unchanged, and its volumes survive the deletion of the instance | Taking over, and later deleting, the data of an existing release |
| `controller/redisinstance` | Finalization waits for the child `InstanceCredential` to disappear before removing its own finalizer | Name reuse racing Key Vault clean-up |
| `controller/chart` | Rendering with and without TLS yields an identical StatefulSet pod template | Toggling TLS restarting every Redis pod |
| `controller/chart` | NetworkPolicies rendered with empty `monitoringNamespaces` and `adminNamespaces` contain no rule with an empty or missing `from` | An empty list becoming "allow everyone" |
| `controller/chart` | The derived PEM is valid when `tls.crt` has no trailing newline | HAProxy rejecting a concatenated certificate and key |
| `controller/credential` | Crash between Secret update and status update, then reconcile: no second password is generated; state resumes in `Applying` | Losing the only password the running pods accept |
| `controller/credential` | While one Redis pod cannot be reached, `password` stays the old one and the new one stays in `next-password` | A restarting pod 0 that every other pod refuses, and that therefore starts as a second master |
| `controller/credential` | A second rotation request during `Finalizing` is deferred, not started | Overwriting `previous-password` while pods still depend on it |
| `controller/credential` | A Secret controlled by another owner is refused (`SecretOwnedByOther`) | One credential hijacking another instance's Secret |
| `controller/credential` | During `DualPassword`, a pod that has lost the previous password gets it back on the next check | Clients locked out mid-grace-period after a pod restart |
| `controller/credential` | Changing `keyVault.secretName` triggers a sync to the new name | A relocated secret never being written |
| `controller/volume` | Combined scale-down and expansion: the scale-down pre-step runs first; only PVCs below `spec.replicas` are patched | Deleting the StatefulSet while the master sits on a doomed pod |
| `controller/tlssecret` | A labelled TLS Secret whose Certificate has been gone for two minutes is deleted; one with an owner reference is left alone | Leaked private keys after a Dragonfly instance is deleted |
| `agent/stream` | A snapshot is written contiguously while State, Metrics and command results are queued; they follow after `SnapshotEnd` | `SnapshotEnd` overtaking updates and causing resync loops |
| `agent/stream` | A `CommandResult` produced while disconnected is sent on the next session | A finished operation appearing to hang until its deadline |
| `agent/sampler` | One pod restarts between samples: the instance's rates stay positive | A single restart zeroing the whole instance's metrics |
| `agent/sampler` | Redis's network counters are taken without the replication | Every write counted again for each replica, and Redis not comparable with Dragonfly |
| `portal/metrics` | The partition job runs while the job runner holds its lock | The job waiting for itself, and partitions never created ahead or dropped |
| `agent/commands` | `flush` with `db` set issues the flush on the connection that selected that database (asserted against a real Redis with data in databases 0 and 3) | Flushing database 0 instead of the requested one |
| `agent/commands` | `slowlog` entries for `AUTH` and `CONFIG SET requirepass` have their arguments redacted; `events` excludes a sibling instance's events | Credential and cross-team leaks through diagnostics |
| `agent/commands` | The result cache stays within `resultCacheMaxBytes` under many large results | Unbounded Agent memory |
| `agent/inventory` | A Certificate status change schedules a reload; the reload marker is not written when one pod fails | Dragonfly serving an expired certificate; a partial reload recorded as complete |
| `agent/inventory` | A deleted `Dragonfly` resource with a still-terminating `InstanceCredential` is reported `TERMINATING`, not removed | Name reuse racing clean-up |
| `instancespec` | `CanonicalJSON` of a spec whose config value contains `<`, `>` and `&` contains those characters literally and round-trips | Spurious drift from HTML escaping |
| `instancespec` | An update with an unchanged, now-inactive cost center and an unchanged, now-disabled config key validates | Deactivating catalog entries blocking unrelated changes |
| `portal/instances` | `stale` is false for a connected cluster however old `observedAt` is | Every healthy instance shown as stale |
| `portal/instances` | `PUT` immediately after a merge builds on the merged spec | A second change silently reverting the first |
| `portal/gitops` | Cancel while the worker is opening the pull request ends `cancelled`, with the PR declined and the branch deleted | A cancelled change being merged |
| `portal/gitops` | `Approved`: a requester's own Bitbucket approval does not count; a non-admin's does not count; any `NeedsWork` blocks, even with a Portal approval | Approval bypass through Bitbucket |
| `portal/gitops` | A commit pushed to the branch of an open change request is never merged, also not with an approval | Changing what was approved |
| `portal/gitops` | Applying a `delete` sets `deleted_at`, frees the name, and marks earlier `merged` change requests `superseded` | Instances stuck in `deleting`; change requests stuck in `merged` |
| `portal/gitops` | `update` whose `spec_before` no longer matches the file at head fails with `stale_base` | Overwriting a change that landed in between |
| `portal/gitops/gitrepo` | A clone that a crash left behind, or whose files are deleted or damaged while the Portal runs, does not prevent the next operation; an unreachable Git host does not cause a new clone | A crash wedging all GitOps work until the pod is replaced |
| `portal/hub` | An `InstanceUpdate` carrying the `instance-id` of a deleted row is dropped | A late report resurrecting a deleted instance |
| `portal/hub` | A heartbeat from a superseded session closes that session | Two replicas each believing they hold a cluster |
| `portal/hub` | A batch with one sample dated a year ahead inserts the others | One bad timestamp discarding a whole batch |
| `portal/operations` | A `dispatched` operation with no ack is re-queued after `ackTimeout`; a mutating operation is failed, not re-run, when the Agent process changed | A lost command blocking an instance for 30 minutes; a restart executed twice |
| `portal/operations` | Two concurrent Dragonfly creates that together exceed the vCPU limit: exactly one succeeds | The licence limit exceeded by a race |
| `portal/auth` | A bootstrap admin e-mail without `email_verified: true` is not made admin, and does not get a placeholder's account; `SafeReturnTo` rejects `//x`, `/\x` and control characters; a callback in another browser than the one that started the login is refused; an ID token is refused as a bearer token | Privilege from an unverified claim; open redirect; login CSRF; leaked ID token |
| `portal/httpapi` | A stream is closed within one keepalive interval of its session being deleted, and stops delivering a team's events after the user leaves the team | Access outliving its authorisation |
| `portal/auth` | Re-validating a stream's session does not refresh `last_seen_at` | An open browser tab that keeps its user signed in for ever |
| `portal/audit` | A denied request leaves an audit row although its transaction rolled back | Lost audit records for refused actions |
| `portal/httpapi` | Every operation except `getAuthConfig` answers 401 without a caller, everything under `/admin` answers 403 to others than administrators, and every refused change is in the audit log | A new endpoint without access control |
| `portal/jobs` | A job whose unlock fails does not return its connection to the pool | A singleton job blocked on every replica |
| `portal/db` | The retention job deletes an old instance that still has operations and change requests | A foreign-key failure stopping retention |
| `controller/rollout` | A running pod that does not say what it is, is not deleted while nobody knows the master; a pod stuck on a bad revision is replaced also if there are too many pods | Deleting the master while Sentinels are away; a scale-down that waits for ever |
| `controller/redisinstance` | The `Certificate` is refused by a webhook that is down: everything else is applied, and people are told | cert-manager's outage blocking upgrades and password rotations |
| `controller/redisinstance` | Deleting an instance whose StatefulSet was deleted without its pods deletes these too | An instance stuck in `Terminating`, with its name taken |
| `controller/credential` | A rotation starts although the certificate could not be renewed or the volume cannot grow | A leaked password that cannot be replaced |
| `naming` | `default` and `kubernetes` are no names for instances | An instance taking over the ServiceAccount of all other pods |
| `controller/credential` | A Secret from a backup, with an old version and request: no rotation begins by itself, and the next one has its grace period and ends with the old password refused; put back during a rotation, it is brought into use everywhere | A leaked password that still works after it was replaced; HAProxy with another password than the servers |
| `controller/redisinstance`, `controller/rollout` | An instance that clients could reach, but that never was completely ready, counts as one with data | Deleting the master with the only copy |
| `agent/access` | The only pod that calls itself master is believed for unmanaged releases, but not for managed instances whose Sentinels are silent | A flush or a restart on the wrong side of a network failure |
| `agent/stream` | Results are sent again since the last acknowledged heartbeat | An operation without an end, because its result was sent into a dead connection |
| `agent/inventory` | The reload marker is not written while a pod still presents the old certificate (also against a real Dragonfly) | An expired certificate, although the Agent believes it has reloaded it |
| `agent/commands` | A flush runs while there are more slow diagnostics than workers | One person's diagnostics blocking a whole cluster |
| `cli/session` | Eight commands at once with an expired token renew it exactly once; a renewal does not undo a logout | "Session expired" in scripts |
| `portal/operations` | The sixth unfinished diagnostic of an instance is refused | A queue without a limit |
| `portal/jobs` | A run that takes too long is ended and counts as failed; the metrics exist before the first run | A job that hangs for good while the Portal seems healthy |
| `portal/db` | After a database that was silent while connections were opened, the pool recovers by itself | A Portal that stays down although the database is back |
| `portal/httpapi` | Twenty refused retries at once, with a pool of five connections, are all answered and recorded | Any user stopping a replica |
| `portal/catalogfile` | A backup with environments and settings that are not allowed any more is restored, with warnings | A backup that is useless on the day it is needed |
| `controller/credential` | Every reason why a password is not in the vault has a metric, and it disappears afterwards | An alert that stays silent |
| `portal/db` | A connection whose other end is gone is noticed; PostgreSQL has the settings with which it notices the same | Locks that outlive their Portal by hours |
| `portal/httpapi` | Connections that send nothing are closed, event streams are not; a handler's context ends | Exhausting connections with a few clients |
| `portal/httpapi` | Refused changes of something that the caller may not see are answered with 404 and recorded | Attempts on other teams' instances that nobody can find |
| `portal/gitops` | A crash between declining a pull request and opening its replacement does not decline the change | A change that is lost because the Portal restarted |
| `portal/gitops/gitrepo` | A push sends only the new objects | Memory that grows with the history of the repository |
| `portal/instances` | `Compare` notices a change of every field of a spec, found by reflection | A new field that cannot be changed, without any error |
| `portal/instances`, `portal/gitops` | `renderAgain` brings new settings of the environment to an instance; members cannot use it | Settings that never reach existing instances |
| `instancespec` | Stored settings that lack a key get its default | A setting of a new release being 0 in existing environments |

### 20.3 Integration tests

Run by `make test`; they need Docker.

- **Portal + PostgreSQL** (testcontainers): migrations apply cleanly and are idempotent; every sqlc query is exercised; partial unique indexes behave as specified (one unmerged change request per instance, one mutating operation per instance, name uniqueness excluding `deleted` and `rejected`); metric partition creation and bucketed queries; `LISTEN/NOTIFY` fan-out across two in-process "replicas" sharing one database.
- **Hub + Agent stream.** The Agent's side is tested against a scripted Portal over `bufconn` in a `testing/synctest` bubble, so that backoff and timeouts take no time. The hub is tested against a scripted Agent and PostgreSQL. `test/integration` runs both real sides over loopback TCP. To cover: authentication failures; `Hello` validation; snapshot then delta ingest; supersede; heartbeat timeout; token revocation; command dispatch through to result, including when the result arrives on a different "replica" than the one that dispatched.
- **API server tests** use `internal/testutil/kubetest`, which starts envtest with the CRDs a test names. It downloads the pinned `kube-apiserver` and `etcd` binaries into `bin/envtest` on first use, so `go test ./...` needs no preparation, and its client refuses unknown fields.
- **Controller** (envtest): CRD validation rules accept and reject the right objects (including the CEL rules for odd replicas, non-shrinking storage and immutable fields); a `RedisInstance` produces the expected owned objects with owner references and inventory; toggling TLS and service monitors prunes correctly; announce Services are not pruned for live ordinals. envtest runs no workload controllers and no garbage collector, so pods never appear and deletions do not cascade: these tests assert on applied objects and owner references, and rollout behaviour is covered by the pure tests in 20.2 and by e2e.
- **Engines** (testcontainers with real `redis:8.12` and Dragonfly images): `INFO`, `SLOWLOG`, `CLIENT LIST`, `CONFIG GET/SET`, `FLUSHALL`, the settings of §6.8 at their limits, `ACL SETUSER default >pw` dual-password behaviour on Redis, `CONFIG SET requirepass` on Dragonfly, and the unsupported-command mapping for `LATENCY` on Dragonfly.

### 20.4 End-to-end tests

`make test-e2e`, Go tests under `test/e2e` using the generated REST client and a Kubernetes client against the stack of §19.6 (kind, local Git provider, devsync).

**The stack is a second one**, next to the development stack: kind cluster `nanaki-e2e`, containers of the project `nanaki-e2e`, directory `.e2e`, and ports from 25432 on (`test/e2e/environment/`). The suites delete the Portal's database and kill Portals, which must never happen to what a developer is working with. `deploy/dev/cluster/up.sh` creates both. The cluster has five workers, because a Redis instance with five pods needs as many nodes, and the grace period of a rotation is 3 minutes.

`test/e2e/stack` runs the Portal and devsync as processes that end with the tests, even if these crash. Users sign in with the CLI's own device flow (§16.1). Portals are behind a small relay with a fixed address, so that the Agent and the users find another one when one is gone. What applications would do happens in pods in other namespaces. Every run gives its instances names of their own and deletes them at the end; if a test fails, the state of its instance and the logs of Controller and Agent are in `.e2e/logs`. Without the stack, `go test ./...` skips all of it.

`TestControlPlane` (approval, drift, takeover, rebuild) runs alone; all other suites run at the same time. All but one use a Portal that runs as a process; "Portal chart" tests its image and chart. Scenarios:

| Suite | Steps and assertions |
|---|---|
| **Redis lifecycle** | Provision (auto policy) → `ready`; write keys through the primary endpoint, read through the read-only endpoint; reveal credentials and authenticate with them; upgrade version while a writer loop runs → exactly one master change, no lost acknowledged writes beyond the documented pause, all pods at the new image; restart → `observedRestartRequest` set, one master change; flush → `DBSIZE` 0; scale 3 → 5 → 3 with Sentinel reporting the right counts; delete → no pods, no PVCs, name reusable |
| **Redis TLS** | Provision with TLS → both HAProxy ports require TLS and present a certificate valid for the Service name; plaintext connection refused; toggle TLS off → the HAProxy pods are replaced, **no Redis pod's UID changes**, and the `Certificate`, `Secret/<name>-proxy-tls` and `Secret/<name>-tls` are gone |
| **Redis rotation** | Rotate → both passwords work during the grace period; HAProxy never reports the master down; after finalisation the old password fails |
| **Dragonfly lifecycle** | Provision with snapshot and TLS → `ready`; data survives a restart; version upgrade through the operator; flush; rotate (new connections need the new password); scale 3 → 1 → the PVCs of the removed pods are gone; delete → no `df-<name>-*` or `tiering-<name>-*` PVC, no `Secret/<name>-tls`, and the instance is reported removed only after its `InstanceCredential` is gone |
| **Dragonfly TLS reload** | With a TLS instance running, force a renewal (delete the Certificate's Secret so cert-manager re-issues) → within the reload window the certificate served on 6379 has a new serial number, no pod restarted, `certificateNotAfter` in the API has moved, and the reload marker annotation equals the new hash |
| **Network policy** | With policies enabled: a pod in an unrelated namespace can reach HAProxy 6379/6380 and Dragonfly 6379, but **cannot** reach Redis 6379/26379 or Dragonfly 9999; the Agent, Controller and Dragonfly operator can; with `monitoringNamespaces: []` nothing outside the instance and Nanaki's namespace reaches a metrics port |
| **Deletion and name reuse** | Delete an instance and immediately provision another with the same name → the second create is refused with `409 name_taken` until the first is fully gone, then succeeds; it starts empty and has its own password. (There is no Key Vault in the cluster. Its part of the suite is covered by the tests of `controller/credential` and `controller/keyvault`.) |
| **StatefulSet recreation** | Delete a managed instance's StatefulSet with `--cascade=orphan` → the Controller recreates it, no pod UID changes, and `currentRevision == updateRevision` (the path §8.8 relies on) |
| **Rapid changes** | Submit two updates in quick succession under the `auto` policy → both are applied and the final manifest contains both changes; cancel a third while its pull request is being opened → it ends `cancelled` and nothing merges |
| **Restart is real** | Restart an instance → the operation does not succeed until every pod's start time is later than the request (guards against the "completed with zero pods restarted" failure) |
| **Approval flow** | Environment with `approval`: change request waits; approve in the Portal → merges and applies; second change rejected → instance unchanged; third change "merged externally" through the dev endpoint → detected |
| **Unmanaged discovery** | Apply a redis-ha release rendered from the vendored chart and a hand-written `Dragonfly` resource in another namespace → both listed as unmanaged; diagnostics and restart work; flush works for Dragonfly, and ends with `command_disabled` for a redis-ha release with the defaults of its chart, which disable `FLUSHDB` and `FLUSHALL`; edit and delete are refused with `422 not_managed` |
| **Drift and rebuild** | Hand-edit a manifest in the bare repo → `manifestDrift`; update without the flag → `409`; with the flag → overwritten. Then drop the Portal database, start empty, import the catalog → managed instances reappear with the same IDs and specs |
| **Portal chart** | Build the Portal's image and install its chart as `docs/install.md` says, without `devMode`, in a namespace that enforces the Pod Security level `restricted`, with PostgreSQL over TLS and an internal CA → both replicas get ready with an empty database; the web application, the API and the port for Agents answer; the network policy lets in the namespace of the gateway and no other; an upgrade with `config.db.autoMigrate: false` runs the Job `migrate`; the catalog export succeeds; the release can be uninstalled |
| **Portal HA** | Two Portal processes; kill the one holding the agent stream while a restart is running → Agent reconnects to the other, which hears of the end of the restart; operations and SSE continue |

Volume expansion cannot be tested on kind's default storage (no expansion support); it is covered by unit and envtest tests, by the StatefulSet recreation suite above for its riskiest step, and by a manual pre-release check on AKS recorded in the release checklist (`docs/release.md`).

The browser suite of §15.11 is separate: `make test-ui-e2e` runs Playwright against the same stack (§4.5), after `make test-e2e` in CI.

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
| WP-00 | Tooling | `Makefile`, `.golangci.yml` (including the logging rules of §4.3), `tools/filelint`, `tools/lintcheck`, `internal/buildinfo`, `internal/clock`, `internal/secret`, `internal/logging` and its bridge subpackages (§4.2.7), `internal/configload` (§13.2), Dockerfiles, CI recipe in `README.md` | none | `make lint test build` succeed on the empty skeleton; `filelint` rejects each fixture violation; a fixture file that imports `log/slog` or calls `zap.L()` fails lint; `logging` tests of §20.2 pass |
| WP-01 | Domain core | `internal/naming`, `internal/instancespec` (types, `Validate`, sizing, `EnvironmentSettings`), `internal/engine/capabilities.go` | WP-00 | §6 implemented; tests of §20.2 for both packages |
| WP-02 | Kubernetes API | `api/v1alpha1`, CRD generation into `api/crds/`, `tools/crdwrap` (§19.3), `internal/foreignapi`, vendored upstream CRD schemas in `test/fixtures/crds` | WP-00 | CRDs generate; envtest accepts the §7 examples and rejects each CEL violation |
| WP-03 | Protocol | `agent.proto`, buf config, `internal/agentpb` | WP-00 | `buf lint` clean; generated code compiles |
| WP-04 | API contract | `api/openapi/portal.yaml` covering all of §14; oapi-codegen config for server and CLI client; `@hey-api/openapi-ts` config | WP-01 | **First**, a pilot document (two endpoints, one nullable property, one `POST` action path, one list envelope) goes through all three generators and the request-validation middleware, confirming the OpenAPI 3.0.3 choice of §14. Then the full document validates and all three generators produce compiling code |

### M1: Controller

| ID | Package | Scope | Depends on | Acceptance |
|---|---|---|---|---|
| WP-10 | Chart rendering | `tools/vendor-chart`, `controller/chart` (§8.3, §8.5, §8.6): values, rendering, and **all** post-processing steps as pure functions, including the HAProxy TLS patch and the typed builders for NetworkPolicies, the Certificate and the PEM Secret | WP-02 | Golden renders; all chart **VERIFY** tests; the `controller/chart` regression cases of §20.2 |
| WP-11 | Apply and reconcile | `controller/apply`, `controller/redisinstance` steps 1 to 7, 11, 12 and 16 of §8.4; status and conditions (§8.13); deletion (§8.12), because an instance with a finalizer could not be deleted without it; the metrics `nanaki_redisinstance_phase` and `nanaki_controller_chart_info` (§8.14); `cmd/controller`. An instance with TLS reports `WaitingForCertificate` and gets no objects until WP-15. | WP-10, WP-12 | On kind: a `RedisInstance` reaches `Ready`; primary and read-only endpoints work |
| WP-12 | Credentials (basic) | `controller/credential` steady state (§8.9.1) | WP-02 | Secret generated once, metadata repaired when damaged, never regenerated; a Secret owned by someone else is refused |
| WP-13 | Engine clients | `internal/engine/{redisconn,sentinel,dragonfly}` | WP-00 | Engine integration tests of §20.3 |
| WP-14 | Rollout manager | `controller/rollout` (§8.7), its metrics (§8.14), restart annotation handling, scale-down pre-step and Sentinel membership reset (§8.7.6) | WP-11, WP-13 | `Decide` table tests including the regression cases of §20.2; e2e upgrade and restart show exactly one failover; "Restart is real" e2e suite |
| WP-15 | TLS and network policy | Reconciling the generated objects of WP-10 in the cluster: Certificate and derived Secret (§8.10), their place in apply and inventory (§8.6 step 9), TLS clean-up (§8.4 steps 8 and 15), `controller/tlssecret` janitor | WP-11 | Redis TLS and Network policy e2e suites |
| WP-16 | Volumes and deletion | §8.8, scale-down clean-up (§8.4 step 14), the e2e suites for deletion and name reuse (the code for both is in WP-11) | WP-11, WP-14 | Unit and envtest coverage; delete e2e leaves no PVCs; StatefulSet recreation and Deletion and name reuse e2e suites |
| WP-17 | Key Vault | `controller/keyvault`, its metric (§8.14), §8.9.4, finalizer | WP-12 | Fake-store tests including 409 recovery; manual check against a real vault recorded |
| WP-18 | Rotation | §8.9.2, §8.9.3 | WP-13, WP-14, WP-17 | Rotation e2e suites for both engines; the `controller/credential` regression cases of §20.2 |

### M2: Portal core

| ID | Package | Scope | Depends on | Acceptance |
|---|---|---|---|---|
| WP-20 | Portal skeleton | `portal/config`, `portal/db` (migrations, sqlc), `portal/jobs`, `portal/events`, `portal/audit` (`Record`, which every later Portal package calls), ops listener, `cmd/portal` with the subcommands `serve` and `migrate`, and `make dev-services` with the seeded Keycloak realm (§19.6) | WP-00 | Migrations apply; `LISTEN/NOTIFY` integration test; health endpoints; `dev-services` starts PostgreSQL and Keycloak; the `portal/audit`, `portal/jobs` and `portal/db` regression cases of §20.2 |
| WP-21 | Auth | `portal/auth`, `portal/authz`, `internal/outbound`; the start of `portal/httpapi`: listener, request IDs, client addresses, error envelope, `/auth/*`, `GET /auth/config` and `GET /me` (signing out needs the CSRF token that it returns) | WP-20 | Browser login against the dev Keycloak; bearer verification; authz matrix test |
| WP-22 | Catalog and teams | `portal/catalog`, `portal/teams`, catalog import/export (`portal catalog`) | WP-20, WP-01 | CRUD with validation; export → import round trip on an empty database |
| WP-23 | HTTP API | `portal/httpapi`: the remaining middleware of §13.15 (request log, body limit, security headers, rate limits, request validation), the remaining error codes, static assets; handlers for §14.2, §14.3, §14.8, §14.9 (catalog, teams, users, clusters, tokens, environments) | WP-04, WP-21, WP-22 | Contract tests: every implemented endpoint returns responses valid against the OpenAPI document |

### M3: Agent and hub

| ID | Package | Scope | Depends on | Acceptance |
|---|---|---|---|---|
| WP-30 | Stream | `agent/stream`, `agent/config`, `cmd/agent`; `portal/hub` server, token auth, session registry, heartbeat, supersede | WP-03, WP-20 | `bufconn` integration tests of §20.3 |
| WP-31 | Inventory | `agent/inventory`, `agent/access`; hub snapshot and instance ingest (§13.7.3, §13.7.4); `GET /instances`, `GET /instances/{id}` | WP-01, WP-02, WP-13, WP-23, WP-30 | Managed and unmanaged instances on kind appear in the API with correct phases |
| WP-32 | Metrics | `agent/sampler`; hub metrics ingest; `portal/metrics`; metrics endpoint | WP-31 | Samples flow end to end; bucketed query tests |

### M4: GitOps

| ID | Package | Scope | Depends on | Acceptance |
|---|---|---|---|---|
| WP-40 | Manifests | `internal/manifest` (§9, §10.2) | WP-01, WP-02 | Golden and contract tests |
| WP-41 | Git and local provider | `gitops/gitrepo`, `gitops/localprovider`, `tools/devsync` (built on `controller/apply`), `make dev-up` (the kind cluster, on top of WP-20's `dev-services`) | WP-02, WP-11, WP-20 | Push, read, diff against a local bare repo; dev stack starts |
| WP-42 | Bitbucket | `gitops/bitbucketdc`, webhook endpoint | WP-20 | Fixture-based client tests; signature tests; optional live contract test behind an environment variable |
| WP-43 | Change requests | `portal/gitops` worker and approvals; `portal/instances` create, update, delete, validate; change request endpoints (§14.7) | WP-40, WP-41, WP-23, WP-31 | Redis and Dragonfly provisioning e2e on the local provider; approval flow e2e |
| WP-44 | Indexer | §13.6.7, drift detection, `portal reindex`, admin gitops endpoints | WP-43 | Drift and rebuild e2e suite |

### M5: Operations

| ID | Package | Scope | Depends on | Acceptance |
|---|---|---|---|---|
| WP-50 | Operations core | `portal/operations`; `agent/commands` dispatcher; `restart`, `flush`; operation endpoints | WP-31, WP-14 | Restart and flush e2e for managed Redis, Dragonfly and unmanaged redis-ha |
| WP-51 | Diagnostics | All kinds of §6.11 and §11.8.3. (The capability matrix is WP-01 and its endpoint `GET /capabilities` is WP-23.) | WP-50 | Each kind returns the specified shape on both engines where supported |
| WP-52 | Credentials operations | Reveal (D-27), `rotate_credentials`, Dragonfly TLS reload (§11.9) | WP-50, WP-18 | Seal/open tests; reveal e2e; rotation e2e through the Portal |
| WP-53 | Events and reporting | SSE endpoint, activity timeline, audit queries, Dragonfly licence accounting | WP-43, WP-50 | SSE delivers and filters by team; licence totals match fixtures |

### M6: Frontend

| ID | Package | Scope | Depends on | Acceptance |
|---|---|---|---|---|
| WP-60 | Shell | Build setup (including the Node stage of `build/portal.Dockerfile` and the web step of `make build`), theme, session, API client, event stream, shared components (§15.2 to §15.5) | WP-04 | Component tests; signed-in shell renders against MSW |
| WP-61 | Instances | List and detail (Overview, Activity) | WP-60, WP-31 | §15.7.1 and the Overview tab against the dev stack |
| WP-62 | Provision and changes | Provision, edit, delete; change request pages | WP-61, WP-43 | Playwright: provision to ready; edit to approval to applied |
| WP-63 | Operations and metrics | Dialogs, diagnostics views, Metrics tab | WP-61, WP-51, WP-52, WP-32 | Playwright: restart, flush, reveal, one diagnostic; charts render with gaps |
| WP-64 | Teams and admin | §15.7.5, §15.7.6 | WP-60, WP-23 | CRUD flows; token shown exactly once |

### M7: CLI, packaging, hardening

| ID | Package | Scope | Depends on | Acceptance |
|---|---|---|---|---|
| WP-70 | CLI | §16 | WP-04, WP-32, WP-43, WP-51, WP-52 | Device login against dev Keycloak; each command against the dev stack; exit codes |
| WP-71 | Charts and docs | `charts/nanaki-portal`, `charts/nanaki-cluster`, `deploy/argocd`, `deploy/postgres`, `docs/install.md`, `docs/runbooks.md` | WP-11, WP-17, WP-20, WP-23, WP-30, WP-44, WP-52 | `helm lint`; `helm template` output validates; install on kind from the charts |
| WP-72 | End-to-end | All suites of §20.4 wired into `make test-e2e`, and the Playwright suite of §15.11 into `make test-ui-e2e` | everything above | Both targets pass twice in a row from a clean cluster |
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
| 3 | **Scale assumption.** Nothing in this design depends on a small fleet, but its defaults (30-second sampling, one PostgreSQL instance, a per-user Bitbucket rate limit of 4 requests per second) were chosen for **up to about 25 clusters and 1,000 instances**, managed and unmanaged together. That is roughly 3 million metric rows a day and 5 GB of metric storage at the default retention. A substantially larger fleet should raise `agents.metricsInterval` or shorten `retention.metrics` first. | The owner, by stating the expected fleet size | Nothing, unless the fleet is much larger |
| 4 | **Namespace resource policies.** If the engine namespaces enforce a `LimitRange` or `ResourceQuota` that requires CPU limits on every container, the defaults here would be rejected: the Redis container has no CPU limit unless `redis.cpuLimitMillis` is set, and the sidecar defaults in the Controller config (§8.2) set memory limits only. Both are configurable. | Whoever prepares each target cluster (§19.5) | Pods starting, in clusters with such policies |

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
- The Redis rotation grace period is best-effort: a pod that restarts during it accepts only the new password for up to 30 seconds (§8.9.2).
- Dragonfly has no read-replica endpoint: clients reach the master on 6379 only. PROJECT.md asks for the 6379/6380 split for Redis, and the Dragonfly operator creates a master Service only.
- Unmanaged redis-ha releases that are TLS-only or use Sentinel passwords are reported but not fully operable (§11.6). The owner confirmed that none exist today.
- A Dragonfly instance with one replica has downtime on every restart, upgrade or resize.
- Volume expansion needs a StorageClass that allows it; there is no shrink.
- Metrics history is at most the retention window (default 7 days) and one aggregated series per instance; per-pod history lives in the existing Prometheus stack.
- English-only UI.

### 22.4 Future work (explicitly out of scope now)

End-to-end Redis TLS; adoption of unmanaged instances; per-team quotas and cost reports; scheduled password rotation; backup and restore workflows (Redis RDB export, Dragonfly snapshots to object storage); additional Git providers (the interfaces of §13.6.1 are the seam); key-space analysis diagnostics (big keys, hot keys) with safe sampling; Slack or e-mail notifications for approvals and failures; maintenance windows for rollouts; Valkey as a third engine option; an MCP or API-token surface for automation beyond the CLI.

### 22.5 Design review record

The first draft of this specification was put through an adversarial review (`SPEC_REVIEW.md`: 56 findings and 12 questions for the owner). Each finding was checked against the draft and, where it rested on a claim about a tool, against the tool. This section records the outcome so that a reader of the review can see what became of each point.

**Accepted and incorporated.** Unless listed further down, every finding was accepted, usually with the fix the review proposed. The principal changes, by review section:

| Review | Finding | Where it is now specified |
|---|---|---|
| 1.1 | Every healthy instance shown as stale after two minutes | D-36, §6.9, §13.7.4, §14.4 |
| 1.2, 1.3, 1.4 | Rollouts reported complete before starting; step timeouts measured from the rollout start; an unready master could be deleted; no split-brain guard | D-35, §7.1 (`stepStartedAt`), §8.7.1 to §8.7.3 |
| 1.5 | Dragonfly certificate reload never triggered by a renewal | §11.3 (Certificate informer), §11.9 |
| 1.6, 1.14 | Managed deletes never completing; late reports reviving deleted rows; cancel racing the worker; change requests stuck in `merged` | D-32, §6.10 (`superseded`), §13.6.5, §13.7.4 |
| 1.7 | Deletion racing Key Vault clean-up and name reuse | D-39, §8.12, §11.5.2 |
| 1.8 | Rotation: crash could lose the working password; second rotation during the final rollout; no resume condition; no timer requeue; no exclusion with rollouts | D-34, §7.2, §8.9 |
| 1.9 | TLS objects and Secrets never removed; PEM concatenation; mount path | D-39, §8.4 steps 8 and 15, §8.6 step 9, §8.10 |
| 1.11, 1.12 | Stale Sentinel membership after scale-down; announce Services pruned too early; expansion ordering, phase flash and offline resize | §8.6.1, §8.7.6, §8.8, §8.13 |
| 1.13 | A second update could revert the first; render inputs never stored; HTML escaping in the spec annotation | §6.4 (`CanonicalJSON`), §10.2, §13.6.5 ("The transition to `merged` updates the instance", stale-base check) |
| 1.15, 2.6 | Empty monitoring list opening a policy to everyone; a monitoring namespace having admin access to Dragonfly | §6.12 (`monitoringPodSelector`), §8.11, §9.4 |
| 2.1 | Approval bypass through Bitbucket | D-33, §13.6.6, §17.6, §19.5 |
| 2.2, 2.3, 2.7, 2.8 | Unverified e-mail granting admin; per-request user writes; event streams outliving authorisation; inline script blocked by the CSP; redirect, redaction and logout gaps | §13.3, §13.13, §13.15, §15.3, §11.8.3 |
| 2.4, 2.5 | Config injection through a hand-written resource; a credential pointed at another instance's Secret | §7.1 (CEL), §8.4 step 5, §7.2 (no `secretName` field), §8.9.1 |
| 3.1, 3.2 | No private CA or proxy configuration; database transactions held across HTTP calls | §13.2, §19.2, §19.3, D-32 |
| 3.3, 3.4 | Snapshot framing; lost commands never redelivered; unbounded result cache; two live sessions for one cluster | §11.2, §11.8, §13.7.2, §13.8 |
| 3.5, 3.6, 3.7 | Licence check race; one bad timestamp failing a batch; fixed 30-second bucket; rates zeroed by one pod restart | §13.10, §13.7.5, §13.9, §11.7 |
| 3.9 A to L | Twelve contradictions in layout, linting, CRD packaging, embedding and signatures | §4.1 to §4.5, §4.2.7, §6.5, §8.5, §10.2, §13.6.1, §13.15, §19.2, §19.3 |
| 3.10 | Image pattern, clone corruption, retention foreign keys, audit in rolled-back transactions, advisory lock handling, metric series leak, namespace discovery, deactivated catalog entries, flush on a pooled connection, standard-library UUIDs | §7.1, §13.6.2, §13.5, §13.14, §13.12, §8.14, §8.1, §6.5, §11.8.2, §5.2 |
| 4.1 to 4.3 | Missing contracts: list envelope, admin schemas, response fields the UI needs, update semantics, status rules, error mappings, catalog file format, configuration loading, CLI flags and lookups | §14.1, §14.4, §14.7, §14.9.1, §13.1, §13.2, §15, §16 |
| 5.1, 5.2 | Work-package dependencies and ownership; untested network policy, certificate reload, UI suite | §21, §19.6, §20.2 (regression cases), §20.4 |

**Accepted, with a different fix from the one proposed.**

| Review | Proposed | Adopted instead, and why |
|---|---|---|
| 1.8 (crash during the grace period) | Accept that the grace period ends early, or guarantee no breakage | Keep both passwords asserted every 30 seconds during the grace period. This bounds the exposure without redesigning the rotation, and the remaining 30-second window is documented (§8.9.2, §22.3). |
| 2.5 (mutable `secretName`) | Add an immutability rule | Remove the field. The Secret name is derived, which closes the hijack path entirely rather than only after creation (§7.2). |
| 3.2 (locks across HTTP) | Lease the row in the handler, call Bitbucket, commit | Handlers record intent and the worker acts (D-32). This also fixes 1.14, with one code path talking to Bitbucket instead of two. |
| 3.9 B (`klog` installer) | One installer function in `internal/logging` | A separate subpackage per bridge, so that the Portal does not link controller-runtime (§4.2.7). |
| 4.3.1 (shaded chart bands) | A custom SVG overlay | A separate Availability chart, which needs no custom drawing (§15.7.3). |
| 1.9.3 (cert-manager leaves Secrets) | Document cert-manager's owner-reference flag | A small janitor reconciler, so no cluster-wide cert-manager setting is required and Dragonfly is covered too (§8.10). |

**Stated as fact by the review, treated here as something to verify.**

| Review | Claim | Treatment |
|---|---|---|
| 1.9.1 | Toggling TLS restarts every Redis pod, because the chart hashes the whole ConfigMap | Research on chart 4.52.0 indicated separate checksums for the Redis and HAProxy templates, so this is not assumed either way. A test renders with and without TLS and requires identical StatefulSet pod templates; the fallback (recomputing the checksum over Redis keys only) is specified if it fails (§8.6 step 7). |
| 1.10 | Volumes of scaled-down Dragonfly pods are never deleted and leak to the next instance | The Kubernetes behaviour described is doubtful (the StatefulSet remains owner of such claims), but `whenScaled: Delete` is simpler, matches Redis, and removes the question, so it was adopted with an e2e assertion (§9.2). |
| 1.12.1 | Orphaned `ControllerRevision` objects collide on recreation | A recreated StatefulSet normally adopts them. Not changed; covered by the StatefulSet recreation e2e suite (§8.8, §20.4). |

**Not adopted.**

| Review | Point | Reason |
|---|---|---|
| 3.8.2 | Support unmanaged releases with Sentinel passwords | The owner confirmed that existing releases use chart defaults (§22.1 item 8). A fallback through `ROLE` is specified and the limitation is documented (§11.6). |
| Question 6 | A read-replica Service for Dragonfly | Outside PROJECT.md and outside what the operator provides. Recorded as a limitation (§22.3). |

**The review's twelve questions for the owner.** None needed to block the specification. Each was resolved by the more conservative option, which the owner can overturn:

| Question | Resolution |
|---|---|
| 1. Who may approve in Bitbucket | Platform admins only, not the requester; "needs work" blocks (D-33) |
| 2. Internal CA and proxies | Supported by configuration in all three binaries, whether or not they are needed |
| 3. May TLS toggling restart Redis | No; guarded by a test, with a specified fallback |
| 4. Dragonfly volumes on scale-down | Deleted |
| 5. Snapshot volume without a schedule | Supported, as "On shutdown only" |
| 6. Dragonfly read replicas | Not in v1 |
| 7. Non-default existing redis-ha releases | None exist; limitations documented |
| 8. Grace period across a pod crash | Best-effort, bounded at 30 seconds |
| 9. Deactivated cost centers and disabled config keys | Unchanged values stay valid on update |
| 10. OpenAPI version | 3.0.3 (D-38) |
| 11. `DELETE` with a body | Replaced by `POST /instances/{id}/delete` (D-38) |
| 12. Scale and namespace policies | Stated as assumptions in §22.1, items 3 and 4 |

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
