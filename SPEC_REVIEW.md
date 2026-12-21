# Nanaki `SPEC.md` — Adversarial Review

| | |
|---|---|
| **Reviewed document** | `SPEC.md` (Draft v1 for implementation, dated 2026-12-21, 5,111 lines) |
| **Reference brief** | `PROJECT.md`, `img.png` |
| **Review stance** | Adversarial end-to-end architecture, Kubernetes/engine, distributed-systems, security, API/UI/CLI, and implementability audit |
| **Overall verdict** | **Strong architectural foundation, NOT yet ready for autonomous end-to-end implementation.** The core design (three planes, GitOps + Argo CD, outbound gRPC agents, sealed credential reveal, pure-function decision cores) is sound, but the spec currently contains **critical runtime bugs, security bypasses, data-leakage hazards, internal contradictions, and underspecified contracts** that will either break in production or force implementers to invent incompatible behavior across work packages. |

---

## Summary of Findings

| Severity | Count | Categories |
|---|---|---|
| **P0 — Critical (Broken as Designed / Data Loss / Lockout / Security Bypass)** | 15 | Rollout manager, credential rotation, Dragonfly cert reload, stale-badge bug, deleted-instance lifecycle, TLS toggle vs Redis pods, PVC cross-team data leak, Bitbucket approval bypass, GitOps merge/indexer race, cancel/worker race, NetworkPolicy empty-list exposure, secret leaks on delete |
| **P1 — High (Security Flaws, Concurrency Races, Architectural Contradictions)** | 19 | SSE stale authz, `bootstrapAdmins` claim check, Redis config value injection, CSP blocking MUI script, DB lock across HTTP I/O, missing corporate CA config, Hub supersede race, Dragonfly vCPU race, Agent outbox/snapshot & operation redelivery bugs, volume expansion orphan hazard, import/linter/Helm/embed contradictions |
| **P2 — Medium (Contract Gaps, API/UI/CLI Mismatches, Missing Specs)** | 22 | Undocumented admin CRUD schemas, missing UI fields in API, pagination ambiguity, `DELETE` body hazard, CLI lookup/flags/URL format, OpenAPI 3.1 codegen risk, `koanf` env mapping, work-package dependency graph errors, testing blind spots |
| **Owner Decisions Required** | 12 | Unresolved product, operational, security, and environment questions that need explicit answers before locking v2 |

---

## 1. Critical Runtime, Distributed-Systems & Kubernetes Design Bugs (P0)

### 1.1 Every healthy instance is permanently marked "Stale" after 2 minutes
* **Where:** §11.3 (line 2451) vs. §13.7.4 (line 3835) vs. §14.4 (line 4064)
* **Defect:** The Agent suppresses identical `InstanceUpdate` messages (§11.3: *"identical messages are not resent"*). Heartbeats and metric batches do not update `instances.observed_at`. However, §14.4 defines `InstanceSummary.stale` as `cluster disconnected or observedAt older than 2 minutes`.
* **Impact:** Two minutes after connecting, every healthy, stable instance across the entire fleet flips to `stale: true` and renders a permanent warning badge (`StaleBadge: "Stale since ..."`) in the UI until something crashes or changes.
* **Fix:** Define `stale` from cluster heartbeat freshness and observation presence: `!cluster.connected || (now - cluster.last_heartbeat_at > disconnectAfter) || instance.observed_at IS NULL`. Clarify in §14.4 that `observedAt` is either last state-change time or `max(instance.observed_at, cluster.last_heartbeat_at)` while connected.

### 1.2 Rollout Manager falsely completes `restart` and updates in <1 s with zero pods replaced
* **Where:** §8.4 step 10–11 (lines 1613–1614), §8.7.1–8.7.2 (lines 1719–1762), §8.13 (line 1953)
* **Defect:** `rollout.Snapshot` does not include `StatefulSet.generation` vs. `StatefulSet.status.observedGeneration`, and Rule 1 (`No pod is outdated → None`) does not check that the StatefulSet controller has processed the latest apply. Immediately after Step 10 applies a pod template change (such as `restarted-at`), `sts.Status.UpdateRevision` is still the *old* revision. Step 11 runs in the same reconcile, sees all pods matching the old `UpdateRevision`, returns `None`, and Step 13 sets `RolloutComplete=True` and `status.observedRestartRequest = <new value>`.
* **Impact:** The Agent immediately observes `status.observedRestartRequest` matching its patch and reports the `restart` operation `SUCCEEDED` with zero pods actually restarted. Upgrades and config changes similarly flash `Ready` before starting.
* **Fix:** Add `Generation`, `ObservedGeneration`, and `CurrentRevision` to `rollout.Snapshot`. Add Rule 0 before Rule 1: if `ObservedGeneration < Generation` or `UpdateRevision == ""`, return `Wait{"waiting for statefulset controller"}`. Never update `status.observedRestartRequest` unless every pod's template actually carries the requested timestamp and `ObservedGeneration == Generation`.

### 1.3 Rollout Manager `StepStartedAt` bug causes false stalls on healthy rollouts
* **Where:** §7.1 `RolloutStatus` (lines 1317–1325), §8.7.1–8.7.2 (lines 1725, 1755–1761)
* **Defect:** `RolloutStatus` has only a single timestamp (`StartedAt`), which §8.7.1 feeds directly into `Snapshot.StepStartedAt`. Rules 2, 3, 5, and 8 compare `Now - StepStartedAt` against `podReadyTimeout` (10 m) and `failoverTimeout` (60 s).
* **Impact:** If `StartedAt` tracks rollout start (as needed by `nanaki_controller_rollout_duration_seconds` in §8.14 and UI elapsed display), a healthy 5-pod rollout taking 3 minutes per pod falsely stalls on pod 4 (`> 10m`), and any 2-second Sentinel agreement pause after the first pod rolls immediately triggers a false stall (`> 60s`). Conversely, if `StartedAt` resets per step, total rollout duration metrics and UI start times are wrong, and the spec never defines when a "step" changes.
* **Fix:** Split `RolloutStatus` into `StartedAt` (rollout start) and `StepStartedAt` (reset whenever `(Step, Pod)` changes).

### 1.4 Rollout Manager Rule 4 kills an outdated master without failover, and ignores split-brain
* **Where:** §8.7.2 Rule 4 (line 1757), §8.7.3 (line 1773)
* **Defect:**
  1. Rule 4 (`An outdated pod is not Ready → DeletePod`) executes *before* Rule 5 (`Master == nil`) and *before* checking whether that pod is the current master. A transient readiness blip on the master (e.g., slow RDB fork or probe jitter) causes the Controller to hard-delete the live master without `CLIENT PAUSE`, replica catch-up, or `SENTINEL FAILOVER`.
  2. §8.7.3 sets `Master` whenever a Sentinel majority agrees and that pod reports `Role == "master"`, without checking if a *second* pod also reports `Role == "master"` (split-brain).
* **Impact:** Uncoordinated master deletion causes avoidable data loss and write errors; deleting pods during a split-brain can destroy the sole pod holding recent writes.
* **Fix:** Exclude the Sentinel-known master (and any pod reporting `Role == "master"`) from Rule 4, or wait for `failoverTimeout` / failover first. Add an explicit split-brain guard (`count(Role == "master") > 1 → Wait / Stall`).

