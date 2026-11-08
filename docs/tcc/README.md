# TCC — TenantForge

Fonte LaTeX da monografia, em `abntex2` (classe que já implementa ABNT NBR 14724,
6023, 6024, 6027, 6028 e 10520).

## Compilar

```bash
./build-entregas.sh       # gera os 2 PDFs de entrega + o documento completo
./tex2docx.py entrega1-tcc-santiago.docx 01-introducao 02-fundamentacao
./tex2docx.py entrega2-tcc-santiago.docx 01-introducao 02-fundamentacao \
              03-metodologia 04-requisitos 05-modelagem
latexmk -pdf main.tex     # gera só o main.pdf
latexmk -C                # limpa artefatos
```

| PDF | Capítulos | Para quê |
|---|---|---|
| `entrega1-tcc-santiago.pdf` | 1 e 2 | 1ª entrega: objetivos, justificativa, fundamentação |
| `entrega2-tcc-santiago.pdf` | 1 a 5 | 2ª entrega, cumulativa: acrescenta metodologia, requisitos e modelagem |
| `main.pdf` | 1 a 8 | documento completo, com 6, 7 e 8 ainda em esqueleto |

Os recortes saem do mesmo `main.tex`, trocando só a lista de `\include`. Referência
cruzada entre capítulos usa número literal ("o Capítulo 6") em vez de `\ref`,
porque um `\ref` para capítulo fora do recorte renderiza `??`. Se reordenar
capítulos, confira esses números.

Sem LaTeX na máquina? Sobe a pasta `docs/tcc` no Overleaf — `abntex2` já vem
instalado lá, não precisa configurar nada.

## Estrutura

| Arquivo | Conteúdo |
|---|---|
| `main.tex` | preâmbulo, dados do trabalho e todos os elementos pré/pós-textuais |
| `capitulos/01-introducao.tex` | **escrito** |
| `capitulos/02-fundamentacao.tex` | **escrito** — inclui trabalhos correlatos e justificativa técnica das escolhas |
| `capitulos/03-metodologia.tex` | **escrito** — DSR, condução, ambiente e cenários |
| `capitulos/04-requisitos.tex` | **escrito** — RF01-RF12, RNF01-RNF08, RN01-RN07 |
| `capitulos/05-modelagem.tex` | **escrito** — atores, casos de uso, arquitetura, fluxo de reconciliação |
| `capitulos/06-desenvolvimento.tex` | esqueleto |
| `capitulos/07-resultados.tex` | esqueleto |
| `capitulos/08-conclusao.tex` | esqueleto |
| `referencias.bib` | 34 entradas em ABNT NBR 6023 |

## Versão .docx para revisão

O PDF é o artefato oficial. O `.docx` existe porque o orientador corrige em
Word, e é gerado pelo `tex2docx.py` a partir dos mesmos capítulos, então não há
cópia divergente do texto.

Rode `./build-entregas.sh` antes: o conversor depende dos `.aux` (para resolver
as referências cruzadas com os números reais) e do `.bbl` da entrega (de onde
saem as citações e a lista de referências, nas mesmas formas do PDF).

O que o conversor resolve, e que o pandoc sozinho erraria:

| Problema | Tratamento |
|---|---|
| Diagramas TikZ | compilados isolados com a classe `standalone` e inseridos como PNG a 200 dpi |
| `\ref` entre capítulos | substituído pelo número real lido dos `.aux` |
| `\fonte`, `alineas`, `\citeonline` | convertidos para equivalentes que o pandoc entende |
| Citações e referências | lidas do `.bbl`, não do citeproc |

O citeproc com o CSL da ABNT foi testado e descartado: punha a letra de
desambiguação antes do ano (`e2026`), não maiusculizava o sobrenome dentro do
parêntese e errava o nome na citação textual. O `.bbl` já traz as duas formas
que a norma pede, prontas, porque o `abntex2cite` as grava no `\abntrefinfo`.

Limitação conhecida: o `.docx` não reproduz a formatação ABNT de página (capa,
margens, numeração). Ele serve para revisão de texto, e as correções voltam
para os `.tex`, que seguem sendo a fonte.

## Mapeamento das entregas

| Cobrança do professor | Onde está | Situação |
|---|---|---|
| 1ª entrega: objetivos | 1.2 | pronto |
| 1ª entrega: justificativa | 1.3 | pronto |
| 1ª entrega: fundamentação teórica | cap. 2 | pronto |
| 1ª entrega: trabalhos correlatos | 2.7.4 | pronto, com quadro comparativo |
| 2ª entrega: metodologia | cap. 3 | pronto |
| 2ª entrega: requisitos | cap. 4 | pronto |
| 2ª entrega: modelagem | cap. 5 | pronto |
| 2ª entrega: revisão da 1ª | caps. 1 e 2 | pronto |

Falta escrever os capítulos 6, 7 e 8, que não são cobrados nestas duas entregas.

Os esqueletos têm as seções já numeradas e, em comentário `%`, o que entra em
cada uma — inclusive de qual seção do `notas-aprendizado.md` sai o material.

## Antes de entregar

1. **Nome completo do orientador** em `main.tex` (`\orientador{}`). Hoje está
   `Prof. Eduardo`, sem sobrenome e sem titulação. É o único campo que falta e
   aparece na folha de rosto.
2. **Edição do Gil** marcada `% CONFERIR` no `referencias.bib`. Só afeta a 2ª
   entrega, que é onde ele é citado (capítulo 3). As normas da ABNT estão no
   `.bib` mas não são citadas no texto, então não entram na lista de
   referências e o ano delas é irrelevante enquanto seguir assim.
3. **Checar o regulamento do curso** — muita faculdade tem modelo próprio que
   sobrepõe a ABNT em capa, margens e folha de aprovação. Se o teu curso exigir
   `.docx`, o conteúdo migra sem perda: o texto está todo em arquivos separados.

Já resolvido: instituição, curso, cidade, preâmbulo, resumo e abstract.
Folha de aprovação, dedicatória, agradecimentos e epígrafe seguem comentados
em `main.tex`, de propósito, porque imprimiriam página em branco numa entrega
parcial. O cabeçalho do arquivo explica como religar cada um.

## Detalhes de norma que já estão resolvidos

- Fonte Times New Roman 12 no corpo; Helvetica nos títulos; Courier em código.
  Para o documento todo em Arial, descomenta o `\renewcommand{\familydefault}`.
- Recuo de parágrafo 1,3 cm e indentação do primeiro parágrafo de seção.
- Citação autor-data (`\usepackage[alf]{abntex2cite}`). Para numérico, troca
  `[alf]` por `[num]`.
- Citação direta com mais de três linhas: usa `\begin{citacao}` (a classe já
  aplica recuo de 4 cm, corpo 10 e espaçamento simples).
- Alíneas: `\begin{alineas}` + `\item` (gera a), b), c) ... como a norma pede).
- Só aparece em **Referências** o que foi efetivamente citado no texto — é o
  comportamento correto pela NBR 6023. As entradas restantes do `.bib` ficam
  disponíveis pra quando tu citar.
5. **Capa** — a classe imprime autor, título, local e ano (o que a NBR 14724
   exige). Se o teu curso pedir nome ou logo da instituição na capa, isso entra
   manualmente em `main.tex`.
6. **Links em azul** — o `hypersetup` do `main.tex` usa `colorlinks=true`, bom pra
   versão digital. Pra impressão, troca as cores por `black`.
