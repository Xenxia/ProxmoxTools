# vm-cli — spécification fonctionnelle

> Commande installée : `vm` · Module Go : `vm-cli/` · Statut : v3.3.0

## Objectif

Regrouper derrière une seule commande `vm` les opérations courantes sur les VM QEMU (`qm`) et les conteneurs LXC (`pct`), ainsi que les sauvegardes (`vzdump`) et leur restauration (`qmrestore`, `pct restore`), sans avoir à savoir si un identifiant correspond à une VM ou à un conteneur.

## Concepts

- **Invité** : une VM QEMU (`VM`) ou un conteneur LXC (`CT`), identifié par son `vmid` (unique dans le cluster).
- **Sélecteur** : arguments qui désignent un ou plusieurs invités, combinables :
  - `100` : un invité ;
  - `100.101` ou `100,101` ou `100 101` : plusieurs invités (`.` gardé pour la compatibilité) ;
  - `100-110` : une plage (seuls les VMID existants) ;
  - un nom d'invité (erreur s'il est ambigu) ;
  - `all` : tous les invités du cluster.
- **Nœud** : lu depuis Proxmox pour chaque invité (`/cluster/resources`). Tous les nœuds d'un cluster sont vus.
- **Transport** :
  - par défaut `pvesh`, sur un nœud, en root ;
  - l'API REST avec un token dès que `PVE_HOST` est défini (`PVE_TOKEN_ID`, `PVE_TOKEN_SECRET`, `PVE_INSECURE`), depuis n'importe quelle machine.
- **Tâche** : chaque action lance une tâche Proxmox (UPID) dont `vm` attend la fin. L'erreur affichée est celle de Proxmox, avec les dernières lignes du journal de la tâche.

Les options peuvent être placées avant ou après les VMID (`vm destroy 101 --yes`).

## Commandes

| Commande | Description |
|---|---|
| `vm list` (alias `ls`) | Tableau des invités : VMID, statut, type, nom, nœud (si cluster), uptime, CPU, mémoire |
| `vm alloc [sélecteur]` | vCPU, RAM et disque alloués, comparés à la capacité des nœuds et des stockages, ou détaillés par invité |
| `vm config show <vmid>` | Configuration groupée par section |
| `vm config set <vmid> <clé>=<valeur>...` | Modifie des paramètres |
| `vm config add <vmid> <périphérique>=<valeur>...` | Ajoute un disque, une carte réseau ou un autre périphérique |
| `vm config delete <vmid> <clé>...` (alias `rm`) | Retire des paramètres ou des périphériques |
| `vm start <sélecteur>` | Démarre les invités arrêtés |
| `vm start all --atboot` | Démarre seulement les invités dont l'option « Start at boot » est activée |
| `vm stop <sélecteur>` | Arrêt propre (`shutdown`) ; `--force` tue après le délai, `--kill` arrête tout de suite |
| `vm reboot <sélecteur>` | Redémarre les invités en marche |
| `vm clone <vmid> [newid]` | Clone un invité |
| `vm backup <sélecteur>` | Sauvegarde `vzdump` |
| `vm backup ls [sélecteur]`, `vm restore ls [sélecteur]` (alias `show`, `list`) | Sauvegardes disponibles et leur stockage |
| `vm restore <vmid> [sauvegarde]` | Restaure une VM (`qmrestore`) ou un conteneur (`pct restore`) |
| `vm destroy <sélecteur>` (alias `delete`, `rm`) | Supprime des invités arrêtés |
| `vm console <vmid>` | Console d'un conteneur ou terminal série d'une VM |

Code de sortie : `0` si tout a réussi, `1` si au moins une action a échoué, `2` pour une erreur d'usage (VMID inconnu, option invalide).

### `vm list`

Options : `--sort, -s <id|status|type|name|node|uptime|cpu|mem>` (défaut `id`), `--reverse, -r`, `--status <état>`, `--type <vm|ct>`, `--node, -n <nœud>`, `--json`.

