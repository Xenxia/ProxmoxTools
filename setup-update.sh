#!/usr/bin/env bash
# setup-update : installe, met à jour et désinstalle les outils ProxmoxTool.
#
# La liste des outils n'est pas écrite ici : elle est lue dans index.tsv,
# généré par la CI sur la branche `dist` du dépôt GitHub à partir des
# fichiers tool.conf. Ajouter un outil au dépôt suffit pour qu'il apparaisse.
#
# Installation en une ligne (en root sur l'hôte Proxmox) :
#   bash <(curl -fsSL https://raw.githubusercontent.com/Xenxia/ProxmoxTool/dist/setup-update.sh) install setup-update
#
# Usage :
#   setup-update                     menu interactif
#   setup-update list                état de chaque outil
#   setup-update install <outil>...  installe
#   setup-update update [<outil>...] met à jour (tous les outils installés sans argument)
#   setup-update uninstall <outil>...
#   setup-update --version | --help
#
# Variables d'environnement :
#   PT_REPO         dépôt GitHub          (défaut : Xenxia/ProxmoxTool)
#   PT_BRANCH       branche de publication (défaut : dist)
#   PT_URL          URL de base complète, remplace les deux précédentes
#   PT_INSTALL_DIR  dossier d'installation (défaut : /usr/local/bin)
#   NO_COLOR        désactive les couleurs

set -uo pipefail

SETUP_UPDATE_VERSION="2.0.0"

PT_REPO="${PT_REPO:-Xenxia/ProxmoxTool}"
PT_BRANCH="${PT_BRANCH:-dist}"
PT_URL="${PT_URL:-https://raw.githubusercontent.com/${PT_REPO}/${PT_BRANCH}}"
PT_INSTALL_DIR="${PT_INSTALL_DIR:-/usr/local/bin}"

if [[ -t 1 && -z "${NO_COLOR:-}" ]]; then
	RESET=$'\e[0m' DIM=$'\e[2m' BOLD=$'\e[1m'
	RED=$'\e[38;5;160m' GREEN=$'\e[38;5;82m' YELLOW=$'\e[38;5;226m'
	ORANGE=$'\e[38;5;208m' BLUE=$'\e[38;5;33m'
else
	RESET="" DIM="" BOLD="" RED="" GREEN="" YELLOW="" ORANGE="" BLUE=""
fi

# Tableaux remplis par load_index / refresh_state, indexés de 0 à n-1.
T_NAME=() T_CMD=() T_VERSION=() T_KIND=() T_DESC=()
T_CURRENT=() # version installée, vide si absent
T_STATE=()   # missing | ok | update | newer

WORKDIR=""

###############################################################################
# Utilitaires

die() {
	echo "${RED}erreur:${RESET} $*" >&2
	exit 1
}
info() { echo "${ORANGE}>>${RESET} $*"; }

cleanup() { [[ -n "$WORKDIR" ]] && rm -rf "$WORKDIR"; }
trap cleanup EXIT

# fetch <url> <destination>
fetch() {
	if command -v curl >/dev/null 2>&1; then
		curl -fsSL --retry 2 -o "$2" "$1"
	elif command -v wget >/dev/null 2>&1; then
		wget -q -O "$2" "$1"
	else
		die "curl ou wget est requis"
	fi
}

detect_arch() {
	case "$(uname -m)" in
	x86_64 | amd64) echo amd64 ;;
	aarch64 | arm64) echo arm64 ;;
	*) die "architecture non prise en charge : $(uname -m)" ;;
	esac
}

# Vrai si $1 est strictement plus récent que $2 (tri de versions).
version_gt() {
	[[ "$1" != "$2" && "$(printf '%s\n%s\n' "$1" "$2" | sort -V | tail -n1)" == "$1" ]]
}

ensure_workdir() {
	[[ -n "$WORKDIR" ]] || WORKDIR="$(mktemp -d "${TMPDIR:-/tmp}/setup-update.XXXXXX")" ||
		die "impossible de créer un dossier temporaire"
}

###############################################################################
# Index distant

