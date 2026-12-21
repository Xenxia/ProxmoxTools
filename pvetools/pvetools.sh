#!/usr/bin/env bash
# pvetools : installe et met à jour les outils ProxmoxTool via apt.
#
# Les outils sont des paquets .deb publiés par la CI dans un dépôt APT signé
# (GitHub Pages). Ce script ajoute le dépôt et sa clé, puis s'appuie sur apt :
# la liste des outils vient du dépôt, rien n'est écrit en dur ici.
#
# Première installation (en root sur l'hôte Proxmox) :
#   bash <(curl -fsSL https://xenxia.github.io/ProxmoxTools/pvetools.sh) setup
#
# Usage :
#   pvetools                     menu interactif
#   pvetools setup               ajoute le dépôt APT et installe pvetools
#   pvetools list                état de chaque outil du dépôt
#   pvetools install <outil>...  installe (apt-get install)
#   pvetools update [<outil>...] met à jour (tous les outils installés sans argument)
#   pvetools uninstall <outil>...
#   pvetools remove-repo         retire le dépôt et sa clé
#   pvetools --version | --help
#
# Variables d'environnement :
#   PT_APT_URL  URL du dépôt (défaut : https://xenxia.github.io/ProxmoxTools)
#   NO_COLOR    désactive les couleurs

set -uo pipefail

PVETOOLS_VERSION="dev"

PT_APT_URL="${PT_APT_URL:-https://xenxia.github.io/ProxmoxTools}"
PT_APT_URL="${PT_APT_URL%/}"
PT_SUITE="stable"
PT_ORIGIN="ProxmoxTool"
PT_KEYRING="/etc/apt/keyrings/proxmoxtool.gpg"
PT_SOURCES="/etc/apt/sources.list.d/proxmoxtool.sources"

if [[ -t 1 && -z "${NO_COLOR:-}" ]]; then
	RESET=$'\e[0m' DIM=$'\e[2m' BOLD=$'\e[1m'
	RED=$'\e[38;5;160m' GREEN=$'\e[38;5;82m' YELLOW=$'\e[38;5;226m'
	ORANGE=$'\e[38;5;208m' BLUE=$'\e[38;5;33m'
else
	RESET="" DIM="" BOLD="" RED="" GREEN="" YELLOW="" ORANGE="" BLUE=""
fi

# Paquets du dépôt, indexés de 0 à n-1 (remplis par load_packages).
P_NAME=() P_VERSION=() P_DESC=()
P_CURRENT=() # version installée, vide si absent
P_STATE=()   # missing | ok | update

###############################################################################
# Utilitaires

die() {
	echo "${RED}erreur:${RESET} $*" >&2
	exit 1
}
info() { echo "${ORANGE}>>${RESET} $*"; }

require_root() {
	[[ $EUID -eq 0 ]] || die "à lancer en root"
}

repo_configured() { [[ -f "$PT_SOURCES" && -f "$PT_KEYRING" ]]; }

require_repo() {
	repo_configured || die "dépôt ProxmoxTool absent : lancer « pvetools setup »"
}

fetch() {
	if command -v curl >/dev/null 2>&1; then
		curl -fsSL --retry 2 -o "$2" "$1"
	elif command -v wget >/dev/null 2>&1; then
		wget -q -O "$2" "$1"
	else
		die "curl ou wget est requis"
	fi
}

# apt-get update limité au dépôt ProxmoxTool (rapide, ne touche pas aux autres listes).
apt_refresh() {
	apt-get update -qq \
		-o Dir::Etc::sourcelist="$PT_SOURCES" \
		-o Dir::Etc::sourceparts="-" \
		-o APT::Get::List-Cleanup="0" ||
		die "apt-get update a échoué pour le dépôt ProxmoxTool ($PT_SOURCES)"
}

###############################################################################
# Dépôt

