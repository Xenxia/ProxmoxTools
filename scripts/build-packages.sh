#!/usr/bin/env bash
# Construit un paquet .deb par outil et un dépôt APT prêt à servir en statique.
#
# Un outil = un dossier à la racine qui contient un nfpm.yaml.
# Rien n'est à déclarer ailleurs : ajouter le dossier suffit.
#
# Compilation de chaque outil, dans son dossier, vers build/ :
#   - build.sh présent : il est exécuté (VERSION, BUILD_DIR, GOARCH fournis) ;
#   - sinon go.mod présent : go build (options MAIN, BIN, VERSION_VAR de tool.conf).
# nfpm.yaml décrit ensuite le paquet (nom, version, dépendances, fichiers).
# `arch: all` = un seul paquet, sinon un paquet par architecture de $ARCHES.
#
# Usage : scripts/build-packages.sh [dossier_de_sortie]   (défaut : ./dist)
# Variables :
#   ARCHES="amd64 arm64"
#   NFPM=nfpm                commande nfpm
#   APT_GPG_KEY_ID=<id>      clé GPG (déjà importée) pour signer le dépôt ;
#                            sans elle le dépôt n'est pas signé (tests).
#
# Sortie (racine du site GitHub Pages) :
#   pool/main/<paquet>_<version>_<arch>.deb
#   dists/stable/{Release,InRelease,Release.gpg}
#   dists/stable/main/binary-<arch>/Packages{,.gz}
#   KEY.gpg, KEY.asc         clé publique du dépôt (si signé)
#   pvetools.sh          script d'amorçage
#   index.html           page d'accueil (scripts/build-index.sh)

set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
OUT="$(mkdir -p "${1:-$ROOT/dist}" && cd "${1:-$ROOT/dist}" && pwd)"
ARCHES="${ARCHES:-amd64 arm64}"
NFPM="${NFPM:-nfpm}"
SUITE=stable
COMPONENT=main

command -v "$NFPM" >/dev/null || {
	echo "erreur: nfpm introuvable (go install github.com/goreleaser/nfpm/v2/cmd/nfpm@latest)" >&2
	exit 1
}
command -v apt-ftparchive >/dev/null || {
	echo "erreur: apt-ftparchive introuvable (paquet apt-utils)" >&2
	exit 1
}

rm -rf "${OUT:?}/pool" "${OUT:?}/dists"
mkdir -p "$OUT/pool/$COMPONENT"

# Valeur d'une clé de premier niveau d'un YAML simple (`cle: valeur`).
yaml_get() {
	tr -d '\r' <"$1" | sed -n "s/^$2:[[:space:]]*//p" | head -n1 | sed 's/[[:space:]]*#.*$//; s/^["'\'']\(.*\)["'\'']$/\1/'
}
conf_get() {
	[[ -f "$1" ]] || return 0
	tr -d '\r' <"$1" | sed -n "s/^$2=//p" | tail -n1 | sed 's/^"\(.*\)"$/\1/'
}

# build_tool <dossier> <version> <goarch|vide>
build_tool() {
	local dir="$1" version="$2" arch="$3"
	local build_dir="$dir/build"
	rm -rf "$build_dir"
	mkdir -p "$build_dir"

	if [[ -x "$dir/build.sh" ]]; then
		(cd "$dir" && VERSION="$version" BUILD_DIR="$build_dir" GOARCH="$arch" ./build.sh)
	elif [[ -f "$dir/go.mod" ]]; then
		local conf="$dir/tool.conf" main bin version_var ldflags
		main="$(conf_get "$conf" MAIN)"
		bin="$(conf_get "$conf" BIN)"
		version_var="$(conf_get "$conf" VERSION_VAR)"
		ldflags="-s -w"
		[[ -n "$version_var" ]] && ldflags+=" -X ${version_var}=${version}"
		(cd "$dir" && CGO_ENABLED=0 GOOS=linux GOARCH="${arch:-amd64}" \
			go build -trimpath -ldflags "$ldflags" -o "build/${bin:-$(basename "$dir")}" "${main:-.}")
	else
		echo "erreur: $dir : ni build.sh ni go.mod" >&2
		exit 1
	fi
}

found=0
for spec in "$ROOT"/*/nfpm.yaml; do
	[[ -e "$spec" ]] || continue
	dir="$(dirname "$spec")"
	name="$(yaml_get "$spec" name)"
	version="$(yaml_get "$spec" version)"
	arch_field="$(yaml_get "$spec" arch)"
	if [[ -z "$name" || -z "$version" ]]; then
		echo "erreur: $spec : name et version sont obligatoires" >&2
		exit 1
	fi

	if [[ "$arch_field" == all ]]; then
		targets=("")
	else
		read -r -a targets <<<"$ARCHES"
	fi

	for arch in "${targets[@]}"; do
		echo ">> $name $version (${arch:-all})"
		build_tool "$dir" "$version" "$arch"
		(cd "$dir" && GOARCH="$arch" "$NFPM" pkg --packager deb --config nfpm.yaml \
			--target "$OUT/pool/$COMPONENT/") >/dev/null
	done
	rm -rf "$dir/build"
	found=$((found + 1))
done

if [[ $found -eq 0 ]]; then
	echo "erreur: aucun nfpm.yaml trouvé" >&2
	exit 1
fi

# Index APT
cd "$OUT"
for arch in $ARCHES; do
	d="dists/$SUITE/$COMPONENT/binary-$arch"
	mkdir -p "$d"
	apt-ftparchive --arch "$arch" packages "pool/$COMPONENT" >"$d/Packages"
	gzip -9nkf "$d/Packages"
done

apt-ftparchive \
	-o APT::FTPArchive::Release::Origin=ProxmoxTools \
	-o APT::FTPArchive::Release::Label=ProxmoxTools \
	-o APT::FTPArchive::Release::Suite="$SUITE" \
	-o APT::FTPArchive::Release::Codename="$SUITE" \
	-o APT::FTPArchive::Release::Architectures="$ARCHES" \
	-o APT::FTPArchive::Release::Components="$COMPONENT" \
	-o APT::FTPArchive::Release::Description="Outils ProxmoxTools" \
	release "dists/$SUITE" >"$OUT/Release.tmp"
mv "$OUT/Release.tmp" "dists/$SUITE/Release"

if [[ -n "${APT_GPG_KEY_ID:-}" ]]; then
	gpg --batch --yes --local-user "$APT_GPG_KEY_ID" --clearsign \
		-o "dists/$SUITE/InRelease" "dists/$SUITE/Release"
	gpg --batch --yes --local-user "$APT_GPG_KEY_ID" --armor --detach-sign \
		-o "dists/$SUITE/Release.gpg" "dists/$SUITE/Release"
	gpg --batch --yes --export "$APT_GPG_KEY_ID" >KEY.gpg
	gpg --batch --yes --armor --export "$APT_GPG_KEY_ID" >KEY.asc
	echo ">> dépôt signé avec $APT_GPG_KEY_ID"
else
	echo ">> APT_GPG_KEY_ID absent : dépôt NON signé"
fi

install -m 644 "$ROOT/pvetools/pvetools.sh" pvetools.sh
"$ROOT/scripts/build-index.sh" "$OUT"

echo
echo "== paquets"
ls -1 "pool/$COMPONENT"
