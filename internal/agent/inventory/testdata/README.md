# Test data

`redis-ha-release.json` has the StatefulSet, Services and pods of a release `old` of the
chart redis-ha 4.52.0 in the namespace `legacy`, with `auth`, `haproxy.enabled` and
`haproxy.readOnly.enabled`, read from a kind cluster:

```sh
kubectl get statefulsets,services,pods -n legacy -l release=old -o json
```

Fields that the Agent does not look at were removed.
