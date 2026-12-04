#!/usr/bin/env python3
"""Gera versao .docx editavel dos capitulos do TCC, para revisao do orientador.

O PDF segue sendo o artefato oficial, produzido pelo abnTeX2. Este script existe
porque o orientador corrige em Word, e resolve, nesta ordem, o que o pandoc nao
daria conta sozinho:

  - diagramas TikZ, compilados a parte como PNG e inseridos como imagem;
  - referencias cruzadas, resolvidas com os numeros reais que o LaTeX gravou nos
    .aux, em vez de virarem [?] no texto;
  - comandos do abnTeX2 que o pandoc desconhece (\\fonte, alineas, \\citeonline);
  - formatacao ABNT (capa, folha de rosto, sumario, margens, fonte, entrelinha
    e numeracao de pagina), via o modelo gerado pelo abnt-reference.py;
  - citacoes e lista de referencias, lidas do .bbl que o BibTeX ja gerou, de
    modo que o .docx usa exatamente as mesmas formas do PDF. O citeproc com CSL
    da ABNT foi testado e descartado: punha a letra de desambiguacao antes do
    ano ("e2026"), nao maiusculizava o sobrenome dentro do parentese e errava o
    nome na citacao textual.

Uso: ./tex2docx.py saida.docx 01-introducao 02-fundamentacao [...]
"""
import re
import shutil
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
    def listagem(m):
        legenda, rotulo, codigo = m.groups()
        return "Código %s – %s\n\n\\begin{verbatim}%s\\end{verbatim}" % (
            refs[rotulo], legenda, codigo)

    texto = re.sub(r"\\begin\{lstlisting\}\[[^\]]*caption=\{([^}]+)\},\s*"
                   r"label=\{([^}]+)\}\](.*?)\\end\{lstlisting\}", listagem, texto, flags=re.S)
    for bloco, png in figs.items():
        texto = texto.replace(bloco, r"\includegraphics[width=0.95\textwidth]{%s}" % png)
    # \begin{center} dentro de figure faz o pandoc emitir HTML cru no markdown,
    # e o escritor de docx descarta HTML cru: a imagem sumiria.
    texto = texto.replace("\\begin{center}\n", "").replace("\\end{center}\n", "")
    # \fonte{} sai de dentro do table e da figure e vira paragrafo depois deles
    for amb in ("table", "figure"):
        texto = re.sub(r"\\fonte\{((?:[^{}]|\{[^{}]*\})*)\}\s*\\end\{%s\}" % amb,
                       lambda m, a=amb: "\\end{%s}\n\nFonte: %s\n" % (a, m.group(1).strip()),
                       texto)
    texto = re.sub(r"\\fonte\{((?:[^{}]|\{[^{}]*\})*)\}", r"Fonte: \1", texto)
    texto = texto.replace(r"\begin{alineas}", r"\begin{itemize}")
    texto = texto.replace(r"\end{alineas}", r"\end{itemize}")
    texto = citacoes(texto, bib)
    texto = re.sub(r"\\ref\{([^}]+)\}", lambda m: refs.get(m.group(1), "?"), texto)
    return texto.replace("~", " ")


QUEBRA = """```{=openxml}
<w:p><w:r><w:br w:type="page"/></w:r></w:p>
```"""

# Fecha a primeira secao (capa ate sumario) sem cabecalho. A secao seguinte,
# definida no modelo, tem o numero de pagina. Como o Word continua a contagem
# entre secoes, o resultado e o que a norma pede: conta desde a capa, mostra a
# partir da introducao.
SECAO_SEM_NUMERO = """```{=openxml}
<w:p><w:pPr><w:sectPr><w:pgSz w:w="11906" w:h="16838"/>
<w:pgMar w:top="1701" w:right="1134" w:bottom="1134" w:left="1701" w:header="709" w:footer="567" w:gutter="0"/>
</w:sectPr></w:pPr></w:p>
```"""

LARGURA = 9071  # largura util da mancha, em twips: A4 menos as margens


