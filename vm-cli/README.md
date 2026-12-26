# vm-cli

`vm` drives Proxmox VMs (qm) and containers (pct) with one command, on one node or a whole cluster.

## Commands

| Command | What it does |
| --- | --- |
| `vm list [--sort uptime -r] [--status running] [--type ct] [--node pve1] [--json]` | List guests of the cluster |
| `vm alloc [--running] [--pool p] [--node n] [--json]` | Allocated vCPU, RAM and disk per node against its capacity, and per storage |
| `vm alloc --guests` | The nodes, then the vCPU, RAM, disk and storages of each guest |
| `vm alloc <vmid>...` | The same guest table, only for these guests |
| `vm config show <vmid> [--current] [--snapshot s] [--json]` | Configuration grouped by section |
| `vm config set <vmid> <key>=<value>...` | Change parameters; `net0.tag=20` changes one option, `scsi0.size=+10G` grows a disk |
| `vm config add <vmid> <device>=<value>...` | Add a disk, network card, ... on the first free number: `scsi=local-lvm:32` |
| `vm config delete <vmid> <key>... [--yes]` | Remove parameters or devices; deleting `unusedN` erases the disk |
| `vm start <vmid>...` | Start |
| `vm start all --atboot` | Start only the guests whose "Start at boot" option (`onboot`) is on |
| `vm stop <vmid>... [--force] [--kill] [--timeout 3m]` | Clean shutdown; `--force` kills after the timeout, `--kill` stops at once |
| `vm reboot <vmid>...` | Reboot running guests |
| `vm clone <vmid> [newid] [--name] [--full] [--storage] [--target] ...` | Clone; without `newid` the next free VMID is used |
| `vm backup <vmid>... [--storage] [--mode snapshot] [--compress zstd] [--notes]` | vzdump; unset options keep `/etc/vzdump.conf` |
| `vm backup ls [vmid...] [--storage] [--node] [--type vm] [--json]` (aliases `show`, `list`) | Available backups and the storage they are on; same as `vm restore ls` |
| `vm restore <vmid> [backup] [--from id] [--storage] [--unique] [--start] ... [key=value...]` | qmrestore and `pct restore`; without `backup`, the latest one. Asks for a storage when the original one cannot be used. Overwriting a guest asks to type its VMID, or `--force` |
| `vm destroy <vmid>... [--purge] [--yes]` (aliases `delete`, `rm`) | Delete stopped guests, after typing each VMID; `all` is refused |
| `vm console <vmid>` | `pct console` / `qm terminal`, on the guest's node only |

`<vmid>` accepts `100`, `100.101`, `100,101`, `100-105`, a guest name, or `all`.
Flags can go before or after the VMIDs.
`vm config set --help` lists every parameter, with its values and whether it applies to VMs or containers.

## Where it runs

- **On a Proxmox node (default)**: uses `pvesh`, needs root. Nothing to configure.
- **From any machine**: set an API token and `vm` uses the REST API.

```sh
export PVE_HOST=pve1.lan            # host[:port], port 8006 by default
export PVE_TOKEN_ID='root@pam!vm'   # Datacenter > Permissions > API Tokens
export PVE_TOKEN_SECRET=xxxxxxxx-xxxx-xxxx-xxxx-xxxxxxxxxxxx
export PVE_INSECURE=1               # only for a self-signed certificate
vm list
```

Only `console` and a restore from stdin (`vm restore 120 -`) need the node itself.

## Code layout

```
main.go                 entry point
internal/pve/           Proxmox API: Backend (pvesh | HTTP), guests, tasks, vzdump, restore
internal/selector/      "100.101", "100-105", names, all -> guests
internal/ui/            progress lines, colors, table, prompts
internal/cli/           one file per command
```

Every action starts a Proxmox task and waits for its real result (`/tasks/{upid}/status`),
so errors shown are the ones Proxmox reports.

## Develop

```sh
go vet ./... && go test -race ./...
go build -ldflags "-X vm-cli/internal/cli.Version=2.0.0" -o vm .
```

The tests in `internal/cli` run every command against a fake Proxmox API, no node needed.
