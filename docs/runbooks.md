# Runbooks

What to watch, and what to do when something is wrong. Instances do not need Nanaki to run: when the
Portal, the Agent or the Controller is down, applications go on working, but nobody can change
anything, and after the loss of a pod nobody but Kubernetes and Sentinel repairs it.

- [Alerts](#alerts)
- [The Controller does not run](#the-controller-does-not-run)
- [An Agent is not connected](#an-agent-is-not-connected)
- [A change does not arrive](#a-change-does-not-arrive)
- [The fleet repository is not read](#the-fleet-repository-is-not-read)
- [Bitbucket refuses requests](#bitbucket-refuses-requests)
- [A background job does not succeed](#a-background-job-does-not-succeed)
- [A Redis instance is degraded](#a-redis-instance-is-degraded)
- [The Secret with a password is gone](#the-secret-with-a-password-is-gone)
- [The replacement of a password does not end](#the-replacement-of-a-password-does-not-end)
- [A server refuses the password](#a-server-refuses-the-password)
- [The password is not in the Key Vault](#the-password-is-not-in-the-key-vault)
- [Metrics are lost](#metrics-are-lost)
- [Too many Dragonfly vCPUs](#too-many-dragonfly-vcpus)
- [The Portal does not start](#the-portal-does-not-start)
- [Nobody can sign in](#nobody-can-sign-in)
- [The database is lost](#the-database-is-lost)
- [A token has leaked](#a-token-has-leaked)
- [Seeing more in the log](#seeing-more-in-the-log)

Commands assume that the Portal is the release `nanaki` in the namespace `nanaki`.

## Alerts

Both charts have a value `serviceMonitor.enabled`. With the Prometheus Operator, apply the rules in
[deploy/prometheus](../deploy/prometheus); adapt the times and the labels.

- `cluster-alerts.yaml` in every cluster with an Agent and a Controller.
- `portal-alerts.yaml` only where the Portal runs, because elsewhere *NanakiPortalDown* would always fire.

```bash
kubectl apply --namespace monitoring --filename deploy/prometheus/cluster-alerts.yaml
```

```bash
kubectl apply --namespace monitoring --filename deploy/prometheus/portal-alerts.yaml
```

| Alert | What to do |
|---|---|
| NanakiPortalDown | [The Portal does not start](#the-portal-does-not-start) |
| NanakiControllerDown | [The Controller does not run](#the-controller-does-not-run) |
| NanakiAgentNotConnected | [An Agent is not connected](#an-agent-is-not-connected) |
| NanakiChangesNotApplied | [A change does not arrive](#a-change-does-not-arrive) |
| NanakiFleetRepositoryNotRead | [The fleet repository is not read](#the-fleet-repository-is-not-read) |
| NanakiBitbucketFailing | [Bitbucket refuses requests](#bitbucket-refuses-requests) |
| NanakiPushesFailing | [Nanaki cannot push](#nanaki-cannot-push) |
| NanakiJobNotSucceeding | [A background job does not succeed](#a-background-job-does-not-succeed) |
| NanakiRedisInstanceNotHealthy | [A Redis instance is degraded](#a-redis-instance-is-degraded) |
| NanakiKeyVaultFailing | [The password is not in the Key Vault](#the-password-is-not-in-the-key-vault) |
| NanakiAgentMetricsLost | [Metrics are lost](#metrics-are-lost) |
| NanakiDragonflyLicenseExceeded | [Too many Dragonfly vCPUs](#too-many-dragonfly-vcpus) |

With many changes, there may always be one that was merged a moment ago, so that
`NanakiChangesNotApplied` fires without a reason. The Portal marks the changes that really take too
long.

## The Controller does not run

*NanakiControllerDown. Redis instances go on working, and Sentinel still replaces a master that is lost. But
nothing applies changes, renews passwords or finishes a rolling update.*

```bash
kubectl get pods --namespace nanaki-system
```

```bash
kubectl logs --namespace nanaki-system deployment/nanaki-controller --tail 50
```

An error in the configuration is in the last line of the log. If the pods run, Prometheus does not find
them: look at the ServiceMonitor `nanaki-controller` and which labels your Prometheus wants
(`serviceMonitor.labels`).

## An Agent is not connected

*NanakiAgentNotConnected. The Portal says "disconnected" and shows the last known state. Changes are still
deployed, but restarts, diagnostics and passwords do not work.*

```bash
kubectl logs --namespace nanaki-system deployment/nanaki-agent --tail 50
```

| The log says | Reason |
|---|---|
| `Unauthenticated`, or that the token was revoked | The token in the Secret `nanaki-agent-token` is wrong or revoked. [Create another one](#a-token-has-leaked) |
| `PermissionDenied` | The token belongs to another cluster than `agent.clusterName` says |
| that another Agent has replaced it, again and again | Two Agents have the same token, such as in a copy of the cluster. Stop one of them. The audit log has the addresses of both, with the action `cluster.session_replaced`. If you do not know one of them, [the token has leaked](#a-token-has-leaked) |
| `x509` | The certificate of the host for Agents is not trusted. Set `agent.extraCa` |
| that the stream has ended, always after the same time | The gateway limits how long requests may take: see [the installation](install.md#exposing-the-portal) |
| nothing about the Portal | Look at the pod. Without the Secret it does not start. It connects only after it has read the state of the cluster |

If all Agents are disconnected, look at the Portal and its gateway instead.

## A change does not arrive

*NanakiChangesNotApplied. The change request stays "merged".*

The file is in Git, but the Agent has not seen it in the cluster.

1. Is the [Agent connected](#an-agent-is-not-connected)?
2. Does Argo CD deploy it? Look at the Application of the cluster. If it is *OutOfSync* without an
   error, it may only be waiting for its next look into Git: see
   [faster changes](../deploy/argocd/README.md#faster-changes). An error often comes from a kind or a
   namespace that the project does not allow.
3. Has the Controller taken it over? `kubectl get redisinstance --all-namespaces`, and the conditions of
   the instance with `kubectl describe`.

Do not merge the same change by hand a second time. As soon as the cause is gone, everything goes on by
itself.

## The fleet repository is not read

*NanakiFleetRepositoryNotRead. Changes that others make in the repository go unnoticed, and so does that a
change has been merged by hand.*

*Administration → Fleet repository* shows the last error. Most of the time Bitbucket cannot be reached or
the [token has expired](#bitbucket-refuses-requests). *Warnings* on the same page are about single files,
which do not keep the others from being read.

## Bitbucket refuses requests

*NanakiBitbucketFailing. Changes stay "pending" or "pull request open" and are tried again.*

```bash
kubectl logs --namespace nanaki deployment/nanaki --all-pods --tail 200 | grep -i -E "bitbucket|git"
```

| Status | Reason |
|---|---|
| 401 | The token has expired or was revoked. Create another one, change the Secret, and restart the Portal |
| 403 | The service user lacks a permission. If it is the one to write, [pushing fails too](#nanaki-cannot-push) |
| 409 when merging | A merge check in Bitbucket objects. The change request says which one |
| 429 | Rate limit: exempt the service user, or lower `config.gitops.bitbucket.requestsPerSecond` |
| `error` | No answer: network, proxy or an [internal CA](install.md#5-the-portal) |

## Nanaki cannot push

*NanakiPushesFailing. All changes stay "pending" and are tried again at least every five minutes. The repository
can still be read, so nothing else looks wrong.*

```bash
kubectl logs --namespace nanaki deployment/nanaki --all-pods --since 1h | grep -i push
```

The answer of Bitbucket is in the message. Most of the time, the service user has lost the permission to write
to the repository, or a branch permission or a hook does not let it create branches that begin with
`nanaki/`. See [the installation](install.md#3-bitbucket) for what it needs. Once that is in order, the changes go on
by themselves.

## A background job does not succeed

*NanakiJobNotSucceeding. The label `name` says which one. It has missed at least two runs.*

```bash
kubectl logs --namespace nanaki deployment/nanaki --all-pods --since 24h | grep -E '"job (failed|interrupted)'
```

| Job | What stops |
|---|---|
| `gitops-worker` | Change requests: see [Bitbucket refuses requests](#bitbucket-refuses-requests) |
| `git-indexer` | [The fleet repository is not read](#the-fleet-repository-is-not-read) |
| `metric-partitions` | There will be no room for new metrics within a few days |
| `retention`, `session-cleanup` | The database grows |
| `sealed-result-scrubber` | Encrypted passwords stay in the database longer than they should |
| others | The state that people see gets old |

"the job took longer than" means that the database or the Git host did not answer in time. Jobs try again
by themselves, so there is nothing to repeat once the cause is gone.

## A Redis instance is degraded

*NanakiRedisInstanceNotHealthy. The page of the instance says why.*

```bash
kubectl describe redisinstance orders --namespace redis
```

| Condition | Reason and what to do |
|---|---|
| `Available=False/NoMaster` | Sentinel has no majority, usually because pods or nodes are gone. *Diagnostics → Sentinel* shows who can be reached. It elects a master as soon as most of the Sentinels are back |
| `RolloutComplete=False/Stalled` | A replaced pod does not become ready, and nothing further is touched meanwhile. Look at this pod: image, volume, memory. The Controller tries again every two minutes. A change that takes back the cause, such as the version, also goes through |
| `RolloutComplete=False/PodsNotReady` | A pod was lost. Kubernetes replaces it. If it is `Pending`, there may be fewer nodes than pods |
| `VolumesReady=False/ExpansionNotSupported` | The storage class cannot make volumes larger. Everything else goes on working with the old size |
| `VolumesReady=False/StaleVolumesFound` | There are volumes of an earlier instance with the same name, with its data. If nobody needs them, delete them by hand. Nanaki never does that |
| `Reconciled=False/NameInUse` | Something that Nanaki does not manage has objects of these names, such as a release of the chart redis-ha. The message names one. Nanaki changes nothing about it, and deleting the instance does not touch it either. Give the instance another name, or remove the other one |
| `CredentialsReady=False/SecretMissing` | Somebody has deleted the Secret with the password, or the `InstanceCredential` with it, while the instance runs. [Put it back](#the-secret-with-a-password-is-gone) |
| `CertificateReady=False` | cert-manager has not issued the certificate: `kubectl describe certificate`. With the reason `NotApplied`, it has refused what the instance asks for, or its webhook does not answer; the message says which. The instance goes on with the certificate it has, which may be from another issuer |
| `Reconciled=False/ScalingDown` for longer | The master is on a pod that is to be removed, and no pod that stays has a copy of the data yet. It goes on when one has. If that does not happen, look at the pods with the lowest numbers |
| `Reconciled=False/InvalidSpec` | Somebody has edited the file by hand. Correct it in Git, or save the instance once more in the Portal |

**Stop the Controller from touching an instance**, for example to repair it by hand: set `spec.paused: true`
in its file in the fleet repository. In the cluster, Argo CD would undo it. Do not forget to remove it.

## The Secret with a password is gone

*The instance goes on working, but nobody can reveal or replace the password. `kubectl describe
instancecredential <name>` says `SecretMissing`.*

Nanaki does not invent another password, because the servers still have the old one. It is in the Key
Vault, if passwords are published there, and in the pods. For Redis:

```bash
password=$(kubectl exec --namespace redis orders-server-0 --container redis -- printenv AUTH)
kubectl create secret generic orders-credentials --namespace redis --from-literal=password="$password"
kubectl label secret orders-credentials --namespace redis app.kubernetes.io/managed-by=nanaki \
  nanaki.jkratz55.github.io/instance=orders nanaki.jkratz55.github.io/engine=redis
```

For Dragonfly, the pod is `<name>-0` in the namespace `dragonfly`, the container `dragonfly`, the variable
`DFLY_requirepass` and the engine `dragonfly`. If its password was replaced after the pod had started, the
variable still has the one from before. The server itself knows the right one, and tells it on the port for
administration, which wants no password:

```bash
password=$(kubectl exec --namespace dragonfly sessions-0 --container dragonfly -- redis-cli -p 9999 CONFIG GET requirepass | tail -n 1)
```

**Do not restart the pods for this.** An instance without snapshots would lose its data.

Within half a minute, the Controller takes over the Secret. [Check that every server accepts
it](#a-server-refuses-the-password), and then replace the password in the Portal, because other people may
have seen the old one meanwhile.

A Secret from a backup works too, also with an old version number in its annotations. What counts is that
its password is the right one.

## The replacement of a password does not end

*The operation in the Portal runs for more than half an hour, or another one is refused because of it.
Applications go on working: the old password stays valid until everything uses the new one.*

```bash
kubectl describe instancecredential orders --namespace redis
```

`Status → Rotation` says how far it is, and the condition `Applied` what it waits for:

| Phase, reason or message | What to do |
|---|---|
| `WaitingForInstance` | It has not begun, and begins by itself when the instance is at rest. The message says what is going on. If the instance does not get there, see [above](#a-redis-instance-is-degraded) |
| `PartiallyApplied`, a pod is missing, has no address or does not answer | Repair the pod. The Controller tries again every 30 seconds |
| `PartiallyApplied` with `WRONGPASS` or `NOAUTH` | [A server refuses the password](#a-server-refuses-the-password) |
| `DualPassword`, with a time in `Finalize After` | Nothing: this is the time for applications to change over |
| `DualPassword`, "HAProxy pods still use the previous password" | The new HAProxy pods do not start: `kubectl describe pods --namespace redis --selector nanaki.jkratz55.github.io/instance=orders,nanaki.jkratz55.github.io/component=proxy` |
| `Finalizing` | The Redis pods are being replaced one after the other. If that does not go on, `RolloutComplete` of the RedisInstance says why |
| `RotationAlreadyInProgress` | Somebody has asked for another password meanwhile. It is made after this one |

Do not change the Secret to get out of it. No step is lost if the Controller or a pod is restarted.

## A server refuses the password

*After a Secret was put back, or because somebody has changed the password of a server by hand.*

This asks every Redis pod whether it accepts the password in the Secret, which appears neither on the screen
nor in the list of processes. The answer should be `PONG`:

```bash
for pod in orders-server-0 orders-server-1 orders-server-2; do
  echo "$pod: $(kubectl get secret orders-credentials --namespace redis --output 'jsonpath={.data.password}' | base64 -d |
    kubectl exec --stdin --namespace redis $pod --container redis -- sh -c 'REDISCLI_AUTH=$(cat) redis-cli ping' 2>&1)"
done
```

Most of the time, a server that refuses it still accepts the one with which its pod was started. With that,
teach it the one in the Secret, for each such pod:

```bash
kubectl get secret orders-credentials --namespace redis --output 'jsonpath={.data.password}' | base64 -d |
  kubectl exec --stdin --namespace redis orders-server-0 --container redis -- \
  sh -c 'printf "ACL SETUSER default \">%s\"\n" "$(cat)" | REDISCLI_AUTH=$AUTH redis-cli'
```

`OK` means that it worked. If the answer is `NOAUTH`, nobody knows the password of this server. Delete the pod: it
starts again with the password in the Secret. Never delete several at a time, and the master last. *Overview* in
the Portal shows which one that is, and writes of the last moment can be lost when it goes away.

A replacement that was waiting goes on by itself. If there was none, replace the password in the Portal now: it
gives HAProxy, the Sentinels and all servers the same one again.

Dragonfly has no such trouble, because its password is set through a port that wants none.

## The password is not in the Key Vault

*NanakiKeyVaultFailing, or the instance says so. The instance itself works.*

`kubectl describe instancecredential <name>` shows the condition `KeyVaultSynced`:

| Reason | What to do |
|---|---|
| `Forbidden` | The identity lacks the role Key Vault Secrets Officer, the vault uses access policies instead of Azure RBAC, or its firewall refuses the cluster |
| `AuthenticationFailed` | The federated credential does not fit: compare issuer, subject and audience with [the installation](install.md#azure-key-vault). Is `controller.azureWorkloadIdentity.clientId` set? |
| `RestoringDeletedSecret` | An earlier secret of the same name is being restored. It takes a minute |
| `SecretOwnedByOther` | The vault has a secret of this name that belongs to an instance in another cluster, or that Nanaki has not created. Nothing is overwritten. Give the environment another prefix or a vault of its own |
| `Throttled`, `RequestFailed` | It is tried again, after at most ten minutes |
| `Disabled` | `keyVault.enabled` is false in the configuration of the Controller |

## Metrics are lost

*NanakiAgentMetricsLost. The Agent has more measurements than it can send.*

The connection to the Portal is too slow or the Portal cannot keep up with its database. Compare
`nanaki_portal_http_request_duration_seconds` and the load of PostgreSQL. A longer
`config.agents.metricsInterval` in the Portal helps at once.

## Too many Dragonfly vCPUs

*NanakiDragonflyLicenseExceeded. Usually somebody has created an instance without Nanaki, or the limit does not
apply because `enforceLicenseLimit` is false.*

From version 2.1, the license of Dragonfly allows its use in production free of charge only up to a
number of vCPUs. *Administration → Dragonfly license* shows how many are in use and by which instances,
also those that Nanaki only discovered. The limit is `config.dragonfly.licenseVcpuLimit`. The Portal
refuses to exceed it, unless `enforceLicenseLimit` is false.

To get below the limit, reduce shards or replicas, or buy a license and raise the number.

## The Portal does not start

The pod runs, but does not become ready. It says what it is waiting for:

```bash
kubectl port-forward --namespace nanaki deployment/nanaki 8081 &
curl http://localhost:8081/readyz
kubectl logs --namespace nanaki deployment/nanaki --tail 50
```

- **It stops at once:** the configuration is wrong. The log lists all problems together.
- **`starting`:** it migrates the database or waits for Keycloak. It gives up on Keycloak after a minute.
- **The database:** wrong address or password, or a pooler in transaction mode.
- **A pending migration:** `config.db.autoMigrate` is false, and the Job `nanaki-migrate` has failed.

## Nobody can sign in

- *Too many requests:* `config.http.trustedProxyCidrs` is missing, so all users share one limit.
- Keycloak says *Invalid redirect_uri:* the redirect URI of the client is not
  `<publicUrl>/auth/callback`.
- The page says that the address belongs to somebody else: a user with this e-mail address exists with
  another ID in Keycloak, for example after a move to another realm.
- The page says that the address is not verified: Keycloak has to vouch for it with the claim
  `email_verified`. Mark the address as verified there, or let the user confirm it.
- Nobody is an administrator: the address in `config.auth.bootstrapAdmins` takes effect with the next login.

## The database is lost

Nothing happens to the instances. If there is a backup, restore it: the Portal then reads what has
changed in the fleet repository since, and the Agents report the current state. Two things are left to do:

- Tokens of Agents are as they were when the backup was made. Revoke again what was revoked since, or a token
  that has leaked works again. Create the tokens that are missing, and [replace them](#a-token-has-leaked).
- Look at *Administration → Fleet repository* after some minutes. If there is a warning about a file, the Portal
  knows something else under its name than the repository does.

Without a backup:

1. Stop the nightly export, so that nothing happens to the files from before:

   ```bash
   kubectl patch cronjob nanaki-catalog-export --namespace nanaki --patch '{"spec": {"suspend": true}}'
   ```

   It refuses to add an empty catalog to files that are not empty, but as soon as somebody has created
   the first team by hand, it would begin to replace the oldest of them.
2. Start the Portal with an empty database, and wait until it is ready.
3. Get the last exported catalog from the volume `nanaki-catalog`, which `catalogExport.enabled` fills
   every night, as described below, and import it. The image has no shell, but reads standard input:

   ```bash
   kubectl exec --stdin --namespace nanaki deployment/nanaki -- \
     /nanaki-portal catalog import --config /etc/nanaki/config/config.yaml --file - < catalog.yaml
   ```

4. Click *Administration → Fleet repository → Re-index now*. All managed instances are back, with their
   old IDs.
5. Tokens of Agents are not in the export. Create one for every cluster and
   [replace it there](#a-token-has-leaked). Instances that Nanaki does not manage appear as soon as the
   Agents are connected.
6. Start the nightly export again: the same command as above with `false`.

The audit log, the history of changes and operations, the metrics, and the teams of instances that
Nanaki does not manage are gone.

Each export is a file of its own, named after the time in UTC. To copy the newest one out of the volume, let
a pod that has a shell mount it for a moment. A backup from an older release can be imported too. The log says what was adapted and what somebody should look at. Look at the file before you import it:

```bash
kubectl apply --namespace nanaki --filename - <<'END'
apiVersion: v1
kind: Pod
metadata: {name: catalog-copy}
spec:
  securityContext: {runAsNonRoot: true, runAsUser: 65532, fsGroup: 65532, seccompProfile: {type: RuntimeDefault}}
  containers:
    - name: copy
      image: busybox
      command: [sleep, "600"]
      securityContext: {allowPrivilegeEscalation: false, capabilities: {drop: [ALL]}}
      volumeMounts: [{name: export, mountPath: /export}]
  volumes: [{name: export, persistentVolumeClaim: {claimName: nanaki-catalog}}]
END
kubectl wait --namespace nanaki --for=condition=Ready pod/catalog-copy
kubectl exec --namespace nanaki catalog-copy -- sh -c 'ls -l /export >&2; cat "$(ls /export/catalog-*.yaml | tail -n 1)"' > catalog.yaml
kubectl delete pod --namespace nanaki catalog-copy
```

## A token has leaked

**Of an Agent.** Whoever has it can pretend to be this cluster. Create another token on the page of the
cluster, replace the Secret, and revoke the old one. The Agent reads the file each time it connects, so
nothing has to be restarted:

```bash
kubectl create secret generic nanaki-agent-token --namespace nanaki-system \
  --from-literal=token=nnk_... --dry-run=client --output yaml | kubectl apply --filename -
```

It can take a minute until the new Secret has reached the pod. Then revoke the old token. Look into the
audit log for `cluster.session_replaced`, which says from where somebody has connected.

**Of Bitbucket, or the client secret of Keycloak.** Replace it at its source, change the Secret, and restart
the Portal:

```bash
kubectl rollout restart --namespace nanaki deployment nanaki
```

**The password of an instance.** Its page in the Portal has *Replace password*. With Redis, the old password
works for another 15 minutes, so that applications can change over. For Dragonfly, only new connections
need the new one.

## Seeing more in the log

Without a restart, until the pod is replaced:

```bash
kubectl port-forward --namespace nanaki deployment/nanaki 8081 &
curl --request PUT --data level=debug http://localhost:8081/loglevel
```

The Agent has the same at port 8081, and the Controller at port 8080. The Portal has several replicas, and
this changes only one of them. Each answer of the API has a header `X-Request-Id`, which is also in
the log and in error messages.
