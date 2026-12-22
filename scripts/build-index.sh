#!/usr/bin/env bash
# Génère index.html, la page d'accueil du site GitHub Pages : commande
# d'installation, paquets (lus dans les index APT) et autres fichiers du site.
# Appelé à la fin de build-packages.sh ; rien n'est à déclarer pour un nouvel outil.
#
# Usage : scripts/build-index.sh <dossier_du_site>

set -euo pipefail

SITE="${1:?usage : scripts/build-index.sh <dossier_du_site>}"
SITE_URL="${SITE_URL:-https://xenxia.github.io/ProxmoxTools}"
REPO_URL="${REPO_URL:-https://github.com/Xenxia/ProxmoxTools}"

cd "$SITE"

html_escape() { sed 's/&/\&amp;/g; s/</\&lt;/g; s/>/\&gt;/g; s/"/\&quot;/g'; }

# Une ligne de tableau par paquet, un lien .deb par architecture. Un paquet
# `arch: all` figure dans l'index de chaque architecture : lu une seule fois.
package_rows() {
	cat dists/*/*/binary-*/Packages | html_escape | awk '
		function flush() {
			if (name != "" && !(file in seen)) {
				seen[file] = 1
				if (!(name in version)) { order[++n] = name; version[name] = ver; desc[name] = text }
				links[name] = links[name] sprintf("<a href=\"%s\" aria-label=\"%s, %s .deb\">%s</a> <small>%s</small><br>", \
					file, name, arch, arch == "all" ? "all architectures" : arch, human(size))
			}
			name = ver = arch = file = size = text = ""; in_desc = 0
		}
		function human(b) { return b >= 1048576 ? sprintf("%.1f MB", b / 1048576) : sprintf("%.0f KB", b / 1024 + 0.49) }
		/^$/ { flush(); next }
		/^ / { if (in_desc) { sub(/^ +/, ""); text = text (text ~ /<br>/ ? " " : "<br>") $0 } next }
		{ in_desc = 0 }
		/^Package: / { name = $2 }
		/^Version: / { ver = $2 }
		/^Architecture: / { arch = $2 }
		/^Filename: / { file = $2 }
		/^Size: / { size = $2 }
		/^Description: / { sub(/^Description: /, ""); text = $0; in_desc = 1 }
		END {
			flush()
			for (i = 1; i <= n; i++) {
				p = order[i]
				printf "<tr><th scope=\"row\">%s <span>%s</span></th><td>%s</td><td class=\"get\">%s</td></tr>\n", p, version[p], desc[p], links[p]
			}
		}'
}

describe() {
	case "$1" in
	pvetools.sh) echo "Setup script used by the command above" ;;
	KEY.gpg) echo "Repository signing key, binary (for apt keyrings)" ;;
	KEY.asc) echo "Repository signing key, text" ;;
	*/InRelease) echo "Signed repository index" ;;
	*/Release.gpg) echo "Signature of Release" ;;
	*/Release) echo "Repository index" ;;
	*/Packages) echo "Package list" ;;
	*/Packages.gz) echo "Package list, compressed" ;;
	esac
}

# Tous les fichiers du site, sauf les .deb (déjà dans le tableau) et cette page.
file_rows() {
	local f
	find . -type f ! -path './pool/*' ! -name index.html | sed 's|^\./||' | LC_ALL=C sort |
		while IFS= read -r f; do
			printf '<li><a href="%s">%s</a> <span>%s</span></li>\n' "$f" "$f" "$(describe "$f")"
		done
}

packages="$(package_rows)"
files="$(file_rows)"
if [[ -z "$packages" ]]; then
	echo "erreur: aucun paquet dans les index APT de $SITE" >&2
	exit 1
fi

cat >index.html <<HTML
<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>ProxmoxTools APT repository</title>
<meta name="description" content="Signed APT repository of small command-line tools for Proxmox VE.">
<link rel="icon" href="data:,">
<style>
:root { color-scheme: light dark; --bg: #fff; --fg: #26292c; --soft: #5c6166; --line: #d5d8db; --link: #a34700; }
@media (prefers-color-scheme: dark) {
	:root { --bg: #26292c; --fg: #eceeef; --soft: #aeb4b9; --line: #454a4f; --link: #ff9d45; }
}
* { box-sizing: border-box; }
body { margin: 0; background: var(--bg); color: var(--fg); font: 1rem/1.55 "Segoe UI", Ubuntu, Cantarell, "Helvetica Neue", sans-serif; }
header { background: #e57000; color: #000; padding: 3.5rem 0 3rem; }
header > div, main, footer { width: min(60rem, 100% - 2.5rem); margin-inline: auto; }
h1 { margin: 0; font-size: clamp(2.4rem, 8vw, 4.25rem); line-height: 1; letter-spacing: -.035em; }
header p { max-width: 38rem; margin: 1rem 0 1.75rem; font-size: 1.15rem; }
.cmd { display: flex; background: #26292c; color: #fff; }
.cmd code { flex: 1; min-width: 0; padding: 1rem 1.15rem; overflow-wrap: anywhere; }
.cmd button { border: 0; padding: 0 1.25rem; background: #45494d; color: #fff; font: inherit; cursor: pointer; }
.cmd button:hover { background: #5c6166; }
code { font: .95rem/1.5 ui-monospace, Consolas, "DejaVu Sans Mono", monospace; }
h2 { margin: 3rem 0 .75rem; font-size: 1.5rem; }
table { width: 100%; border-collapse: collapse; }
th, td { padding: 1rem 1.5rem 1rem 0; border-top: 1px solid var(--line); text-align: left; vertical-align: top; }
th { font-size: 1.15rem; white-space: nowrap; }
th span, small, li span, footer { color: var(--soft); font-weight: 400; }
th span, small { font-size: .9rem; }
.get { padding-right: 0; white-space: nowrap; }
a { color: var(--link); text-underline-offset: .18em; }
a:focus-visible, button:focus-visible { outline: 3px solid currentColor; outline-offset: 2px; }
ul { margin: 0; padding: 0; list-style: none; }
li { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 1fr); gap: 0 1.5rem; padding: .3rem 0; }
li a { overflow-wrap: anywhere; }
footer { margin-block: 3rem; }
@media (max-width: 40rem) {
	tr, th, td { display: block; }
	th { padding: 1rem 0 0; }
	td { padding: .25rem 0; border: 0; }
	.get { padding-bottom: 1rem; }
	li { grid-template-columns: 1fr; padding: .5rem 0; }
}
</style>
</head>
<body>
<header><div>
<h1>ProxmoxTools</h1>
<p>Small command-line tools for Proxmox VE, installed and updated with apt. Run this as root on your Proxmox host:</p>
<div class="cmd"><code id="setup">bash &lt;(curl -fsSL ${SITE_URL}/pvetools.sh) setup</code><button type="button" id="copy" hidden>Copy</button></div>
</div></header>
<main>
<h2>Packages</h2>
<table>
${packages}
</table>
<p>After setup, install a package with <code>pvetools install &lt;name&gt;</code> or <code>apt install &lt;name&gt;</code>.</p>
<h2>Repository files</h2>
<ul>
${files}
</ul>
</main>
<footer><a href="${REPO_URL}">Source code and documentation on GitHub</a></footer>
<script>
const button = document.getElementById("copy");
if (navigator.clipboard) {
	button.hidden = false;
	button.addEventListener("click", async () => {
		await navigator.clipboard.writeText(document.getElementById("setup").textContent);
		button.textContent = "Copied";
		setTimeout(() => { button.textContent = "Copy"; }, 2000);
	});
}
</script>
</body>
</html>
HTML
echo ">> index.html"
