# Release checklist

What to do before a version of Nanaki goes to anybody, and what the tests cannot tell. Copy the list
into the release notes or a ticket, and write down the date and the result next to each item.

## 1. The code

- [ ] The working tree is clean, and CI is green for the commit to release.
- [ ] `make vulncheck` reports nothing that Nanaki uses, or somebody has written down why it does not matter.
- [ ] `make test-e2e` and then `make test-ui-e2e` pass twice in a row, after `make e2e-down`.
- [ ] Migrations in `internal/portal/db/migrations` since the last release work while the last version is
      still running: new columns are nullable or have a default, and nothing is dropped that it reads.
- [ ] CRDs have only been extended: `git diff <last tag> -- api/crds`.
- [ ] `make release-protocol`, and what it changes in `proto/released.binpb` is committed. Later versions are
      compared with it, so that Agents of this one can still talk to them.
- [ ] `git diff <last tag> --stat -- internal/controller/chart` shows whether the embedded Redis chart has
      changed. If so, the release notes say that **every managed Redis instance is rolled**.

## 2. What needs a real environment

The tests run in kind, with a local Git repository, a stand-in for Argo CD and without Azure. So try these
in a test environment on AKS. Those marked with a star are needed only if something about them has
changed since they were last tried, and before the very first release.

- [ ] **Upgrade** from the last version: first the Portal, then `nanaki-cluster`. Agents of the last version
      stay connected to the new Portal, and no instance is restarted unless the release notes say so.
- [ ] **Volume expansion.** kind cannot do it. Enlarge the volume of a Redis instance and of a Dragonfly
      instance that hold data and are being written to. The volumes grow, no pod of Redis is replaced, and
      nothing is lost.
- [ ] **Azure Key Vault.** \* Provision an instance: its password is in the vault with the right tags. Replace the
      password: the vault has the new one. Delete the instance: the secret is gone, or kept, as the
      environment says. Provision it again under the same name: the deleted secret is recovered.
- [ ] **Bitbucket Data Center.** \* `TestBitbucketServer` in `test/integration` runs against a repository that nobody
      needs, given by variables that begin with `NANAKI_TEST_BITBUCKET_`. Then make one change by webhook and
      one with the webhook switched off, and one that needs an approval in Bitbucket.
- [ ] **Argo CD.** \* The examples in `deploy/argocd` work: a new instance becomes *Healthy*, a deleted one goes
      away, and a manifest with another kind is refused by the project. Deleting the Application keeps the
      instances.
- [ ] **The gateway.** \* An Agent stays connected for an hour without interruption, and so does an open page
      in the browser. The audit log shows the address of the user and not that of the gateway.
- [ ] **Network policies** \* are enforced by the cluster's network plugin: from a pod in another namespace,
      port 6379 of a Redis pod does not answer.
- [ ] **The database is lost.** \* Do what [the runbook](runbooks.md#the-database-is-lost) says, with a backup and
      with only the catalog.

## 3. Security

- [ ] The image runs as a normal user and its root file system is read-only: `kubectl get pod -o yaml` shows
      what the chart asks for, and nothing in the cluster has changed it.
- [ ] A look at the logs of the Portal, the Agent and the Controller at level `debug`, while a password is
      revealed and replaced: neither it nor a token appears.
- [ ] The answers of the Portal behind the gateway still have `Content-Security-Policy`,
      `Strict-Transport-Security`, `X-Content-Type-Options` and `Referrer-Policy`:
      `curl --head https://nanaki.example.com`.
- [ ] The eleventh attempt to sign in within a minute is refused with status 429, for this client only.
- [ ] The versions of Redis and Dragonfly in the catalog are still supported, and the note about the
      Dragonfly license is still right.

## 4. The release

- [ ] The release notes name new settings, changed defaults, a changed Redis chart, and anything to do
      by hand.
- [ ] Push the tag. On GitHub, the workflow *Release* then builds and pushes images and charts and prepares a
      release with the CLI, whose text is still missing. Elsewhere, do it
      [by hand](install.md#1-images-and-charts).
- [ ] The images are there for amd64 and arm64: `docker buildx imagetools inspect <image>`.
- [ ] `nanaki login` and `nanaki instance list` work with the published program on macOS, Linux and Windows.
      The tests run only on the machine of whoever starts them.
- [ ] `helm install` from the registry works in an empty cluster.
- [ ] The alerts in the [runbooks](runbooks.md#alerts) are installed, and one of them has been seen to fire:
      stop an Agent for five minutes.
