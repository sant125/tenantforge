#!/usr/bin/env bash
# Cenario C7: capacidade computacional dedicada por inquilino.
#
# Unico cenario que exige provedor com substrato de nuvem. No ambiente local o
# NodePool e aceito pela API e nenhum no aparece, de modo que ali se verifica a
# emissao do objeto e nao o seu efeito.
#
# O que este roteiro observa, em ordem:
#   1. o NodePool emitido pelo laco a partir do Tenant;
#   2. o no efetivamente provisionado, com a marcacao e o rotulo do inquilino;
#   3. a carga do inquilino agendada nesse no;
#   4. a cascata: ao remover o Tenant, o NodePool e removido por ownerReference
#      e o Karpenter desprovisiona o no.
#
# O passo 4 e o que sustenta a distincao do trabalho frente a projetos que
# governam inquilinos dentro da capacidade existente: aqui o ciclo de vida da
# capacidade e o mesmo ciclo de vida do inquilino.
#
# Uso: ./c7-eks.sh <nome-do-cluster> <subnet-id,...> <security-group-id> <papel-do-no>
set -uo pipefail
cd "$(dirname "$0")/../.."

CLUSTER="${1:?informe o nome do cluster}"
SUBNETS="${2:?informe as subnets separadas por virgula}"
SG="${3:?informe o security group}"
PAPEL="${4:?informe o papel IAM dos nos}"
SAIDA="${SAIDA:-/tmp/tenantforge-c7}"
mkdir -p "$SAIDA"
K="kubectl"
falhas=0

mata_controller() {
  pkill -f -- '--config-map-name=tenantforge-config' >/dev/null 2>&1
  pkill -f -- 'go run ./cmd/main.go' >/dev/null 2>&1
  sleep 2
}
# uid_criado guarda a identidade do Tenant que este roteiro criou. A limpeza so
# remove se o objeto no cluster for o mesmo: um Tenant preexistente de mesmo
# nome pertence a outra pessoa, e apaga-lo levaria junto o Namespace dela.
uid_criado=""
limpa() {
  mata_controller
  local atual
  atual=$($K get tenant dedicado --ignore-not-found -o jsonpath='{.metadata.uid}' 2>/dev/null)
  if [ -n "$atual" ] && [ "$atual" = "$uid_criado" ]; then
    $K delete tenant dedicado --ignore-not-found --wait=false >/dev/null 2>&1
  elif [ -n "$atual" ]; then
    echo "  aviso: o Tenant 'dedicado' no cluster nao e o que este roteiro criou, e foi preservado" >&2
  fi
}
trap limpa EXIT

espera() { local i; for i in $(seq 1 "${2:-90}"); do eval "$1" >/dev/null 2>&1 && return 0; sleep 2; done; return 1; }

printf '=== preparando ===\n'
make install >/dev/null 2>&1
$K create namespace tenantforge-system >/dev/null 2>&1