- Tri typé (numérique pour `id`, `uptime`, `cpu`, `mem`), égalités départagées par VMID.
- Statut en couleur (vert `running`, rouge `stopped`, cyan `template`), verrou affiché à côté. Couleurs désactivées si `NO_COLOR` est défini, avec `--no-color`, ou si la sortie n'est pas un terminal.

### `vm alloc`

Options : `--guests, -g` (détail par invité), `--running` (seulement les invités en marche), `--pool <pool>` (un pool de ressources), `--node, -n <nœud>`, `--json`.

- Par nœud : nombre d'invités, vCPU alloués / threads du nœud, RAM allouée / RAM du nœud, disque alloué / taille des stockages du nœud qui acceptent des disques d'invités (`images` ou `rootdir`). Une ligne Total quand il y a plusieurs nœuds.
- Par invité : `--guests` garde le tableau des nœuds et affiche dessous celui des invités, à la place des stockages ; un sélecteur seul (`vm alloc 100 web`) n'affiche que les invités choisis. Le tableau des invités donne les vCPU, la RAM, le disque et les stockages de chaque invité, puis une ligne Total. Les pourcentages sont la part des threads et de la RAM du nœud de l'invité. Les filtres `--running`, `--pool` et `--node` s'appliquent aussi.
- `--json` ajoute alors un tableau `guests`, avec chaque disque (`key`, `storage`, `size`). Avec un sélecteur, les totaux par nœud et par stockage ne comptent que les invités choisis.
- Un invité dont la config est illisible affiche `?` pour le disque (`"disks": null` en JSON) et un avertissement.
- Par stockage : alloué, utilisé, total. Un stockage partagé est compté une seule fois.
- Le disque alloué vient de la config de chaque invité (`size=` des disques). Les CD-ROM, les bind mounts et les volumes `unused` sont exclus.
- Les templates comptent pour le disque, pas pour les vCPU ni la RAM.
- Pourcentage en jaune au-delà de 80 %, en rouge au-delà de 100 % (sur-allocation).

### `vm config show <vmid>`

Options : `--current` (valeurs en cours, sans les modifications en attente), `--snapshot <nom>`, `--json` (configuration brute).

Sections : Général, CPU / Mémoire, Boot, Disques, Réseau, Périphériques, Autre. Mémoire affichée en MiB et GiB ; `digest`, `meta`, `vmgenid` et `smbios1` masqués.

`vm config <vmid>` (affichage jusqu'à la v2) est une erreur d'usage qui indique `vm config show`.

### `vm config set | add | delete <vmid>`

Un seul invité à la fois. Les paramètres sont ceux de `qm.conf(5)` et `pct.conf(5)`, décrits dans `internal/cli/params.go` et listés par `vm config set --help`. Un paramètre inconnu, ou réservé à l'autre type d'invité, est une erreur d'usage et rien n'est modifié. Les valeurs sont vérifiées par Proxmox, selon la version du nœud.

- `set <clé>=<valeur>` remplace toute la valeur ; `set <clé>.<option>=<valeur>` ne change qu'une option (`net0.tag=20` garde l'adresse MAC et le bridge).
- `set <disque>.size=50G` ou `+10G` agrandit le disque (`/resize`) ; Proxmox refuse de le réduire.
- `set sshkeys="$(cat id.pub)"` : les clés sont encodées pour l'API.
- `add <périphérique>=<valeur>` prend le premier numéro libre ; `add net2=...` impose le numéro et refuse de remplacer l'existant. Pour un CT, `name=ethN` est ajouté à une carte réseau sans nom.
- `delete <clé>` remet la valeur par défaut ; `delete <clé>.<option>` retire une seule option. Un disque retiré est détaché et devient `unusedN`.
- `delete unusedN` efface les données du disque : demande confirmation, sauf `--yes` (obligatoire sans terminal).
- `lock`, `template`, `unprivileged` et les champs internes ne sont pas modifiables.
- Invité en marche : les changements qui attendent un arrêt puis un démarrage sont signalés (`/pending`).
- Le `digest` de la configuration lue est envoyé : Proxmox refuse la modification si elle a changé entre-temps.
- Option `--timeout` (défaut `10m`).

