# Code review of Nanaki

Reviewed: commit `9b471ba`, 2026-12-24, the whole repository against `SPEC.md`.

## How it was done

Nine independent reviewers each compared one area with its sections of the spec, read its code, and tried to
disprove their own suspicions. Several findings were reproduced against real PostgreSQL, Redis, Dragonfly and
Kubernetes API servers. The serious findings were then checked a second time in the code.

The column or line **Checked** says how sure a finding is:

- **run**: reproduced with a test or program
- **read**: follows from the code, confirmed twice
- **once**: reported by one reviewer and not checked a second time

## Answers to the four questions

| Question | Answer |
|---|---|
| Does it implement the spec? | Almost completely. One feature has no user interface (finding 10), and some rules are only partly met: audit of refused attempts (20), alerts (32), timeouts (21), links in the Activity tab (59). |
| Is it well designed and correct? | The design is sound, and the normal paths work. The errors are in rare situations: something restarts, disappears or fails half-way. Several of these gaps are in the spec itself. |
| Can it be extended and maintained? | Day to day, yes. The step from one release to the next is weak (1, 33 to 36). |
| Is it secure and ready for production? | Not yet. No way was found for one team to reach another team's instances through the API. Findings 1 to 14 should be fixed first, and Nanaki has to be tried with the real Azure, Bitbucket and Argo CD. |

What held up when the reviewers tried to break it: access rules of all API endpoints, sign-in, sealed passwords,
password rotation with a crash after each step, several Portals at the same time, commands that must not run
twice, approvals (nobody can approve their own change), and injection into the fleet repository. Of 15 behaviours
broken on purpose, the tests noticed 13.

## 1. Fix before production

All 14 are fixed, with tests, and `SPEC.md` says the same. The descriptions are those of the reviewed commit.

### 1. A release that changes how files are written marks every instance as "edited by hand"
- **Where:** `internal/portal/gitops/proposal.go:116`, `internal/portal/gitops/indexing.go:267`, `internal/manifest/render.go` (`IsCanonical`)
- **What happens:** hand edits are detected by writing the old file again with the *current* code and comparing. If a
  new Portal adds a single label, the next change of every existing instance fails with `manifest_drift`. Users learn
  to confirm "overwrite manual edits" without reading.
- **Fix:** store a hash of the file that was written, and compare with that. This is easiest while no files exist.
- **Checked:** run (found by two reviewers independently)
- **Fixed:** Every file now has a checksum. A release that writes files in another way no longer matters.

### 2. The nightly catalog export can destroy the only backup
- **Where:** `charts/nanaki-portal/templates/catalog-export.yaml:44`, `cmd/portal/catalog.go`, `docs/runbooks.md` ("The database is lost")
- **What happens:** the export always replaces the same file. If the database is lost and the Portal starts with an
  empty one, the next export overwrites teams, members, clusters and environments with nothing.
- **Fix:** dated files, of which the last ones are kept; refuse to replace a full export by an empty one; tell the
  operator in the runbook to suspend the job first.
- **Checked:** run
- **Fixed:** Each export is a dated file, of which 30 stay. An empty catalog is refused if there is a backup that is not empty. The runbook begins with suspending the job.

### 3. Deleting the fleet Application in Argo CD deletes all instances of a cluster with their data
- **Where:** `deploy/argocd/`, `docs/install.md`, `internal/manifest/render.go`
- **What happens:** the Argo CD web page and `argocd app delete` also delete what an application has deployed. For Redis,
  Nanaki then deletes the volumes. Nothing prevents this, and no document warns of it. CRDs and namespaces are protected.
- **Fix:** write `argocd.argoproj.io/sync-options: Delete=false` into the manifests, before there are any (see 1), and
  warn in both documents.
- **Checked:** read; not tried with a real Argo CD
- **Fixed:** Every object has `Delete=false`, and the documents say what still deletes data. Not tried with a real Argo CD.

### 4. An instance can take over an existing Redis release of the same name, and delete its data
- **Where:** `internal/controller/apply/applier.go:51`, `internal/controller/redisinstance/converger.go:83`, `terminator.go:70`
- **What happens:** the Controller applies its objects without asking who owns those that exist. If a `RedisInstance` gets
  the full name of an existing redis-ha release, it takes over that release's objects. Deleting the instance then
  deletes the release's volumes. The Portal refuses such names only once the Agent has reported the release, and a hand
  edit in Git avoids the Portal.
- **Fix:** before the first apply, stop with a clear reason if an object exists that the instance does not control.
- **Checked:** run
- **Fixed:** The Controller stops with `NameInUse` before it changes anything, and deleting such an instance leaves the volumes alone.

