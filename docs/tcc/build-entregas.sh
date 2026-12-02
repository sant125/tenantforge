#!/usr/bin/env bash
# Gera os PDFs recortados por entrega a partir do main.tex.
# Cada recorte reutiliza o mesmo preâmbulo e os mesmos capítulos: a única
# diferença é a lista de \include. Uso: ./build-entregas.sh
set -euo pipefail
cd "$(dirname "$0")"

gerar() {
  local saida=$1; shift
  local lista="" remissoes="" fonte cap
  for cap in "$@"; do
    lista+="\\include{capitulos/${cap}}"$'\n'
  done

  for fonte in capitulos/*.tex; do
    cap="\include{${fonte%.tex}}"
    if [[ "$lista" != *"$cap"* ]]; then
      remissoes+="\externaldocument{${fonte%.tex}}"$'\n'
    fi
  done

  awk -v lista="$lista" -v remissoes="$remissoes" '
    /^\\begin\{document\}/ && remissoes != "" { print "\\usepackage{xr}"; printf "%s", remissoes }
    /^\\include\{capitulos\// { if (!feito) { printf "%s", lista; feito=1 } ; next }
    { print }
  ' main.tex > "${saida}.tex"

  latexmk -pdf -halt-on-error -interaction=nonstopmode "${saida}.tex" >/dev/null
  rm -f "${saida}.tex"

  if [[ -f "${saida}.pdf" ]]; then
    echo "${saida}.pdf: $(pdfinfo "${saida}.pdf" | awk '/^Pages/{print $2}') páginas"
  else
    echo "${saida}.pdf: FALHOU, veja ${saida}.log" >&2
    return 1
  fi
}

# Os recortes consultam os rótulos dos capítulos ausentes no documento completo.
latexmk -pdf -halt-on-error -interaction=nonstopmode main.tex >/dev/null
echo "main.pdf: $(pdfinfo main.pdf | awk '/^Pages/{print $2}') páginas"

# 1a entrega: objetivos, justificativa e fundamentação teórica.
gerar entrega1-tcc-santiago 01-introducao 02-fundamentacao

# 2a entrega: cumulativa, acrescenta metodologia, requisitos e modelagem.
gerar entrega2-tcc-santiago 01-introducao 02-fundamentacao 03-metodologia \
                            04-requisitos 05-modelagem

# 3a entrega: documento completo.
gerar entrega3-tcc-santiago 01-introducao 02-fundamentacao 03-metodologia \
                            04-requisitos 05-modelagem 06-desenvolvimento \
                            07-resultados 08-conclusao