### 1.5 Dragonfly certificate reload (§11.9) never triggers on cert-manager renewal
* **Where:** §11.3 (lines 2439–2451), §11.9 (lines 2662–2671), §11.10 (line 2685)
* **Defect:** §11.9 relies on inventory rebuilds to read `Secret/<name>-tls`, compare its `tls.crt` SHA-256 against `tls-reloaded-hash`, wait 120 s, and run `CONFIG SET tls true`. However, the Agent **does not watch Secrets or Certificates** (RBAC only grants `get` on Secrets, no `list`/`watch`), and inventory rebuilds are only triggered by informer events on watched objects or pod role changes.
* **Impact:** When cert-manager renews `Secret/<name>-tls` 30 days before expiry, **nothing triggers an inventory rebuild**. Dragonfly continues serving the old certificate until it expires and breaks all TLS clients.
* **Additional gaps in §11.9:**
  * Does not specify what happens if `CONFIG SET tls true` succeeds on pod-0 and fails on pod-1 (annotation must NOT be patched unless all pods succeed).
  * `Endpoints.certificate_not_after` (§12.3 line 2931) has no defined source in §11.5.1 or §11.5.2 (and Dragonfly's §11.5.2 omits `ca_pem` entirely); without a periodic check, `certificate_not_after` also goes stale on renewal.
* **Fix:** Add a dedicated periodic reconciliation loop in the Agent (e.g., every 5 minutes) for managed TLS Dragonfly instances (or watch `Certificate` resources via `foreignapi` with read-only RBAC, which exposes `status.revision` and `status.notAfter` without granting Secret `list`/`watch`!). Explicitly specify parsing `tls.crt` (or `Certificate.status.notAfter`) for `certificate_not_after` and `ca.crt` for `ca_pem` on both engines.

### 1.6 Managed instances never complete deletion (`deleted_at` is never set; late updates can resurrect them)
* **Where:** §6.9 (lines 960, 964), §13.6.5 `merged` handler (lines 3735–3736), §13.7.4 (lines 3823, 3833)
* **Defect:**
  1. `DeriveStatus` Rule 1 requires `deleted_at` to be set for an instance to enter status `deleted` (and free its name in the partial unique indexes of §13.5). Yet §13.7.4 sets `deleted_at = now()` only for *unmanaged* instances, and §13.6.5's `merged` handler marks the delete change request `applied` without setting `instances.deleted_at = now()` or transitioning the instance to `deleted`.
  2. If a user deletes an instance that was never observed yet (e.g., Argo CD was lagging after `create`), `merged` sees "no observed resource" and immediately completes the delete even if Argo CD is about to apply the earlier `create` commit.
  3. §13.7.4 step 1a matches incoming `InstanceUpdate`s by `instance-id` annotation without filtering out `status = 'deleted'`, allowing a late Agent report to overwrite/resurrect a deleted row.
* **Impact:** Deleted managed instances stay stuck in `deleting` forever and permanently lock their names; race conditions on rapid delete can resurrect deleted instances.
* **Fix:** Explicitly set `instances.deleted_at = now()` and `status = 'deleted'` atomically when a `delete` change request transitions to `applied`. Exclude `deleted`/`rejected` rows in Hub lookup step 1a. Require that for `delete` of a never-observed instance, the indexer has confirmed the delete commit (or wait until `git_present = false` and a post-merge snapshot).

### 1.7 `RedisInstance` & Dragonfly deletion races with `InstanceCredential` Key Vault cleanup, blocking name reuse
* **Where:** §8.12 (lines 1921–1927), §9.1 (line 2018), §20.4 (line 4910)
* **Defect:**
  1. `RedisInstance`'s finalizer removes itself in Step 3 *before* `InstanceCredential` is deleted, relying on Kubernetes garbage collection afterward. As soon as `RedisInstance` disappears, the Agent sends `InstanceRemoved`, the Portal marks the instance `deleted`, and the name becomes reusable. Meanwhile, `InstanceCredential/<name>` can stay `Terminating` for up to 10 minutes waiting on Azure Key Vault `DeleteSecret`.
  2. For Dragonfly, `Dragonfly` and `InstanceCredential` are siblings pruned concurrently by Argo CD, creating the exact same race.
  3. If a user recreates `<name>` during that window, the new `RedisInstance` (or Argo CD for Dragonfly) collides with the terminating `InstanceCredential/<name>`, or the old finalizer deletes the Key Vault secret *after* the new instance's creation starts.
* **Fix:** In `RedisInstance` finalization (§8.12), explicitly delete the child `InstanceCredential` and wait until it returns `NotFound` *before* removing the `RedisInstance` finalizer. For Dragonfly, either hold deletion completion in the Agent/Portal until both `Dragonfly` and `InstanceCredential` are gone, or give `InstanceCredential` a unique/name-versioned finalization guard and document the Argo CD sync-wave ordering (`argocd.argoproj.io/sync-wave`) for deletion. Also specify explicitly that the 10-minute Key Vault timeout is measured from `metadata.deletionTimestamp`.

### 1.8 Redis password rotation has crash-lockout, double-rotation lockout, and grace-period auth failures
* **Where:** §7.2 (lines 1453–1460), §8.5 (line 1629), §8.6 step 6 (line 1692), §8.9.1–8.9.3 (lines 1818–1854)
* **Defects (five interlocking bugs):**
  1. **Crash-consistency lockout:** In `Generate` (§8.9.2), if the Controller updates the Kubernetes Secret (`previous-password ← P1`, `password ← P2`) and crashes *before* patching `InstanceCredential.status` (`passwordVersion++`, `observedRotationRequest`), on restart it sees `rotate-requested-at != observedRotationRequest` again, generates `P3`, overwrites `previous-password` with `P2`, and permanently loses `P1`. Neither Controller nor Agent can authenticate to running `P1` pods anymore.
  2. **Double-rotation lockout & dead `Finalizing` phase:** When `now >= finalizeAfter`, §8.9.2 immediately sets `finalizedVersion = passwordVersion` and `rotation = nil` *before* the `RedisInstance` rollout has replaced the Redis pods. (`RotationStatus.Phase = "Finalizing"` in §7.2 is never even entered!) A second rotation requested before the rollout finishes overwrites `previous-password` with `P2` while pods still run `P1`, causing permanent lockout.
  3. **Missing resume condition & timer requeue:** §8.9.1 triggers rotation only when `rotate-requested-at != observedRotationRequest`, leaving partial-apply retries (`acceptedVersion < passwordVersion`) underspecified for both Redis and Dragonfly (§8.9.3 has no retry/partial-apply spec at all). And §8.9.2 never specifies returning `RequeueAfter: time.Until(finalizeAfter)` during `DualPassword`.
  4. **Grace-period breakage on pod restart & `split-brain-fix`:** Because `Generate` overwrites Secret key `password` with `P2` immediately, any Redis pod that crashes/restarts during the 15-minute grace period boots with `requirepass P2` ONLY (losing `P1`). If the master restarts, `P1` clients immediately break during the promised grace period, AND `split-brain-fix` containers on the non-restarted pods (whose `AUTH` env var is still `P1`) fail auth against the restarted pod.
  5. **Concurrency with GitOps rollouts & paused instances:** Mutual exclusion (§11.8) only blocks concurrent Agent operations; nothing blocks rotating passwords during an active upgrade/resize rollout or while `RedisInstance.spec.paused == true`.
* **Fix:**
  * Persist `nanaki.jkratz55.github.io/rotate-requested-at` on the Secret atomically when writing the new password; check the Secret's annotations before generating a new password.
  * Keep `status.rotation.phase = "Finalizing"` (blocking new rotations!) until `RedisInstance` confirms all pods are updated to `credentials-version == passwordVersion` (and refuse to start rotation if `RedisInstance` is paused or mid-rollout).
  * Explicitly drive `credential.Reconciler` state machine from `(passwordVersion, acceptedVersion, finalizedVersion, Secret annotations)` with explicit `RequeueAfter`.
  * Verify `split-brain-fix` and pod-crash behavior during the grace period, or explicitly document that a master crash during the grace period ends the grace period early.

### 1.9 Toggling Redis TLS contradicts "Redis pods are not restarted" (and leaks TLS Secrets)
* **Where:** §6.2 (line 718), §8.4 step 7 (line 1610), §8.6 step 7 (line 1693), §8.10 (lines 1869–1896), §20.3 (line 4901), §20.4 (line 4911)
* **Defects:**
  1. §8.6 step 7 edits `haproxy.cfg` inside ConfigMap `<name>-configmap` — the *same* ConfigMap that holds `redis.conf`, `sentinel.conf`, and `init.sh` in DandyDeveloper `redis-ha`. In that chart, the Redis `StatefulSet` carries `checksum/init-config` hashed over the *entire* `redis-ha-configmap.yaml`. Toggling `haproxy.tls.enabled` changes `haproxy.cfg` inside `<name>-configmap`, which changes `checksum/init-config` on the Redis StatefulSet, **rolling every Redis pod** — directly contradicting §8.10 line 1896 and breaking the Redis TLS e2e test in §20.4!
  2. When `spec.tls` is toggled OFF, Step 7 of §8.4 only runs *"If `spec.tls` is set"* and neither `Certificate` nor `Secret/<name>-proxy-tls` is produced by the chart renderer (Step 1 of §8.6 even forbids `Certificate` and `Secret` in the kind allow-list!), so **neither is ever pruned** on TLS toggle-off.
  3. cert-manager does **not** set an ownerReference from `Certificate` onto `Secret/<name>-tls` by default (`--enable-certificate-owner-ref` defaults to `false`). When TLS is toggled off OR an instance (Redis **or** Dragonfly!) is deleted, **`Secret/<name>-tls` (containing private key material) is leaked forever** in the shared engine namespace and can collide with future instances of the same name.
  4. §8.10 concatenates `tls.crt` + `tls.key` into `tls.pem` without guaranteeing a trailing `\n` between them (HAProxy rejects malformed PEM concatenation). Also mounting `ProxyTLSSecret` at `certMountPath: /tmp/` (§8.5 line 1666) risks overlaying `/tmp` as a read-only filesystem.
* **Fix:**
  * Verify whether `redis-ha 4.52.0` uses a separate HAProxy ConfigMap or shared ConfigMap; if shared, recompute `checksum/init-config` in PostProcessor solely from the Redis/Sentinel keys of `<name>-configmap` (and hash `haproxy.cfg` onto the HAProxy Deployment only).
  * Explicitly delete `Certificate/<name>-tls`, `Secret/<name>-proxy-tls`, and `Secret/<name>-tls` when `spec.tls == nil` and in `RedisInstance` finalization. For Dragonfly, document `--enable-certificate-owner-ref` or have `InstanceCredential`/cleanup policy handle `Secret/<name>-tls` (or document cert-manager `secretTemplate` / retention caveat).
  * Normalize newlines when joining `tls.crt` + `tls.key`, and verify `haproxy.tls.certMountPath` does not break `/tmp` writes.

### 1.10 Dragonfly `whenScaled: Retain` causes orphaned PVCs and cross-team data leakage
* **Where:** §9.2 (line 2043), §9.3 (line 2160), §20.4 (line 4913)
* **Defect:** Dragonfly manifests set `persistentVolumeClaimRetentionPolicy: {whenDeleted: Delete, whenScaled: Retain}`. In Kubernetes, `whenDeleted: Delete` only attaches deletion ownerReferences to PVCs for currently active ordinals (`< replicas`). If Team A creates a 3-replica Dragonfly instance `cache` with snapshots/tiering, scales it down to 1 replica (`df-cache-1`, `df-cache-2`, `tiering-cache-1`, `tiering-cache-2` are retained without StatefulSet ownerReferences), and later deletes `cache`, **PVCs 1 and 2 are NEVER deleted**.
* **Impact:**
  1. Cloud disks leak forever (violating §20.4 "delete removes PVCs" and inconsistent with Redis §8.4 step 12 which deletes scaled-down PVCs).
  2. **Cross-team data leak:** If Team B later creates a 3-replica Dragonfly instance named `cache` in the shared `dragonfly` namespace, pods 1 and 2 silently mount Team A's leftover snapshot/tiering PVCs and load Team A's cached data!
* **Fix:** Set `persistentVolumeClaimRetentionPolicy: {whenDeleted: Delete, whenScaled: Delete}` (consistent with Redis §8.4 step 12), OR verify Dragonfly Operator 1.9.0 behavior and add explicit PVC cleanup on delete/scale-down.

### 1.11 Redis scale-down (5 → 3) Sentinel quorum & stale-member hazard
* **Where:** §8.4 step 12 (line 1615), §8.6.1 (line 1704), §8.7.6 (line 1796)
* **Defect:**
  1. Redis Sentinel never forgets removed Sentinels automatically until `SENTINEL RESET *` is executed. When scaling 5 → 3, pods 0–2 continue knowing 5 Sentinels (majority = 3) while pods 3–4 are deleted. During the subsequent rollout of pods 0–2, while pod-2 is recreating, only 2 of the remembered 5 Sentinels are online — breaking failover quorum if a master fails mid-rollout — and if `redis-ha` persists `sentinel.conf` on the `/data` PVC rather than regenerating it cleanly on every init, dead Sentinels remain forever.
  2. Step 10 prunes `<name>-announce-3` and `<name>-announce-4` immediately when `spec.replicas` drops to 3, *before* pods 3 and 4 finish terminating.
* **Fix:** Verify where `sentinel.conf` lives in `redis-ha 4.52.0` and run `SENTINEL RESET mymaster` across remaining Sentinels after scale-down rollout completes. Defer pruning of `<name>-announce-<i>` (`i >= spec.replicas`) to Step 12 after no pod with ordinal `i` exists.

### 1.12 Volume expansion (`Orphan` delete) causes `ControllerRevision` collisions, `Pending` flashes, and scale-down bugs
* **Where:** §8.8 (lines 1798–1812), §8.13 (line 1947), §8.7.6 (line 1796)
* **Defect:**
  1. Deleting a StatefulSet with `propagationPolicy: Orphan` also orphans its `ControllerRevision` objects (same name `<name>-server-<hash>`, no ownerReference). Recreating the StatefulSet can collide with orphaned `ControllerRevision`s, incrementing collision counters and triggering unintended revision hash churn/rollouts.
  2. Between Step 3 (orphan delete) and Step 4 (next reconcile recreate), no StatefulSet exists, so §8.13 flashes `Phase: Pending`.
  3. On a combined **scale-down + memory/storage increase**, Step 8 deletes the StatefulSet *before* Step 10 runs the scale-down pre-step (§8.7.6). If the scale-down check reads `sts.Spec.Replicas` instead of counting existing pods, it skips `replica-priority 0` and failover, killing the master pod!
  4. If storage was expanded without a pod template change (e.g., manual Git edit) and the CSI driver requires offline filesystem resize (`FileSystemResizePending`), pods are never restarted so `VolumesReady` stays `False` forever.
* **Fix:** Delete orphaned `ControllerRevision`s (or recreate the StatefulSet immediately in the same reconcile loop after confirming deletion rather than waiting for the next reconcile, avoiding both the `Pending` flash and crash gap). Base the scale-down pre-step strictly on existing pods (`ordinal >= spec.replicas`), not `sts.Spec.Replicas`. Only patch PVCs with `ordinal < spec.replicas`. Trigger a rollout when `FileSystemResizePending` persists and no rollout is otherwise scheduled.

### 1.13 GitOps `desired_spec` race silently reverts updates, and `render_inputs` is never saved
* **Where:** §2.2 D-30, §10.2 (line 2257), §13.6.5 (lines 3716, 3725), §13.6.7 (lines 3770–3774), §14.4 (line 4143)
* **Defects:**
  1. The spec never defines *when* `instances.desired_spec` is updated on `PUT /instances/{id}`. Because D-30 allows submitting CR #2 immediately once CR #1 is `merged`, if `desired_spec` is updated only asynchronously by the `git-indexer`, CR #2 submitted right after CR #1 merges (or before the 30 s poll on an external merge) reads the stale pre-CR-#1 `desired_spec` and **silently reverts CR #1's changes**.
  2. `gitops.Worker` stores `render_inputs` on `change_requests.render_inputs` (§13.6.5 line 3716), but **nothing ever copies it to `instances.render_inputs`**. Consequently, `manifest.IsCanonical` (§13.6.7 line 3770) compares against `NULL` or stale creation inputs, falsely flagging `manifest_drift = true` after any environment setting update or DB rebuild.
  3. When a user makes a consistent hand-edit in Git changing `version` (updating both `spec` and `image`), `IsCanonical` using the old `instances.render_inputs` still renders the old catalog version and falsely flags `manifest_drift = true`.
  4. `manifest.Parse` (§10.2 lines 2237–2246) does not extract `requested-by`, which `IsCanonical` needs in `RenderMeta` to reproduce the exact bytes!
* **Fix:**
  * Update `instances.desired_spec`, `instances.render_inputs`, `instances.git_commit`, and denormalized columns atomically inside the transaction that marks a CR `merged` (for Portal merges), and have `PUT /instances/{id}` check `git_state` or base against the latest merged CR.
  * Have the Indexer copy `render_inputs` from the matching Portal CR when indexing a Portal commit; when `render_inputs` is `NULL` (post-DB-rebuild) or when `spec.Version` changed in a hand-edit, resolve current env + catalog version for `spec.Version`.
  * Add `RequestedBy string` to `manifest.Parsed`.
  * Explicitly require canonical JSON serialization via `json.NewEncoder` with `SetEscapeHTML(false)` (standard `json.Marshal` HTML-escapes `<`, `>`, `&`, contradicting §10.2 rule 3!) after unmarshaling from PostgreSQL `jsonb` (which reorders object keys).

### 1.14 `POST /change-requests/{id}/cancel` races with `gitops.Worker`, resurrecting cancelled PRs
* **Where:** §13.6.5 (lines 3709–3721), §13.6.6 (line 3754)
* **Defect:** The worker claims a `pending` row with a lease (`locked_by`, `locked_until`) and releases the DB transaction while performing `git push` and `Open` PR. If a user calls `cancel` during that window, `cancel` commits `status = 'cancelled'`, and seconds later the worker finishes `Open` PR and updates the row to `pr_open` — **resurrecting a cancelled change request and potentially auto-merging it**!
* **Additional bug in §13.6.5 `merged`:** If CR #1 (`update`) merges and CR #2 (`delete`) merges before Argo CD syncs CR #1, Argo CD prunes the resource directly. CR #2 becomes `applied`, while CR #1 stays `merged` forever because `observed_change_id` will never appear.
* **Fix:** Guard every worker state update with `WHERE id = $1 AND status = $expected AND locked_by = $replicaID`. If 0 rows are updated (e.g., cancelled concurrently), decline the opened PR and delete the remote branch. When a `delete` CR transitions to `applied`, close any earlier `merged` CRs for the same instance.

### 1.15 Empty `monitoringNamespaces` opens `NetworkPolicy` to the entire cluster
* **Where:** §8.6 step 2 (line 1688), §8.11 (lines 1908, 1915), §9.3 (lines 2106–2111)
* **Defect:** Step 2 of the PostProcessor strips empty maps and lists (`null`, `{}`, `[]`). In Kubernetes `NetworkPolicy`, an ingress rule with `from` omitted (or `from: []`) means **allow traffic from ALL pods in ALL namespaces**. If an environment sets `monitoringNamespaces: []`, generating a rule for port 9121 / 9101 with `from: []` (which Step 2 strips) opens metrics ports to every namespace. Worse, if `from: []` ever occurred on Dragonfly port 9999, it would expose unauthenticated root admin access cluster-wide.
* **Fix:** Explicitly specify in §8.11 and §9.3 that any `NetworkPolicy` ingress rule whose resolved peer list is empty **MUST NOT be emitted at all**, and add a unit test with `monitoringNamespaces: []` and `adminNamespaces: []` asserting no rule has an empty or omitted `from` slice.

---

## 2. Security Vulnerabilities & Trust-Boundary Gaps (P0/P1)

### 2.1 [P0] Bitbucket approval bypasses self-approval rules, admin-only approval, and `NeedsWork` vetoes
* **Where:** §2.1 D-16, §13.6.1 (lines 3652–3653), §13.6.5 `awaiting_approval` (line 3731), §13.6.6 (line 3749)
* **Defect:** `awaiting_approval` step 2 treats a PR as approved whenever `len(pr.Approvers) > 0`.
  1. It completely ignores `pr.NeedsWork` (even though `PullRequest.NeedsWork` is parsed and `pr:reviewer:needs_work` webhooks are wired!). One approval + one `NEEDS_WORK` still auto-merges!
  2. In Bitbucket Data Center, any user with repository read access (including the **developer who requested the change**) can approve an open PR unless explicitly restricted. Because `len(pr.Approvers) > 0` does not verify who approved, the requester can click Approve in Bitbucket and bypass `allowSelfApproval: false` and Platform-Admin-only approval for production environments!
* **Fix:**
  * Require `len(pr.NeedsWork) == 0` before merging.
  * Specify who counts as a valid Bitbucket approver (e.g., restrict to configured `gitops.approvedReviewers` / `defaultReviewers` slugs, or map Bitbucket approver email to a Portal platform admin who is not `requested_by`, or explicitly document that only Platform Engineering may have Bitbucket repo access).

### 2.2 [P1] `bootstrapAdmins` grants platform admin when `email_verified` claim is missing
* **Where:** §13.3.3 step 4 (line 3189)
* **Defect:** *"If the e-mail is in `auth.bootstrapAdmins` (case-insensitive) and `email_verified` is not `false`, set `is_admin = true`."* If an OIDC token omits the `email_verified` claim, "not `false`" evaluates to true and grants platform admin on an unverified email.
* **Additional defect (§13.3.2–13.3.3):** Bearer auth says *"The user is resolved exactly as for the browser flow."* That triggers `UPDATE users SET last_login_at = now()` (and re-promotes demoted bootstrap admins!) on **every single CLI HTTP GET request**, causing write lock contention on `users` rows under concurrent CLI usage.
* **Fix:** Require `email_verified == true` explicitly. On bearer requests, only `UPDATE users` when `subject`/`email`/`display_name` actually changed or `last_login_at` is older than 5 minutes (throttled like `sessions.last_seen_at`), and clarify whether `bootstrapAdmins` is evaluated only on initial user creation or on every login.

### 2.3 [P1] SSE stream (`GET /api/v1/events`) never re-checks auth, logout, or team removal
* **Where:** §13.13 (line 3952)
* **Defect:** The SSE handler *"authorises once, then forwards events the caller may see."*
* **Impact:** If a user signs out, their session expires, they are removed from a team, or their admin role is revoked, an already-open SSE connection continues streaming instance/change/operation/cluster event IDs indefinitely (until pod restart). Conversely, a user added to a new team never receives events for it until page reload.
* **Fix:** Periodically re-verify session validity and refresh `Identity` (e.g., every 60 s on the keepalive loop), and close SSE streams immediately on session logout or when the user's session disappears.

### 2.4 [P1] Controller Step 5 does not prevent `redis.conf` injection on `spec.config` values/keys
* **Where:** §6.5 V8 (line 844) vs. §8.4 step 5 (line 1608) vs. §17.5 (line 4666)
* **Defect:** The Portal validator rejects newlines/CR in `config` values (§6.5 V8), but the Controller (§8.4 step 5) only checks `spec.config` **keys** against the deny-list. A hand-edited `RedisInstance` in Git or Kubernetes containing `\nrequirepass hacked` or `\nrename-command ...` in a config value (or whitespace/newlines in a key) passes Controller validation and injects arbitrary directives into `redis.conf`.
* **Fix:** Have Controller Step 5 validate both keys (match `^[a-z0-9-]+$`) and values (reject `\n`, `\r`, `\x00`, and enforce max length 256).

### 2.5 [P1] `InstanceCredential.spec.secretName` is mutable and unrestricted in a shared namespace
* **Where:** §7.2 (lines 1401–1403), §8.9.1 step 3 (line 1824)
* **Defect:** `SecretName` says *"Immutable"* in a comment, but has no CEL `XValidation` immutability rule (and `Engine` also lacks one). More critically, in a shared engine namespace (`redis` or `dragonfly`), an `InstanceCredential` whose `secretName` is hand-edited to another instance's Secret name will have §8.9.1 step 3 attempt to "repair" the owner reference onto itself, hijacking or fighting over another team's Secret.
* **Fix:** Add CEL immutability rules to `secretName` and `engine`. In §8.9.1 step 3, **refuse** (set `SecretReady=False/SecretOwnedByOther`) if the existing Secret has a controller `ownerReference` pointing to a different UID!

### 2.6 [P1] Dragonfly `NetworkPolicy` grants every pod in `monitoring` full unauthenticated root admin access
* **Where:** §9.3 (lines 2106–2111), §9.4 (line 2171)
* **Defect:** Because Dragonfly exposes Prometheus `/metrics` on unauthenticated admin port `9999` (`--admin_nopass`), the generated `NetworkPolicy` allows *any pod* in `monitoringNamespaces` to connect to port `9999`. Any compromised or multi-tenant pod in `monitoring` (Grafana, Alertmanager, exporters, ad-hoc tools) has unauthenticated root read/write/flush/shutdown access to every Dragonfly database in the cluster.
* **Fix:** Add an optional `monitoringPodSelector` (e.g., `app.kubernetes.io/name: prometheus`) in `EnvironmentSettings.networkPolicy` so operators can restrict port `9999` strictly to the Prometheus scraper pods rather than the entire namespace, and call this out explicitly in §17.8.

### 2.7 [P1] Portal's own Content-Security-Policy blocks MUI's `InitColorSchemeScript`
* **Where:** §13.15 (line 3970) vs. §15.3 (line 4371)
* **Defect:** The Portal emits `Content-Security-Policy: default-src 'self'; style-src 'self' 'unsafe-inline'; ...` with no `script-src` hash/nonce. Yet §15.3 puts MUI's `InitColorSchemeScript` (which injects an inline `<script>`) in `index.html`.
* **Impact:** Every page load fires a CSP violation and blocks `InitColorSchemeScript`, breaking dark-mode flash prevention.
* **Fix:** Replace the inline script with a static external `<script src="/init-color-scheme.js">` loaded synchronously in `<head>` (same-origin `'self'`), or include the script's SHA-256 hash in `script-src`.

### 2.8 [P1] Minor security hardening gaps across `returnTo`, `slowlog`, `config` redaction, and `logout`
* **Where:** §13.3.1 (lines 3170–3172), §11.8.3 (lines 2630, 2635), §17.7 (line 4680)
* **Defects:**
  1. `returnTo` check ("must start with a single `/`") must explicitly reject `/\evil.com`, `//evil.com`, and control characters (many browsers normalize `\` to `/`).
  2. `slowlog` diagnostic (§11.8.3) does not redact arguments of auth-bearing commands (`AUTH`, `HELLO`, `ACL SETUSER`, `CONFIG SET requirepass/masterauth`), which could leak passwords on Dragonfly or older unmanaged Redis.
  3. `config` diagnostic redaction (§11.8.3) omits `*auth*` and `*token*` patterns.
  4. `POST /auth/logout` redirects back to `<publicUrl>` (`/`), where `SessionProvider` immediately calls `/api/v1/me` → `401` → redirects straight back to `/auth/login`. If Keycloak brokers to an enterprise SSO IdP with an active session, users are trapped in an infinite auto-re-login loop. Add an unauthenticated `/signed-out` route as `post_logout_redirect_uri`.
  5. `POST /auth/logout` CSRF protection is unclear because `/auth/*` routes are registered outside the API group (§13.15). State explicitly that `POST /auth/logout` requires `X-CSRF-Token`.

---

## 3. Internal Spec Contradictions, Concurrency Races & Build Traps (P1/P2)

### 3.1 [P1] Missing corporate CA bundle config for Portal (self-hosted Bitbucket DC, Keycloak, PostgreSQL)
* **Where:** §13.2 (lines 3100–3160), §19.1 (line 4769), §19.2 (line 4771)
* **Defect:** Target deployments run self-hosted Bitbucket Data Center and self-hosted Keycloak inside enterprise networks that almost always use an internal corporate CA, and the Portal runs on `gcr.io/distroless/static:nonroot`. While the Agent has `portal.tls.caFile` (§11.1), the **Portal has no `caFile` / custom CA bundle configuration** for OIDC discovery/token exchange, Bitbucket REST/Git HTTPS (`go-git`), or PostgreSQL TLS (`sslrootcert`), nor does `nanaki-portal` chart specify mounting a custom CA ConfigMap/Secret.
* **Fix:** Add `tls.caFile` (or per-integration `caFile` / `SSL_CERT_FILE` support in `nanaki-portal` chart values) to §13.2 and §19.2. Also note `HTTP_PROXY`/`HTTPS_PROXY`/`NO_PROXY` env var passthrough in both charts (especially for Controller → Azure Key Vault).

### 3.2 [P1] Holding PostgreSQL `SELECT ... FOR UPDATE` transactions across synchronous Bitbucket HTTP calls
* **Where:** §13.6.4 (lines 3700–3703), §13.6.6 (line 3754)
* **Defect:** Approve, reject, and cancel run Bitbucket calls *inside* a PostgreSQL transaction holding a row lock. Each Bitbucket call has a 20 s timeout, up to 3 optimistic-lock retries, and 429 backoff (plus `Decline` + `DeleteRemoteBranch`). Even with a 10 s cap, holding DB transactions and `pgxpool` connections (`maxConns: 20`) open across external HTTP I/O risks exhausting the connection pool whenever Bitbucket is slow.
* **Fix:** Use the existing lease columns (`locked_by`, `locked_until`) to claim the change request in a short tx, perform the Bitbucket HTTP call outside any DB transaction (with a strict 10 s total context deadline), then commit the state transition in a second short tx (or enqueue reject/cancel to the worker).

### 3.3 [P1] Agent Outbox breaks snapshot framing (`SnapshotBegin` .. `SnapshotEnd`) and operation delivery across reconnects
* **Where:** §11.2 (lines 2423–2433), §11.8 (line 2599), §12.2 rules 5 & 8 (lines 2714, 2717), §13.8 (lines 3853–3868)
* **Defects:**
  1. `SnapshotBegin` and `SnapshotEnd` are not assigned to any lane in the §11.2 Outbox table. If they travel on Control while `InstanceUpdate` travels on State, `SnapshotEnd` overtakes `InstanceUpdate`s, causing `instance_count` mismatch and infinite resync loops. Even during a mid-session `ResyncRequest`, queued `MetricsBatch` or `InstanceRemoved` messages will interleave inside `SnapshotBegin..SnapshotEnd`, violating §12.2 rule 5.
  2. §12.2 rule 8 says *"A `Command` may be redelivered after a reconnect"*, yet §13.8 only dispatches `WHERE status = 'queued'`. If a Portal replica dies or the stream drops right after setting `status = 'dispatched'`, the Portal **never redelivers it**, leaving a `restart` or `rotate_credentials` operation stuck and blocking all other mutating operations on that instance for **30–45 minutes** until `deadline` expires!
  3. §11.2 does not state whether the Control outbox survives across stream reconnects (if recreated per `Session`, a `CommandResult` produced while disconnected is dropped).
  4. `commands.resultCacheSize: 1000` (§11.1 line 2405) has no byte limit; caching 1,000 `logs`/`info` responses (up to 256 KiB each) consumes ~256 MiB of Agent RAM.
* **Fix:**
  * Explicitly gate normal State/Metrics draining while a snapshot is streaming, sending `SnapshotBegin`, snapshot `InstanceUpdate`s, and `SnapshotEnd` directly in order on the writer goroutine.
  * Add an unacknowledged-dispatch timeout (e.g., if `status = 'dispatched'` receives no `CommandAck` within 15 s, or its `dispatched_by` replica is no longer the cluster's `connected_replica`, reset it to `queued` for redelivery—taking advantage of the Agent's idempotency cache!).
  * Keep the Control lane across reconnects (bounded, re-sending pending `CommandResult`s after the new snapshot completes), and cap the Agent result cache by total bytes (e.g., 16 MiB) as well as count.

### 3.4 [P1] Multi-replica Hub supersede race can leave two active streams for one cluster
* **Where:** §13.7.2 (lines 3807–3810), §13.13 (line 3948)
* **Defect:** Superseding an old session on another replica relies solely on `NOTIFY nanaki_hub`. If Replica A's `LISTEN` connection is momentarily reconnecting, it misses the notification and keeps its old session open. Unlike `Close`, `Heartbeat` (§13.7.2 line 3808) does not guard its `UPDATE clusters` with `AND session_id = $2`.
* **Fix:** Guard `Heartbeat` with `WHERE id = $1 AND session_id = $2`; if 0 rows are affected, immediately close the local stream with `Goodbye{SUPERSEDED}`. Also re-verify all locally held sessions against `clusters.session_id` whenever the `LISTEN` connection reconnects.

### 3.5 [P1] Dragonfly vCPU licence enforcement has a TOCTOU concurrency race and ignores pending CRs
* **Where:** §13.10 (lines 3898–3905), §14.4 (line 4141)
* **Defect:** Two concurrent `POST /instances` or `PUT /instances/{id}` requests running in default `READ COMMITTED` transactions read the same `SUM(vcpus)` and both commit past `licenseVcpuLimit`. Furthermore, pending/unmerged `update` change requests that raise `vcpus` are not counted until merged, allowing multiple simultaneous resize requests in `approval` environments to exceed 100 vCPUs.
* **Fix:** Acquire `pg_advisory_xact_lock(hashtext('nanaki:dragonfly-vcpus'))` inside the create/update transaction, and compute the committed + pending-increase maximum vCPU total across live instances and open `create`/`update` CRs.

### 3.6 [P1] `MetricsBatch` insert fails completely on one out-of-partition timestamp, and `1h` query breaks if `metricsInterval > 30s`
* **Where:** §13.2 (line 3150), §13.7.5 (line 3839), §13.9 (lines 3886–3896)
* **Defects:**
  1. One sample with a skewed Agent clock or stale buffered timestamp outside existing `metric_samples_YYYYMMDD` partitions causes PostgreSQL to abort the entire 200-row batch with `no partition of relation "metric_samples" found for row`.
  2. `GET /instances/{id}/metrics?range=1h` hardcodes a 30 s bucket step, while `agents.metricsInterval` is configurable (§13.2). If `metricsInterval` is set to 60 s, every second bucket is `null`, breaking continuous line charts into isolated dots.
  3. `date_bin` + `GROUP BY` does not emit empty buckets on its own; gap generation (`LEFT JOIN generate_series(...)` or Go-side bucket filling) is unspecified.
* **Fix:** Filter/clamp incoming sample timestamps against `[now() - retention.metrics, now() + 5m]` (and create partitions using explicit UTC boundaries + tomorrow+2). Set the `1h` bucket step to `max(30s, agents.metricsInterval)` and specify gap-filling explicitly.

### 3.7 [P1] Agent `Sampler` computes counter deltas on aggregated pods, producing spurious zeros
* **Where:** §11.7 (lines 2577–2590)
* **Defect:** Summing counters (`keyspace_hits`, `total_net_input_bytes`, `used_cpu_sys + used_cpu_user`) across pods *before* computing deltas means any single pod restart, scale-down, or transient unreachable pod causes the aggregate sum to drop, clamping the entire instance's rate to `0`.
* **Fix:** Track previous counter snapshots **per pod UID** (`map[types.UID]podCounters`), compute non-negative deltas per pod, and then sum the per-pod deltas.

### 3.8 [P1] Unmanaged `REDIS_HA_RELEASE` discovery misses HAProxy pods, Sentinel auth, and non-announce master addressing
* **Where:** §8.7.3 (line 1773), §11.3 (line 2446), §11.5.3 (lines 2526–2528), §11.6 (lines 2553–2557)
* **Defects:**
  1. §11.3 watches only three Pod label selectors (`nanaki.jkratz55.github.io/instance`, `app in (<appLabelValues>)`, `app.kubernetes.io/name=dragonfly`). Unmanaged `redis-ha` HAProxy pods typically carry `app: <release>-redis-ha-haproxy` (or `redis-ha-haproxy`), NOT `app: redis-ha` — so §11.5.3's requirement to list unmanaged HAProxy pods will always return empty!
  2. §11.6 has no support for unmanaged releases where `sentinel.auth: true` (Sentinel requires password) or where Sentinel announces pod IPs / DNS hostnames (`useHostnames: true`) instead of `<name>-announce-<i>` ClusterIPs.
  3. §11.5.3 assumes `AUTH` comes from `valueFrom.secretKeyRef` and HAProxy service ports are named `tcp-haproxy` / `tcp-haproxyreadonly` (not marked **VERIFY**; also ignores inline literal `AUTH` values).
* **Fix:** Add a Pod informer selector matching unmanaged HAProxy pods (e.g., `haproxyAppLabelValues` or matching by `Deployment/<name>-haproxy`'s selector), support Sentinel password + pod-IP/DNS fallback in master resolution, and mark HAProxy Service port names as **VERIFY**.

### 3.9 [P1] Direct contradictions in repository layout, linters, Helm CRDs, and `go:embed`
These will immediately break WP-00 / WP-02 / WP-23 / WP-40 / WP-71 if followed literally:

| # | Contradiction | Where | Fix |
|---|---|---|---|
| **A** | `internal/manifest.Render` takes `version catalog.Version`, but `catalog` lives in `internal/portal/catalog` — importing it from `internal/manifest` violates §4.1's `depguard` boundary! | §4.1 (line 421) vs. §10.2 (line 2231) | Pass a struct (`manifest.VersionInfo{Version, Image}`) defined in `internal/manifest` or `internal/instancespec`. |
| **B** | `depguard` forbids importing `k8s.io/klog/v2` outside `internal/logging`, yet §4.2.7 rule 10 tells `main` to call `klog.SetLogger`. | §4.2.7 (line 517) vs. §4.3 (line 544) | Expose `logging.InstallK8s(logger)` in `internal/logging` (like `InstallGRPC`). |
| **C** | `forbidigo` forbids `fmt.Print*` outside `cmd/` and `internal/cli`, blocking CLI output in `tools/vendor-chart`, `tools/devsync`, and `tools/filelint`. | §4.3 (line 545) | Exempt `tools/` in `forbidigo`. |
| **D** | `tools/filelint` requires every `*_test.go` to have a sibling `.go` file and every package to have `doc.go`, which fails on `test/e2e/*_test.go`, `cmd/*`, and `tools/*`. Also `testname` fails on white-box tests of unexported functions (`TestParseLine` vs. `parseLine`) unless case-insensitive! | §4.2.2, §4.3 (lines 532–536), §20.4 | Explicitly document `filelint` exemptions (`test/e2e`, `cmd/`, `tools/`) and case-insensitive identifier matching in `testname`. |
| **E** | `make generate` says `openapi-typescript`, whereas §5.3 and §15.1 chose `@hey-api/openapi-ts` specifically over `openapi-typescript`. | §4.5 (line 555) vs. §5.3 (line 643) & §15.1 (line 4293) | Update §4.5 to `@hey-api/openapi-ts`. |
| **F** | §4.5 & §7 generate CRDs into `charts/nanaki-cluster/crds/`, whereas §19.3 templates them under `charts/nanaki-cluster/templates/crds/` behind `crds.enabled` with `helm.sh/resource-policy: keep`. Having both breaks Helm; `crds/` cannot be templated or upgraded by Helm. | §4.5 (line 555), §7 (line 1097) vs. §19.3 (line 4795) | Pick `templates/crds/` (recommended so upgrades work) and define the `Makefile` wrapper step that wraps `controller-gen` output with `{{- if .Values.crds.enabled }}` and the keep annotation. |
| **G** | `web/dist` cannot be embedded via `//go:embed` from `internal/portal/httpapi` because Go forbids `..` in embed paths, and the build tag name is unspecified. | §4.1 (line 411) vs. §13.15 (line 3969) | Add `web/embed.go` (`package web`, `//go:build embedweb`, `//go:embed all:dist`) plus `web/embed_stub.go` (`//go:build !embedweb`), and document the exact tag in `Makefile` and `build/portal.Dockerfile`. |
| **H** | `ValuesInput` (§8.5) only has `FinalizedCredVersion`, omitting `AcceptedCredVersion` needed by PostProcessor Step 6 (§8.6). | §8.5 (line 1629) vs. §8.6 (line 1692) | Add `AcceptedCredVersion int64` to `ValuesInput`. |
| **I** | `instancespec.Validate(spec, env, catalog, existing)` omits `allowDowngrade` needed by rule U2, and never defines the `CatalogView` struct. | §6.5 (lines 829, 871) | Add `opts ValidateOptions` (`AllowDowngrade bool`) and define `CatalogView` explicitly. |
| **J** | `Repo` is defined as host-agnostic (§13.6.1), yet §13.6.4 says `Repo.DeleteRemoteBranch` calls Bitbucket's proprietary `/rest/branch-utils/latest/...` REST API. Meanwhile `pending` step 5 needs the commit message of a remote branch, which `SingleBranch: true` never fetches and `Repo` has no method to read! | §13.6.1–13.6.5 (lines 3624–3625, 3665, 3695, 3718) | Move Bitbucket REST branch deletion onto `PullRequests` (or have `gitrepo` delete via `git push origin :refs/heads/<branch>`), and add `ReadBranchHeadMessage(ctx, branch)` (fetching that single ref) to `Repo`. |
| **K** | `catalog-export` CronJob suggests writing into a ConfigMap (§19.2 line 4784), but Portal neither imports `client-go` (§4.1) nor mounts a ServiceAccount token (§17.9). | §4.1, §17.9, §19.2 (line 4784) | Restrict `catalog-export` CronJob to PVC / object storage, or explicitly describe a `kubectl` sidecar with minimal RBAC. |
| **L** | §13.7.4 rule 2 says `managed` is *"true exactly when the indexer has seen the instance in Git"*, contradicting `POST /instances` creating managed rows with `status = requested` before merge. | §3.4.1 (line 239), §6.9 vs. §13.7.4 (line 3827) | Clarify: `managed = true` for instances created via the Portal or indexed from Git; the Hub must never toggle `managed`. |

### 3.10 [P1] Other concrete implementation bugs baked into the spec
* **`RedisInstanceSpec.Image` regex bug (§7.1 line 1115):** `^[^@\s]+:[^@:\s]+$` matches `localhost:5000/library/redis` (because `/` is allowed after `:`). Splitting at the last `:` (§8.5 line 1639) yields `repository = "localhost"`, `tag = "5000/library/redis"`. Fix regex to `^[^@\s]+:[^@:/\s]+$`. Also forbid `limits.memory <= 0` and `requests.memory > limits.memory` in CRD CEL, and add `MinLength=1` on `PersistenceSpec.StorageClassName`.
* **Portal `gitops.workDir` on `emptyDir` corruption (§13.2 line 3145, §17.9):** An `emptyDir` persists across container restarts inside the same pod. An OOMKill/crash during `go-git` commit/checkout leaves `.git/index.lock` or a dirty detached worktree. Require `gitrepo` to wipe and re-clone `workDir` on startup (and on repo lock/corruption errors).
* **PostgreSQL `retention` job FK violation (§13.5 line 3515, §13.12 line 3934):** Deleting `instances` older than `retention.audit` fails with a foreign-key violation if any `operations` row still references that instance (e.g., if `retention.operations > retention.audit`) because neither `operations` nor `change_requests` has `ON DELETE CASCADE`.
* **`audit.Record` inside rolled-back transactions (§13.4, §13.8, §13.14):** `denied` and `error` outcomes (plus pre-attempt `credentials.reveal`) must write to the pool outside the rolled-back transaction, or the audit entry is lost.
* **`pg_try_advisory_lock` connection leak hazard (§13.12 line 3922):** Must explicitly specify `defer pg_advisory_unlock` and destroying/closing the connection if unlock fails so a locked connection is never returned to `pgxpool`; prefer 64-bit `hashtextextended('nanaki:' || name, 0)`.
* **Controller `nanaki_redisinstance_phase` Prometheus gauge leak (§8.14 line 1963):** Changing phases or deleting an instance leaves stale `phase="<old>" = 1` time series forever unless the reconciler explicitly deletes previous phase label sets on transition and all phase labels on finalization.
* **Controller `POD_NAMESPACE` & late cert-manager install (§8.1, §8.2, §8.11):** Controller never specifies how it discovers its own namespace (for Leader Election Lease and `adminNamespaces` in `NetworkPolicy`)—add `POD_NAMESPACE` Downward API env var. Also unlike the Agent, the Controller only checks for cert-manager CRD at startup; installing cert-manager afterward requires a manual Controller restart unless detected periodically.
* **Deactivating a cost center or disabling a config key breaks updates on existing instances (§6.5 V4 & V8):** Unlike V5 (which lets unchanged `deprecated` versions stay on update), V4 and V8 require `active` status even on unchanged fields during `PUT`, blocking teams from upgrading Redis or resizing memory until they also change cost center (causing a restart) or drop existing config keys.
* **`flush` connection pooling data-loss trap (§11.8.2):** Executing `SELECT <db>` followed by `FLUSHDB` must be explicitly pinned to a single connection (`go-redis` `Options{DB: db}` or dedicated `Conn()`), never issued as separate commands on a pooled client where `FLUSHDB` could wipe DB 0 instead of DB N! Also validate `db >= 0` (and upper bound).
* **`gitops.Worker` `pending` edge cases (§13.6.5):**
  * Does not handle `delete` when the file is already absent at `HEAD` (`go-git` remove fails).
  * On `awaiting_approval` merge conflict rebase (§13.6.5 line 3732), opening a new PR loses Bitbucket approvals (whereas Portal `approved_at` stays set)—behavior needs explicit specification.
* **Go 1.27 `uuid` stdlib check (§5.2 line 624):** This can be settled immediately: Go 1.27.5's stdlib `uuid` package **does** include `uuid.NewV7()`, so remove the conditional fallback to `github.com/google/uuid` and pin stdlib `uuid`.

---

## 4. Missing Specifications & Underspecified Contracts (Not Enough Information to Build End-to-End)

The spec states in §0 that *"an implementer with no other context can build any one work package without re-deriving design decisions."* The following areas currently lack the detail needed to meet that bar:

### 4.1 REST API & OpenAPI Contract (`api/openapi/portal.yaml` — blocks WP-04, WP-23, WP-60, WP-70)
1. **OpenAPI 3.1 vs. `oapi-codegen` / `echo-v5-middleware` compatibility (§5.1–§5.2, §14):** `oapi-codegen` v2 + `kin-openapi` middleware have historically had incomplete OpenAPI 3.1 support (`type: ["string", "null"]`, JSON Schema 2020-12). Either standardize on **OpenAPI 3.0.3** or add an explicit WP-04 **VERIFY** gate before authoring the full spec.
2. **Admin CRUD schemas are omitted (§14.9):** §14.9 lists 11 admin resource groups as one-line summaries without request/response schemas, required vs. optional fields, immutable fields, validation rules, or sortable/filterable fields (for example: can an admin change `environments.settings.redis.namespace` after managed instances already exist in the old namespace? Should be forbidden!).
3. **Pagination envelope ambiguity (§14.1, §14.3, §14.8, §14.9):** Only five endpoints are explicitly marked "Paged"; all other list endpoints (`/teams`, `/catalog/*`, `/admin/clusters`, `/admin/environments`, `/admin/versions`, `/admin/cost-centers`, `/admin/config-keys`, `/admin/users`) don't specify whether they return a bare JSON array, `{items: [...]}`, or `{items, page, pageSize, total}`.
4. **Missing fields in API responses that the UI explicitly requires (§14 vs. §15):**
   * `InstanceDetail.links` (§14.4 line 4096) has `grafana` and `pullRequest`, but **no `gitFile` / Bitbucket file URL** required by §15.7.3 Configuration tab (line 4506).
   * `InstanceDetail` has **no `activeOperation`** field required by §15.7.3 (line 4520) to display `"Restart in progress"` in the header after a page reload.
   * `InstanceDetail` has **no `firstReadyAt`** field required by §15.7.3 (line 4477) to decide whether to render the provisioning timeline.
   * `GET /catalog/environments` (§14.3 line 4040) hides `keyVault.secretNamePrefix`, yet §15.7.2 Provision Form (line 4453) promises to display *"published to Azure Key Vault as `<prefix><name>`"* (expose `keyVaultSecretPrefix` in `/catalog/environments` or in `POST /instances/validate`'s `derived` object).
   * `InstanceSummary.openChangeRequest` (§14.4 line 4066) does not define whether `merged` (awaiting Agent evidence) CRs count as "open" (and which one wins if multiple are `merged`).
   * `git_state` table (§13.5 lines 3496–3501) is missing `last_successful_push_at`, `last_webhook_at`, and `last_veto_reason`, all required by `GET /admin/gitops/status` (§14.9 line 4270, §13.6.6 line 3758).
5. **`DELETE /instances/{id}` with JSON body (§14.4 line 4111):** Sending a request body on `DELETE` is fragile across HTTP proxies, gateways, `oapi-codegen` middleware, and browser `fetch` generators. Verify toolchain + gateway support or change to `POST /instances/{id}/delete` (or header/query).
6. **Underspecified endpoint schemas & semantics:**
   * `POST /instances/validate` (§14.4 line 4107): Create and Update bodies have different shapes; specify a discriminated or dedicated update-validation schema (also needed by `EditInstanceDialog` to compute derived storage expansion!).
   * `PUT /instances/{id}` (§14.4 line 4143): Define exact `null` vs. omitted semantics for clearing optional fields (especially pausing `dragonfly.snapshotCron` with `""` vs. leaving it unchanged, and clearing `config`).
   * `warnings` array schema in `POST /instances`, `PUT /instances/{id}`, and `POST /instances/validate` (`string[]` vs. `{code, message}[]`).
   * `429 rate_limited` is missing from §14.1 error codes; rate limiters are missing from §13.15 middleware order and unspecified for CLI bearer tokens.
   * `/api/v1/auth/config` exemption from authentication middleware is missing from §13.15.
   * Synchronous error HTTP status mappings for `POST /instances/{id}/credentials/reveal` when the Agent returns `NO_CREDENTIALS`, `ENGINE_UNREACHABLE`, `CLUSTER_OFFLINE`, etc. (§13.8 only defines `200` and `504`).
   * `POST /change-requests/{id}/retry` (§14.7 line 4240) is missing from the authorization matrix (§13.4), does not handle `delete` CRs (`specAfter == null`), and does not handle retrying a failed `create` CR after another instance reused the freed name.
   * `GET /instances/{id}/activity` (§14.4 line 4115) unions `change_requests`, `operations`, and `audit_log`, which will duplicate every CR and operation 2–3× unless deduplication/filtering rules are specified.
   * `GET /change-requests?needsApproval=true` (§14.7 line 4235) does not exclude the caller's own requests when `allowSelfApproval: false`, causing the admin nav badge (§15.4) to show unapprovable items.
   * Allowed instance statuses for `PUT` and `DELETE` (must explicitly reject `deleted`, `rejected`, `deleting`, and `PUT` on `requested`).
   * `InstanceDetail.connection.primary` should be nullable for unmanaged `redis-ha` releases deployed without HAProxy (`haproxy.enabled: false`).
   * `PUT /instances/{id}/assignment` vs. §10.6 line 2363: clarify how an admin fixes a *managed* instance imported from Git with an unresolved `team` (via `PUT /instances/{id}` Git PR, not DB-only assignment).

### 4.2 Portal Backend & Operations
1. **`portal catalog export` / `import` schema (§13.1, §13.11):** Exact YAML file format, natural-key upsert matching, conflict handling, and whether team memberships reference users by email (creating placeholder users) are unspecified.
2. **`koanf` config & `xFile` rules (§8.2, §11.1, §13.2):**
   * YAML uses `camelCase` (`clientSecret`), while `NANAKI_AUTH__OIDC__CLIENT_SECRET` lowercases to `snake_case` unless the exact `koanf` tag and env-mapping callback are specified.
   * Specify whether `xFile` trims trailing whitespace/newlines (`strings.TrimSpace`) and whether setting both `x` and `xFile` is an error or has precedence.
   * Clarify whether Controller and Agent also support env-var overrides or YAML-only.
3. **Database & API input length bounds (§13.5, §14):** Free-text columns (`reason`, `decision_comment`, `description`, `display_name`, `notes`, `license_note`) and `config` map size have no maximum length/count limits in API validation or schema.
4. **Dragonfly `snapshot` creation ambiguity (§6.4, §9.2, §14.4, §15.7.2):** Create body has no `snapshotEnabled` toggle (`snapshotCron: ""` means *no volume*), so a user cannot create a Dragonfly instance with a snapshot volume for shutdown durability / future cron activation without first supplying a cron expression; also `snapshotStorageGb` is accepted by the API (§14.4 line 4134) but omitted from both the UI Provision form (§15.7.2) and CLI `instance create dragonfly` (§16.2).
5. **Diagnostics details (§6.11, §11.8.3):**
   * `logs` default container name (`redis` vs. `dragonfly` vs. `haproxy` when targeting a proxy pod) and whether HAProxy pods / sidecar containers (`sentinel`, `split-brain-fix`, `redis-exporter`) are allowed.
   * `events` diagnostic is not backed by an informer (§11.3); specify on-demand API `List` and exact object-name filtering so events from sibling instances in the shared namespace are never leaked.
   * `Dragonfly` `INFO ALL` metric keys (§11.7) and admin-port command compatibility (`SELECT`, `DBSIZE`, `FLUSHDB`, `FLUSHALL`, `SLOWLOG`, `CLIENT LIST`) should be explicitly marked **VERIFY**.
6. **Observability & runtime config details:**
   * `Hello.AgentCapabilities` (§12.3) should include `watch_namespaces` so the Portal can warn admins if an environment's configured engine namespace isn't watched by that cluster's Agent.
   * OIDC `end_session_endpoint` discovery (not a direct field on `coreos/go-oidc.Provider`; requires `provider.Claims(...)`) and Keycloak device endpoint discovery (`device_authorization_endpoint` for CLI).

### 4.3 Frontend & CLI
1. **MUI X Charts Community shaded bands (§15.7.3 line 4485):** `@mui/x-charts` Community `LineChart` does not provide a built-in shaded reference-area prop for unreachable-master bands; specify implementing it via custom SVG overlay (`useXScale` + `useDrawingArea`) or verify v9.20 API.
2. **Edit dialog client-side consequences (§15.7.3 line 4505):** `EditInstanceDialog` cannot compute Redis storage growth client-side because `storageFactor` is hidden from `/catalog/environments`; clarify it calls `POST /instances/validate`.
3. **Admin Clusters `kubectl create secret` snippet (§15.7.6 line 4536):** Specify the exact default namespace (`nanaki-system`), Secret name (e.g., `nanaki-agent-token`), and key (`token`) matching `charts/nanaki-cluster`.
4. **CLI (`§16`) gaps:**
   * Exact-name lookup: `GET /instances` only supports substring `q` (capped at 100 results) and `environmentId` UUID—add an exact `name` (and `environment` name) query filter so `<env>/<name>` resolution never breaks past 100 matching instances.
   * Confirm `--team` and `--cost-center` accept slugs/codes (resolved via API to UUIDs).
   * Missing `nanaki instance update` flags: `--reason`, `--allow-downgrade`, `--overwrite-manual-edits`, `--acknowledge-tls-change` (do NOT silently equate `--yes` with `--acknowledge-tls-change`).
   * Missing `nanaki instance create dragonfly --snapshot-storage` flag.
   * Exact connection URL format for `nanaki instance credentials --field url` and UI ConnectionCard (`redis://` vs. `rediss://`, `default:<pw>@` vs. `:<pw>@`, mandatory URL-encoding of password for unmanaged instances).
   * `nanaki logout` behavior (local token deletion only vs. Keycloak token revocation).
   * `nanaki ... --wait` UX in `approval` environments (immediately print PR URL and `"waiting for approval"` instead of silently hanging for 20 minutes).
5. **Helm v4 SDK paths (§8.3.2):** Explicitly mark `helm.sh/helm/v4` package paths (`chart/v2/loader`, `chart/common/util`, `release/v1/util`) and `Engine.RenderWithContext` as **VERIFY** in WP-10.

---

## 5. Work Package Dependency Graph & Testing Blind Spots (§20–§21)

### 5.1 Broken dependencies and missing/duplicate ownership in §21
| Work Package | Problem | Fix |
|---|---|---|
| **Missing: `internal/portal/audit`** | `audit.Record` is called by `WP-21`, `WP-22`, `WP-23`, `WP-43`, `WP-50`, yet `audit` is never listed in M2 (only "audit queries" appear in `WP-53`!). | Move `internal/portal/audit` (`Record` + migration) into `WP-20`. |
| **`WP-21` (M2) → `WP-41` (M4)** | `WP-21` acceptance requires *"Browser login against the dev Keycloak"*, but `deploy/dev` + Keycloak setup isn't built until `WP-41` (`make dev-up`)! | Move PostgreSQL + Keycloak dev compose setup into `WP-20`. |
| **`WP-31` (Inventory)** | Implements `GET /instances` and `GET /instances/{id}` but omits `WP-23` (`httpapi`) and `WP-01` from `Depends on`. | Add `WP-23`, `WP-01` to `WP-31` dependencies. |
| **`WP-41` (`make dev-up`)** | Installs Nanaki CRDs on kind, but omits `WP-02` from `Depends on`. | Add `WP-02` to `WP-41` dependencies. |
| **`WP-10` vs. `WP-15`** | Both claim PostProcessor steps 6–7 and the HAProxy TLS patch test. | Keep pure PostProcessor + golden tests in `WP-10`; keep Certificate/Secret derivation, NetworkPolicy wiring, and TLS e2e in `WP-15`. |
| **`WP-23` vs. `WP-51`** | Both claim `GET /capabilities`. | Assign `GET /capabilities` to one package (`WP-23`, since `internal/engine/capabilities.go` is already in `WP-01`). |
| **`WP-18` (Rotation)** | Missing explicit dependency on `WP-17` (Key Vault sync on rotated version). | Add `WP-17` (or clarify integration point). |
| **`WP-70` (CLI)** | Implements `metrics`, `credentials`, `rotate-password`, but omits `WP-32` and `WP-52` from `Depends on`. | Add `WP-32`, `WP-52` to `WP-70` dependencies. |
| **`WP-71` (Charts & docs)** | Omits `WP-17` (Workload Identity), `WP-20` (migrate/export), `WP-44`/`WP-52` (`ignoreDifferences` for `tls-reloaded-hash`). | Update `WP-71` dependencies. |

### 5.2 Testing & local-dev blind spots (§19.6, §20)
1. **kind default CNI (`kindnet`) does NOT enforce `NetworkPolicy`:** None of the e2e suites in §20.4 will ever verify that Redis or Dragonfly `NetworkPolicy` rules actually permit HAProxy/Agent/Controller/Operator while blocking unauthorized namespaces (nor catch bugs like §1.15). Configure kind with Calico/Cilium in `deploy/dev` or add a dedicated NetworkPolicy e2e verification check.
2. **Dragonfly TLS certificate reload has NO e2e test:** §9.5 marks `CONFIG SET tls true` cert reload as **VERIFY in e2e**, but §20.4's Dragonfly lifecycle suite never forces a cert-manager renewal and checks the served TLS serial number!
3. **`tools/devsync` `kubectl apply --server-side --prune` trap (§19.6 line 4846):** `kubectl apply --server-side --prune` has cross-namespace limitations (`redis` + `dragonfly` in one directory) and requires ApplySet flags depending on `kubectl` version. Specify `devsync` as a small Go SSA + inventory pruner (reusing `internal/controller/apply` logic) rather than shelling out to `kubectl --prune`.
4. **Playwright e2e tests are orphaned from `Makefile` / CI (§4.5, §4.6, §15.11, §20.4):** §4.5 and §20.4 define `make test-e2e` purely as Go tests under `test/e2e/`; specify the `Makefile` target and CI stage that executes the Playwright suite from §15.11.
5. **Missing Redis `hardAntiAffinity` / `Unschedulable` pod UX:** When a pod cannot schedule (e.g., 2-node cluster with `replicas: 3`), §8.13 leaves the instance in `Provisioning` forever without surfacing pod scheduling failures in `Available`/`Ready` condition messages.

---

## 6. Questions & Decisions Needed from the Project Owner

Before finalizing `SPEC.md` v2, please clarify the following items:

1. **Bitbucket PR approval authority (§2.1):** In `approval` environments, who is allowed to approve a PR in Bitbucket so Nanaki merges it? Should Nanaki accept approvals *only* from users listed in `defaultReviewers` (or Portal platform admins), block merges when any reviewer selects `Needs Work`, and reject self-approvals in Bitbucket too—or do Bitbucket repository permissions already restrict repo access strictly to Platform Engineering?
2. **Enterprise TLS / internal CA & proxies (§3.1):** Do your self-hosted Bitbucket Data Center, Keycloak, PostgreSQL, or internal container registries use an internal corporate CA or outbound HTTP proxy? (Determines required TLS/CA/proxy configuration in Portal, Controller, Agent, and Helm charts.)
3. **Redis TLS toggle impact (§1.9):** If `redis-ha 4.52.0` stores `haproxy.cfg` in the shared ConfigMap, is it acceptable for Nanaki's PostProcessor to override `checksum/init-config` so toggling TLS never rolls Redis pods, or would you accept Redis pods rolling on TLS toggle?
4. **Dragonfly PVC retention on scale-down (§1.10):** Should Dragonfly delete scaled-down PVCs (`whenScaled: Delete`, matching Redis §8.4 step 12 and preventing cross-team data leakage on name reuse), or must scaled-down PVCs be retained with an explicit cleanup step on instance delete?
5. **Dragonfly snapshot-volume-only mode (§4.2):** Should developers be able to provision a Dragonfly instance with a snapshot PVC enabled *without* an active cron schedule (for shutdown persistence and the ability to turn cron on later without recreating)?
6. **Dragonfly read-only replica routing (§6.2):** Is master-only routing on port 6379 intentional for Dragonfly v1 (since `PROJECT.md` specifically asked for 6379/6380 on Redis), or do product teams also need a read-replica Service for Dragonfly?
7. **Unmanaged `redis-ha` releases with `updateStrategy: OnDelete` or `sentinel.auth: true` (§3.8):** Do any of your existing production `redis-ha` releases use `updateStrategy: OnDelete`, `sentinel.auth: true`, `haproxy.enabled: false`, or `useHostnames: true`? (Right now `OnDelete` unmanaged releases reject `restart` as `UNSUPPORTED`, and `sentinel.auth: true` / `useHostnames: true` will fail to connect.)
8. **Redis rotation grace period on pod crash (§1.8):** During the 15-minute Redis dual-password grace period, if a master pod unexpectedly crashes and restarts with only the new password, is ending the grace period early acceptable (documented caveat), or do you require zero-breakage even across mid-grace-period crashes?
9. **Deactivated cost centers & disabled config keys (§3.10):** When an admin deactivates a cost center or disables a config key, should existing instances using them remain editable for unrelated changes (like upgrades/resizes, matching how `deprecated` versions work in V5), or should edits force teams to migrate off them?
10. **OpenAPI version (`3.0.3` vs. `3.1`) (§4.1):** Are you fine pinning `api/openapi/portal.yaml` to **OpenAPI 3.0.3** if `oapi-codegen` / `echo-v5-middleware` has any 3.1 incompatibilities, rather than maintaining workarounds?
11. **`DELETE /instances/{id}` request body (§4.1):** Are you fine switching delete to `POST /instances/{id}/delete` (or passing `confirmName` via header/query) if gateways/proxies or `oapi-codegen`/`@hey-api/openapi-ts` struggle with `DELETE` bodies?
12. **Portal scale & `LimitRange` constraints:** Roughly how many target clusters and total instances (managed + unmanaged) should v1 comfortably support (e.g., 5 clusters / 200 instances vs. 50 clusters / 2,000 instances)? And do your target AKS clusters enforce `LimitRange` or `ResourceQuota` requiring CPU limits on Redis pods (currently `cpuLimitMillis: null` by default)?

---

## 7. Prioritized Spec-Fix Checklist (Before Starting WP-00)

1. **Fix the 15 P0 runtime & security bugs** (§1.1–§1.15, §2.1):
   * `stale` derived from cluster heartbeat, not `observed_at > 2m`.
   * Rollout manager `ObservedGeneration == Generation` gate, `StepStartedAt` separation, master-protection in Rule 4, split-brain guard.
   * Periodic / `Certificate`-watched Dragonfly TLS reload + `certificate_not_after` & `ca_pem` population.
   * Managed instance `deleted_at` update + Hub exclusion of deleted rows + `RedisInstance` finalizer waiting for `InstanceCredential` deletion.
   * Credential rotation crash-consistency (Secret annotations), `Finalizing` phase held until Redis rollout completes, explicit `RequeueAfter`, and Key Vault change detection on `(vaultUrl, secretName, passwordVersion)`.
   * Redis TLS toggle-off pruning, cert-manager `Secret/<name>-tls` cleanup on delete/toggle-off, `checksum/init-config` isolation, PEM newline join, `/tmp/` mount verification.
   * Dragonfly `whenScaled: Delete` (or explicit PVC cleanup).
   * Redis scale-down `SENTINEL RESET` + deferred announce-Service pruning.
   * Volume expansion immediate StatefulSet recreate + `ControllerRevision` cleanup + pod-based scale-down pre-step.
   * Atomic `desired_spec` + `render_inputs` updates on merge, `Parsed.RequestedBy`, canonical `SetEscapeHTML(false)` JSON marshaling.
   * Worker optimistic `status` + `locked_by` update guard + superseded `merged` CR closure on delete.
   * Empty `NetworkPolicy` peer-list omission rule.
   * Bitbucket `NeedsWork` check + authorized-approver enforcement.
2. **Fix the P1 security, concurrency, and architecture contradictions** (§2.2–§2.8, §3.1–§3.10):
   * `email_verified == true`, throttled bearer user updates, SSE periodic re-auth, Controller `spec.config` value/key validation, `InstanceCredential` CEL immutability + foreign-owner refusal, externalized `InitColorSchemeScript` (CSP), `/signed-out` route, corporate `caFile` config, lease-based Bitbucket actions (no DB tx across HTTP), Agent snapshot framing + unacked operation redelivery + byte-capped result cache, Hub heartbeat `session_id` guard, per-pod-UID sampler counters, partition timestamp clamping + dynamic `1h` metric step, Dragonfly vCPU advisory lock, and resolving all 12 repository/linter/CRD/embed contradictions in §3.9.
3. **Complete the missing contracts** (§4.1–§4.3) and **repair the §21 Work Package DAG & §20 e2e gaps** (§5.1–§5.2) after resolving the 12 owner questions in §6.