### 5. An empty value of a setting that ships with Nanaki keeps Redis from starting
- **Where:** `internal/portal/db/migrations/0002_seed_config_keys.sql:15`, `internal/instancespec/catalog.go` (`acceptsText`), chart template `_configs.tpl`
- **What happens:** `notify-keyspace-events` may be empty ("Empty means none"), and the web form begins with an empty
  value. Redis 8 refuses such a line. A new instance never becomes ready; an existing one gets stuck in its rollout. The type
  `bool` has the same problem, because Redis wants `yes` or `no`, and Nanaki writes `true` or `false`.
- **Fix:** write values in quotes; map or refuse `bool` for Redis; start a real Redis with the limits of every setting
  that ships with Nanaki. The spec (§6.8) needs the same correction.
- **Checked:** run, twice
- **Fixed:** An empty value is written as `""`. The type `bool` is refused for Redis. A test starts the real engines with the limits of every setting that ships with Nanaki.

### 6. A special character in a setting adds forbidden lines to the Redis configuration
- **Where:** `internal/instancespec/config_rules.go:78` (`CheckConfigText`); the same pattern in the CRD and in `api/openapi/portal.yaml`
- **What happens:** the YAML parser reads U+0085 as a line break, but the check only knows `\n` and `\r`. A team member can
  then set what the block list forbids, such as switching off the password.
- **Condition:** an administrator has added a text setting without a strict pattern. The settings that ship with Nanaki are safe.
- **Fix:** refuse all control characters, U+0085, U+2028 and U+2029, in all three places.
- **Checked:** run, twice
- **Fixed:** Control characters, U+2028 and U+2029 are refused in all three places, and in the web form.

### 7. One bad certificate disconnects a whole cluster
- **Where:** `internal/agent/inventory/detail_reader.go:83`
- **What happens:** if the `ca.crt` of a Dragonfly instance is not valid UTF-8, the message to the Portal cannot be encoded.
  The connection ends and the Agent tries again without end. No instance of that cluster can be seen or operated.
- **Fix:** pass on only decoded certificates; leave out and log an instance that cannot be encoded.
- **Checked:** run
- **Fixed:** Only certificates that can be read are passed on. Besides, no invalid text in any message can end the connection any more.

### 8. An unverified e-mail address can get somebody else's role
- **Where:** `internal/portal/auth/users.go`, query `EnsureUser` in `internal/portal/db/queries/teams.sql`
- **What happens:** somebody signs in with an unverified address that belongs to a colleague. If that address is later added
  to a team or made administrator, the wrong person gets the role.
- **Condition:** the identity provider lets people have unverified addresses. The spec (§13.3.3) has the same gap.
- **Fix:** refuse sign-ins without a verified address, or never match such a user by address.
- **Checked:** run
- **Fixed:** Sign-ins and tokens without a verified address are refused, also for users who exist.

### 9. Two environments with the same Key Vault and prefix overwrite each other's passwords
- **Where:** `internal/controller/keyvault/secret.go`, `client.go` (`Set`), `internal/portal/catalog/environments.go`
- **What happens:** the owner of a secret is recorded without its cluster, and is not checked when writing. Two instances of
  the same name replace each other's password, and deleting one deletes the secret of the other.
- **Condition:** the decision is one vault per environment, but nothing enforces it.
- **Fix:** refuse an environment with the vault and prefix of another one; add the cluster to the owner; check it when writing.
- **Checked:** run
- **Fixed:** The Portal refuses overlapping prefixes in the same vault. Secrets name their cluster, and the Controller does not write to those of another one.

### 10. Nobody can assign a discovered instance to a team
- **Where:** missing in `web/src` and `internal/cli`; the API has `PUT /instances/{id}/assignment`
- **What happens:** existing instances without a team label can be seen and operated only by administrators, and there is no
  page or command to change that. §15.7 forgot the action too.
- **Fix:** a dialog "Assign team" in the menu of the instance.
- **Checked:** read
- **Fixed:** The menu of an unmanaged instance has "Assign team". There is no command for it, because the CLI has none for administrators (D-14).

### 11. Saving an environment can silently undo another administrator's change
- **Where:** `web/src/features/admin/environments/EnvironmentEditor.tsx`, query `UpdateEnvironment`
- **What happens:** the server does not notice that the page was out of date. The second save can switch the approval for
  production off again.
- **Fix:** send the version that was edited, as for instances, and refuse an outdated one.
- **Checked:** run
- **Fixed:** Saving needs the version that was edited. An outdated one is refused, and the page offers to load the new one.