load_index() {
	ensure_workdir
	fetch "$PT_URL/index.tsv" "$WORKDIR/index.tsv" ||
		die "impossible de récupérer $PT_URL/index.tsv"

	T_NAME=() T_CMD=() T_VERSION=() T_KIND=() T_DESC=()
	local name cmd version kind desc
	while IFS='|' read -r name cmd version kind desc; do
		[[ -z "$name" || "$name" == \#* ]] && continue
		# Refuse les noms qui pourraient sortir du dossier d'installation.
		[[ "$name" =~ ^[A-Za-z0-9._-]+$ && "$cmd" =~ ^[A-Za-z0-9._-]+$ ]] || continue
		T_NAME+=("$name") T_CMD+=("$cmd") T_VERSION+=("$version")
		T_KIND+=("$kind") T_DESC+=("$desc")
	done <"$WORKDIR/index.tsv"

	[[ ${#T_NAME[@]} -gt 0 ]] || die "index vide : $PT_URL/index.tsv"
}

installed_version() {
	local path="$PT_INSTALL_DIR/$1"
	[[ -x "$path" ]] || return 1
	"$path" --version 2>/dev/null | head -n1 | awk '{print $NF}' | sed 's/^v//'
}

refresh_state() {
	T_CURRENT=() T_STATE=()
	local i cur
	for i in "${!T_NAME[@]}"; do
		if [[ -e "$PT_INSTALL_DIR/${T_CMD[$i]}" ]]; then
			cur="$(installed_version "${T_CMD[$i]}")"
			cur="${cur:-?}"
			T_CURRENT[i]="$cur"
			if [[ "$cur" == "${T_VERSION[$i]}" ]]; then
				T_STATE[i]=ok
			elif [[ "$cur" != "?" ]] && version_gt "$cur" "${T_VERSION[$i]}"; then
				T_STATE[i]=newer
			else
				T_STATE[i]=update
			fi
		else
			T_CURRENT[i]=""
			T_STATE[i]=missing
		fi
	done
}

find_tool() {
	local i
	for i in "${!T_NAME[@]}"; do
		if [[ "${T_NAME[$i]}" == "$1" || "${T_CMD[$i]}" == "$1" ]]; then
			echo "$i"
			return 0
		fi
	done
	return 1
}

###############################################################################
# Actions

require_writable() {
	[[ -d "$PT_INSTALL_DIR" ]] || mkdir -p "$PT_INSTALL_DIR" 2>/dev/null ||
		die "$PT_INSTALL_DIR n'existe pas (lancer en root ?)"
	[[ -w "$PT_INSTALL_DIR" ]] || die "pas de droit d'écriture sur $PT_INSTALL_DIR (lancer en root ?)"
}

# install_tool <index> : télécharge, vérifie la somme SHA-256, remplace atomiquement.
install_tool() {
	local i="$1" file tmp expected actual
	require_writable
	ensure_workdir

	if [[ "${T_KIND[$i]}" == "script" ]]; then
		file="${T_NAME[$i]}"
	else
		file="${T_NAME[$i]}-linux-$(detect_arch)"
	fi

	info "téléchargement de ${T_NAME[$i]} ${T_VERSION[$i]}"
	if [[ ! -s "$WORKDIR/SHA256SUMS" ]]; then
		fetch "$PT_URL/SHA256SUMS" "$WORKDIR/SHA256SUMS" || die "impossible de récupérer SHA256SUMS"
	fi
	fetch "$PT_URL/bin/$file" "$WORKDIR/$file" || die "impossible de récupérer bin/$file"

	expected="$(awk -v f="$file" '$2 == f || $2 == "*"f {print $1}' "$WORKDIR/SHA256SUMS")"
	actual="$(sha256sum "$WORKDIR/$file" | awk '{print $1}')"
	[[ -n "$expected" && "$expected" == "$actual" ]] || die "somme de contrôle invalide pour $file"

	# Copie dans le dossier cible puis mv : remplacement atomique, y compris
	# pour setup-update en cours d'exécution.
	tmp="$PT_INSTALL_DIR/.${T_CMD[$i]}.new.$$"
	install -m 755 "$WORKDIR/$file" "$tmp" || die "écriture impossible dans $PT_INSTALL_DIR"
	mv -f "$tmp" "$PT_INSTALL_DIR/${T_CMD[$i]}" || {
		rm -f "$tmp"
		die "écriture impossible dans $PT_INSTALL_DIR"
	}
	echo "${GREEN}✔${RESET} ${T_NAME[$i]} ${T_VERSION[$i]} installé dans $PT_INSTALL_DIR/${T_CMD[$i]}"
}

uninstall_tool() {
	local i="$1"
	require_writable
	rm -f "$PT_INSTALL_DIR/${T_CMD[$i]}" || die "suppression impossible"
	echo "${GREEN}✔${RESET} ${T_NAME[$i]} désinstallé"
}

###############################################################################
# Commandes

state_line() {
	local i="$1" num="${2:-}"
	[[ -n "$num" ]] && num="$num : "
	case "${T_STATE[$i]}" in
	ok) echo "${GREEN}●${RESET} ${num}${T_NAME[$i]} - v${T_CURRENT[$i]}" ;;
	update) echo "${YELLOW}●${RESET} ${num}${T_NAME[$i]} - v${T_CURRENT[$i]} → v${T_VERSION[$i]}" ;;
	newer) echo "${BLUE}●${RESET} ${num}${T_NAME[$i]} - v${T_CURRENT[$i]} (publiée : v${T_VERSION[$i]})" ;;
	missing) echo "${RED}●${RESET} ${num}${T_NAME[$i]} - non installé (v${T_VERSION[$i]})" ;;
	esac
}

cmd_list() {
	local i
	for i in "${!T_NAME[@]}"; do
		state_line "$i"
		echo "    ${DIM}${T_DESC[$i]}${RESET}"
	done
}

cmd_install() {
	[[ $# -gt 0 ]] || die "usage : setup-update install <outil>..."
	local t i
	for t in "$@"; do
		i="$(find_tool "$t")" || die "outil inconnu : $t (voir « setup-update list »)"
		install_tool "$i"
	done
}

cmd_update() {
	local t i count=0
	if [[ $# -eq 0 ]]; then
		for i in "${!T_NAME[@]}"; do
			if [[ "${T_STATE[$i]}" == update ]]; then
				install_tool "$i"
				count=$((count + 1))
			fi
		done
		[[ $count -gt 0 ]] || echo "${GREEN}✔${RESET} tout est à jour"
		return 0
	fi
	for t in "$@"; do
		i="$(find_tool "$t")" || die "outil inconnu : $t"
		case "${T_STATE[$i]}" in
		missing) die "${T_NAME[$i]} n'est pas installé" ;;
		ok | newer) echo "${GREEN}✔${RESET} ${T_NAME[$i]} est à jour" ;;
		update) install_tool "$i" ;;
		esac
	done
}

cmd_uninstall() {
	[[ $# -gt 0 ]] || die "usage : setup-update uninstall <outil>..."
	local t i
	for t in "$@"; do
		i="$(find_tool "$t")" || die "outil inconnu : $t"
		[[ "${T_STATE[$i]}" != missing ]] || die "${T_NAME[$i]} n'est pas installé"
		uninstall_tool "$i"
	done
}

pause() {
	echo
	read -r -p "${DIM}Entrée pour continuer${RESET}" _ || true
}

# Les actions sont lancées dans un sous-shell : un « die » revient au menu.
menu_tool() {
	local i="$1" choice
	while :; do
		refresh_state
		clear
		echo "${BOLD}${T_NAME[$i]}${RESET} - ${T_DESC[$i]}"
		echo "Installée : ${T_CURRENT[$i]:-aucune}"
		echo "Publiée   : ${T_VERSION[$i]}"
		echo "===================="
		local can_install=0 can_update=0 can_remove=0
		[[ "${T_STATE[$i]}" == missing ]] && can_install=1
		[[ "${T_STATE[$i]}" == update ]] && can_update=1
		[[ "${T_STATE[$i]}" != missing ]] && can_remove=1
		[[ $can_install -eq 1 ]] && echo "1 : Installer" || echo "${DIM}1 : Installer${RESET}"
		[[ $can_update -eq 1 ]] && echo "2 : Mettre à jour" || echo "${DIM}2 : Mettre à jour${RESET}"
		[[ $can_remove -eq 1 ]] && echo "3 : Désinstaller" || echo "${DIM}3 : Désinstaller${RESET}"
		echo "0 : Retour"
		echo
		read -r -p "Choix : " choice || exit 0
		case "$choice" in
		0) return ;;
		1) [[ $can_install -eq 1 ]] && { (install_tool "$i"); pause; } ;;
		2) [[ $can_update -eq 1 ]] && { (install_tool "$i"); pause; } ;;
		3) [[ $can_remove -eq 1 ]] && { (uninstall_tool "$i"); pause; } ;;
		esac
	done
}

