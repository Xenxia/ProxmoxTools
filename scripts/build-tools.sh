#!/usr/bin/env bash
# Compile tous les outils du dépôt et prépare le contenu de la branche `dist`.
#
# Un outil = un dossier à la racine qui contient un fichier tool.conf
# (voir vm-cli/tool.conf). Aucune liste n'est à maintenir à la main.
#
# Usage : scripts/build-tools.sh [dossier_de_sortie]   (défaut : ./dist)
# Variables : ARCHES="amd64 arm64"
#
# Sortie :
#   <out>/index.tsv          name|cmd|version|kind|description (une ligne par outil)
#   <out>/bin/<name>-linux-<arch>   binaires Go
#   <out>/bin/setup-update   le script d'installation lui-même
#   <out>/SHA256SUMS         sommes de contrôle de bin/*
#   <out>/setup-update.sh    copie pour l'installation en une ligne

set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT="$(mkdir -p "${1:-$ROOT/dist}" && cd "${1:-$ROOT/dist}" && pwd)"
ARCHES="${ARCHES:-amd64 arm64}"

rm -rf "${OUT:?}/bin"
mkdir -p "$OUT/bin"
: >"$OUT/index.tsv"

# Lit une clé d'un tool.conf sans l'exécuter (format CLE=valeur).
conf_get() {
	local file="$1" key="$2"
	sed -n "s/^${key}=//p" "$file" | tail -n1 | sed 's/^"\(.*\)"$/\1/'
}

check_field() {
	local conf="$1" key="$2" value="$3"
	if [[ -z "$value" ]]; then
		echo "erreur: $conf : $key manquant" >&2
		exit 1
	fi
	if [[ "$value" == *"|"* || "$value" == *$'\t'* ]]; then
		echo "erreur: $conf : $key ne doit pas contenir « | » ni de tabulation" >&2
		exit 1
	fi
}

found=0
for conf in "$ROOT"/*/tool.conf; do
	[[ -e "$conf" ]] || continue
	dir="$(dirname "$conf")"
	name="$(conf_get "$conf" NAME)"
	cmd="$(conf_get "$conf" CMD)"
	version="$(conf_get "$conf" VERSION)"
	desc="$(conf_get "$conf" DESCRIPTION)"
	main="$(conf_get "$conf" MAIN)"
	version_var="$(conf_get "$conf" VERSION_VAR)"
	main="${main:-.}"

	for f in NAME CMD VERSION DESCRIPTION; do
		check_field "$conf" "$f" "$(conf_get "$conf" "$f")"
	done
	if [[ ! "$name" =~ ^[A-Za-z0-9._-]+$ || ! "$cmd" =~ ^[A-Za-z0-9._-]+$ ]]; then
		echo "erreur: $conf : NAME et CMD ne doivent contenir que [A-Za-z0-9._-]" >&2
		exit 1
	fi

	ldflags="-s -w"
	[[ -n "$version_var" ]] && ldflags+=" -X ${version_var}=${version}"

	for arch in $ARCHES; do
		echo ">> $name $version (linux/$arch)"
		(cd "$dir" && CGO_ENABLED=0 GOOS=linux GOARCH="$arch" \
			go build -trimpath -ldflags "$ldflags" -o "$OUT/bin/${name}-linux-${arch}" "$main")
	done

	printf '%s|%s|%s|%s|%s\n' "$name" "$cmd" "$version" "bin" "$desc" >>"$OUT/index.tsv"
	found=$((found + 1))
done

if [[ $found -eq 0 ]]; then
	echo "erreur: aucun tool.conf trouvé" >&2
	exit 1
fi

# setup-update se met à jour comme n'importe quel outil.
su_version="$(sed -n 's/^SETUP_UPDATE_VERSION="\(.*\)"$/\1/p' "$ROOT/setup-update.sh")"
check_field "setup-update.sh" SETUP_UPDATE_VERSION "$su_version"
install -m 755 "$ROOT/setup-update.sh" "$OUT/bin/setup-update"
install -m 755 "$ROOT/setup-update.sh" "$OUT/setup-update.sh"
printf '%s|%s|%s|%s|%s\n' "setup-update" "setup-update" "$su_version" "script" \
	"Installe et met à jour les outils ProxmoxTool" >>"$OUT/index.tsv"

(cd "$OUT/bin" && sha256sum -- * >"$OUT/SHA256SUMS")

echo
echo "== index.tsv"
cat "$OUT/index.tsv"