### 12. A recreated `InstanceCredential` gets a password that the servers do not know
- **Where:** `internal/controller/credential/reconciler.go` (`createSecret`), `status.go` (`updateVersions`)
- **What happens:** if the resource is deleted while the instance runs, the Controller creates a new password and reports
  everything as healthy. Reveal and Key Vault give out a wrong password, and a rotation cannot repair it.
- **Fix:** refuse, as for a lost Secret, if the instance has pods that have already started.
- **Checked:** run
- **Fixed:** If a server has started, no password is invented, and `SecretMissing` says so. The runbook says how to put it back.

### 13. The old password ends although HAProxy still uses it
- **Where:** `internal/controller/credential/rotation.go` (`proceed`), `redis_engine.go` (`hasForgotten`)
- **What happens:** the grace period ends by the clock. If HAProxy could not be restarted completely, its old pods lose all
  servers but stay ready, and the instance cannot be reached.
- **Fix:** wait until HAProxy uses the new password.
- **Checked:** run for the missing wait; the outage follows from the chart
- **Fixed:** The previous password stays valid until no HAProxy pod uses it any more.

### 14. Flush trusts an address that may be out of date
- **Where:** `internal/agent/commands/flush.go`, `servers.go` (`findMaster`)
- **What happens:** the pod's address comes from the Agent's memory. If the pod was just replaced and its address given to
  another Dragonfly pod, that one is emptied, because Dragonfly's admin port has no password. The time window is short,
  the loss is not repairable.
- **Fix:** read the instance and the pod from Kubernetes right before the flush, as restarts do.
- **Checked:** read; a wrong flush was not reproduced
- **Fixed:** Once connected and before it deletes anything, the Agent asks Kubernetes whether the pod still exists, has this address and is the master.

## 2. Fix soon

All 26 are fixed, with tests, and `SPEC.md` says the same. The descriptions are those of the reviewed commit. What
could not be tested here: the pipelines (39) have never run, because there is no Git host yet, and the CLI (37)
was only started on macOS.

| # | Finding | Where | Fix | Checked |
|---|---|---|---|---|
| 15 | If the database host disappears without closing connections, background jobs hang while the Portal reports itself healthy | `internal/portal/jobs/runner.go`, `internal/portal/db/store.go` | Time limit per job and request, ping timeout, alert | run |
| 16 | Locks of a Portal whose node disappears stay in PostgreSQL, by default for hours | `internal/portal/db/store.go` | Set TCP keepalives and `idle_in_transaction_session_timeout` | run |
| 17 | The list of operations loads all full results. 50 of the largest took 0.9 GB, and the limit is 1 GB | query `ListOperations` | Leave the result out of the list | run |
| 18 | Two jobs read the whole operations table every 5 seconds | `operations.sql`, `0001_init.sql` | Partial index on open operations | run |
| 19 | Any number of diagnostics can be queued. They can hold all four workers of an Agent, so that reveal and flush of all teams time out | `internal/portal/operations/create.go`, `internal/agent/commands/dispatcher.go` | Limit per instance; keep a worker free | run for the queue |
| 20 | Refused attempts on another team's instance or change are not in the audit log (§13.14), nor is a refused retry | `internal/portal/httpapi/access.go`, `change_requests_handler.go` | Record first, then answer 404 | run |
| 21 | No time limit for request bodies, idle connections and requests | `internal/portal/httpapi/server.go:102` | Set them, except for the event stream | run |
| 22 | The dialogs for teams and clusters undo what somebody else changed while they were open | `TeamDialog.tsx`, `ClusterDialog.tsx` | Compare with the values at opening | run |
| 23 | An error while Nanaki replaces its own pull request ends the change as "declined"; the approval is lost | `internal/portal/gitops/review.go` (`reopen`) | Record the intention first | run |
| 24 | After two lost connections in a row, a finished operation can show as running until its time limit | `internal/agent/stream/client.go:152` | Resend everything since the last confirmed heartbeat | run |
| 25 | Reducing the replicas while a pod is broken blocks the rollout until somebody deletes the pod | `internal/controller/rollout/decide.go` (`unblock`) | Also apply the rule if there are too many pods | run |
| 26 | If the webhook of cert-manager is down, changes and restarts of all TLS instances stop | `internal/controller/redisinstance/certifier.go` | Report it and continue if there is a certificate | run |
| 27 | Deleting an instance never ends if its StatefulSet is missing but its pods exist | `internal/controller/redisinstance/terminator.go` | Delete the remaining pods; show what is waited for | run |
| 28 | A volume that cannot grow also blocks password rotation, possibly for good | `internal/controller/credential/redis_engine.go` | Check only what a rotation needs | read |
| 29 | If the Controller reaches no pod, it may delete a master that is not ready | `decide.go` (`isMaster`) | Treat unknown as "may be the master" | run |
| 30 | A reloaded Dragonfly certificate is not checked, so an old one may stay until it expires | `internal/agent/inventory/certificate_reloader.go` | Compare with what the server presents | read |
| 31 | The memory and time of a push grow with the history: 60,000 commits took 9 s and about 490 MB | `internal/portal/gitops/gitrepo/clone.go` | Send only the new objects; recommend a repository of its own | run |
| 32 | Alerts: none if the Portal or Controller is down; hourly and daily jobs can never trigger theirs; labels collide with those of Prometheus; expired Bitbucket access is not included | `docs/runbooks.md`, both ServiceMonitors | Correct them, and test them with `promtool` | run |
| 33 | New environment settings, such as network policies, cannot be applied to existing instances without changing something else | `internal/portal/instances/plan.go` (`isUnchanged`) | An action "render again" for administrators | run |
| 34 | A setting added in a later release is read as 0 instead of its default for existing environments | `sqlc.yaml`, `environment_settings.go` | Start from the defaults when reading | run |
| 35 | If a new field of an instance is forgotten in one hand-written list, changes to it are ignored without any error | `internal/portal/instances/difference.go:48` | One test that sets every field | run |
| 36 | The check for compatible protocol changes skips itself without a message if there is no local branch `main` | `Makefile` (`lint-proto`) | Compare with the last release, and fail without it | run |
| 37 | Images are built only for the processor of the machine that builds them; nothing says how users get the CLI | `Makefile`, `docs/install.md`, `docs/release.md` | Build for amd64 and arm64; publish the CLI | read |
| 38 | The Portal's image and chart have never been started in a test | `Makefile`, `test/` | One test that installs the chart in kind | read |
| 39 | There is no CI pipeline, but the release checklist requires a green one | - | Add one for your Git host | read |
| 40 | Parallel CLI commands can report "Session expired" if the identity provider replaces refresh tokens | `internal/cli/session/source.go`, `settings/store.go` | Lock the file while renewing | run |