def titulos(md):
    """(nivel, numero, texto) de cada secao numerada, na ordem do documento.

    A numeracao e calculada aqui e nao lida do pandoc porque o sumario precisa
    dela antes de o docx existir.
    """
    contador, saida = [0, 0, 0], []
    for linha in md.split("\n"):
        m = re.match(r"^(#{1,3}) +(.*)$", linha)
        if not m or "{.unnumbered}" in m.group(2):
            continue
        nivel = len(m.group(1))
        contador[nivel - 1] += 1
        for i in range(nivel, 3):
            contador[i] = 0
        numero = ".".join(str(x) for x in contador[:nivel])
        texto = re.sub(r"\s*\{[^{}]*\}\s*$", "", m.group(2)).strip()
        texto = re.sub(r"[*_]", "", texto)
        saida.append((nivel, numero, texto))
    return saida


def sumario(itens, paginas):
    """Sumario estatico, com preenchimento por pontos e numero de pagina.

    Estatico de proposito: um campo TOC so se resolve quando o editor atualiza
    os campos, e nem todos atualizam. O Google Docs, por exemplo, importa o
    texto de reserva e o mantem.
    """
    linhas = []
    for nivel, numero, texto in itens:
        pagina = paginas.get(numero, "")
        negrito = "<w:b/>" if nivel == 1 else ""
        caixa = "<w:caps/>" if nivel == 1 else ""
        rpr = ('<w:rPr><w:rFonts w:ascii="Times New Roman" w:hAnsi="Times New Roman"/>'
               '%s%s<w:sz w:val="24"/></w:rPr>' % (negrito, caixa))
        linhas.append(
            '<w:p><w:pPr>'
            '<w:tabs><w:tab w:val="right" w:leader="dot" w:pos="%d"/></w:tabs>'
            '<w:spacing w:before="0" w:after="0" w:line="360" w:lineRule="auto"/>'
            '<w:ind w:left="%d" w:firstLine="0"/><w:jc w:val="left"/></w:pPr>'
            '<w:r>%s<w:t xml:space="preserve">%s</w:t></w:r>'
            '<w:r>%s<w:tab/><w:t>%s</w:t></w:r></w:p>'
            % (LARGURA, (nivel - 1) * 283, rpr, escapa(f"{numero} {texto}".strip()), rpr, pagina))
    return "```{=openxml}\n%s\n```" % "".join(linhas)


def escapa(t):
    return t.replace("&", "&amp;").replace("<", "&lt;").replace(">", "&gt;")


def paragrafo(texto, jc="center", antes=0, depois=0, negrito=False,
              caixa_alta=False, recuo_esq=0):
    """Paragrafo em OOXML cru, com formatacao direta.

    A capa e a folha de rosto nao usam estilo nomeado de proposito: o Google
    Docs so conhece os estilos dele (Normal, Titulo 1 a 6) e descarta qualquer
    estilo customizado na importacao, o que achatava o titulo da capa em texto
    corrido. Formatacao direta sobrevive.
    """
    def runs(linha):
        """Quebra em runs, porque OOXML cru nao interpreta o *italico* do
        markdown: sem isto o asterisco sai impresso no titulo da capa."""
        saida = []
        for pedaco in re.split(r"(\*[^*]+\*)", linha):
            if not pedaco:
                continue
            italico = pedaco.startswith("*") and pedaco.endswith("*") and len(pedaco) > 1
            texto_run = pedaco[1:-1] if italico else pedaco
            rpr = ('<w:rPr><w:rFonts w:ascii="Times New Roman" w:hAnsi="Times New Roman"/>'
                   '%s%s%s<w:sz w:val="24"/></w:rPr>'
                   % ("<w:b/>" if negrito else "", "<w:i/>" if italico else "",
                      "<w:caps/>" if caixa_alta else ""))
            saida.append('<w:r>%s<w:t xml:space="preserve">%s</w:t></w:r>'
                         % (rpr, escapa(texto_run)))
        return "".join(saida)

    linhas = "".join(
        '<w:p><w:pPr><w:spacing w:before="%d" w:after="%d" w:line="360" w:lineRule="auto"/>'
        '<w:ind w:left="%d" w:firstLine="0"/><w:jc w:val="%s"/></w:pPr>%s</w:p>'
        % (antes if i == 0 else 0, depois, recuo_esq, jc, runs(linha))
        for i, linha in enumerate(texto.split("\n\n")) if linha.strip())
    return "```{=openxml}\n%s\n```" % linhas


