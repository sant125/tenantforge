#!/usr/bin/env bash
# Cenarios C10 e C11, que exigem o artefato implantado dentro do cluster.
#
#   C10: o laco executa com a conta de servico prevista, sem recusa por
#        autorizacao, reexecutando criacao, correcao de desvio e remocao.
#   C11: o webhook de mutacao injeta seletor e tolerancia na admissao da carga,
#        e preserva o direcionamento que a propria carga declarar.
#
# Uso: ./c10-c11-cluster.sh [diretorio-de-saida]
set -uo pipefail
cd "$(dirname "$0")/../.."
RAIZ=$(pwd)

SAIDA="${1:-/tmp/tenantforge-c10-c11}"
IMAGEM="${IMAGEM:-kindest/node:v1.36.1}"
IMG="${IMG:-tenantforge:avaliacao}"
CERTMANAGER="${CERTMANAGER:-https://github.com/cert-manager/cert-manager/releases/download/v1.16.2/cert-manager.yaml}"
KARPENTER_CRDS="$(go env GOMODCACHE)/sigs.k8s.io/karpenter@v1.14.1/pkg/apis/crds"
mkdir -p "$SAIDA"
export KUBECONFIG="$SAIDA/kubeconfig"
K="kubectl --context kind-tf-deploy"
NS=operatorzin-system
falhas=0

# O 'make deploy' reescreve config/manager/kustomization.yaml para fixar a
# imagem. Restaurar isso com 'git checkout' destruiria qualquer alteracao nao
# commitada no arquivo, entao a copia de seguranca e feita aqui e devolvida no
# fim, sem envolver o git.
KUSTOMIZATION="$RAIZ/config/manager/kustomization.yaml"
cp "$KUSTOMIZATION" "$SAIDA/kustomization.original" 2>/dev/null

limpa() {
  [ -f "$SAIDA/kustomization.original" ] && cp "$SAIDA/kustomization.original" "$KUSTOMIZATION"
  kind delete cluster --name tf-deploy >/dev/null 2>&1
}
trap limpa EXIT

ok()  { printf '  ACEITO\n'; }
nok() { printf '  RECUSADO: %s\n' "$1"; falhas=$((falhas+1)); }
espera() { local i; for i in $(seq 1 120); do eval "$1" >/dev/null 2>&1 && return 0; sleep 1; done; return 1; }

echo "=== preparando cluster e implantacao ==="
kind delete cluster --name tf-deploy >/dev/null 2>&1
kind create cluster --name tf-deploy --image "$IMAGEM" >/dev/null 2>&1
$K wait --for=condition=Ready node --all --timeout=180s >/dev/null

echo "  CRDs do Karpenter, para que o NodePool seja aceito pela API"
$K apply -f "$KARPENTER_CRDS/karpenter.sh_nodepools.yaml" >/dev/null
$K apply -f "$KARPENTER_CRDS/karpenter.sh_nodeclaims.yaml" >/dev/null

echo "  cert-manager, que emite o certificado do webhook"
$K apply -f "$CERTMANAGER" >/dev/null 2>&1 || { echo "  nao foi possivel instalar o cert-manager"; exit 1; }
$K -n cert-manager rollout status deploy/cert-manager-webhook --timeout=300s >/dev/null 2>&1

echo "  construindo e carregando a imagem do manager"
docker build -t "$IMG" "$RAIZ" >"$SAIDA/build.log" 2>&1 || { echo "  falhou a construcao, veja $SAIDA/build.log"; exit 1; }
kind load docker-image "$IMG" --name tf-deploy >/dev/null 2>&1
docker pull alpine:3.20 >/dev/null 2>&1
kind load docker-image alpine:3.20 --name tf-deploy >/dev/null 2>&1

echo "  preenchendo o NodeClass no ConfigMap, exigido pelo NodePool do Karpenter"
echo "  make deploy"
$K config use-context kind-tf-deploy >/dev/null
make deploy IMG="$IMG" > "$SAIDA/deploy.log" 2>&1 || { echo "  make deploy falhou:"; tail -5 "$SAIDA/deploy.log"; exit 1; }
$K -n "$NS" patch deployment operatorzin-controller-manager --type=json \
  -p '[{"op":"add","path":"/spec/template/spec/containers/0/args/-","value":"--enable-node-pool"}]' >/dev/null
# Substituir, e nao acrescentar: o ConfigMap distribuido ja traz as tres chaves
# vazias, e acrescentar produziria chaves duplicadas no YAML.
$K -n "$NS" get configmap operatorzin-config -o jsonpath='{.data.config\.yaml}' \
  | sed -e 's|^nodeClassGroup:.*|nodeClassGroup: "karpenter.k8s.aws"|' \
        -e 's|^nodeClassKind:.*|nodeClassKind: "EC2NodeClass"|' \
        -e 's|^nodeClassName:.*|nodeClassName: "default"|' > "$SAIDA/cfg.yaml"
