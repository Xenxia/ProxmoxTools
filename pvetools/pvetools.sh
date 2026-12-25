#!/usr/bin/env bash
# pvetools: install and update the ProxmoxTool tools with apt.
#
# The tools are .deb packages published by the CI in a signed APT repository
# (GitHub Pages). This script adds the repository and its key, then relies on
# apt: the tool list comes from the repository, nothing is hard-coded here.
#
# First install (as root on the Proxmox host):
#   bash <(curl -fsSL https://xenxia.github.io/ProxmoxTools/pvetools.sh) setup
#
# Usage:
#   pvetools                     interactive menu
#   pvetools setup               add the APT repository and install pvetools
#   pvetools list                status of every tool in the repository
#   pvetools install <tool>...   install (apt-get install)
#   pvetools update [<tool>...]  update (every installed tool when no argument)
#   pvetools uninstall <tool>...
#   pvetools remove-repo         remove the repository and its key
#   pvetools --version | --help
#
# Environment variables:
#   PT_APT_URL  repository URL (default: https://xenxia.github.io/ProxmoxTools)
#   NO_COLOR    disable colors

set -uo pipefail

PVETOOLS_VERSION="dev"

PT_APT_URL="${PT_APT_URL:-https://xenxia.github.io/ProxmoxTools}"
PT_APT_URL="${PT_APT_URL%/}"
PT_SUITE="stable"
PT_ORIGIN="ProxmoxTools"
PT_KEYRING="/etc/apt/keyrings/proxmoxtools.gpg"
PT_SOURCES="/etc/apt/sources.list.d/proxmoxtools.sources"

if [[ -t 1 && -z "${NO_COLOR:-}" ]]; then
	RESET=$'\e[0m' DIM=$'\e[2m' BOLD=$'\e[1m'
	RED=$'\e[38;5;160m' GREEN=$'\e[38;5;82m' YELLOW=$'\e[38;5;226m'
	ORANGE=$'\e[38;5;208m' BLUE=$'\e[38;5;33m'
else
	RESET="" DIM="" BOLD="" RED="" GREEN="" YELLOW="" ORANGE="" BLUE=""
fi

# Repository packages, indexed from 0 to n-1 (filled by load_packages).
P_NAME=() P_VERSION=() P_DESC=()
P_CURRENT=() # installed version, empty if not installed
P_STATE=()   # missing | ok | update

###############################################################################
# Helpers

die() {
	echo "${RED}error:${RESET} $*" >&2
	exit 1
}
info() { echo "${ORANGE}>>${RESET} $*"; }

require_root() {
	[[ $EUID -eq 0 ]] || die "must be run as root"
}

repo_configured() { [[ -f "$PT_SOURCES" && -f "$PT_KEYRING" ]]; }

require_repo() {
	repo_configured || die "ProxmoxTools repository not configured: run \"pvetools setup\""
}

fetch() {
	if command -v curl >/dev/null 2>&1; then
		curl -fsSL --retry 2 -o "$2" "$1"
	elif command -v wget >/dev/null 2>&1; then
		wget -q -O "$2" "$1"
	else
		die "curl or wget is required"
	fi
}

# apt-get update restricted to the ProxmoxTool repository (fast, leaves the other lists alone).
apt_refresh() {
	apt-get update -qq \
		-o Dir::Etc::sourcelist="$PT_SOURCES" \
		-o Dir::Etc::sourceparts="-" \
		-o APT::Get::List-Cleanup="0" ||
		die "apt-get update failed for the ProxmoxTools repository ($PT_SOURCES)"
}

###############################################################################
# Repository

cmd_setup() {
	require_root
	local tmp
	tmp="$(mktemp)" || die "mktemp failed"
	info "repository key: $PT_APT_URL/KEY.gpg"
	fetch "$PT_APT_URL/KEY.gpg" "$tmp" || {
		rm -f "$tmp"
		die "could not download the key"
	}
	install -d -m 755 "$(dirname "$PT_KEYRING")"
	install -m 644 "$tmp" "$PT_KEYRING"
	rm -f "$tmp"

	info "APT source: $PT_SOURCES"
	cat >"$PT_SOURCES" <<EOF
# Added by pvetools (https://github.com/Xenxia/ProxmoxTools)
Types: deb
URIs: $PT_APT_URL
Suites: $PT_SUITE
Components: main
Signed-By: $PT_KEYRING
EOF
	apt_refresh

	# pvetools becomes a package itself, updated like the other tools.
	DEBIAN_FRONTEND=noninteractive apt-get install -y -q pvetools ||
		die "could not install the pvetools package"

	local legacy
	for legacy in /usr/local/bin/vm /usr/local/bin/setup-update; do
		[[ -e "$legacy" ]] && echo "${YELLOW}warning:${RESET} $legacy (old install) shadows the packaged version; remove it"
	done
	echo "${GREEN}✓${RESET} ProxmoxTools repository configured"
}

cmd_remove_repo() {
	require_root
	rm -f "$PT_SOURCES" "$PT_KEYRING"
	echo "${GREEN}✓${RESET} repository removed (installed packages are kept)"
}

###############################################################################
# Packages