def estilo(nome, texto):
    return '::: {custom-style="%s"}\n%s\n:::' % (nome, texto)


def frente(bloco_sumario):
    """Capa, folha de rosto, resumo, abstract e sumario, na ordem da NBR 14724."""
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
        """Normaliza espacos dentro de cada paragrafo, preservando a separacao
        entre eles: sem isso as palavras-chave grudam no fim do resumo."""
        m = re.search(padrao, main, re.S)
        if not m:
            return ""
        paragrafos = re.split(r"\n\s*\n", m.group(1).strip())
        return "\n\n".join(" ".join(x.split()) for x in paragrafos)

    def md(texto):
        """LaTeX curto (\\textit, \\textbf) para markdown.

        Os comandos de espacamento precisam sair antes: sobrando no markdown,
        \\noindent colado no **Keywords** impedia o negrito de fechar e os
        asteriscos apareciam no texto.
        """
        texto = re.sub(r"\\vspace\*?\{[^{}]*\}", "", texto)
        texto = re.sub(r"\\(noindent|onelineskip|bigskip|medskip|smallskip)\b", "", texto)
        texto = re.sub(r"\\textit\{([^{}]*)\}", r"*\1*", texto)
        texto = re.sub(r"\\textbf\{([^{}]*)\}", r"**\1**", texto)
        texto = re.sub(r"\\texttt\{([^{}]*)\}", r"`\1`", texto)
        # normaliza espacos por paragrafo, sem juntar paragrafos
        texto = texto.replace("\\par", "")
        return "\n\n".join(" ".join(x.split())
                            for x in re.split(r"\n\s*\n", texto)).strip()

    autores = [a.strip() for a in re.split(r"\\\\", campo("autor")) if a.strip()]
    inst = [md(x) for x in re.split(r"\\par", campo("instituicao")) if x.strip()]
    titulo = md(campo("titulo"))
    local, ano = campo("local"), campo("data")
    preambulo = md(campo("preambulo").replace(r"\imprimirtipotrabalho{}", campo("tipotrabalho")))

    partes = []
    # capa
    partes.append(paragrafo("\n\n".join(x.upper() for x in inst)))
    partes.append(paragrafo("\n\n".join(autores)))
    partes.append(paragrafo(titulo, antes=2600, depois=1200, negrito=True, caixa_alta=True))
    partes.append(paragrafo(local.upper(), antes=3600) + "\n\n" + paragrafo(ano))
    partes.append(QUEBRA)
    # folha de rosto
    partes.append(paragrafo("\n\n".join(autores)))
    partes.append(paragrafo(titulo, antes=2600, depois=1200, negrito=True, caixa_alta=True))
    partes.append(paragrafo(preambulo + "\n\nOrientador: " + campo("orientador") + ".", jc="both", recuo_esq=4536))
    partes.append(paragrafo(local.upper(), antes=3600) + "\n\n" + paragrafo(ano))
    partes.append(QUEBRA)
    # resumo e abstract
    partes.append("# Resumo {.unnumbered}\n\n" + md(bloco(r"\\begin\{resumo\}\s*\n(.*?)\\end\{resumo\}")))
    partes.append(QUEBRA)
    abstract = bloco(r"\\begin\{resumo\}\[Abstract\].*?\\begin\{otherlanguage\*\}\{english\}(.*?)\\end\{otherlanguage\*\}")
    partes.append("# Abstract {.unnumbered}\n\n" + md(abstract))
    partes.append(QUEBRA)
    # sumario
    partes.append("# Sumário {.unnumbered}")
    partes.append(bloco_sumario)
    partes.append(SECAO_SEM_NUMERO)
    return "\n\n".join(partes)