grep -q 'karpenter.k8s.aws' "$SAIDA/cfg.yaml" || { echo "  nao foi possivel preencher o NodeClass"; exit 1; }
$K -n "$NS" create configmap operatorzin-config --from-file=config.yaml="$SAIDA/cfg.yaml" \
  --dry-run=client -o yaml | $K -n "$NS" apply -f - >/dev/null
$K -n "$NS" rollout status deploy/operatorzin-controller-manager --timeout=300s >/dev/null 2>&1 \
  || { echo "  o manager nao ficou pronto"; $K -n "$NS" describe pod -l control-plane=controller-manager | tail -30; exit 1; }
POD=$($K -n "$NS" get pod -l control-plane=controller-manager -o jsonpath='{.items[0].metadata.name}')
echo "  manager em execucao: $POD"
echo "  conta de servico: $($K -n "$NS" get pod "$POD" -o jsonpath='{.spec.serviceAccountName}')"

# ------------------------------------------------------------------ C10
printf '\n=== C10 ===\nestado inicial: artefato implantado no cluster com a conta de servico prevista\n  acao: reexecutar criacao, correcao de desvio e remocao nessa modalidade\n  esperado: mesmos resultados, sem recusa por autorizacao nos registros\n'
$K apply -f - >/dev/null <<EOF
apiVersion: multitenancy.tenantforge.io/v1alpha1
kind: Tenant
metadata:
  name: dentro
spec:
  clientName: dentro
  tier: Medium
  networkIsolation: Isolated
EOF
criou=sim
espera "$K get ns dentro" || criou=nao
espera "$K get resourcequota dentro-resource-quota -n dentro" || criou=nao
espera "$K get networkpolicy dentro-network-policy -n dentro" || criou=nao
cond=$($K get tenant dentro -o jsonpath='{.status.conditions[?(@.type=="Available")].status}')
$K delete ns dentro >/dev/null 2>&1
recriou=sim; espera "$K get ns dentro -o jsonpath='{.status.phase}' | grep -q Active" || recriou=nao
espera "$K get resourcequota dentro-resource-quota -n dentro" >/dev/null
$K delete tenant dentro >/dev/null 2>&1
removeu=sim; espera "! $K get ns dentro >/dev/null 2>&1" || removeu=nao
# A recusa por autorizacao tem forma propria: nomeia o usuario e o verbo. Usar
# apenas "forbidden" confunde com o Namespace em terminacao, que e transitorio e
# esperado no proprio cenario, ja que ele apaga o Namespace de proposito.
recusas=$($K -n "$NS" logs "$POD" 2>/dev/null | grep -c 'User \\"system:serviceaccount' )
transitorias=$($K -n "$NS" logs "$POD" 2>/dev/null | grep -c 'because it is being terminated')
printf '  observado: criacao=%s condicao=%s recriacao=%s remocao=%s\n' "$criou" "$cond" "$recriou" "$removeu"
printf '  recusas por autorizacao: %s | erros transitorios de Namespace em terminacao: %s\n' "$recusas" "$transitorias"
if [ "$criou" = sim ] && [ "$cond" = True ] && [ "$recriou" = sim ] && [ "$removeu" = sim ] && [ "$recusas" -eq 0 ]; then ok; else nok "ver $SAIDA/manager.log"; fi
$K -n "$NS" logs "$POD" > "$SAIDA/manager.log" 2>&1

# ------------------------------------------------------------------ C11
printf '\n=== C11 ===\nestado inicial: Tenant com capacidade dedicada e webhook registrado\n  acao: criar uma carga no Namespace do inquilino, e outra declarando o direcionamento de um vizinho\n  esperado: na primeira, seletor e tolerancia gravados; na segunda, a declaracao da carga preservada\n'
ca=$($K get mutatingwebhookconfiguration operatorzin-mutating-webhook-configuration -o jsonpath='{.webhooks[0].clientConfig.caBundle}' 2>/dev/null | wc -c)
sel=$($K get mutatingwebhookconfiguration operatorzin-mutating-webhook-configuration -o jsonpath='{.webhooks[0].namespaceSelector.matchExpressions[0].key}' 2>/dev/null)
printf '  registro do webhook: caBundle com %s bytes, namespaceSelector em %s\n' "$ca" "$sel"
$K apply -f - >/dev/null <<EOF
apiVersion: multitenancy.tenantforge.io/v1alpha1
kind: Tenant
metadata:
  name: dedicado
