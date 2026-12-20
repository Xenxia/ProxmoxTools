# Skills d'agent retenus pour ProxmoxTool

Sélection faite le 20/12/2026 dans le catalogue VoltAgent « Awesome Agent Skills » (1 404 skills), pour un monorepo Go de CLI Proxmox avec un installeur bash et une CI GitHub Actions.

> ⚠️ Le catalogue précise que ses skills ne sont **pas audités**. Lire le `SKILL.md` (et les scripts éventuels) de chaque skill avant de l'installer, surtout les skills `communauté`.

## Constat sur le catalogue

- **Go** : seulement 6 skills classés Go, dont un seul utile au dev (`eduardo-sl/go-agent-skills`). Les autres concernent le marketing (mal classés), Genkit ou Sentry.
- **Shell / Bash** : 17 des 18 skills sont des outils Google Workspace ; **aucun skill bash/shellcheck** exploitable.
- **Proxmox** : **aucun skill**. Les plus proches (VMware vCenter, OpenShift Virtualization) ne s'appliquent pas.
- **Releases Go** (GoReleaser, builds multi-arch) : aucun skill.

D'où un skill projet écrit pour ce dépôt : `.claude/skills/proxmox-pvesh/` (référence des endpoints `pvesh`).

## Sélection

### Essentiels (à installer)

| Skill | Source | Pourquoi pour ce dépôt | Quand |
|---|---|---|---|
| [eduardo-sl/go-agent-skills](https://github.com/eduardo-sl/go-agent-skills) | communauté | Revue de code Go, concurrence, tests et architecture : exactement les faiblesses actuelles de vm-cli (data race, `log.Fatal` partout, zéro test) | Tout travail sur du code Go |
| [obra/test-driven-development](https://github.com/obra/superpowers/blob/main/skills/test-driven-development/SKILL.md) | communauté | vm-cli n'a aucun test ; le refacto et les nouvelles commandes doivent partir de tests avec un faux client `pvesh` | Nouvelle commande, correction de bug |
| [obra/systematic-debugging](https://github.com/obra/superpowers/blob/main/skills/systematic-debugging/SKILL.md) | communauté | Bugs dépendant de l'environnement Proxmox qu'on ne peut pas reproduire localement : forcer l'enquête avant le correctif | Rapport de bug |
| [obra/verification-before-completion](https://github.com/obra/superpowers/blob/main/skills/verification-before-completion/SKILL.md) | communauté | Impose `gofmt`/`vet`/`test -race`/`shellcheck` avant de déclarer une tâche terminée | Fin de chaque tâche |
| [obra/writing-plans](https://github.com/obra/superpowers/blob/main/skills/writing-plans/SKILL.md) + [obra/executing-plans](https://github.com/obra/superpowers/blob/main/skills/executing-plans/SKILL.md) | communauté | Plan de refacto de vm-cli et réécriture de setup-update découpés en étapes vérifiables | Chantiers multi-fichiers |
| [openai/gh-fix-ci](https://officialskills.sh/openai/skills/gh-fix-ci) | officiel · OpenAI | Diagnostiquer et corriger les checks GitHub Actions en échec à partir des logs | CI rouge sur une PR |
| [trailofbits/insecure-defaults](https://officialskills.sh/trailofbits/skills/insecure-defaults) | officiel · Trail of Bits | `setup-update.sh` télécharge des binaires et les installe en root : vérifier HTTPS, sommes de contrôle, permissions, absence de secrets | Modif de l'installeur ou de la CI de release |

### Utiles (selon le besoin)

| Skill | Source | Pourquoi | Quand |
|---|---|---|---|
| [gfargo/tui-design-skill](https://github.com/gfargo/tui-design-skill) | communauté | vm-cli est une CLI avec tableaux, couleurs et spinners : cohérence et lisibilité des sorties | Changement d'affichage |
| [mattpocock/skills](https://github.com/mattpocock/skills) | communauté | Plans de refactorisation, architecture de codebase, garde-fous Git (n'installer que ces sous-skills) | Refacto de vm-cli |
| [fvadicamo/dev-agent-skills](https://github.com/fvadicamo/dev-agent-skills) | communauté | Commits Conventional Commits, PR et revues sur GitHub | Préparer une PR |
| [garrytan/careful](https://officialskills.sh/garrytan/skills/careful) | officiel · gstack | Alerte avant commandes destructrices ; utile si un agent travaille dans un shell qui a accès à un nœud Proxmox | Session sur un nœud |
| [garrytan/document-release](https://officialskills.sh/garrytan/skills/document-release) | officiel · gstack | Remettre `README.md` et `docs/tools/` en phase après une release | Après une release |
| [anthropics/skill-creator](https://officialskills.sh/anthropics/skills/skill-creator) | officiel · Anthropic | Faire évoluer le skill projet `proxmox-pvesh` ou en créer d'autres (ex. « ajouter un outil au monorepo ») | Au besoin |

### Écartés (et pourquoi)

| Skill | Raison |
|---|---|
| `firebase/developing-genkit-go`, `getsentry/sentry-go-sdk` | Go, mais IA Genkit / télémétrie Sentry : hors sujet pour une CLI locale |
| `mvanhorn/printing-press` | Génère des CLI Go depuis une spec OpenAPI ; Proxmox n'en publie pas d'officielle et les outils passent par `pvesh` |
| `vmware-skills/VMware-AIops`, `redhat/openshift-virtualization` | Autres hyperviseurs |
| `samvallad33/vestige-guardrails` | Recoupe `garrytan/careful` et ajoute une mémoire inter-sessions non nécessaire |
| `garrytan/ship`, `land-and-deploy`, `qa`, `browse` | Pensés pour des applis web déployées, pas pour une CLI |
| `hashicorp/*`, `antonbabenko/terraform-skill` | Terraform, hors périmètre |
| `obra/subagent-driven-development`, `dispatching-parallel-agents` | Surdimensionné pour un dépôt de cette taille |

## Installation

Pour Claude Code, un skill s'installe en copiant son dossier (celui qui contient `SKILL.md`) dans :

- `.claude/skills/<nom>/` du dépôt pour le partager avec tous les contributeurs ;
- ou `~/.claude/skills/<nom>/` pour un usage personnel.

Exemple :

```bash
git clone --depth 1 https://github.com/obra/superpowers /tmp/superpowers
# relire /tmp/superpowers/skills/test-driven-development/SKILL.md avant de copier
cp -r /tmp/superpowers/skills/test-driven-development .claude/skills/
```

Recommandation : committer dans `.claude/skills/` uniquement les skills essentiels relus, et garder les « utiles » en installation personnelle.
