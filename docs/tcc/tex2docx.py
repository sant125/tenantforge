#!/usr/bin/env python3
"""Gera versao .docx editavel dos capitulos do TCC, para revisao do orientador.

O PDF segue sendo o artefato oficial, produzido pelo abnTeX2. Este script existe
porque o orientador corrige em Word, e resolve, nesta ordem, o que o pandoc nao
daria conta sozinho:

  - diagramas TikZ, compilados a parte como PNG e inseridos como imagem;
  - referencias cruzadas, resolvidas com os numeros reais que o LaTeX gravou nos
    .aux, em vez de virarem [?] no texto;
  - comandos do abnTeX2 que o pandoc desconhece (\\fonte, alineas, \\citeonline);
  - citacoes e lista de referencias, lidas do .bbl que o BibTeX ja gerou, de
    modo que o .docx usa exatamente as mesmas formas do PDF. O citeproc com CSL
    da ABNT foi testado e descartado: punha a letra de desambiguacao antes do
    ano ("e2026"), nao maiusculizava o sobrenome dentro do parentese e errava o
    nome na citacao textual.

Uso: ./tex2docx.py saida.docx 01-introducao 02-fundamentacao [...]
"""
import re
import subprocess
import unicodedata
import sys
from pathlib import Path

BASE = Path(__file__).resolve().parent
TMP = BASE / ".docx-build"
FIG = TMP / "figuras"
FIG_TEX = r"""\documentclass[border=4pt]{standalone}
\usepackage[T1]{fontenc}
\usepackage[utf8]{inputenc}
\usepackage[brazil]{babel}
\usepackage{mathptmx}
\usepackage[scaled]{helvet}
\usepackage{tikz}
\usetikzlibrary{positioning,arrows.meta,shapes.geometric,fit}
\begin{document}
%s
\end{document}
"""


def grupos(texto, i):
    """Devolve os grupos {...} consecutivos a partir de i."""
    saida = []
    while i < len(texto) and texto[i] == "{":
        nivel, ini = 1, i + 1
        i += 1
        while nivel:
            if texto[i] == "{":
                nivel += 1
            elif texto[i] == "}":
                nivel -= 1
            i += 1
        saida.append(texto[ini:i - 1])
    return saida, i


def acentos(texto):
    """Resolve as macros de acento do .bbl.

    Necessario porque o pandoc traduz {\\'\\i} para i-sem-ponto mais acento
    combinante, e essa sequencia nao compoe em NFC: o til de i-sem-ponto nao e o
    mesmo caractere base do i acentuado.
    """
    for macro, char in {r"{\'\i}": "í", r"{\^\i}": "î", r"{\`\i}": "ì"}.items():
        texto = texto.replace(macro, char)
    return unicodedata.normalize("NFC", texto)


def bibliografia(bbl):
    """key -> (forma textual, forma entre parenteses, ano, referencia completa).

    As tres primeiras vem do \\abntrefinfo, que o estilo abntex2cite grava com o
    sobrenome ja maiusculizado para a citacao entre parenteses. A quarta e o
    terceiro grupo do \\bibitem, que e a referencia formatada pela norma.
    """
    texto = Path(bbl).read_text(encoding="utf-8")
    entradas = {}
    ordem = []
    for m in re.finditer(r"\\bibitem\[[^\]]*\]\{([^}]+)\}", texto):
        chave = m.group(1)
        resto = texto[m.end():]
        info = re.search(r"\\abntrefinfo", resto)
        args, fim = grupos(resto, info.end())
        ref, _ = grupos(resto, fim + len(resto[fim:]) - len(resto[fim:].lstrip()))
        if len(args) < 3 or not ref:
            sys.exit(f"erro: nao consegui ler a entrada {chave} do .bbl")
        entradas[chave] = tuple(
            acentos(x) for x in
            (args[0].strip(), args[1].strip(), args[2].strip(), " ".join(ref[0].split())))
        ordem.append(chave)
    return entradas, ordem


def citacoes(texto, bib):
    def parentetica(m):
        partes = []
        for k in [c.strip() for c in m.group(1).split(",")]:
            if k not in bib:
                sys.exit(f"erro: citacao {k} fora do .bbl desta entrega")
            partes.append("%s, %s" % (bib[k][1], bib[k][2]))
        return "(%s)" % "; ".join(partes)

    def textual(m):
        k = m.group(1).strip()
        if k not in bib:
            sys.exit(f"erro: citacao {k} fora do .bbl desta entrega")
        return "%s (%s)" % (bib[k][0], bib[k][2])

    texto = re.sub(r"\\citeonline\{([^}]+)\}", textual, texto)
    return re.sub(r"\\cite\{([^}]+)\}", parentetica, texto)


def rotulos():
    """label -> numero, lido dos .aux que o latexmk ja produziu."""
    mapa = {}
    for aux in list(BASE.glob("*.aux")) + list((BASE / "capitulos").glob("*.aux")):
        texto = aux.read_text(errors="ignore")
        for chave, num in re.findall(r"\\newlabel\{([^}]+)\}\{\{([^}]*)\}", texto):
            mapa.setdefault(chave, num)
    return mapa