spec:
  clientName: dedicado
  tier: Small
  networkIsolation: Open
  nodePool: true
EOF
espera "$K get ns dedicado" >/dev/null
for i in $(seq 1 30); do $K get nodepool dedicado >/dev/null 2>&1 && break; sleep 1; done
np=$($K get nodepool dedicado -o jsonpath='{.spec.template.spec.taints[0].key}={.spec.template.spec.taints[0].value}' 2>/dev/null)
if [ -n "$np" ]; then
  printf '  NodePool emitido e aceito pela API, com marcacao %s\n' "$np"
  printf '  rotulo no gabarito do no: %s\n' "$($K get nodepool dedicado -o jsonpath='{.spec.template.metadata.labels.tenantforge\.io/tenant}')"
else
  printf '  NodePool AUSENTE. Estado do inquilino: %s / %s\n' \
    "$($K get tenant dedicado -o jsonpath='{.status.conditions[0].reason}')" \
    "$($K get tenant dedicado -o jsonpath='{.status.conditions[0].message}' | cut -c1-140)"
fi

# A carga precisa declarar cpu e memoria: a ResourceQuota do inquilino recusa
# quem nao o faca, conforme a RT02. O cenario C5 tropecou no mesmo ponto.
erro_carga=$($K apply -f - 2>&1 >/dev/null <<EOF
apiVersion: v1
kind: Pod
metadata:
  name: carga
  namespace: dedicado
spec:
  containers:
  - name: app
    image: alpine:3.20
    command: ["sleep","3600"]
    resources:
      requests: { cpu: 50m, memory: 64Mi }
      limits:   { cpu: 200m, memory: 128Mi }
EOF
)
[ -n "$erro_carga" ] && printf '  erro ao criar a carga: %s\n' "$(echo "$erro_carga" | head -1 | cut -c1-180)"
sleep 2
inj_sel=$($K get pod carga -n dedicado -o jsonpath='{.spec.nodeSelector.tenantforge\.io/tenant}' 2>/dev/null)
inj_tol=$($K get pod carga -n dedicado -o jsonpath='{.spec.tolerations[?(@.key=="tenantforge.io/tenant")].value}' 2>/dev/null)
printf '  carga comum: nodeSelector=%s tolerancia=%s\n' "${inj_sel:-nenhum}" "${inj_tol:-nenhuma}"

erro_forjada=$($K apply -f - 2>&1 >/dev/null <<EOF
apiVersion: v1
kind: Pod
metadata:
  name: forjada
  namespace: dedicado
spec:
  nodeSelector:
    tenantforge.io/tenant: vizinho
  containers:
  - name: app
    image: alpine:3.20
    command: ["sleep","3600"]
    resources:
      requests: { cpu: 50m, memory: 64Mi }
      limits:   { cpu: 200m, memory: 128Mi }
EOF
)
[ -n "$erro_forjada" ] && printf '  erro ao criar a carga forjada: %s\n' "$(echo "$erro_forjada" | head -1 | cut -c1-180)"
sleep 2
forj_sel=$($K get pod forjada -n dedicado -o jsonpath='{.spec.nodeSelector.tenantforge\.io/tenant}' 2>/dev/null)
forj_tol=$($K get pod forjada -n dedicado -o jsonpath='{.spec.tolerations[?(@.key=="tenantforge.io/tenant")].value}' 2>/dev/null)
printf '  carga que declara o direcionamento de outro inquilino: nodeSelector=%s tolerancia=%s\n' "${forj_sel:-nenhum}" "${forj_tol:-nenhuma}"

if [ "$inj_sel" = dedicado ] && [ "$inj_tol" = dedicado ] && [ "$forj_sel" = vizinho ] && [ -z "$forj_tol" ]; then
  ok
  printf '  nota: a segunda carga confirma que a mutacao e valor padrao e nao imposicao,\n        conforme a secao 2.7.3\n'
else
  nok "a injecao ou a preservacao nao ocorreu como previsto"
fi

# Diagnostico guardado antes de o cluster ser destruido, para que uma falha
# possa ser investigada sem reexecutar tudo.
$K -n "$NS" logs "$POD" > "$SAIDA/manager-final.log" 2>&1
$K get tenant dedicado -o yaml > "$SAIDA/tenant-dedicado.yaml" 2>&1
$K -n "$NS" get configmap operatorzin-config -o jsonpath='{.data.config\.yaml}' > "$SAIDA/configmap-aplicado.yaml" 2>&1
$K get nodepool -o yaml > "$SAIDA/nodepools.yaml" 2>&1
printf '  diagnostico guardado em %s\n' "$SAIDA"

printf '\ncenarios recusados: %d\n' "$falhas"
exit $((falhas > 0))
