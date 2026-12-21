# AGENTS.md — ProxmoxTool

Guide pour les agents de code (Claude Code, Codex, Copilot…) qui travaillent sur ce dépôt. `CLAUDE.md` renvoie ici.

## Le projet en bref

Monorepo d'outils CLI **en Go** pour administrer **Proxmox VE** depuis le shell d'un nœud. Chaque outil est un binaire statique Linux installé dans `/usr/local/bin` par `setup-update.sh`.

Outils actuels :

| Dossier | Commande | Rôle | Spec |
|---|---|---|---|
| `vm-cli/` | `vm` | Lister, démarrer, arrêter, redémarrer VM et conteneurs | `docs/tools/vm-cli.md` |
| `setup-update.sh` | — | Installer / mettre à jour les outils | `docs/SPECS.md` §5 |

Lire **`docs/SPECS.md`** avant tout changement d'architecture, de distribution ou de conventions.

## Commandes utiles

À lancer depuis le dossier de l'outil (ex. `cd vm-cli`) :

```bash
gofmt -l .                                   # doit ne rien afficher
go vet ./...
go test -race ./...
GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -o bin/vm .
```

Script d'installation :

```bash
shellcheck setup-update.sh
bash -n setup-update.sh
```

Les outils ciblent Linux : sous Windows ou macOS, toujours préfixer `go build` / `go vet` par `GOOS=linux`.

## Règles

### Faire

- Garder **un outil = un dossier = un module Go** (`go.mod` propre à l'outil).
- Faire passer tous les appels Proxmox par une **interface** (client `pvesh`) pour pouvoir les remplacer par un faux dans les tests.
- Décoder le JSON de `pvesh` dans des **structs typées**.
- Retourner des `error` enveloppées (`fmt.Errorf("start %s: %w", vmid, err)`) ; seul `main` choisit le code de sortie.
- Écrire un test pour chaque bug corrigé et chaque commande ajoutée (réponses `pvesh` enregistrées dans `testdata/`).
- Mettre à jour la spec de l'outil dans `docs/tools/` quand une commande, une option ou un comportement change.
- Messages de CLI, identifiants et commits **en anglais** ; documentation du dépôt **en français**.
- Commits au format Conventional Commits, portée = outil : `feat(vm-cli): add clone command`.

### Ne pas faire

- **Ne jamais exécuter `pvesh`, `qm`, `pct`, `vzdump` ni un binaire de ce dépôt contre un vrai nœud Proxmox** sans demande explicite de l'utilisateur : ces commandes arrêtent ou suppriment de vraies machines. `vm stop all` arrête tout le nœud.
- Pas de `log.Fatal`, `os.Exit` ou `panic` hors de `main`.
- Pas d'état global mutable partagé entre goroutines ; lancer les tests avec `-race`.
- Ne pas committer de binaire, d'artefact de build ni de secret (tokens API Proxmox, mots de passe).
- Ne pas coder en dur la liste des outils dans `setup-update.sh` : elle est découverte dynamiquement.
- Ne pas coder la version en dur dans le code Go : elle est injectée au build par `-ldflags`.
- Ne pas réintroduire Python (`setup-update.py`, `build.py` sont obsolètes et voués à disparaître).

## Ajouter un nouvel outil

1. Créer `<outil>/` avec son `go.mod` (`module github.com/Xenxia/ProxmoxTools/<outil>`), et l'ajouter à `go.work`.
2. Respecter le contrat d'outil de `docs/SPECS.md` §4 (version, codes de sortie, `--help`, testabilité).
3. Ajouter le manifeste de l'outil (format défini dans `docs/SPECS.md` §4, point 3) pour que `setup-update.sh` le découvre.
4. Écrire `docs/tools/<outil>.md` et ajouter une ligne dans le tableau ci-dessus et dans le `README.md`.
5. Vérifier que la CI construit et teste le nouveau module.

## Tester sans Proxmox

- Tests unitaires : faux client `pvesh` qui renvoie le contenu de fichiers `testdata/*.json`.
- Pour capturer de vraies réponses, demander à l'utilisateur de lancer sur son nœud, par exemple :
  `pvesh get /nodes/$(hostname)/qemu --output-format json > testdata/qemu_list.json`
  et anonymiser les noms avant de committer.
- Tests d'intégration éventuels : uniquement sur un nœud de test dédié, derrière un build tag `integration`, jamais en CI publique.

## Repères Proxmox

La référence des endpoints `pvesh` utilisés (et à utiliser) est dans le skill projet `.claude/skills/proxmox-pvesh/SKILL.md`.

## Skills recommandés

Voir `docs/SKILLS.md` pour la liste des skills d'agent retenus pour ce dépôt et quand les utiliser.