### `vm start | stop | reboot <sélecteur>`

1. Le sélecteur est résolu en liste d'invités ; un VMID ou un nom inconnu est une erreur d'usage.
2. Les invités déjà dans l'état visé sont ignorés avec un message (templates compris pour `start`).
3. Les actions tournent en parallèle (`--parallel, -p <n>`, 0 = toutes), une ligne de progression par invité.
4. Chaque ligne attend la fin de la tâche Proxmox.

Options : `stop --force, -f` (`forceStop=1`), `stop --kill, -k` (`status/stop`), `stop|reboot --timeout <durée>` (défaut `3m`).

`start all --atboot` ne démarre que les invités dont l'option « Start at boot » (`onboot`) est activée :

- refusé sans `all` (erreur d'usage) ;
- l'option est lue dans la configuration de chaque invité arrêté ; les autres invités sont ignorés avec un message ;
- une configuration illisible met l'invité en échec sans le démarrer, les autres continuent ;
- l'ordre et les délais de démarrage (`startup`) ne sont pas appliqués.

### `vm clone <vmid> [newid]`

- Sans `newid`, prend le prochain VMID libre (`/cluster/nextid`) ; un `newid` déjà utilisé est refusé.
- Options : `--name` (devient `hostname` pour un CT), `--description`, `--full`, `--storage`, `--target <nœud>`, `--pool`, `--snapshot`, `--format <raw|qcow2|vmdk>` (VM seulement), `--bwlimit`, `--timeout` (défaut `1h`).

### `vm backup <sélecteur>`

- Options : `--storage, -s`, `--mode, -m <snapshot|suspend|stop>`, `--compress, -c <0|gzip|lzo|zstd>`, `--notes <modèle>`, `--protected`, `--bwlimit`, `--dumpdir`, `--parallel, -p` (défaut 1), `--yes, -y`, `--timeout` (défaut `6h`).
- Une option non fournie garde la valeur du nœud (`/etc/vzdump.conf`).
- En mode `stop`, demande confirmation si des invités sont en marche, sauf `--yes`.
- Avec plusieurs invités, les templates sont ignorés.

### `vm backup ls` et `vm restore ls`

La même commande aux deux endroits. Options : `--storage, -s`, `--node, -n` (ce que ce nœud peut lire), `--type <vm|ct>`, `--json`.

- Lit tous les stockages qui acceptent le contenu `backup`, y compris Proxmox Backup Server. Un stockage partagé n'est lu qu'une fois.
- Colonnes : VMID, type, nom (`(deleted)` si l'invité n'existe plus), date, taille, stockage, nœud (si cluster), volume, notes. Tri par VMID puis de la plus récente à la plus ancienne.
- Le sélecteur accepte le VMID d'un invité supprimé.
- Un stockage illisible ou un nœud hors ligne donne un avertissement sur la sortie d'erreur, sans masquer le reste.

### `vm restore <vmid> [sauvegarde] [<clé>=<valeur>...]`

Regroupe `qmrestore` et `pct restore`. Le type est déduit de la sauvegarde.

- `<vmid>` est l'invité à créer ou à écraser.
- `[sauvegarde]` : un volume donné par `vm restore ls`, son nom de fichier, un chemin absolu sur le nœud, ou `-` pour l'entrée standard. Sans elle, la plus récente de `<vmid>`, ou de `--from <vmid>`.
- Invité existant : refusé s'il est en marche ou d'un autre type ; sinon il faut retaper le VMID, ou `--force` (obligatoire sans terminal). Ses disques actuels sont perdus.
- Nœud : celui de l'invité existant ; sinon `--node`, le nœud local s'il lit la sauvegarde, ou le premier qui la lit.
- Stockage : il doit être actif sur le nœud et accepter les disques du type d'invité (contenu `images` ou `vm-vol` pour une VM, `rootdir` ou `ct-vol` pour un CT), sinon rien n'est lancé.
  - Avec `--storage`, un stockage incompatible est une erreur qui liste ceux qui conviennent.
  - Sans `--storage`, le stockage d'origine est lu dans la sauvegarde (`extractconfig`). Pour un CT, c'est celui de `rootfs`, et il reçoit tous les disques.
  - S'il ne convient pas ou n'est pas lisible, `vm` demande lequel utiliser, avec l'espace libre de chacun. Le seul possible est pris d'office. Sans terminal, `--storage` est obligatoire s'il y en a plusieurs.
  - VM lue sur l'entrée standard sans `--storage` : pas de vérification, la sauvegarde n'est pas lisible à l'avance.
- Le stockage choisi est affiché dans la confirmation et sur la ligne de progression.
- `<clé>=<valeur>` remplace un paramètre de la configuration sauvegardée (mêmes clés que `vm config set`). Les disques d'une VM ne sont pas remplaçables. Pour un CT, `rootfs=` et `mpN=` le sont (`rootfs` est alors obligatoire), ainsi que `unprivileged=`.
- Entrée standard : l'API ne la lit pas, `vm` lance donc `qmrestore` ou `pct` sur le nœud local. `--type` est obligatoire, `rootfs=` aussi pour un CT, et la configuration d'une VM n'est pas modifiable.

| Option | VM | CT | Rôle |
|---|---|---|---|
| `--storage, -s` | oui | oui | Stockage des disques (défaut : celui d'origine) |
| `--force, -f` (alias `--yes, -y`) | oui | oui | Écrase l'invité existant sans demander |
| `--unique, -u` | oui | oui | Nouvelles adresses MAC |
| `--start` | oui | oui | Démarre après la restauration |
| `--pool` | oui | oui | Ajoute l'invité à un pool |
| `--bwlimit` | oui | oui | Limite en KiB/s, `0` = aucune |
| `--ha-managed` | oui | oui | Ajoute l'invité à la HA (versions récentes de Proxmox) |
| `--allow-identity-mismatch` | oui | oui | Écrase un invité dont l'uid n'est pas celui de la sauvegarde (versions récentes) |
| `--live-restore` | oui | non | Démarre tout de suite et restaure en arrière-plan (PBS) |
| `--ignore-unpack-errors` | non | oui | Ignore les erreurs d'extraction |
| `--password` | non | oui | Nouveau mot de passe root |
| `--ssh-public-keys <fichier>` | non | oui | Clés SSH de root |
| `--timeout` | oui | oui | Attente maximale (défaut `6h`) |

### `vm destroy <sélecteur>`

- Refuse `all` et les invités en marche.
- Demande de retaper chaque VMID, sauf `--yes` ; sans terminal, `--yes` est obligatoire.
- Options : `--purge` (retire aussi des jobs de sauvegarde, réplication, HA), `--unreferenced-disks`, `--timeout` (défaut `10m`).
- Les suppressions se font une par une.

### `vm console <vmid>`

Seulement avec `pvesh`, sur le nœud de l'invité, invité en marche. CT : `pct console`. VM : `qm terminal` (port série requis). Sortie : `Ctrl+a q`.

## Exigences non fonctionnelles

- Aucun `log.Fatal` ni `os.Exit` hors de `main` ; les erreurs remontent jusqu'à `cli.Run`.
- Le transport est une interface (`pve.Backend`) ; les tests utilisent un faux backend et un faux serveur HTTP Proxmox.
- Réponses JSON décodées dans des structs typées.
- Aucun état global mutable partagé entre goroutines.
- La version affichée par `vm --version` est injectée au build depuis `nfpm.yaml`.
- Compile pour Linux, Windows et macOS (affichage sans mode raw du terminal).
