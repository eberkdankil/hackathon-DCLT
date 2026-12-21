"""Validação do payload de criação de ONG (limites espelham o schema SQL)."""

import re

EMAIL_RE = re.compile(r"^[^@\s]+@[^@\s]+\.[^@\s]+$")
FIELDS = {"name": 150, "email": 100, "cause": 100, "city": 100}


def validate_ngo(data):
    """Retorna (dados_limpos, erros). erros vazio == válido."""
    if not isinstance(data, dict):
        return {}, {"body": "esperado um objeto JSON"}

    clean, errors = {}, {}
    for field, max_len in FIELDS.items():
        value = data.get(field)
        if value is None:
            errors[field] = "obrigatório"
            continue
        if not isinstance(value, str):
            errors[field] = "deve ser texto"
            continue
        value = value.strip()
        if not value:
            errors[field] = "obrigatório"
        elif len(value) > max_len:
            errors[field] = f"máximo de {max_len} caracteres"
        else:
            clean[field] = value

    if "email" in clean:
        clean["email"] = clean["email"].lower()
        if not EMAIL_RE.match(clean["email"]):
            errors["email"] = "formato inválido"

    return clean, errors