def paginas_do_pdf(pdf, itens):
    """numero da secao -> pagina impressa, lido do PDF renderizado.

    Casa pelo indicativo no inicio da linha seguido do titulo, e nao so pelo
    indicativo: "2.7.3" tambem aparece no corpo do texto como remissao.
    """
    mapa = {}
    info = subprocess.run(["pdfinfo", pdf], capture_output=True, text=True).stdout
    total = int(re.search(r"Pages:\s+(\d+)", info).group(1))
    for pag in range(1, total + 1):
        texto = subprocess.run(["pdftotext", "-layout", "-f", str(pag), "-l", str(pag), pdf, "-"],
                               capture_output=True, text=True).stdout
        linhas = [l.strip() for l in texto.split("\n")]
        for nivel, numero, titulo in itens:
            if numero in mapa:
                continue
            chave = re.sub(r"\s+", " ", titulo).casefold()[:18]
            for l in linhas:
                if not numero:
                    if "1" in mapa and l.casefold() == titulo.casefold():
                        mapa[numero] = str(pag)
                        break
                    continue
                # o proprio sumario lista todos os titulos: as entradas dele
                # trazem preenchimento por pontos, e sao descartadas aqui
                if ".." in l or not l.startswith(numero + " "):
                    continue
                resto = re.sub(r"\s+", " ", l[len(numero):]).strip().casefold()
                if resto.startswith(chave):
                    mapa[numero] = str(pag)
                    break
    return mapa


def renderiza(docx):
    """Converte para PDF com o LibreOffice, so para medir a paginacao."""
    saida = TMP / "render"
    shutil.rmtree(saida, ignore_errors=True)
    saida.mkdir(parents=True)
    r = subprocess.run(["soffice", "--headless", "--convert-to", "pdf",
                        "--outdir", saida.as_posix(), docx.as_posix()],
                       capture_output=True, timeout=300)
    pdf = saida / (docx.stem + ".pdf")
    if not pdf.exists():
        sys.exit("erro: LibreOffice nao converteu o docx\n" + r.stderr.decode()[-400:])
    return pdf.as_posix()


def larguras_tabelas(corpo_tex):
    """Proporcao das colunas de cada tabela, lida das specs p{Ncm} do LaTeX.

    O pandoc distribui as colunas igualmente, ignorando as larguras do fonte, e
    ainda assume a mancha padrao dele em vez da que o modelo define. O resultado
    sao colunas estreitas que partem palavra no meio.
    """
    saida = []
    for spec in re.findall(r"\\begin\{tabular\}\{(.*?)\}\s*\n", corpo_tex, re.S):
        larguras = [float(x) for x in re.findall(r"p\{([\d.]+)cm\}", spec)]
        saida.append(larguras)
    return saida


def fixa_larguras(tbl, cols):
    """Aplica as larguras de coluna em uma tabela do OOXML.

    Nao basta a grade: sem w:tblLayout fixo o editor recalcula as colunas pelo
    conteudo e ignora a grade, e sem w:tcW em cada celula o resultado diverge
    entre Word e LibreOffice. Os tres precisam concordar.
    """
    tbl = re.sub(r"<w:tblGrid>.*?</w:tblGrid>",
                 "<w:tblGrid>%s</w:tblGrid>" % "".join('<w:gridCol w:w="%d"/>' % c for c in cols),
                 tbl, flags=re.S)
    tbl = re.sub(r"<w:tblW[^/]*/>", '<w:tblW w:type="dxa" w:w="%d"/>' % sum(cols), tbl)
    if "tblLayout" not in tbl:
        tbl = tbl.replace("</w:tblPr>", '<w:tblLayout w:type="fixed"/></w:tblPr>')

    def por_linha(m):
        i = [0]

        def por_celula(c):
            idx = min(i[0], len(cols) - 1)
            i[0] += 1
            celula = re.sub(r"<w:tcW[^/]*/>", "", c.group(0))
            tcw = '<w:tcW w:type="dxa" w:w="%d"/>' % cols[idx]
            # o pandoc emite <w:tcPr /> vazio e auto-fechado: sem tratar essa
            # forma o codigo criaria um segundo tcPr, que o esquema recusa
            celula = re.sub(r"<w:tcPr\s*/>", "<w:tcPr></w:tcPr>", celula)
            if "<w:tcPr>" in celula:
                return celula.replace("<w:tcPr>", "<w:tcPr>" + tcw, 1)
            return celula.replace("<w:tc>", "<w:tc><w:tcPr>" + tcw + "</w:tcPr>", 1)

        return re.sub(r"<w:tc>.*?</w:tc>", por_celula, m.group(0), flags=re.S)

    return re.sub(r"<w:tr(?: [^>]*)?>.*?</w:tr>", por_linha, tbl, flags=re.S)


