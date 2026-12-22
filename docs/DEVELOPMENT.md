# Développement : outils, paquets et CI

Ce document s'adresse aux personnes qui développent dans le dépôt.
Le `README.md` reste réservé à l'utilisateur final (installation, utilisation).

## Distribution

Chaque outil est livré en paquet Debian (`.deb`) dans un dépôt APT signé,
publié sur GitHub Pages (https://xenxia.github.io/ProxmoxTools) par la CI à
chaque push sur `main`. `pvetools` ajoute ce dépôt et sa clé sur le nœud
Proxmox, puis passe par `apt` pour installer et mettre à jour les outils.

La page d'accueil du site (`index.html`) est générée par `scripts/build-index.sh`
à la fin de `build-packages.sh`. Elle liste les paquets et les fichiers du dépôt
APT ; un nouvel outil y apparaît sans rien modifier.

## Ajouter un outil

1. Créer un dossier à la racine du dépôt.
2. Décrire le paquet dans `<outil>/nfpm.yaml`
   ([format nfpm](https://nfpm.goreleaser.com/configuration/)) : nom, version,
   description, dépendances et fichiers à installer depuis `build/`.
   Partir de `vm-cli/nfpm.yaml`. `arch: ${GOARCH}` pour un binaire (un paquet
   par architecture), `arch: all` pour un script.
3. Compilation :
   - module Go : compilé automatiquement. `tool.conf` fixe `MAIN` (paquet Go à
     compiler), `BIN` (nom du fichier dans `build/`) et `VERSION_VAR` (variable
     Go qui reçoit la version du paquet via `-ldflags -X`) ;
   - autre chose : un `build.sh` qui écrit dans `$BUILD_DIR` (`VERSION` et
     `GOARCH` sont fournis), comme `pvetools/build.sh`.
4. Merger dans `main` puis lancer le workflow Deploy : le `.deb` est publié et
   `pvetools` propose l'outil. Rien à modifier dans `pvetools.sh`.

Pour publier une nouvelle version : changer `version` dans `nfpm.yaml`.

## Construire en local

```bash
go install github.com/goreleaser/nfpm/v2/cmd/nfpm@latest
sudo apt-get install apt-utils
scripts/build-packages.sh            # sortie dans dist/
```

Sans `APT_GPG_KEY_ID`, le dépôt généré n'est pas signé (suffisant pour
inspecter les paquets, pas pour `apt`).

## CI

`.github/workflows/ci.yml` : tests, à chaque push sur `main` et sur les pull requests.
Rien n'est publié.

- `shell` : ShellCheck sur `scripts/` et les scripts des outils.
- `go` : `go vet` et `go test` pour chaque outil Go (détecté via `nfpm.yaml` + `go.mod`), gofmt en avertissement.
- `package` : construction des `.deb` et du dépôt APT avec une clé jetable, puis
  test avec un vrai `apt` sur le runner (`scripts/smoke-test.sh`).

`.github/workflows/deploy.yml` : publication, **lancée à la main** depuis
Actions > Deploy > Run workflow. Relance les tests, construit le dépôt signé
avec `APT_GPG_PRIVATE_KEY`, le teste, puis le publie sur GitHub Pages.
Pour livrer une nouvelle version d'un outil : changer `version` dans son
`nfpm.yaml`, pousser sur `main`, puis lancer Deploy.

## Configuration du dépôt GitHub (une fois)

- Settings > Pages > Source : **GitHub Actions**.
- Settings > Secrets and variables > Actions : secret `APT_GPG_PRIVATE_KEY`,
  clé privée armurée sans phrase de passe, qui signe le dépôt APT :

  ```bash
  gpg --batch --passphrase '' --quick-gen-key "ProxmoxTool APT <xenxia.dev+github@proton.me>" ed25519 sign never
  gpg --armor --export-secret-keys "ProxmoxTool APT"   # à coller dans le secret
  ```

  Sans ce secret, le workflow Deploy échoue ; la CI de test n'en a pas besoin.
