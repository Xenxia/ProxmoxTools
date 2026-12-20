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

Every tool is a Debian package published in a signed APT repository
(GitHub Pages: https://xenxia.github.io/ProxmoxTool). On the Proxmox host, as root:

```bash
bash <(curl -fsSL https://xenxia.github.io/ProxmoxTool/setup-update.sh) setup
setup-update            # interactive menu
setup-update list       # status of every tool in the repository
setup-update install vm-cli
setup-update update     # update every installed tool
```

`setup` adds the repository key (`/etc/apt/keyrings/proxmoxtool.gpg`) and the
source (`/etc/apt/sources.list.d/proxmoxtool.sources`), then installs the
`setup-update` package itself. After that plain `apt` works too
(`apt install vm-cli`, `apt upgrade`).

## Adding a tool

1. Create a folder at the repository root.
2. Describe the package in `<tool>/nfpm.yaml` ([nfpm format](https://nfpm.goreleaser.com/configuration/)):
   name, version, description, dependencies, and the files to install from `build/`.
   Copy `vm-cli/nfpm.yaml`. Use `arch: ${GOARCH}` for a binary, `arch: all` for a script.
3. How it is built:
   - Go module: built automatically. `tool.conf` sets `MAIN`, `BIN` (file name in
     `build/`) and `VERSION_VAR` (Go variable that receives the package version).
   - Anything else: a `build.sh` that writes into `$BUILD_DIR` (see `setup-update/build.sh`).
4. Merge into `main`: the CI builds the `.deb`, publishes the repository and
   `setup-update` lists it. Bump `version` in `nfpm.yaml` to ship an update.

Build locally: `scripts/build-packages.sh` (needs `nfpm` and `apt-utils`, output in `dist/`).

## Repository setup (once)

- Settings > Pages > Source: **GitHub Actions**.
- Settings > Secrets and variables > Actions: secret `APT_GPG_PRIVATE_KEY`, an
  armored private key without passphrase used to sign the repository:

  ```bash
  gpg --batch --passphrase '' --quick-gen-key "ProxmoxTool APT <you@example.com>" ed25519 sign never
  gpg --armor --export-secret-keys "ProxmoxTool APT" > apt-key.asc   # paste into the secret, then delete the file
  ```

## [Wiki](https://github.com/Xenxia/ProxmoxTool/wiki)

## TODO

- [x] : Create an install/update script
- [x] : Create binary
- [x] : Redo the install/update script



