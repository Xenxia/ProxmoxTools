# Spécifications — ProxmoxTool

> Statut : **v0.1 (brouillon)** — 20/12/2026
> Ce document décrit ce que le dépôt doit être. L'état actuel du code est rappelé quand il diffère de la cible.

## 1. Objet

ProxmoxTool est un **monorepo d'outils en ligne de commande pour Proxmox VE**, écrits en **Go**, destinés à être installés et exécutés **directement sur un nœud Proxmox** (en root, via le shell du nœud).

Objectifs :

1. Simplifier les opérations courantes d'administration (VM QEMU et conteneurs LXC) avec des commandes plus courtes et plus lisibles que `qm`, `pct`, `vzdump` et `pvesh`.
2. Distribuer chaque outil sous forme d'**un binaire statique unique**, sans dépendance à installer sur le nœud.
3. Installer et mettre à jour tous les outils avec **un seul script shell** (`setup-update.sh`) qui découvre automatiquement les outils disponibles.

Hors périmètre :

- Remplacer l'interface web ou l'API Proxmox.
- Piloter un nœud à distance (les outils tournent sur le nœud lui-même ; l'accès distant via l'API HTTP est une évolution possible, voir §8).
- Supporter Windows ou macOS à l'exécution (le développement depuis ces OS reste possible avec `GOOS=linux`).

## 2. Environnement cible

