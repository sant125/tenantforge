#!/usr/bin/env bash
set -euo pipefail
cd "$(dirname "$0")/../.."
saida=$(mktemp -d "${TMPDIR:-/tmp}/tenantforge-c13-XXXXXXXX")
cluster="tf-c13-${saida##*-}"
cluster=${cluster,,}
export KUBECONFIG="$saida/kubeconfig"
echo "Evidências em $saida"
manager=${IMG:-tenantforge:c13}
docker image inspect "$manager" >/dev/null || { echo "Pré-requisito: imagem local $manager" >&2; exit 1; }
app=nginx:alpine
docker image inspect "$app" >/dev/null 2>&1 || docker pull "$app"
plataforma=$(docker image inspect "$manager" --format '{{.Os}}/{{.Architecture}}')
docker image save --platform "$plataforma" -o "$saida/imagens.tar" "$manager" "$app"
kind create cluster --name "$cluster" --image "${IMAGEM:-kindest/node:v1.36.1}" --wait 120s
trap 'kind delete cluster --name "$cluster"' EXIT
k() { kubectl --context "kind-$cluster" "$@"; }
inquilino() { k -n tenant-sample "$@"; }
kind load image-archive "$saida/imagens.tar" --name "$cluster"
rm -- "$saida/imagens.tar"
k apply -f config/crd/bases/
k wait --for=condition=Established crd/tenants.multitenancy.tenantforge.io crd/tenantworkloads.multitenancy.tenantforge.io
k create namespace system
k -n system apply -k config/rbac/
k apply -f config/manager/configmap.yaml
k -n system run manager --image="$manager" --restart=Never --image-pull-policy=Never \
  --env=ENABLE_WEBHOOKS=false --overrides='{"spec":{"serviceAccountName":"controller-manager"}}' \
  -- --config-map-namespace=system --config-map-name=config
k apply -f config/samples/multitenancy_v1alpha1_tenant.yaml
k wait --for=condition=Available tenant/tenant-sample --timeout=120s
k apply -f config/samples/multitenancy_v1alpha1_tenantworkload.yaml
inquilino wait --for=condition=Applied tenantworkload/site --timeout=120s
inquilino rollout status deployment/site --timeout=180s
inquilino get tenantworkload/site -o json > "$saida/workload.json"
inquilino get deployment/site -o json > "$saida/inicial.json"
dono=$(jq -r '.metadata.uid' "$saida/workload.json")
jq -e --arg dono "$dono" --slurpfile carga "$saida/workload.json" '
  any(.metadata.ownerReferences[]; .uid == $dono and .controller) and
  .status.readyReplicas == 1 and .spec.template.spec.containers[0].image == $carga[0].spec.image and
  .spec.template.spec.containers[0].resources == $carga[0].spec.resources
' "$saida/inicial.json" >/dev/null
inquilino patch tenantworkload/site --type=merge -p '{"spec":{"replicas":2}}'
inquilino wait --for=jsonpath='{.spec.replicas}'=2 deployment/site --timeout=90s
inquilino rollout status deployment/site --timeout=180s
inquilino patch deployment/site --type=merge -p '{"spec":{"replicas":0}}' -o json > "$saida/desvio.json"
jq -e '.spec.replicas == 0' "$saida/desvio.json" >/dev/null
inquilino wait --for=jsonpath='{.spec.replicas}'=2 deployment/site --timeout=90s
inquilino rollout status deployment/site --timeout=180s
inquilino get deployment/site -o json > "$saida/restaurado.json"
jq -e --slurpfile inicial "$saida/inicial.json" '
  .metadata.uid == $inicial[0].metadata.uid and .status.readyReplicas == 2
' "$saida/restaurado.json" >/dev/null
inquilino delete tenantworkload/site --cascade=foreground --timeout=120s
restante=$(inquilino get deployment/site --ignore-not-found -o name)
test -z "$restante"
k wait --for=condition=Available tenant/tenant-sample
{
  echo "C13 aceito"
  echo "Kubernetes: $(k version -o json | jq -r '.serverVersion.gitVersion')"
  echo "Imagem do manager: $(docker image inspect "$manager" --format '{{.Id}}')"
  echo "Carga: $app; imagem e recursos iguais aos declarados"
  echo "UID do TenantWorkload na referência de propriedade: $dono"
  echo "Réplicas: 1 pronta -> 2 prontas -> desvio gravado de 0 -> 2 prontas no mesmo Deployment"
  echo "Após excluir o TenantWorkload: Deployment removido, Tenant disponível"
} | tee "$saida/resultado.txt"
