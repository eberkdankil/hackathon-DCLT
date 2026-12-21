"""Validação do payload de inscrição de voluntário."""

import re

EMAIL_RE = re.compile(r"^[^@\s]+@[^@\s]+\.[^@\s]+$")
MAX_NAME, MAX_EMAIL = 150, 100


def validate_volunteer(data):
    """Retorna (dados_limpos, erros). erros vazio == válido."""
    if not isinstance(data, dict):
        return {}, {"body": "esperado um objeto JSON"}

    clean, errors = {}, {}

    name = data.get("name")
    if not isinstance(name, str) or not name.strip():
        errors["name"] = "obrigatório"
    elif len(name.strip()) > MAX_NAME:
        errors["name"] = f"máximo de {MAX_NAME} caracteres"
    else:
        clean["name"] = name.strip()

    email = data.get("email")
    if not isinstance(email, str) or not email.strip():
        errors["email"] = "obrigatório"
    else:
        email = email.strip().lower()
        if len(email) > MAX_EMAIL or not EMAIL_RE.match(email):
            errors["email"] = "formato inválido"
        else:
            clean["email"] = email

    ngo_id = data.get("ngo_id")
    # bool é subclasse de int em Python: rejeitar explicitamente
    if isinstance(ngo_id, bool) or not isinstance(ngo_id, int) or ngo_id <= 0:
        errors["ngo_id"] = "deve ser um inteiro positivo"
    else:
        clean["ngo_id"] = ngo_id

    return clean, errors
