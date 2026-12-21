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
(GitHub Pages: https://xenxia.github.io/ProxmoxTools). On the Proxmox host, as root:

```bash
bash <(curl -fsSL https://xenxia.github.io/ProxmoxTools/setup-update.sh) setup
setup-update            # interactive menu
setup-update list       # status of every tool in the repository
setup-update install vm-cli
setup-update update     # update every installed tool
```

`setup` adds the repository key (`/etc/apt/keyrings/proxmoxtool.gpg`) and the
source (`/etc/apt/sources.list.d/proxmoxtool.sources`), then installs the
`setup-update` package itself. After that plain `apt` works too
(`apt install vm-cli`, `apt upgrade`).

## [Wiki](https://github.com/Xenxia/ProxmoxTools/wiki)

## TODO

- [x] : Create an install/update script
- [x] : Create binary
- [x] : Redo the install/update script