cmd_setup() {
	require_root
	local tmp
	tmp="$(mktemp)" || die "mktemp"
	info "clé du dépôt : $PT_APT_URL/KEY.gpg"
	fetch "$PT_APT_URL/KEY.gpg" "$tmp" || {
		rm -f "$tmp"
		die "impossible de récupérer la clé"
	}
	install -d -m 755 "$(dirname "$PT_KEYRING")"
	install -m 644 "$tmp" "$PT_KEYRING"
	rm -f "$tmp"

	info "source APT : $PT_SOURCES"
	cat >"$PT_SOURCES" <<EOF
# Ajouté par pvetools (https://github.com/Xenxia/ProxmoxTools)
Types: deb
URIs: $PT_APT_URL
Suites: $PT_SUITE
Components: main
Signed-By: $PT_KEYRING
EOF
	apt_refresh

	# pvetools devient lui-même un paquet, mis à jour comme les autres.
	DEBIAN_FRONTEND=noninteractive apt-get install -y -q pvetools ||
		die "installation du paquet pvetools impossible"

	local legacy
	for legacy in /usr/local/bin/vm /usr/local/bin/setup-update; do
		[[ -e "$legacy" ]] && echo "${YELLOW}attention:${RESET} $legacy (ancienne installation) masque la version du paquet ; à supprimer"
	done
	echo "${GREEN}✓${RESET} dépôt ProxmoxTool configuré"
}

cmd_remove_repo() {
	require_root
	rm -f "$PT_SOURCES" "$PT_KEYRING"
	echo "${GREEN}✓${RESET} dépôt retiré (les paquets installés sont conservés)"
}

###############################################################################
# Paquets

# Fichiers Packages du dépôt ProxmoxTool déjà téléchargés par apt.
package_lists() {
	# shellcheck disable=SC2016 # $(FILENAME) est un champ apt, pas du shell
	apt-get indextargets --format '$(FILENAME)' "Identifier: Packages" "Origin: $PT_ORIGIN" 2>/dev/null
}

