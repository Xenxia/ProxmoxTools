#!/usr/bin/env bash
# Teste un dépôt APT construit par build-packages.sh avec un vrai apt :
# le sert en local, lance « pvetools setup » puis vérifie « pvetools list ».
# Modifie la configuration apt de la machine : réservé à la CI.
#
# Usage : scripts/smoke-test.sh <dossier_du_site>

set -euo pipefail

SITE="${1:?usage : scripts/smoke-test.sh <dossier_du_site>}"
PORT="${PORT:-8765}"

cd "$SITE"
python3 -m http.server "$PORT" --bind 127.0.0.1 >/dev/null 2>&1 &
server=$!
trap 'kill "$server" 2>/dev/null || true' EXIT
sleep 1

# Page d'accueil : chaque lien local doit mener à un fichier publié.
links="$(curl -fsS "http://127.0.0.1:$PORT/" | grep -o 'href="[^":]*"' | cut -d'"' -f2)"
grep -q '^pool/.*\.deb$' <<<"$links"
while IFS= read -r link; do
	curl -fsS -o /dev/null "http://127.0.0.1:$PORT/$link"
done <<<"$links"

# sudo ne transmet pas l'environnement (sudo -E est ignoré par sudo-rs) :
# les variables sont passées explicitement via env.
sudo env PT_APT_URL="http://127.0.0.1:$PORT" NO_COLOR=1 bash pvetools.sh setup
pvetools --version
list="$(sudo env NO_COLOR=1 pvetools list)"
echo "$list"
grep -q 'pvetools - v' <<<"$list"
