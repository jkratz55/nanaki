# Argo CD

Examples to adapt. Nothing here is applied by Nanaki itself.

| File | What for |
|---|---|
| [fleet.appproject.example.yaml](fleet.appproject.example.yaml) | Limits what the fleet repository can deploy to the few kinds that Nanaki writes |
| [fleet.application.example.yaml](fleet.application.example.yaml) | Deploys the instances of one cluster from the fleet repository. One per cluster |
| [nanaki-cluster.application.example.yaml](nanaki-cluster.application.example.yaml) | Installs the chart `nanaki-cluster` in one cluster. One per cluster |
| [health/](health) | Tells Argo CD when an instance is healthy |

## Deleting

**An instance is deleted by deleting it in the Portal**, which removes its file. Argo CD then prunes the
instance, and its data is gone.

Deleting the *Application* of a cluster does not delete the instances: every object that Nanaki writes has the
annotation `argocd.argoproj.io/sync-options: Delete=false`. They go on working, and a new Application takes
them over. Two things still destroy data, so do not give people permission for them who should not decide
that:

- Deleting a single resource on the page of the Application.
- `argocd app sync --prune`, or automatic pruning, after somebody has changed the path of the Application, or
  has removed files from the repository.

## Health checks

Argo CD does not know the resources of Nanaki and of the Dragonfly operator, and takes them
for healthy as soon as they exist. This adds a check for each of them to its settings and leaves
everything else there alone:

```bash
kubectl create configmap argocd-cm --namespace argocd --dry-run=client --output yaml \
  --from-file resource.customizations.health.nanaki.jkratz55.github.io_RedisInstance=deploy/argocd/health/redis-instance.lua \
  --from-file resource.customizations.health.nanaki.jkratz55.github.io_InstanceCredential=deploy/argocd/health/instance-credential.lua \
  --from-file resource.customizations.health.dragonflydb.io_Dragonfly=deploy/argocd/health/dragonfly.lua |
  kubectl apply --server-side --field-manager nanaki --filename -
```

If a Helm chart or an operator manages `argocd-cm`, put the same keys there instead.

`test/integration/argocd_test.go` runs the scripts with the Lua interpreter that Argo CD uses.
To try one with a resource from a cluster, use Argo CD's own command:

```bash
kubectl get redisinstance orders --namespace redis --output yaml > orders.yaml
argocd admin settings resource-overrides health orders.yaml --argocd-cm-path argocd-cm.yaml
```

## Faster changes

Argo CD asks Git every few minutes. For changes to arrive within seconds, let Bitbucket call it:
add a webhook for `repo:refs_changed` to `https://<argocd>/api/webhook`, and set
`webhook.bitbucketserver.secret` in the Secret `argocd-secret`. The Portal does not call Argo CD.