# O NodeClass e especifico do provedor e por isso vive no ConfigMap, fora do
# codigo e fora do manifesto do inquilino.
termos_subnet=""
for s in ${SUBNETS//,/ }; do termos_subnet="${termos_subnet}    - id: ${s}"$'\n'; done
$K apply -f - >/dev/null <<EOF
apiVersion: karpenter.k8s.aws/v1
kind: EC2NodeClass
metadata:
  name: padrao
spec:
  role: ${PAPEL}
  amiFamily: AL2023
  amiSelectorTerms:
    - alias: al2023@latest
  subnetSelectorTerms:
$(printf '%s' "$termos_subnet")
  securityGroupSelectorTerms:
    - id: ${SG}
EOF
espera "$K get ec2nodeclass padrao" 30 || { echo "  EC2NodeClass nao foi aceito"; exit 1; }
printf '  EC2NodeClass pronto, papel %s\n' "$PAPEL"

$K apply -n tenantforge-system -f - >/dev/null <<'EOF'
apiVersion: v1
kind: ConfigMap
metadata: { name: tenantforge-config }
data:
  config.yaml: |
    tiers:
      Small:
        cpu: "2"
        memory: 4Gi
    instanceTypes: ["t3.medium","t3.large"]
    maxSize: 3
    nodeClassGroup: karpenter.k8s.aws
    nodeClassKind: EC2NodeClass
    nodeClassName: padrao
EOF

ENABLE_WEBHOOKS=false nohup go run ./cmd/main.go \
  --config-map-namespace=tenantforge-system --config-map-name=tenantforge-config \
  --metrics-bind-address=0 --health-probe-bind-address=0 --enable-node-pool \
  > "$SAIDA/controller.log" 2>&1 &
for i in $(seq 1 90); do grep -q "Starting workers" "$SAIDA/controller.log" && break; sleep 1; done
grep -q "Starting workers" "$SAIDA/controller.log" || { echo "  o controller nao subiu"; exit 1; }

nos_antes=$($K get nodes --no-headers | wc -l)
printf '  nos antes do cenario: %s\n' "$nos_antes"

printf '\n=== C7 ===\n'
printf 'estado inicial: cluster gerenciado com Karpenter instalado\n'
printf '  acao: criar Tenant com capacidade dedicada e submeter carga a ele\n'
printf '  esperado: NodePool criado, no provisionado com a marcacao e o rotulo do inquilino, e carga agendada nesse no\n'

$K apply -f - >/dev/null <<'EOF'
apiVersion: multitenancy.tenantforge.io/v1alpha1
kind: Tenant
metadata: { name: dedicado }
spec:
  clientName: dedicado
  tier: Small
  networkIsolation: Open
  nodePool: true
EOF

uid_criado=$($K get tenant dedicado -o jsonpath='{.metadata.uid}' 2>/dev/null)
if ! espera "$K get nodepool dedicado" 60; then
  echo "  RECUSADO: o NodePool nao foi emitido"; exit 1
fi
marca=$($K get nodepool dedicado -o jsonpath='{.spec.template.spec.taints[0].key}={.spec.template.spec.taints[0].value}')
rotulo=$($K get nodepool dedicado -o jsonpath='{.spec.template.metadata.labels.tenantforge\.io/tenant}')
printf '  NodePool emitido: marcacao %s, rotulo do no %s\n' "$marca" "$rotulo"

# A carga declara o direcionamento aqui porque o webhook de admissao exige o
# artefato implantado no cluster, o que o cenario C11 ja verificou. O que este
# cenario mede e o provisionamento, nao a injecao.
$K apply -f - >/dev/null <<'EOF'
apiVersion: v1
kind: Pod
metadata:
  name: carga
  namespace: dedicado
spec:
  nodeSelector:
    tenantforge.io/tenant: dedicado
  tolerations:
    - key: tenantforge.io/tenant
      operator: Equal
      value: dedicado
      effect: NoSchedule
  containers:
    - name: app
      image: public.ecr.aws/docker/library/nginx:alpine
      resources:
        requests: { cpu: 200m, memory: 256Mi }
        limits:   { cpu: 500m, memory: 512Mi }
EOF

printf '  aguardando o Karpenter provisionar o no\n'
if ! espera "[ \"\$($K get pod carga -n dedicado -o jsonpath='{.status.phase}')\" = Running ]" 150; then
  printf '  RECUSADO: a carga nao entrou em execucao. Estado: %s\n' "$($K get pod carga -n dedicado -o jsonpath='{.status.phase}')"
  $K describe pod carga -n dedicado 2>&1 | tail -15
  falhas=$((falhas+1))
else
  no=$($K get pod carga -n dedicado -o jsonpath='{.spec.nodeName}')
  rot_no=$($K get node "$no" -o jsonpath='{.metadata.labels.tenantforge\.io/tenant}')
  taint_no=$($K get node "$no" -o jsonpath='{.spec.taints[?(@.key=="tenantforge.io/tenant")].value}')
  tipo=$($K get node "$no" -o jsonpath='{.metadata.labels.node\.kubernetes\.io/instance-type}')
  nos_depois=$($K get nodes --no-headers | wc -l)
  printf '  resultado observado: no %s (%s) provisionado, rotulo=%s marcacao=%s\n' "$no" "$tipo" "$rot_no" "$taint_no"
  printf '  carga em execucao nesse no; total de nos %s -> %s\n' "$nos_antes" "$nos_depois"
  if [ "$rot_no" = dedicado ] && [ "$taint_no" = dedicado ] && [ "$nos_depois" -gt "$nos_antes" ]; then
    printf '  ACEITO\n'
  else
    printf '  RECUSADO: o no nao traz a identidade do inquilino\n'; falhas=$((falhas+1))
  fi
fi

printf '\n=== C7, cascata da capacidade ===\n'
printf '  acao: remover o Tenant\n'
printf '  esperado: NodePool removido por ownerReference e no desprovisionado pelo Karpenter\n'
$K delete pod carga -n dedicado --wait=false >/dev/null 2>&1
$K delete tenant dedicado --wait=true >/dev/null 2>&1
if espera "! $K get nodepool dedicado >/dev/null 2>&1" 60; then
  printf '  NodePool removido pela cascata\n'
  if espera "[ \"\$($K get nodes --no-headers | wc -l)\" -le \"$nos_antes\" ]" 150; then
    printf '  no desprovisionado; total de nos de volta a %s\n' "$($K get nodes --no-headers | wc -l)"
    printf '  ACEITO\n'
  else
    printf '  RECUSADO: o no permaneceu apos a remocao do inquilino\n'; falhas=$((falhas+1))
  fi
else
  printf '  RECUSADO: o NodePool permaneceu\n'; falhas=$((falhas+1))
fi

printf '\ncenarios recusados: %d\n' "$falhas"
exit $((falhas > 0))