load_packages() {
	P_NAME=() P_VERSION=() P_DESC=() P_CURRENT=() P_STATE=()
	local f name version desc cur
	local -A best=() descs=()

	while read -r f; do
		[[ -n "$f" && -e "$f" ]] || continue
		while IFS=$'\t' read -r name version desc; do
			if [[ -z "${best[$name]:-}" ]] || dpkg --compare-versions "$version" gt "${best[$name]}"; then
				best[$name]="$version"
				descs[$name]="$desc"
			fi
		done < <(/usr/lib/apt/apt-helper cat-file "$f" 2>/dev/null | awk '
			/^Package:/     { p = $2 }
			/^Version:/     { v = $2 }
			/^Description:/ { sub(/^Description: */, ""); d = $0 }
			/^$/            { if (p != "") print p "\t" v "\t" d; p = v = d = "" }
			END             { if (p != "") print p "\t" v "\t" d }')
	done < <(package_lists)

	while read -r name; do
		[[ -n "$name" ]] || continue
		P_NAME+=("$name")
		P_VERSION+=("${best[$name]}")
		P_DESC+=("${descs[$name]}")
		cur="$(dpkg-query -W -f='${db:Status-Status} ${Version}' "$name" 2>/dev/null)"
		if [[ "$cur" == installed\ * ]]; then
			cur="${cur#installed }"
			P_CURRENT+=("$cur")
			if dpkg --compare-versions "${best[$name]}" gt "$cur"; then
				P_STATE+=(update)
			else
				P_STATE+=(ok)
			fi
		else
			P_CURRENT+=("")
			P_STATE+=(missing)
		fi
	done < <(printf '%s\n' "${!best[@]}" | sort)

	[[ ${#P_NAME[@]} -gt 0 ]] || die "aucun paquet trouvé dans le dépôt (lancer « pvetools setup » ?)"
}

find_pkg() {
	local i
	for i in "${!P_NAME[@]}"; do
		[[ "${P_NAME[$i]}" == "$1" ]] && {
			echo "$i"
			return 0
		}
	done
	return 1
}

apt_do() {
	DEBIAN_FRONTEND=noninteractive apt-get "$@" </dev/null
}

# Paquets noyau / firmware que pvetools ne doit jamais installer ni changer.
is_kernel_pkg() {
	case "$1" in
	proxmox-kernel-* | proxmox-default-kernel | pve-kernel-* | pve-firmware | linux-image-*) return 0 ;;
	esac
	return 1
}

# apt_safe <install|remove> [options] <paquets>...
# Simule d'abord l'opération avec apt. Refuse si elle toucherait un noyau, et
# demande confirmation si elle concerne d'autres paquets que ceux du dépôt
# ProxmoxTool. Lance ensuite la vraie commande sans les Recommends.
apt_safe() {
	local plan action pkg rest foreign=() kernels=() answer
	plan="$(LC_ALL=C apt-get -s -q --no-install-recommends "$@" 2>&1)" || {
		echo "$plan" >&2
		die "apt-get refuse l'opération"
	}
	while read -r action pkg rest; do
		if is_kernel_pkg "$pkg"; then
			kernels+=("$pkg")
			continue
		fi
		find_pkg "$pkg" >/dev/null && continue
		# Ancien nom de pvetools, remplacé automatiquement.
		[[ "$pkg" == setup-update ]] && continue
		foreign+=("$action $pkg $rest")
	done < <(grep -E '^(Inst|Remv|Purg) ' <<<"$plan")

	if [[ ${#kernels[@]} -gt 0 ]]; then
		echo "${RED}Opération annulée :${RESET} apt voudrait installer ou modifier un noyau :" >&2
		printf '  %s\n' "${kernels[@]}" >&2
		echo "Les noyaux ne sont jamais touchés par pvetools. Utiliser apt directement si c'est voulu." >&2
		return 1
	fi
	if [[ ${#foreign[@]} -gt 0 ]]; then
		echo "${YELLOW}attention:${RESET} apt modifierait aussi ces paquets hors ProxmoxTool :"
		printf '  %s\n' "${foreign[@]}"
		[[ -t 0 ]] || die "opération annulée (pas de terminal pour confirmer)"
		read -r -p "Continuer ? [o/N] " answer || answer=""
		[[ "$answer" =~ ^[oOyY] ]] || die "opération annulée"
	fi
	apt_do -y --no-install-recommends "$@"
}

###############################################################################
# Commandes

state_line() {
	local i="$1" num="${2:-}"
	[[ -n "$num" ]] && num="$num : "
	case "${P_STATE[$i]}" in
	ok) echo "${GREEN}●${RESET} ${num}${P_NAME[$i]} - v${P_CURRENT[$i]}" ;;
	update) echo "${YELLOW}●${RESET} ${num}${P_NAME[$i]} - v${P_CURRENT[$i]} → v${P_VERSION[$i]}" ;;
	missing) echo "${RED}●${RESET} ${num}${P_NAME[$i]} - non installé (v${P_VERSION[$i]})" ;;
	esac
}

cmd_list() {
	local i
	for i in "${!P_NAME[@]}"; do
		state_line "$i"
		echo "    ${DIM}${P_DESC[$i]}${RESET}"
	done
}

check_names() {
	local t
	for t in "$@"; do
		find_pkg "$t" >/dev/null || die "outil inconnu : $t (voir « pvetools list »)"
	done
}

cmd_install() {
	[[ $# -gt 0 ]] || die "usage : pvetools install <outil>..."
	require_root
	check_names "$@"
	apt_safe install "$@"
}

cmd_update() {
	require_root
	local i pkgs=()
	if [[ $# -gt 0 ]]; then
		check_names "$@"
		pkgs=("$@")
	else
		for i in "${!P_NAME[@]}"; do
			[[ "${P_STATE[$i]}" == update ]] && pkgs+=("${P_NAME[$i]}")
		done
	fi
	if [[ ${#pkgs[@]} -eq 0 ]]; then
		echo "${GREEN}✓${RESET} tout est à jour"
		return 0
	fi
	apt_safe install --only-upgrade "${pkgs[@]}"
}

cmd_uninstall() {
	[[ $# -gt 0 ]] || die "usage : pvetools uninstall <outil>..."
	require_root
	check_names "$@"
	apt_safe remove "$@"
}

pause() {
	echo
	read -r -p "${DIM}Entrée pour continuer${RESET}" _ || true
}

# Les actions tournent dans un sous-shell : une erreur revient au menu.
menu_tool() {
	local i="$1" name="${P_NAME[$1]}" choice
	while :; do
		load_packages
		i="$(find_pkg "$name")" || return
		clear
		echo "${BOLD}${name}${RESET} - ${P_DESC[$i]}"
		echo "Installée : ${P_CURRENT[$i]:-aucune}"
		echo "Publiée   : ${P_VERSION[$i]}"
		echo "===================="
		local can_install=0 can_update=0 can_remove=0
		[[ "${P_STATE[$i]}" == missing ]] && can_install=1
		[[ "${P_STATE[$i]}" == update ]] && can_update=1
		[[ "${P_STATE[$i]}" != missing ]] && can_remove=1
		if [[ $can_install -eq 1 ]]; then echo "1 : Installer"; else echo "${DIM}1 : Installer${RESET}"; fi
		if [[ $can_update -eq 1 ]]; then echo "2 : Mettre à jour"; else echo "${DIM}2 : Mettre à jour${RESET}"; fi
		if [[ $can_remove -eq 1 ]]; then echo "3 : Désinstaller"; else echo "${DIM}3 : Désinstaller${RESET}"; fi
		echo "0 : Retour"
		echo
		read -r -p "Choix : " choice || exit 0
		case "$choice" in
		0) return ;;
		1) [[ $can_install -eq 1 ]] && { (cmd_install "$name"); pause; } ;;
		2) [[ $can_update -eq 1 ]] && { (cmd_update "$name"); pause; } ;;
		3) [[ $can_remove -eq 1 ]] && { (cmd_uninstall "$name"); pause; } ;;
		esac
	done
}

cmd_menu() {
	local i choice n answer
	[[ -t 0 ]] || die "pas de terminal : utiliser list, install, update ou uninstall"
	require_root
	if ! repo_configured; then
		read -r -p "Le dépôt ProxmoxTool n'est pas configuré. L'ajouter ? [O/n] " answer || exit 0
		[[ "$answer" =~ ^[nN] ]] && exit 0
		cmd_setup
		pause
	fi
	apt_refresh
	while :; do
		load_packages
		clear
		echo "${ORANGE}-={ ProxmoxTool }=-${RESET}"
		echo
		n=${#P_NAME[@]}
		for i in "${!P_NAME[@]}"; do
			state_line "$i" "$((i + 1))"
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
		u)
			(cmd_update)
			pause
			;;
		*)
			if [[ "$choice" =~ ^[0-9]+$ && "$choice" -ge 1 && "$choice" -le "$n" ]]; then
				menu_tool "$((choice - 1))"
			fi
			;;
		esac
	done
}

usage() {
	cat <<'EOF'
pvetools : installe et met à jour les outils ProxmoxTool via apt.

  pvetools                     menu interactif
  pvetools setup               ajoute le dépôt APT et installe pvetools
  pvetools list                état de chaque outil du dépôt
  pvetools install <outil>...  installe
  pvetools update [<outil>...] met à jour (tous les outils installés sans argument)
  pvetools uninstall <outil>...
  pvetools remove-repo         retire le dépôt et sa clé
  pvetools --version | --help
EOF
}

main() {
	local cmd="${1:-menu}"
	[[ $# -gt 0 ]] && shift
	case "$cmd" in
	-h | --help | help) usage ;;
	-v | --version | version) echo "$PVETOOLS_VERSION" ;;
	menu) cmd_menu ;;
	setup) cmd_setup ;;
	remove-repo) cmd_remove_repo ;;
	list | ls)
		require_repo
		[[ $EUID -eq 0 ]] && apt_refresh
		load_packages
		cmd_list
		;;
	install | i)
		require_repo
		require_root
		apt_refresh
		load_packages
		cmd_install "$@"
		;;
	update | upgrade | u)
		require_repo
		require_root
		apt_refresh
		load_packages
		cmd_update "$@"
		;;
	uninstall | remove | rm)
		require_repo
		require_root
		load_packages
		cmd_uninstall "$@"
		;;
	*) die "commande inconnue : $cmd (voir --help)" ;;
	esac
}

main "$@"