| Élément | Exigence |
|---|---|
| OS | Proxmox VE 7.x minimum (Debian), à valider sur 8.x et 9.x |
| Architecture | `linux/amd64` obligatoire, `linux/arm64` souhaité |
| Droits | root (les commandes `pvesh` l'exigent) |
| Dépendances runtime | aucune hors outils fournis par Proxmox (`pvesh`) et `bash`, `curl` ou `wget` pour le script d'installation |
| Terminal | compatible ANSI ; les sorties doivent rester lisibles sans couleur (`NO_COLOR`, sortie non TTY) |

## 3. Structure du dépôt

### 3.1 État actuel

```
ProxmoxTool/
├── vm-cli/              # outil Go (module "vm-cli", go 1.19, urfave/cli v2)
│   ├── main.go
│   ├── cli/             # une commande = un fichier (list, config, start, stop, reboot)
│   ├── vm/              # modèle Machine + actions (appels pvesh)
│   ├── util/            # wrapper pvesh, parse JSON, spinner
│   └── term/            # contrôle du curseur et du terminal
├── setup-update.sh      # installeur bash (liste d'outils codée en dur)
├── setup-update.py      # ancien installeur Python (à retirer)
├── build.py, build.json # build PyInstaller de setup-update.py (à retirer)
├── version.yml          # versions des outils (lu par l'ancien installeur)
├── __download/          # binaire compilé committé (à retirer du dépôt)
├── img/                 # captures et GIF pour le README / wiki
└── .github/ISSUE_TEMPLATE/
```

### 3.2 Cible

```
ProxmoxTool/
├── AGENTS.md            # règles pour les agents de code (CLAUDE.md y renvoie)
├── README.md            # présentation, installation, liste des outils
├── go.work              # workspace Go regroupant les modules des outils
├── docs/
│   ├── SPECS.md         # ce document
│   ├── SKILLS.md        # skills d'agent retenus pour ce dépôt
│   └── tools/<outil>.md # spécification fonctionnelle de chaque outil
├── <outil>/             # un dossier par outil, ex. vm-cli/
│   ├── go.mod           # un module Go par outil
│   ├── main.go
│   ├── internal/...     # code non exporté
│   └── <manifeste>      # métadonnées de l'outil (format défini par le chantier setup-update)
├── setup-update.sh      # installeur/updater unique, découverte dynamique des outils
├── .github/
│   ├── workflows/       # CI (build, tests, lint, release)
│   ├── ISSUE_TEMPLATE/
│   └── pull_request_template.md
└── img/
```

Règles :

- **Un outil = un dossier racine = un module Go indépendant.** Les dépendances d'un outil ne doivent pas impacter les autres.
- Le code partagé entre outils (client `pvesh`, rendu terminal) pourra être extrait dans un module commun (`pkg/` ou `internal/` au niveau workspace) **seulement quand deux outils en ont réellement besoin**.
- Aucun binaire, artefact de build ou fichier généré n'est committé. Les binaires sont produits par la CI.

## 4. Contrat d'un outil

Tout outil du monorepo doit :

1. **Se construire** avec `go build` sans CGO (`CGO_ENABLED=0`) pour produire un binaire statique Linux.
2. **Exposer sa version** : `<commande> --version` affiche la version seule sur une ligne (ex. `1.2.0`), sans préfixe. C'est ce que lit `setup-update.sh` pour détecter une mise à jour. La version est injectée au build (`-ldflags "-X main.version=..."`) et non codée en dur.
3. **Déclarer ses métadonnées** (nom, commande installée, description courte, version) dans un manifeste lisible par `setup-update.sh` sans modifier le script. Le format exact et son emplacement sont fixés par le chantier de réécriture de `setup-update` ; ce document sera mis à jour en conséquence.
4. **Respecter les codes de sortie** : `0` succès, `1` erreur d'exécution (appel Proxmox en échec…), `2` ou `3` erreur d'usage (argument invalide). Les erreurs vont sur `stderr`.
5. **Ne jamais appeler `log.Fatal` / `os.Exit` hors de `main`** : les fonctions retournent des `error`, `main` décide du code de sortie.
6. **Fournir une aide** (`--help`) en anglais, cohérente avec la spec de l'outil dans `docs/tools/`.
7. **Être testable sans nœud Proxmox** : les appels à `pvesh` passent par une interface qu'on peut remplacer par un faux dans les tests.

## 5. Distribution et installation

### 5.1 Exigences sur `setup-update.sh`

- Script **bash uniquement** (plus de version Python ni de binaire PyInstaller).
- **Découverte dynamique** : la liste des outils est lue depuis GitHub (manifestes ou index) à l'exécution. Ajouter un outil au monorepo ne doit demander **aucune modification** du script.
- Pour chaque outil : afficher l'état (non installé / à jour / mise à jour disponible), proposer installer, mettre à jour, désinstaller.
- Installation dans `/usr/local/bin/<commande>` avec les droits `755`.
- **Vérifier l'intégrité** des binaires téléchargés (somme SHA-256 publiée à côté du binaire) avant de les installer.
- Échouer proprement (message clair, code de sortie non nul) si le réseau, GitHub ou `curl`/`wget` est indisponible.
- Utilisable de façon non interactive (ex. `setup-update.sh install vm-cli`, `setup-update.sh update --all`) en plus du menu.
- Passer `shellcheck` sans avertissement.

### 5.2 Source des binaires

Actuellement les binaires sont publiés sur une release GitHub fixe nommée `Download`. La cible (releases versionnées par outil, branche ou dépôt dédié aux binaires, ou build depuis les sources) est **à trancher par le chantier setup-update** et sera reportée ici. Contraintes quelle que soit l'option :

- une URL stable pour obtenir la dernière version de chaque outil ;
- les binaires produits par la CI, jamais à la main ;
- un historique des versions consultable.

## 6. Qualité et CI

| Vérification | Outil | Bloquant |
|---|---|---|
| Formatage Go | `gofmt -l` (aucun fichier listé) | oui |
| Analyse statique Go | `go vet`, `staticcheck` (ou `golangci-lint`) | oui |
| Tests Go | `go test -race ./...` dans chaque module | oui |
| Build | `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build` | oui |
| Script shell | `shellcheck setup-update.sh` | oui |
| Vulnérabilités | `govulncheck ./...` | non (avertissement) |

La mise en place des workflows GitHub Actions est traitée par un chantier dédié.

## 7. Conventions

- **Langue** : code, identifiants, messages de CLI et messages de commit en anglais. Documentation du dépôt (`docs/`, `AGENTS.md`) en français.
- **Go** : style idiomatique (`gofmt`, noms en `camelCase`/`PascalCase`, pas de `snake_case` comme `Get_Machines`), erreurs enveloppées avec `fmt.Errorf("...: %w", err)`, pas de variables globales mutables partagées entre goroutines.
- **Commits** : [Conventional Commits](https://www.conventionalcommits.org/) (`feat(vm-cli): ...`, `fix(setup-update): ...`, `docs: ...`). La portée est le nom de l'outil.
- **Versions** : SemVer par outil. Un tag Git par release d'outil, au format `<outil>/vX.Y.Z` (ex. `vm-cli/v1.1.0`).
- **Branches** : `main` toujours vert ; travail sur des branches `feat/…`, `fix/…`, fusion par PR.

## 8. Feuille de route

| Priorité | Élément | Chantier |
|---|---|---|
| P0 | Specs, `AGENTS.md`, skills | ce document |
| P0 | `setup-update.sh` réécrit en bash avec découverte dynamique | setup-update |
| P0 | CI GitHub Actions (build, test, lint, release) | setup-update / CI |
| P1 | ✅ Refactorisation de vm-cli et commandes manquantes (`destroy`/`delete`, `clone`, `backup`, `console`) | vm-cli |
| P1 | Suppression de `setup-update.py`, `build.py`, `build.json`, `__download/` | setup-update |
| P2 | ✅ Support des clusters multi-nœuds (`/cluster/resources`) | vm-cli |
| P2 | ✅ Sortie JSON (`--json`) pour `list`, `config` et `alloc` | vm-cli |
| P3 | ✅ Mode distant via l'API HTTP Proxmox (token API, `PVE_HOST`) | vm-cli |

## 9. Problèmes connus (état au 20/12/2026)

Relevés pendant la rédaction. Les points vm-cli sont corrigés dans vm-cli 2.0.0 (refonte autour de `internal/pve`).

- ~~`vm.Get_Machines` lance deux goroutines qui font `append` sur la même slice sans verrou : **data race**.~~ Corrigé.
- ~~Le tri de `vm list` compare des chaînes : `uptime` et `id` sont triés de façon lexicographique (`1000` < `200`).~~ Corrigé.
- ~~`vm config` fait des assertions de type sans vérification (`config["net0"].(string)`) : panique si un champ est absent.~~ Corrigé.
- ~~Le nœud est déduit de `os.Hostname()` : faux si le nom d'hôte ne correspond pas au nom du nœud, et ignore les autres nœuds d'un cluster.~~ Corrigé.
- ~~La version `1.0.0` est codée en dur dans `cli/main.go`.~~ Corrigé.
- ~~`go 1.19` dans `go.mod` : version de Go qui n'est plus supportée.~~ Corrigé.
- Le modèle de rapport de bug mentionne encore « Python Version ».