## 3. Smaller points

46, 47, 48, 50, 53 and 57 are fixed, with tests, and `SPEC.md` says the same. The others are open.

| # | Finding | Checked |
|---|---|---|
| 41 | The Dragonfly license check can miss a change that is merged at the same moment (`licence.go`) | run |
| 42 | Canceling a deletion whose file is already gone leaves the instance as "ready" for good (`indexing.go`, `forget`) | run |
| 43 | After restoring a backup, an instance whose creation was pending can become unknown to Nanaki (`proposal.go`, `isDone`) | run |
| 44 | Some snapshot schedules are accepted that Dragonfly refuses, such as `0 0 31 2 *` | run |
| 45 | Deleting the last instance does not restore a missing marker file, so Argo CD refuses to delete it | run |
| 46 | The instance name `default` is accepted and takes over the ServiceAccount of the namespace | run |
| 47 | A Secret restored with an old version number ends the next rotation at once, and both passwords stay valid | run |
| 48 | The runbooks do not say how to restore a lost password or repair a stuck rotation | once |
| 49 | A wrong password or an unreachable pod is reported as "no master" | run |
| 50 | The exception for old releases, to trust a single pod that says it is the master, also applies to managed Redis | read |
| 51 | Time limits of commands compare the clocks of the Portal and the cluster | once |
| 52 | Two fields are never set: `status.tlsSecretName` and `Heartbeat.running_commands` | read |
| 53 | An instance whose HAProxy never became complete counts as empty, and loses some protection of its master | once |
| 54 | Forged tokens make the Portal ask the identity provider for its keys every time | run |
| 55 | There is no limit on the open event streams of a user | run |
| 56 | Two administrators can remove each other at the same moment | read |
| 57 | The example `trustedProxyCidrs: [10.0.0.0/8]` lets people inside such a network forge their address | run |
| 58 | If the first connection for live updates fails, changes in that gap are not shown until the next event | run |
| 59 | The Activity tab does not link operations (§15.7.3) | read |
| 60 | "Last heartbeat" grows old on an open page although the cluster is connected | once |
| 61 | A confirmed action can be sent again while its dialog closes | run |
| 62 | Web: comments limited to 500 characters instead of 1,000; spinners instead of skeletons on eight pages; two tooltips cannot be reached with the keyboard; the overview loads the charts | once |
| 63 | A connection for live updates that dies silently is not noticed | once |
| 64 | Migrations wait for table locks without a limit, and block the running Portal meanwhile | once |
| 65 | Some transitions of change requests are missing in the log, the metrics or the audit log | read |
| 66 | Logs: the raw path is logged although §18.1 forbids it; a refused Agent is logged without its address | read |
| 67 | Allowed heartbeat settings can make a healthy cluster appear disconnected again and again | read |
| 68 | The rule "one change at a time" for operations is written down in four places that nothing links | once |
| 69 | Much code treats "not Redis" as Dragonfly, which a third engine would run into | once |
| 70 | CLI: `--wait` gives up on some short interruptions; its help shows a password in the arguments of a process | once |
| 71 | Installation guide: the Dragonfly operator's namespace, the state before the first instance, and the volume of the export are not explained | once |
| 72 | Base images are not pinned by digest; `/loglevel` can be changed by any pod | once |
| 73 | Outdated text in the README, two program comments and SPEC §4.1, §5.2 and §21 (WP-17 needs a check with a real vault) | read |
| 74 | Two behaviours broken on purpose were not noticed by tests: the order in which objects are applied, and the permission for rotations | run |

