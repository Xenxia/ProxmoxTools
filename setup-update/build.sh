#!/usr/bin/env bash
# Appelé par scripts/build-packages.sh depuis ce dossier, avec VERSION
# (lue dans nfpm.yaml) et BUILD_DIR dans l'environnement.
set -euo pipefail
sed "s/^SETUP_UPDATE_VERSION=.*/SETUP_UPDATE_VERSION=\"${VERSION}\"/" setup-update.sh >"${BUILD_DIR}/setup-update"
chmod 755 "${BUILD_DIR}/setup-update"