def figuras(textos):
    """Compila cada tikzpicture isolado; devolve bloco -> caminho do PNG."""
    FIG.mkdir(parents=True, exist_ok=True)
    mapa, n = {}, 0
    for texto in textos:
        for bloco in re.findall(r"\\begin\{tikzpicture\}.*?\\end\{tikzpicture\}", texto, re.S):
            if bloco in mapa:
                continue
            n += 1
            stem = f"fig{n}"
            (FIG / f"{stem}.tex").write_text(FIG_TEX % bloco, encoding="utf-8")
            subprocess.run(["pdflatex", "-interaction=nonstopmode", f"{stem}.tex"],
                           cwd=FIG, capture_output=True)
            if not (FIG / f"{stem}.pdf").exists():
                sys.exit(f"erro: {stem} nao compilou, veja {FIG/stem}.log")
            subprocess.run(["pdftoppm", "-png", "-r", "200", "-singlefile",
                            f"{stem}.pdf", stem], cwd=FIG, check=True)
            mapa[bloco] = f"figuras/{stem}.png"
            print(f"  {stem}.png")
    return mapa


def converte(texto, figs, refs, bib):
    for bloco, png in figs.items():
        texto = texto.replace(bloco, r"\includegraphics[width=0.95\textwidth]{%s}" % png)
    # \fonte{} sai de dentro do table e vira paragrafo logo depois dele
    texto = re.sub(r"\\fonte\{((?:[^{}]|\{[^{}]*\})*)\}\s*\\end\{table\}",
                   lambda m: "\\end{table}\n\nFonte: %s\n" % m.group(1).strip(), texto)
    texto = re.sub(r"\\fonte\{((?:[^{}]|\{[^{}]*\})*)\}", r"Fonte: \1", texto)
    texto = texto.replace(r"\begin{alineas}", r"\begin{itemize}")
    texto = texto.replace(r"\end{alineas}", r"\end{itemize}")
    texto = citacoes(texto, bib)
    texto = re.sub(r"\\ref\{([^}]+)\}", lambda m: refs.get(m.group(1), "?"), texto)
    return texto.replace("~", " ")


def frente():
    """Capa, folha de rosto, resumo e abstract, extraidos do main.tex."""
    main = (BASE / "main.tex").read_text(encoding="utf-8")

    def campo(nome):
        m = re.search(r"\\%s\{" % nome, main)
        if not m:
            return ""
        i, nivel, ini = m.end(), 1, m.end()
        while nivel:
            if main[i] == "{":
                nivel += 1
            elif main[i] == "}":
                nivel -= 1
            i += 1
        return main[ini:i - 1].strip()

    def bloco(padrao):
        m = re.search(padrao, main, re.S)
        return m.group(1).strip() if m else ""

    autor = re.sub(r"\s*\\\\\s*", ", ", campo("autor"))
    inst = re.sub(r"\s*\\par\s*", " / ", campo("instituicao"))
    resumo = bloco(r"\\begin\{resumo\}\s*\n(.*?)\\end\{resumo\}")
    abstract = bloco(r"\\begin\{resumo\}\[Abstract\].*?\\begin\{otherlanguage\*\}\{english\}(.*?)\\end\{otherlanguage\*\}")

    return "\n\n".join([
        r"\chapter*{%s}" % campo("titulo"),
        autor, inst,
        "%s, %s" % (campo("local"), campo("data")),
        campo("tipotrabalho") + ". Orientador: " + campo("orientador") + ".",
        campo("preambulo").replace(r"\imprimirtipotrabalho{}", campo("tipotrabalho")),
        r"\chapter*{Resumo}", resumo,
        r"\chapter*{Abstract}", abstract,
    ])


def main():
    if len(sys.argv) < 3:
        sys.exit(__doc__)
    saida, caps = Path(sys.argv[1]), sys.argv[2:]
    bbl = BASE / (saida.stem.replace(".docx", "") + ".bbl")
    if not bbl.exists():
        sys.exit(f"erro: {bbl.name} nao existe. Rode ./build-entregas.sh primeiro.")
    bib, ordem = bibliografia(bbl)
    TMP.mkdir(parents=True, exist_ok=True)
    textos = [(BASE / "capitulos" / f"{c}.tex").read_text(encoding="utf-8") for c in caps]
    figs = figuras(textos)
    refs = rotulos()
    corpo = frente() + "\n\n" + "\n\n".join(converte(t, figs, refs, bib) for t in textos)
    corpo += "\n\n\\chapter*{Referências}\n\n"
    corpo += "\n\n".join(bib[k][3] for k in ordem)
    (TMP / "corpo.tex").write_text(corpo, encoding="utf-8")

    subprocess.run([
        "pandoc", "corpo.tex", "--to=docx",
        "--toc", "--toc-depth=3",
        "--top-level-division=chapter", "--resource-path=.",
        "-o", saida.resolve().as_posix(),
    ], cwd=TMP, check=True)
    print(f"  {saida.name}")


if __name__ == "__main__":
    main()