## Maintainability

- **Good:** clear layers without cycles, small packages, almost no dead code, rules enforced by lint, comments that give
  reasons. Tests check behaviour with real databases and engines. A new version of the Redis chart is especially well guarded.
- **Weak:** 1 and 33 to 36 all appear with the first upgrade. No test uses an older Agent, Portal or file with a newer one.
- **Effort of typical changes:** a new field of an instance touches about 20 files, and nothing points to some of them (35). A
  new Git host has a good interface. A new engine or secret store would touch about 50 to 70 files.

## Results of the automatic checks

- All Go tests, all 718 web tests, all 11 end-to-end tests and all 13 browser tests pass on this commit.
- The Go tests without the end-to-end tests cover 74.7 % of the statements, generated code included.
- `govulncheck` finds no known vulnerability. `npm audit` was not run.

## Not checked

- A real Azure Key Vault, AKS, Argo CD, Bitbucket Data Center, or a production Keycloak.
- A real failure of a node or a database, and load with hundreds of instances.
- An upgrade from an older release, because there is none.
- Screen readers, contrast, and browsers other than Chrome.
- For approvals in Bitbucket, two questions need the real server: whether people can change their own e-mail address there, and
  how quickly a new commit shows up in the pull request.

# Second review

Reviewed: commit `42b1625`, 2026-12-24: the three commits that fixed 46 of the findings above, and what surrounds them.
Five independent reviewers each read one area and tried to disprove their own suspicions. The findings below were checked a
second time in the code, and the medium ones reproduced unless it says otherwise.

**Answer:** there is nothing critical or high. Most fixes hold. Some were incomplete or had side effects.

## Medium

All five are fixed, with tests, and `SPEC.md` says the same.

