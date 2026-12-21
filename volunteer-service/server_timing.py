"""Registra os saltos internos da requisição no header padrão Server-Timing.

Ex.: Server-Timing: redis;desc="cache-miss";dur=0.31, postgres;desc="select";dur=1.87
O front-end usa esse header para desenhar a conversa entre os microsserviços.
"""

import time

from flask import g


def record(name: str, desc: str, start: float) -> None:
    """Registra um salto iniciado em `start` (time.perf_counter())."""
    g.setdefault("timings", []).append((name, desc, (time.perf_counter() - start) * 1000))


def header() -> str:
    return ", ".join(f'{name};desc="{desc}";dur={ms:.2f}' for name, desc, ms in g.get("timings", []))
