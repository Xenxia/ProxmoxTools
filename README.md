<div align="center">


# ProxMoxTools

</div>

## ProxmoxTools is a list of small utilities for proxmox


<details>
<summary><strong>vm cli : Application to merge the 'qm', 'pct', 'backup' commands from proxmox</strong></summary>

<br/>

![proxmox](https://img.shields.io/static/v1?label=Proxmox&message=v7.x%5E&color=5c5c5c&labelColor=E57000&style=flat-square&logo=proxmox&logoColor=000000)

<img src="https://github.com/Xenxia/ProxmoxTools/blob/main/img/vm-list.gif?raw=true" alt="" />


</details>

## Installation

On the Proxmox host, as root:

```bash
bash <(curl -fsSL https://raw.githubusercontent.com/Xenxia/ProxmoxTool/dist/setup-update.sh) install setup-update
setup-update            # interactive menu
setup-update list       # status of every tool
setup-update install vm-cli
setup-update update     # update everything that is installed
```

`setup-update` reads the tool list from `index.tsv` on the `dist` branch, which
the CI rebuilds on every push to `main`. Binaries are checked against `SHA256SUMS`
before being installed in `/usr/local/bin` (amd64 and arm64).

## Adding a tool

1. Create a folder at the repository root with a Go module.
2. Add a `tool.conf` in it (copy `vm-cli/tool.conf`): `NAME`, `CMD`, `VERSION`,
   `DESCRIPTION`, `MAIN`, and optionally `VERSION_VAR`, the Go variable that
   receives `VERSION` at build time.
3. The tool must print its version on `<cmd> --version`.
4. Merge into `main`: the CI builds it and `setup-update` offers it. Nothing to
   edit in `setup-update.sh`. Bump `VERSION` to ship an update.

Build locally: `scripts/build-tools.sh` (output in `dist/`).

## [Wiki](https://github.com/Xenxia/ProxmoxTool/wiki)

## TODO

- [x] : Create an install/update script
- [x] : Create binary
- [x] : Redo the install/update script