| # | Finding | From a fix? |
|---|---|---|
| 75 | After the host of the database was gone, attempts to connect could keep all places in the pool, so that the Portal stayed down although the database was back (`internal/portal/db/store.go`) | 15 was incomplete |
| 76 | Refused retries of a change that moves an instance to another team recorded the refusal while holding a transaction. As many at once as there are connections blocked a replica (`change_requests_handler.go`) | 20 |
| 77 | The alert about the Key Vault stayed silent if a secret belonged to something else or the identity was missing; Argo CD showed *Progressing* for good | 9, 32 |
| 78 | If cert-manager refused a change of the TLS settings, the instance was reported as ready and the change as applied (read for the Portal's part) | 26 |
| 79 | A nightly backup from an older release could be refused when it was imported | 6, 9 |

## Smaller points

| # | Finding | From a fix? |
|---|---|---|
| 80 | A runbook's command for HAProxy pods had a wrong label. **Fixed** | 48 |
| 81 | An instance whose StatefulSet has lost its owner reference is stuck with `NameInUse`, also when it is deleted. The old release repaired it (`converger.go`, `requireFreeName`) | 4 |
| 82 | While scaling up, a replica that runs but does not answer is never replaced, although another pod says it is the master. The code is more careful than SPEC §8.7.2 rule 5 | 25 |
| 83 | A result that waited in the Agent during a long outage can still be lost if the next connection breaks at once; the operation then runs into its deadline | 24 was incomplete |
| 84 | For releases that Nanaki does not manage, the only pod that calls itself master is trusted also if some Sentinels answered without a majority | no |
| 85 | The limit of five diagnostics can be exceeded by requests that arrive at the same moment | 19 |
| 86 | Members are offered to retry an administrator's "Apply environment settings", and are then told something wrong | 33 |
| 87 | The CLI blames another command for every failure to lock its file, such as a missing permission | 40 |
| 88 | The form for environments loses the keyboard focus if saving is refused | the fix in `42b1625` |
| 89 | The recommended network policy of the Portal cuts off Agents that come through a load balancer instead of the gateway. The installation guide does not say so | 57 |
| 90 | The release workflow publishes images and charts before it has built the CLI, which CI never builds for other systems | 37, 39 |
| 91 | The runbook for a lost database gives the pod that copies the backup only 30 seconds | no |
| 92 | If the Portal is restarted more often than every two days, the alert about jobs does not notice that the daily one fails | 32 |
| 93 | If reading the fleet repository takes too long, the page of the repository does not say why | 15 |
| 94 | Outdated text: README on CI, SPEC §4.1, §8.7.1, §8.7.6, §8.14 and §12 | 25, 36, 39 |
| 95 | `TestConnection_WorksWithRealSentinels` can fail on a busy machine | no |

## Upgrade from the first version

Tried in kind with instances that `9b471ba` had created, with TLS, data and a replaced password: first the Portal, with the old
Agent and Controller and an old Portal running beside it, then the cluster. All data and passwords stayed, and no pod was
replaced by the upgrade. Two things have to be known if `9b471ba` was installed anywhere, which as far as is known is not the case:

- The first change of every instance fails with `manifest_drift` and has to be confirmed as overwriting manual edits.
- Secrets that it has written to a Key Vault lack the tag `cluster` and are refused. Delete them, or add the tag.

# Third review

Reviewed: commit `bef7051`, 2026-12-24, the whole repository. The first two reviews went area by area. This time seven
independent reviewers each followed one flow through all components, because errors between components were the likeliest to be
left.

**All high and medium findings are fixed**, with tests, and `SPEC.md` says the same; so are 115, 117, 130 and 131. The other low ones
are open. The descriptions are those of the reviewed commit, and [how they were fixed](#how-they-were-fixed) is below.

**Checked** says how sure a finding is. **run**: a reviewer reproduced it. **run twice**: reproduced a second time by whoever
wrote this down. **read**: follows from the code. All high and medium findings were also confirmed in the code a second time.

**Answer:** nothing is critical, and no way was found around the access rules of the API. But six findings are high.
Three findings (96, 97, 107) let a team control an instance of another team if a name is reused, and seven can lose data (99, 102 to
106, and 96 for the other team). The high and medium ones should be fixed before production.

## High

| # | Finding | Where | Fix | Checked |
|---|---|---|---|---|
| 96 | A requested Dragonfly takes over somebody else's Dragonfly of the same name in the namespace, even before it is approved. The Portal shows it as *ready* and accepts reveal and flush by the wrong team. The ID in the report is never compared. Finding 4 was the same for Redis | `internal/portal/instances/recorder.go` (`Update`), SPEC §13.7.4 | Ignore reports for a managed row that do not carry its ID; let the creation fail with a reason | run twice for the Portal, read for the Agent |
| 97 | After an older database backup is restored, a team can get control of another team's instance, if it deleted its own after the backup and the other team has reused the name | `recorder.go`, `adoption.go` (`Adopt`), SPEC §13.7.4 | As 96; also adopt the new ID if the file has another one | run, read for reveal and flush |
| 98 | The nightly catalog backup cannot be imported if a retired cost center is still the default of a team. Finding 79 was only partly fixed | `internal/portal/teams/teams.go`, `catalogfile/import.go` | Accept it with a warning when restoring | run twice |
| 99 | Changing a Dragonfly with one pod and no snapshots deletes all its data: also a new team, a restart by CLI, or "Apply environment settings". People are only told that it is "unavailable", and the approver sees nothing | `internal/portal/instances/derived.go`, web dialogs, `internal/cli/operations.go`, SPEC §14.4 | A consequence `data_loss` that must be confirmed separately | run for the messages, read for the loss |
| 100 | Somebody who may create a StatefulSet in any namespace can keep the Agent crashing, which cuts off the whole cluster: it asks everything that looks like redis-ha, and a forged answer makes the Redis library panic. A huge `replicas` stops all metrics | `internal/engine/sentinel`, `internal/engine/redisconn`, `internal/agent/access/resolver.go` (`hosts`) | Limit the size of answers and the number of pods; `recover` alone is not enough | run twice (crash), run (replicas) |
| 101 | A large Redis cannot restart: the startup probe ends the container after about 90 seconds, also while it loads its data or copies it from the master. A rollout stalls, and after an outage of the cluster the instance does not come back. 9 GB of small keys already took 98 seconds on a fast computer | `internal/controller/chart/values.go`, SPEC §8.5 | A startup probe that accepts loading, or a limit that grows with the memory. This replaces all pods once, so do it before production | run for the times, read for the probe |

## Medium

| # | Finding | Where | Fix | Checked |
|---|---|---|---|---|
| 102 | Scaling down can promote a replica that lacks the data, if the master is to be removed and all pods that stay are behind. All 1,000 test writes were lost, and the failover counted as successful | `internal/controller/redisinstance/scaler.go`, `internal/engine/sentinel/failover.go` (`waitForCatchUp`), SPEC §8.7.6 | Wait until a pod that stays is in sync | run twice |
| 103 | If the Controller stops during a failover, for instance because it is upgraded, it ends the pause for writes too early. Up to a second of confirmed writes is lost. A test and SPEC §8.7.4 demand this | `failover.go` (`ResumeWrites`) | Once a failover has begun, let the pause run out | run twice |
| 104 | Near the end of a password rotation, the repair script of the chart in a pod with the old password cannot see the master, and can start a second one. Writes are lost. The timing is rare | `embedded/redis-ha/templates/_configs.tpl`, `internal/controller/credential/redis_engine.go` (`restore`) | A refused password means "unknown, do nothing" | run for the script, read for the timing |
| 105 | The runbook for a lost Dragonfly password says to restart all pods, which empties an instance without snapshots, and is not necessary | `docs/runbooks.md` | Any password in the Secret, then a rotation | read |
| 106 | If an environment is entered again with another namespace, the next change of an instance moves it there without a warning. Argo CD then deletes the old one with its data | `internal/portal/gitops/proposal.go` (`render`) | Refuse to render into another namespace | run twice for the file, read for the loss |
| 107 | An unmanaged instance that is deleted and created again while the Agent is away keeps the team that an administrator gave the old one | `recorder.go` (`observe`), SPEC §13.7.4 | Another UID is another instance | run |
| 108 | An action confirmed while the browser is offline, such as a flush, cannot be cancelled and is sent whenever the connection returns | `web/src/app/queryClient.ts` | `networkMode: 'always'` | run |
| 109 | Approvers are not told that a change discards what somebody has edited by hand, and the audit log does not say so | `provisioner.go`, `description.go`, `api/openapi/portal.yaml`, `SpecDiff.tsx` | Show and record it | run |
| 110 | The Agent may change every StatefulSet, by default in all namespaces, which amounts to control of the cluster. SPEC §17.2 says that it cannot, and the installation guide does not mention it | `charts/nanaki-cluster/templates/agent/rbac.yaml` | An admission policy that allows only the annotations; correct both texts | read |
| 111 | No alert fires if pushing to the fleet repository fails, so that every change of every team stays pending. The runbook expects one | `deploy/prometheus/portal-alerts.yaml` | An alert on failed pushes | read |
| 112 | An unmanaged Redis release is shown as *ready* although no HAProxy pod is, or although it has no pods at all | `internal/agent/inventory/redis_ha_release_builder.go`, SPEC §11.5.3 | Show it as degraded | run |

## Low

| # | Finding | Checked |
|---|---|---|
| 113 | Deleting an instance that no Agent has reported yet counts as done at once. Its name is free while it may still exist (`arrival.go`) | run twice |
| 114 | "Apply environment settings" stays *merged* for good if somebody reverts it in Git before it arrives | run twice |
| 115 | A file that the indexer has refused is not read again when the reason is gone | run twice |
| 116 | If somebody merges in Bitbucket, the requester can be recorded as the approver (`review.go`, `foreignApproval`) | read |
| 117 | The dialog to approve a deletion looks like any other, and names neither the instance nor the loss of data | read |
| 118 | Instances of an inactive environment can only partly be edited, and not be filtered | run, partly read |
| 119 | The edit dialog stays blocked after a colleague's change is finished, until a field is altered | run |
| 120 | `nanaki login` undoes changes that other commands make to the contexts meanwhile. 40 was fixed for the tokens only | run |
| 121 | `nanaki instance list --status deleted` always says that there are none | read |
| 122 | Diagnostics on Dragonfly do not check that the address still belongs to the pod, and a flush does not check that the pod is running. 14 covered the address for flush only | read |
| 123 | An Agent process that is no longer in use can end the operations of its successor (`hub/session.go`) | run, read for the timing |
| 124 | An operation that was never sent ends with "It may still go on in the cluster" | read |
| 125 | The Agent restarts whenever the version of Kubernetes changes, repeatedly during an upgrade, which fails running operations | read |
| 126 | The new expiry date of a Dragonfly certificate is shown before the servers use it, and also if they never do | read |
| 127 | While TLS is being switched on, the connection details already say `rediss://` | read |
| 128 | The command shown with a new Agent token fails if there is a token already | read |
| 129 | After scaling from 7 to 3, there is no automatic failover until the pods have been replaced | read |
| 130 | The runbook names the job `gitops-indexer`, which is called `git-indexer` | read |
| 131 | Restoring the database makes revoked Agent tokens valid again. The runbook does not say so | read |
| 132 | Eleven behaviours broken on purpose were not noticed by the tests that were run; see below | run |

Not noticed by tests (132): closing a change whose branch exists; waking up a claimed change; the time of a merge; `health.Stopping()`,
`preStop` and `Recreate` in a rolling update; the order in which the Agent copies its inventory; dropping the previous password while
a pod is starting; deleting a foreign Secret called `<name>-tls`; switching the Sentinels without the previous password; reading pods from the
cache. The end-to-end tests were not run against these.

## How they were fixed

- **96, 97, 107:** the Portal compares the ID and the UID of what is reported. What has the name of a managed instance but does not
  belong to it is remembered separately and never shown or operated as that instance. A request to create the instance then fails with
  `name_in_use`, also while it waits for approval. If a restored database knows a predecessor, the new instance takes its place.
- **98:** a backup may contain a retired cost center. The test for backups now retires everything.
- **99:** the consequence `data_loss` has to be confirmed separately, in the API (`acknowledgeDataLoss`), the forms and the CLI
  (`--acknowledge-data-loss`).
- **100:** every connection to a server gives up if the replies announce or contain too much. At most 100 pods are looked at.
- **101:** the startup probe is content with a Redis that is still loading. Tried in kind with one that was busy loading for more than three minutes: it was not ended, and then ready.
- **102, 103:** scaling down waits for a pod that stays and has the data. A failover that was interrupted no longer ends the pause for
  writes: repeated with real servers, no confirmed write was lost. The settings that this relies on can no longer be changed.
- **104:** Nanaki changes the script of the chart, so that it does nothing if another pod refuses its password.
- **105:** the runbook reads the password from the server, which knows it.
- **106:** changes are refused while the environment uses another namespace than the instance is in, and the indexer warns.
- **108:** the web application sends at once or says that it cannot.
- **109:** change requests carry their consequences: on their page, in the dialog to approve, in the pull request, the CLI and the audit log.
- **110:** an admission policy limits the Agent to its annotations. Tried with a real API server.
- **111, 112:** the alert `NanakiPushesFailing`, and a release without HAProxy or pods is *degraded*.

**When upgrading** an existing cluster, all Redis pods are replaced once, one after the other, because of 101.

## In which order (as recommended before they were fixed)

1. **96, 97 and 107** have one cause and belong in one change: the Portal must compare the ID and the UID of what is reported.
2. **101, 102, 103 and 104**, because data depends on them, and 101 replaces all pods.
3. **98, 99, 100, 105 and 106**, then the other medium ones.

## What held up

Access rules of every endpoint, sign-in, the event stream, and approvals. No injection was found. Commands do not run twice. Volumes
grow and are removed safely, and the rules for rollouts never take down two pods. The rotation of passwords survives a crash after
every step. The database stays fast with 500 instances and a year of history. Earlier fixes hold, except that 4, 14, 32, 40, 48
and 79 were incomplete (96, 122, 111, 120, 105 and 98).

## Results of the automatic checks

All Go tests with the race detector, all web tests, lint, `govulncheck` and the check of the generated code pass on this commit.
The end-to-end and browser tests were not repeated: 12 and 13 of them passed with the same code before. `npm audit` was not run.

After the fixes, all of them pass again, the 12 end-to-end tests and the 13 browser tests included.

## Not checked

- As before: a real Azure Key Vault, Bitbucket Data Center, Argo CD, AKS, production identity provider, and the pipelines.
- 100 and 104 in a complete cluster.
- Whether the Dragonfly operator loses data when it scales down and the master is on a pod that is removed: tried in kind after the
  fixes, and it does not. All 100,001 keys were still there.
- An old Agent with a new Portal under load, the CLI on Windows, screen readers and contrast.