# Packages files of the ProxmoxTool repository already downloaded by apt.
package_lists() {
	# shellcheck disable=SC2016 # $(FILENAME) is an apt field, not shell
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

	[[ ${#P_NAME[@]} -gt 0 ]] || die "no package found in the repository (run \"pvetools setup\"?)"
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

# Kernel / firmware packages that pvetools must never install or change.
is_kernel_pkg() {
	case "$1" in
	proxmox-kernel-* | proxmox-default-kernel | pve-kernel-* | pve-firmware | linux-image-*) return 0 ;;
	esac
	return 1
}

# apt_safe <install|remove> [options] <packages>...
# Simulates the operation with apt first. Refuses if it would touch a kernel,
# and asks for confirmation if packages outside the ProxmoxTool repository are
# involved. Then runs the real command without Recommends.
apt_safe() {
	local plan action pkg rest foreign=() kernels=() answer
	plan="$(LC_ALL=C apt-get -s -q --no-install-recommends "$@" 2>&1)" || {
		echo "$plan" >&2
		die "apt-get refused the operation"
	}
	while read -r action pkg rest; do
		if is_kernel_pkg "$pkg"; then
			kernels+=("$pkg")
			continue
		fi
		find_pkg "$pkg" >/dev/null && continue
		# Former name of pvetools, replaced automatically.
		[[ "$pkg" == setup-update ]] && continue
		foreign+=("$action $pkg $rest")
	done < <(grep -E '^(Inst|Remv|Purg) ' <<<"$plan")

	if [[ ${#kernels[@]} -gt 0 ]]; then
		echo "${RED}Operation cancelled:${RESET} apt would install or change a kernel:" >&2
		printf '  %s\n' "${kernels[@]}" >&2
		echo "pvetools never touches kernels. Use apt directly if this is intended." >&2
		return 1
	fi
	if [[ ${#foreign[@]} -gt 0 ]]; then
		echo "${YELLOW}warning:${RESET} apt would also change these packages outside ProxmoxTool:"
		printf '  %s\n' "${foreign[@]}"
		[[ -t 0 ]] || die "operation cancelled (no terminal to confirm)"
		read -r -p "Continue? [y/N] " answer || answer=""
		[[ "$answer" =~ ^[yY] ]] || die "operation cancelled"
	fi
	apt_do -y --no-install-recommends "$@"
}

###############################################################################
# Commands

state_line() {
	local i="$1" num="${2:-}"
	[[ -n "$num" ]] && num="$num : "
	case "${P_STATE[$i]}" in
	ok) echo "${GREEN}●${RESET} ${num}${P_NAME[$i]} - v${P_CURRENT[$i]}" ;;
	update) echo "${YELLOW}●${RESET} ${num}${P_NAME[$i]} - v${P_CURRENT[$i]} → v${P_VERSION[$i]}" ;;
	missing) echo "${RED}●${RESET} ${num}${P_NAME[$i]} - not installed (v${P_VERSION[$i]})" ;;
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
		find_pkg "$t" >/dev/null || die "unknown tool: $t (see \"pvetools list\")"
	done
}

cmd_install() {
	[[ $# -gt 0 ]] || die "usage: pvetools install <tool>..."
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
		echo "${GREEN}✓${RESET} everything is up to date"
		return 0
	fi
	apt_safe install --only-upgrade "${pkgs[@]}"
}

cmd_uninstall() {
	[[ $# -gt 0 ]] || die "usage: pvetools uninstall <tool>..."
	require_root
	check_names "$@"
	apt_safe remove "$@"
}

pause() {
	echo
	read -r -p "${DIM}Press Enter to continue${RESET}" _ || true
}

# Actions run in a subshell: an error returns to the menu.
menu_tool() {
	local i="$1" name="${P_NAME[$1]}" choice
	while :; do
		load_packages
		i="$(find_pkg "$name")" || return
		clear
		echo "${BOLD}${name}${RESET} - ${P_DESC[$i]}"
		echo "Installed : ${P_CURRENT[$i]:-none}"
		echo "Published : ${P_VERSION[$i]}"
		echo "===================="
		local can_install=0 can_update=0 can_remove=0
		[[ "${P_STATE[$i]}" == missing ]] && can_install=1
		[[ "${P_STATE[$i]}" == update ]] && can_update=1
		[[ "${P_STATE[$i]}" != missing ]] && can_remove=1
		if [[ $can_install -eq 1 ]]; then echo "1 : Install"; else echo "${DIM}1 : Install${RESET}"; fi
		if [[ $can_update -eq 1 ]]; then echo "2 : Update"; else echo "${DIM}2 : Update${RESET}"; fi
		if [[ $can_remove -eq 1 ]]; then echo "3 : Uninstall"; else echo "${DIM}3 : Uninstall${RESET}"; fi
		echo "0 : Back"
		echo
		read -r -p "Choice: " choice || exit 0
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
	[[ -t 0 ]] || die "no terminal: use list, install, update or uninstall"
	require_root
	if ! repo_configured; then
		read -r -p "The ProxmoxTools repository is not configured. Add it? [Y/n] " answer || exit 0
		[[ "$answer" =~ ^[nN] ]] && exit 0
		cmd_setup
		pause
	fi
	apt_refresh
	while :; do
		load_packages
		clear
		echo "${ORANGE}-={ ProxmoxTools }=-${RESET}"
		echo
		n=${#P_NAME[@]}
		for i in "${!P_NAME[@]}"; do
			state_line "$i" "$((i + 1))"
		done
		echo "${BLUE}●${RESET} u : update everything"
		echo "${BLUE}●${RESET} 0 : quit"
		echo
		read -r -p "Choice: " choice || {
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
pvetools: install and update the ProxmoxTools tools with apt.

  pvetools                     interactive menu
  pvetools setup               add the APT repository and install pvetools
  pvetools list                status of every tool in the repository
  pvetools install <tool>...   install
  pvetools update [<tool>...]  update (every installed tool when no argument)
  pvetools uninstall <tool>...
  pvetools remove-repo         remove the repository and its key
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
	*) die "unknown command: $cmd (see --help)" ;;
	esac
}

main "$@"
