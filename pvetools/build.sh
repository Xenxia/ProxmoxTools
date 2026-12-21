#!/usr/bin/env bash
# Appelé par scripts/build-packages.sh depuis ce dossier, avec VERSION
# (lue dans nfpm.yaml) et BUILD_DIR dans l'environnement.
set -euo pipefail
sed "s/^PVETOOLS_VERSION=.*/PVETOOLS_VERSION=\"${VERSION}\"/" pvetools.sh >"${BUILD_DIR}/pvetools"
chmod 755 "${BUILD_DIR}/pvetools"