cmd_menu() {
	local i choice n
	while :; do
		refresh_state
		clear
		echo "${ORANGE}-={ ProxmoxTool }=-${RESET}"
		echo
		n=0
		for i in "${!T_NAME[@]}"; do
			n=$((i + 1))
			state_line "$i" "$n"
		done
		echo "${BLUE}●${RESET} u : tout mettre à jour"
		echo "${BLUE}●${RESET} 0 : quitter"
		echo
		read -r -p "Choix : " choice || {
			echo
			exit 0
		}
		case "$choice" in
		0 | q) exit 0 ;;
		u) (cmd_update); pause ;;
		*)
			if [[ "$choice" =~ ^[0-9]+$ && "$choice" -ge 1 && "$choice" -le "$n" ]]; then
				menu_tool "$((choice - 1))"
			fi
			;;
		esac
	done
}

usage() {
	sed -n '2,/^$/{s/^# \{0,1\}//;p}' "${BASH_SOURCE[0]}" 2>/dev/null ||
		echo "setup-update [list|install|update|uninstall] [outil...]"
}

main() {
	case "${1:-}" in
	-h | --help | help)
		usage
		return
		;;
	-v | --version | version)
		echo "$SETUP_UPDATE_VERSION"
		return
		;;
	esac

	load_index
	refresh_state

	local cmd="${1:-menu}"
	[[ $# -gt 0 ]] && shift
	case "$cmd" in
	menu)
		[[ -t 0 ]] || die "pas de terminal : utiliser list, install, update ou uninstall"
		cmd_menu
		;;
	list | ls) cmd_list ;;
	install | i) cmd_install "$@" ;;
	update | upgrade | u) cmd_update "$@" ;;
	uninstall | remove | rm) cmd_uninstall "$@" ;;
	*) die "commande inconnue : $cmd (voir --help)" ;;
	esac
}

main "$@"
