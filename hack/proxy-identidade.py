#!/usr/bin/env python3
"""Proxy de identidade para demonstracao local da interface.

A interface nao autentica ninguem: ela le a identidade de um cabecalho e
personifica essa pessoa ao falar com o servidor de API. Em producao quem
preenche esse cabecalho e um proxy reverso autenticador, que fica fora do
recorte do trabalho.

Este script ocupa esse lugar em ambiente local, de modo que a demonstracao
exercite o mesmo caminho que a implantacao real exercitaria, em vez de abrir uma
excecao no codigo da interface so para demonstrar.

Uso: proxy-identidade.py <porta-de-escuta> <destino> <usuario> [grupo,...]
"""
import sys
import urllib.error
import urllib.request
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

PORTA, DESTINO, USUARIO = int(sys.argv[1]), sys.argv[2], sys.argv[3]
GRUPOS = sys.argv[4] if len(sys.argv) > 4 else ""


class Repassa(BaseHTTPRequestHandler):
    protocol_version = "HTTP/1.1"

    def _repassa(self):
        tamanho = int(self.headers.get("Content-Length") or 0)
        corpo = self.rfile.read(tamanho) if tamanho else None
        pedido = urllib.request.Request(DESTINO + self.path, data=corpo, method=self.command)
        if tipo := self.headers.get("Content-Type"):
            pedido.add_header("Content-Type", tipo)
        pedido.add_header("X-Remote-User", USUARIO)
        if GRUPOS:
            pedido.add_header("X-Remote-Group", GRUPOS)
        try:
            with urllib.request.urlopen(pedido) as r:
                dados, codigo, tipo = r.read(), r.status, r.headers.get("Content-Type", "text/plain")
        except urllib.error.HTTPError as e:
            dados, codigo, tipo = e.read(), e.code, e.headers.get("Content-Type", "text/plain")
        except OSError as e:
            dados, codigo, tipo = str(e).encode(), 502, "text/plain"
        self.send_response(codigo)
        self.send_header("Content-Type", tipo)
        self.send_header("Content-Length", str(len(dados)))
        self.end_headers()
        self.wfile.write(dados)

    do_GET = do_POST = do_DELETE = _repassa

    def log_message(self, *_):
        pass


print(f"proxy em :{PORTA} -> {DESTINO}, identidade {USUARIO}", flush=True)
ThreadingHTTPServer(("127.0.0.1", PORTA), Repassa).serve_forever()
