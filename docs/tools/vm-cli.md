# vm-cli — spécification fonctionnelle

> Commande installée : `vm` · Module Go : `vm-cli/` · Statut : v1.0.0 (partielle)

## Objectif

Regrouper derrière une seule commande `vm` les opérations courantes sur les VM QEMU (`qm`) et les conteneurs LXC (`pct`), ainsi que les sauvegardes (`vzdump`), sans avoir à savoir si un identifiant correspond à une VM ou à un conteneur.

## Concepts

- **Machine** : une VM QEMU (`QM`) ou un conteneur LXC (`LXC`), identifiée par son `vmid` (unique dans le cluster).
- **Sélecteur** : argument qui désigne une ou plusieurs machines :
  - `100` : une machine ;
  - `100.101.105` : plusieurs machines (séparateur `.`) ;
  - `all` : toutes les machines du nœud.
  Évolution souhaitée : accepter aussi `100,101` et des plages `100-110`, en gardant `.` pour la compatibilité.
- **Nœud** : aujourd'hui, le nœud local déduit du nom d'hôte. Cible : nom du nœud lu depuis Proxmox, option `--node` pour en viser un autre du cluster.

Toutes les interactions avec Proxmox passent par `pvesh` (API locale, sortie JSON).

## Commandes

| Commande | Statut | Description |
|---|---|---|
| `vm list` | ✅ implémentée | Tableau des machines : VMID, statut, type, nom, uptime |
| `vm config <vmid>` | ⚠️ brouillon | Affiche la configuration (sortie brute `%#v`, à formater) |
| `vm start <sélecteur>` | ✅ implémentée | Démarre les machines arrêtées, une ligne de progression par machine |
| `vm stop <sélecteur> [-f]` | ✅ implémentée | Arrêt propre (`shutdown`), `--force` force l'arrêt après le délai |
| `vm reboot <sélecteur>` | ✅ implémentée | Redémarre les machines en marche |
| `vm delete <vmid>` | ❌ à faire | Supprime une machine |
| `vm clone <vmid> <newid>` | ❌ à faire | Clone une machine |
| `vm backup <sélecteur>` | ❌ à faire | Lance une sauvegarde `vzdump` |

### `vm list`

Options : `--sort, -s <id|status|type|name|uptime>` (défaut `id`), `--reverse, -r`.

Attendu :

- Tri numérique pour `id` et `uptime` (aujourd'hui tri de chaînes).
- Statut en couleur (vert `running`, rouge `stopped`), désactivée si `NO_COLOR` est défini ou si la sortie n'est pas un terminal.
- Cible : `--output json` pour une sortie exploitable par script.

### `vm config <vmid>`

Attendu : affichage lisible (clé / valeur) des champs principaux (nom, cœurs, mémoire, réseau, OS, disques), avec gestion des champs absents. Option `--current` pour la config courante sans les modifications en attente (`pvesh get .../config --current`). Cible : `--output json`.

### `vm start | stop | reboot <sélecteur>`

Comportement commun :

1. Résoudre le sélecteur en liste de machines ; erreur claire si un `vmid` n'existe pas.
2. Ignorer (avec message) les machines déjà dans l'état visé.
3. Lancer les actions en parallèle, avec une ligne de progression par machine (spinner puis ✓ / ✗).
4. Attendre la fin de la **tâche Proxmox** (UPID renvoyé par `pvesh create`) plutôt que de sonder le statut un nombre fixe de fois.
5. Code de sortie non nul si au moins une machine a échoué.

Délais actuels : start QEMU `timeout 10`, shutdown QEMU `30 s` / LXC `10 s`, reboot QEMU `30 s` / LXC `10 s`. Cible : option `--timeout`.

`stop` : `--force, -f` passe `forcestop=1`.

### `vm delete <vmid>` (à faire)

- Demande une confirmation interactive (taper le `vmid`), sauf `--yes`.
- Refuse une machine en marche sauf `--force` (arrêt puis suppression).
- Option `--purge` : retire aussi la machine des jobs de sauvegarde et de réplication.
- API : `pvesh delete /nodes/<node>/<qemu|lxc>/<vmid>`.

### `vm clone <vmid> <newid>` (à faire)

- `newid` facultatif : prend `pvesh get /cluster/nextid` par défaut.
- Options : `--name`, `--full` (clone complet plutôt que lié, QEMU), `--storage`, `--target <node>`.
- API : `pvesh create /nodes/<node>/<qemu|lxc>/<vmid>/clone --newid <newid> ...`.

### `vm backup <sélecteur>` (à faire)

- Options : `--storage`, `--mode <snapshot|suspend|stop>` (défaut `snapshot`), `--compress <zstd|gzip|lzo|0>` (défaut `zstd`).
- Sous-commande `vm backup list <vmid>` pour lister les sauvegardes existantes (cible).
- API : `pvesh create /nodes/<node>/vzdump --vmid <ids> ...`.

## Exigences non fonctionnelles

- Aucun `log.Fatal` hors de `main` ; erreurs remontées et affichées proprement.
- Le client `pvesh` est une interface : les tests unitaires utilisent un faux client avec des réponses JSON enregistrées.
- Réponses JSON décodées dans des structs typées (pas de `map[string]interface{}` + assertions non vérifiées).
- Aucun état global mutable partagé entre goroutines (`sync.WaitGroup` global, slices partagées).
- La version affichée par `vm --version` est injectée au build.
