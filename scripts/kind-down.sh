#!/usr/bin/env bash
# Apaga o cluster kind local criado pelo kind-up.sh.
set -euo pipefail
KIND=$(command -v kind 2>/dev/null || true)
[ -z "$KIND" ] && for k in "$HOME/.solidarytech/bin/kind.exe" "$HOME/.solidarytech/bin/kind"; do [ -x "$k" ] && KIND="$k"; done
[ -n "$KIND" ] || { echo "kind não encontrado"; exit 1; }
"$KIND" delete cluster --name solidarytech
docker rm -f solidarytech-lgtm >/dev/null 2>&1 && echo "Removido o container solidarytech-lgtm" || true
