#!/usr/bin/env bash
# Creates the development cluster, or brings an existing one up to date (SPEC §19.6). Run
# it with "make dev-up", which passes KIND and HELM and starts PostgreSQL first.
#
# The cluster's kubeconfig is .dev/kubeconfig. Your own is neither read nor changed.
#
# "make e2e-up" sets the variables STACK_... to create another one for the end-to-end tests,
# which has nothing in common with this one.
set -euo pipefail
cd "$(dirname "$0")/../../.."

readonly here=deploy/dev/cluster cluster=${STACK_NAME:-nanaki-dev} work=${STACK_DIR:-.dev}
readonly portal_config=${STACK_PORTAL_CONFIG:-deploy/dev/portal.yaml} kind_config=${STACK_KIND_CONFIG:-$here/kind.yaml}
readonly cert_manager=v1.22.0 dragonfly_operator=v1.9.0
readonly system=nanaki-system
export KUBECONFIG=$PWD/$work/kubeconfig

step() { printf '\n==> %s\n' "$*"; }
apply() { kubectl apply --server-side --force-conflicts --filename "$@" >/dev/null; }

mkdir -p "$work"
if "$KIND" get clusters 2>/dev/null | grep --quiet --line-regexp "$cluster"; then
	step "Using the kind cluster $cluster"
	"$KIND" export kubeconfig --name "$cluster" --kubeconfig "$KUBECONFIG" --quiet
else
	step "Creating the kind cluster $cluster"
	"$KIND" create cluster --name "$cluster" --kubeconfig "$KUBECONFIG" --config "$kind_config" --wait 2m
fi

step "Installing cert-manager and the Dragonfly operator"
apply "https://github.com/cert-manager/cert-manager/releases/download/$cert_manager/cert-manager.yaml"
apply "https://raw.githubusercontent.com/dragonflydb/dragonfly-operator/$dragonfly_operator/manifests/dragonfly-operator.yaml"
kubectl wait --namespace cert-manager --for=condition=Available deployment --all --timeout=3m >/dev/null
# The webhook answers a little later than its Deployment is available.
for attempt in $(seq 30); do
	apply "$here/issuer.yaml" 2>/dev/null && break
	[ "$attempt" -lt 30 ] || apply "$here/issuer.yaml"
	sleep 2
done

readonly fleet=$work/fleet.git
if [ ! -d "$fleet" ]; then
	step "Creating the fleet repository $fleet"
	git init --quiet --bare --initial-branch=main "$fleet"
	tree=$(git -C "$fleet" mktree </dev/null)
	commit=$(git -C "$fleet" -c user.name=Nanaki -c user.email=nanaki@example.com commit-tree "$tree" -m "Start the fleet repository")
	git -C "$fleet" update-ref refs/heads/main "$commit"
fi

step "Preparing the Portal's database"
go run ./cmd/portal migrate --config "$portal_config"
for catalog in "$here/catalog.yaml" ${STACK_CATALOG:+"$STACK_CATALOG"}; do
	go run ./cmd/portal catalog import --config "$portal_config" --file "$catalog"
done

step "Building and deploying the Controller and the Agent"
make --no-print-directory -j2 docker-controller docker-agent IMAGE_REPOSITORY=nanaki IMAGE_TAG=dev
"$KIND" load docker-image --name "$cluster" nanaki-controller:dev nanaki-agent:dev --quiet

# The Portal only stores the hash of an Agent's token. If the database is new, it gets to
# know the token that the cluster already has.
token=$(kubectl get secret --namespace "$system" nanaki-agent-token --ignore-not-found --output 'jsonpath={.data.token}' | openssl base64 -d -A)
if [ -z "$token" ]; then
	token=nnk_$(openssl rand -base64 32 | tr '+/' '-_' | tr -d '=\n')
	kubectl create namespace "$system" --dry-run=client --output=yaml | apply -
	kubectl create secret generic --namespace "$system" nanaki-agent-token --from-literal="token=$token" >/dev/null
fi
docker compose --file deploy/dev/compose.yaml exec --no-TTY postgres \
	psql --username=nanaki --quiet --set=ON_ERROR_STOP=1 --command="
	INSERT INTO cluster_tokens (id, cluster_id, token_hash, description)
	SELECT gen_random_uuid(), id, sha256('$token'), 'make dev-up' FROM clusters WHERE name = 'dev'
	ON CONFLICT (token_hash) DO NOTHING"

# With Docker Desktop and OrbStack, containers know this machine under a name; on Linux,
# it is the gateway of their network.
portal=host.docker.internal
if ! docker exec "$cluster-control-plane" getent hosts "$portal" >/dev/null; then
	portal=$(docker network inspect kind --format '{{range .IPAM.Config}}{{println .Gateway}}{{end}}' | grep --max-count=1 '\.')
fi
"$HELM" upgrade --install nanaki-cluster charts/nanaki-cluster --namespace "$system" \
	--values "$here/nanaki-cluster.yaml" ${STACK_VALUES:+--values "$STACK_VALUES"} \
	--set "agent.portal.address=$portal:${STACK_GRPC_PORT:-9090}" >/dev/null
# The images have the same name as before, so Kubernetes does not see that they are new.
kubectl rollout restart --namespace "$system" deployment nanaki-controller nanaki-agent >/dev/null
kubectl rollout status --namespace "$system" deployment nanaki-controller --timeout=2m
kubectl rollout status --namespace "$system" deployment nanaki-agent --timeout=2m

[ "$cluster" = nanaki-dev ] || exit 0
cat <<'END'

The cluster is ready. Now run each of these in a terminal of its own:

  go run ./cmd/portal serve --config deploy/dev/portal.yaml
  go run ./tools/devsync

To look into the cluster:

  export KUBECONFIG=$PWD/.dev/kubeconfig
END