def pos_processa(docx, corpo_tex):
    """Ajustes que o pandoc nao faz: cabecalho, largura de tabela e numeracao
    de legendas (Tabela N, Figura N), como a norma exige."""
    trabalho = TMP / "pos"
    shutil.rmtree(trabalho, ignore_errors=True)
    trabalho.mkdir(parents=True)
    subprocess.run(["unzip", "-q", docx.as_posix(), "-d", trabalho.as_posix()], check=True)

    rels = (trabalho / "word/_rels/document.xml.rels").read_text(encoding="utf-8")
    m = re.search(r'<Relationship[^>]*Id="([^"]+)"[^>]*Target="header1\.xml"|'
                  r'<Relationship[^>]*Target="header1\.xml"[^>]*Id="([^"]+)"', rels)
    if not m:
        sys.exit("erro: o docx saiu sem relacao para o header1.xml")
    rid = m.group(1) or m.group(2)

    doc = trabalho / "word/document.xml"
    texto = doc.read_text(encoding="utf-8")

    # --- secao final: o pandoc a fecha com <w:sectPr/> vazio ---
    completa = ('<w:sectPr><w:headerReference w:type="default" r:id="%s"/>'
                '<w:pgSz w:w="11906" w:h="16838"/>'
                '<w:pgMar w:top="1701" w:right="1134" w:bottom="1134" w:left="1701"'
                ' w:header="709" w:footer="567" w:gutter="0"/></w:sectPr>' % rid)
    secoes = list(re.finditer(r"<w:sectPr\s*/>|<w:sectPr(?: [^>]*)?>.*?</w:sectPr>", texto, re.S))
    if not secoes:
        sys.exit("erro: o docx saiu sem sectPr")
    texto = texto[:secoes[-1].start()] + completa + texto[secoes[-1].end():]

    # --- largura das colunas, na ordem em que as tabelas aparecem ---
    specs = larguras_tabelas(corpo_tex)
    tabelas = list(re.finditer(r"<w:tbl>.*?</w:tbl>", texto, re.S))
    if len(tabelas) != len(specs):
        print("  aviso: %d tabelas no docx e %d specs no LaTeX, larguras nao aplicadas"
              % (len(tabelas), len(specs)), file=sys.stderr)
    else:
        for alvo, larg in reversed(list(zip(tabelas, specs))):
            if not larg:
                continue
            total = sum(larg)
            cols = [int(LARGURA * x / total) for x in larg]
            cols[-1] += LARGURA - sum(cols)
            texto = texto[:alvo.start()] + fixa_larguras(alvo.group(0), cols) + texto[alvo.end():]

    # --- legenda da figura vai para cima da ilustracao ---
    # A norma pede a legenda acima e a fonte abaixo. O pandoc escreve a legenda
    # depois da imagem, entao os dois paragrafos trocam de lugar.
    paragrafos = list(re.finditer(r"<w:p\b(?: [^>]*)?>.*?</w:p>|<w:p\s*/>", texto, re.S))
    trocas = []
    for a, b in zip(paragrafos, paragrafos[1:]):
        if "<w:drawing>" in a.group(0) and 'w:val="ImageCaption"' in b.group(0):
            trocas.append((a, b))
    for a, b in reversed(trocas):
        texto = texto[:a.start()] + b.group(0) + texto[a.start():a.end()] + texto[b.end():]

    # --- Tabela N e Figura N nas legendas ---
    contadores = {"TableCaption": [0, "Tabela"], "ImageCaption": [0, "Figura"]}

    def numera(m):
        estilo_id = m.group(1)
        if estilo_id not in contadores:
            return m.group(0)
        contadores[estilo_id][0] += 1
        n, rotulo = contadores[estilo_id]
        return m.group(0).replace(m.group(2), "%s %d \u2013 %s" % (rotulo, n, m.group(2)), 1)

    texto = re.sub(
        r'<w:pStyle w:val="(TableCaption|ImageCaption)" />.*?<w:t(?: [^>]*)?>([^<]*)</w:t>',
        numera, texto, flags=re.S)

    doc.write_text(texto, encoding="utf-8")
    docx.unlink()
    subprocess.run(["zip", "-XrDq", docx.resolve().as_posix(), "."], cwd=trabalho, check=True)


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
    corpo = "\n\n".join(converte(t, figs, refs, bib) for t in textos)
    corpo += "\n\n\\chapter*{Referências}\n\n"
    corpo += "\n\n".join(bib[k][3] for k in ordem)
    (TMP / "corpo.tex").write_text(corpo, encoding="utf-8")

    # 1a passagem: LaTeX -> markdown, para poder marcar estilos e inserir OOXML
    # cru (quebra de pagina, campo de sumario, quebra de secao) na 2a.
    subprocess.run(["pandoc", "corpo.tex", "--to=markdown", "--wrap=none",
                    "--extract-media=.", "-o", "corpo.md"], cwd=TMP, check=True)
    md = (TMP / "corpo.md").read_text(encoding="utf-8")
    # "Fonte:" de tabela e figura vai para o estilo de legenda, 10 pt
    md = re.sub(r"^(Fonte: .*)$", r'::: {custom-style="Caption"}\n\1\n:::', md, flags=re.M)
    md = re.sub(r"^(Código \d+\.\d+ (?:--|–) .*)$",
                r'::: {custom-style="CodeCaption"}\n\1\n:::', md, flags=re.M)
    # a lista de referencias nao e justificada nem recuada
    cabeca, _, cauda = md.rpartition("# Referências")
    if cabeca:
        md = cabeca + "# Referências {.unnumbered}" + \
             '\n\n::: {custom-style="Bibliography"}\n' + cauda.split("\n", 1)[1] + "\n:::\n"
    ref = BASE / ".docx-build/abnt-reference.docx"
    subprocess.run([(BASE / "abnt-reference.py").as_posix(), ref.as_posix()], check=True)

    itens = titulos(md) + [(1, "", "Referências")]

    def monta(paginas):
        (TMP / "doc.md").write_text(frente(sumario(itens, paginas)) + "\n\n" + md,
                                    encoding="utf-8")
        subprocess.run([
            "pandoc", "doc.md", "--to=docx", "--from=markdown",
            "--number-sections", f"--reference-doc={ref.as_posix()}",
            "--resource-path=.", "-o", saida.resolve().as_posix(),
        ], cwd=TMP, check=True)
        pos_processa(saida, corpo)

    # O sumario muda a paginacao do que vem depois dele, entao monta, mede e
    # remonta ate os numeros paragraem de mudar. E o mesmo motivo pelo qual o
    # LaTeX precisa de duas passagens.
    paginas = {}
    for tentativa in range(1, 5):
        monta(paginas)
        novas = paginas_do_pdf(renderiza(saida), itens)
        if novas == paginas:
            print(f"  sumario estavel na passagem {tentativa}")
            break
        paginas = novas
    else:
        print("  aviso: o sumario nao estabilizou em 4 passagens", file=sys.stderr)
    faltando = [n for _, n, _ in itens if n not in paginas]
    if faltando:
        print("  aviso: sem pagina para as secoes %s" % ", ".join(faltando), file=sys.stderr)
    print(f"  {saida.name}")


if __name__ == "__main__":
    main()
