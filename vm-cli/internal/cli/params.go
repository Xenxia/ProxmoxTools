package cli

import (
	"fmt"
	"strconv"
	"strings"

	"vm-cli/internal/pve"
)

// Param describes a configuration parameter of the Proxmox API.
// Source: qm.conf(5) and pct.conf(5), generated from the schemas in
// PVE/QemuServer.pm and PVE/LXC/Config.pm. Values are checked by Proxmox, so
// the accepted ones always match the version of the node.
type Param struct {
	Name string
	// Type is the guest type, "" for both.
	Type pve.GuestType
	// Count is the number of indexes (net0..net31), 0 for a plain parameter.
	Count int
	// Default is the sub-option that may be written without its name.
	Default string
	Syntax  string
	Help    string
	// ReadOnly tells why the parameter cannot be changed here.
	ReadOnly string
}

const (
	flag     = "0|1"
	diskOpts = "[,cache=none|writethrough|writeback|unsafe|directsync][,discard=on][,backup=0|1][,replicate=0|1][,format=raw|qcow2|vmdk][,aio=native|threads|io_uring][,mbps_rd=N][,mbps_wr=N][,iops_rd=N][,iops_wr=N][,serial=S]"
	mpOpts   = "[,acl=0|1][,mountoptions=noatime;discard;...][,quota=0|1][,replicate=0|1][,ro=0|1][,shared=0|1]"
	ipOpts   = "[ip=CIDR|dhcp][,gw=IP][,ip6=CIDR|dhcp|auto][,gw6=IP]"
)

var params = []Param{
	// General
	{Name: "name", Type: pve.QEMU, Syntax: "NAME", Help: "name of the VM"},
	{Name: "hostname", Type: pve.LXC, Syntax: "NAME", Help: "host name of the container"},
	{Name: "description", Syntax: "TEXT", Help: "notes shown in the web UI"},
	{Name: "tags", Syntax: "TAG[;TAG...]", Help: "tags of the guest"},
	{Name: "onboot", Syntax: flag, Help: "start with the node"},
	{Name: "startup", Syntax: "[order=N][,up=SECONDS][,down=SECONDS]", Help: "start and stop order"},
	{Name: "protection", Syntax: flag, Help: "refuse to remove the guest and its disks"},
	{Name: "hookscript", Syntax: "STORAGE:snippets/FILE", Help: "script run at each step of the guest's life"},
	{Name: "ostype", Type: pve.QEMU, Syntax: "l26|l24|win11|win10|win8|win7|wvista|wxp|w2k8|w2k3|w2k|solaris|other", Help: "guest operating system"},
	{Name: "ostype", Type: pve.LXC, Syntax: "debian|ubuntu|alpine|archlinux|centos|devuan|fedora|gentoo|nixos|opensuse|unmanaged", Help: "guest distribution"},
	{Name: "arch", Syntax: "x86_64|aarch64 (VM), amd64|arm64|... (CT)", Help: "processor architecture"},
	{Name: "agent", Type: pve.QEMU, Default: "enabled", Syntax: "0|1[,fstrim_cloned_disks=0|1][,freeze-fs=0|1][,type=virtio|isa]", Help: "QEMU guest agent"},
	{Name: "features", Type: pve.LXC, Syntax: "[nesting=0|1][,keyctl=0|1][,fuse=0|1][,mknod=0|1][,mount=FS;FS][,force_rw_sys=0|1]", Help: "advanced container features"},
	{Name: "timezone", Type: pve.LXC, Syntax: "host|Europe/Paris", Help: "time zone"},
	{Name: "entrypoint", Type: pve.LXC, Syntax: "COMMAND", Help: "command run as init"},
	{Name: "env", Type: pve.LXC, Syntax: "NAME=VALUE", Help: "environment of the init process"},
	{Name: "debug", Type: pve.LXC, Syntax: flag, Help: "debug log on start"},
	{Name: "autostart", Type: pve.QEMU, Syntax: flag, Help: "restart after a crash (ignored by Proxmox)"},
	{Name: "reboot", Type: pve.QEMU, Syntax: flag, Help: "allow reboot; 0 = the VM exits instead"},
	{Name: "freeze", Type: pve.QEMU, Syntax: flag, Help: "freeze the CPU at startup"},
	{Name: "hotplug", Type: pve.QEMU, Syntax: "0|1|network,disk,cpu,memory,usb,cloudinit", Help: "what can be changed while running"},

	// CPU / Memory
	{Name: "cores", Syntax: "N", Help: "cores (per socket for a VM)"},
	{Name: "sockets", Type: pve.QEMU, Syntax: "N", Help: "CPU sockets"},
	{Name: "vcpus", Type: pve.QEMU, Syntax: "N", Help: "hotplugged vCPUs"},
	{Name: "smp", Type: pve.QEMU, Syntax: "N", Help: "deprecated, use sockets"},
	{Name: "cpu", Type: pve.QEMU, Default: "cputype", Syntax: "TYPE[,flags=+FLAG;-FLAG][,hidden=0|1][,hv-vendor-id=ID][,phys-bits=N|host][,guest-phys-bits=N][,level=N]", Help: "emulated CPU, e.g. host or x86-64-v2-AES"},
	{Name: "cpulimit", Syntax: "N", Help: "CPU time limit in cores, 0 = none"},
	{Name: "cpuunits", Syntax: "N", Help: "CPU weight against the other guests"},
	{Name: "affinity", Type: pve.QEMU, Syntax: "0,5,8-11", Help: "host cores the VM may use"},
	{Name: "numa", Type: pve.QEMU, Syntax: flag, Help: "enable NUMA"},
	{Name: "numa", Type: pve.QEMU, Count: 8, Syntax: "cpus=ID-ID[,memory=MIB][,hostnodes=ID][,policy=preferred|bind|interleave]", Help: "NUMA node"},
	{Name: "memory", Type: pve.QEMU, Default: "current", Syntax: "MIB", Help: "RAM in MiB"},
	{Name: "memory", Type: pve.LXC, Syntax: "MIB", Help: "RAM in MiB"},
	{Name: "swap", Type: pve.LXC, Syntax: "MIB", Help: "swap in MiB"},
	{Name: "balloon", Type: pve.QEMU, Syntax: "MIB", Help: "minimum RAM in MiB, 0 = no ballooning"},
	{Name: "shares", Type: pve.QEMU, Syntax: "N", Help: "memory weight for auto-ballooning"},
	{Name: "hugepages", Type: pve.QEMU, Syntax: "any|2|1024", Help: "size of the huge pages in MiB"},
	{Name: "keephugepages", Type: pve.QEMU, Syntax: flag, Help: "keep the huge pages after shutdown"},
	{Name: "allow-ksm", Type: pve.QEMU, Syntax: flag, Help: "allow memory page merging"},
	{Name: "amd-sev", Type: pve.QEMU, Default: "type", Syntax: "std|es|snp[,no-debug=0|1][,no-key-sharing=0|1][,allow-smt=0|1][,kernel-hashes=0|1]", Help: "AMD memory encryption"},
	{Name: "intel-tdx", Type: pve.QEMU, Default: "type", Syntax: "tdx[,attestation=0|1][,vsock-cid=N][,vsock-port=N]", Help: "Intel trusted domain"},

	// Boot and system
	{Name: "bios", Type: pve.QEMU, Syntax: "seabios|ovmf", Help: "firmware (ovmf = UEFI)"},
	{Name: "boot", Type: pve.QEMU, Default: "legacy", Syntax: "order=DEV[;DEV...]", Help: "boot order, e.g. order=scsi0;net0"},
	{Name: "bootdisk", Type: pve.QEMU, Syntax: "DISK", Help: "deprecated, use boot"},
	{Name: "machine", Type: pve.QEMU, Default: "type", Syntax: "pc|q35|TYPE[,viommu=intel|virtio][,aw-bits=N][,enable-s3=0|1][,enable-s4=0|1]", Help: "QEMU machine type"},
	{Name: "acpi", Type: pve.QEMU, Syntax: flag, Help: "enable ACPI"},
	{Name: "kvm", Type: pve.QEMU, Syntax: flag, Help: "hardware virtualization"},
	{Name: "tdf", Type: pve.QEMU, Syntax: flag, Help: "time drift fix"},
	{Name: "localtime", Type: pve.QEMU, Syntax: flag, Help: "clock on local time"},
	{Name: "startdate", Type: pve.QEMU, Syntax: "now|YYYY-MM-DD[THH:MM:SS]", Help: "initial date of the clock"},
	{Name: "smbios1", Type: pve.QEMU, Syntax: "[uuid=UUID][,manufacturer=B64][,product=B64][,version=B64][,serial=B64][,sku=B64][,family=B64][,base64=1]", Help: "SMBIOS type 1 fields"},
	{Name: "vmgenid", Type: pve.QEMU, Syntax: "UUID|1|0", Help: "VM generation ID, 1 = generate"},
	{Name: "vmstatestorage", Type: pve.QEMU, Syntax: "STORAGE", Help: "storage of the saved VM states"},
	{Name: "migrate_speed", Type: pve.QEMU, Syntax: "MBPS", Help: "migration speed limit, 0 = none"},
	{Name: "migrate_downtime", Type: pve.QEMU, Syntax: "SECONDS", Help: "longest pause during a migration"},
	{Name: "args", Type: pve.QEMU, Syntax: "ARGS", Help: "raw arguments for kvm (experts, root only)"},
	{Name: "cmode", Type: pve.LXC, Syntax: "tty|console|shell", Help: "console mode"},
	{Name: "console", Type: pve.LXC, Syntax: flag, Help: "attach /dev/console"},
	{Name: "tty", Type: pve.LXC, Syntax: "0-6", Help: "number of ttys"},

	// Disks
	{Name: "scsi", Type: pve.QEMU, Count: 31, Default: "file", Syntax: "STORAGE:GIB|VOLUME" + diskOpts + "[,iothread=0|1][,ssd=0|1][,ro=0|1][,queues=N]", Help: "SCSI disk, or CD-ROM with STORAGE:iso/FILE,media=cdrom"},
	{Name: "virtio", Type: pve.QEMU, Count: 16, Default: "file", Syntax: "STORAGE:GIB|VOLUME" + diskOpts + "[,iothread=0|1][,ro=0|1]", Help: "VirtIO disk"},
	{Name: "sata", Type: pve.QEMU, Count: 6, Default: "file", Syntax: "STORAGE:GIB|VOLUME" + diskOpts + "[,ssd=0|1]", Help: "SATA disk or CD-ROM"},
	{Name: "ide", Type: pve.QEMU, Count: 4, Default: "file", Syntax: "STORAGE:GIB|VOLUME" + diskOpts + "[,ssd=0|1][,model=S]", Help: "IDE disk or CD-ROM; STORAGE:cloudinit for cloud-init"},
	{Name: "cdrom", Type: pve.QEMU, Default: "file", Syntax: "STORAGE:iso/FILE|none", Help: "alias of ide2"},
	{Name: "efidisk0", Type: pve.QEMU, Default: "file", Syntax: "STORAGE:1[,efitype=4m][,pre-enrolled-keys=0|1][,format=F]", Help: "disk of the UEFI variables"},
	{Name: "tpmstate0", Type: pve.QEMU, Default: "file", Syntax: "STORAGE:1,version=v2.0", Help: "disk of the TPM state"},
	{Name: "scsihw", Type: pve.QEMU, Syntax: "virtio-scsi-single|virtio-scsi-pci|lsi|lsi53c810|megasas|pvscsi", Help: "SCSI controller"},
	{Name: "rootfs", Type: pve.LXC, Default: "volume", Syntax: "VOLUME" + mpOpts, Help: "root disk"},
	{Name: "mp", Type: pve.LXC, Count: 256, Default: "volume", Syntax: "STORAGE:GIB|VOLUME|/HOST/DIR,mp=/PATH[,backup=0|1]" + mpOpts, Help: "mount point"},
	{Name: "unused", Count: 256, Syntax: "VOLUME", Help: "detached disk", ReadOnly: "it is managed by Proxmox; 'vm config delete' erases the disk"},

	// Network and cloud-init
	{Name: "net", Type: pve.QEMU, Count: 32, Default: "model", Syntax: "virtio|e1000|e1000e|rtl8139|vmxnet3[=MAC][,bridge=BR][,tag=VLAN][,trunks=ID;ID][,firewall=0|1][,link_down=0|1][,mtu=N][,queues=N][,rate=MBPS]", Help: "network card"},
	{Name: "net", Type: pve.LXC, Count: 32, Syntax: "name=IFACE[,bridge=BR][,hwaddr=MAC][,ip=CIDR|dhcp|manual][,gw=IP][,ip6=CIDR|auto|dhcp|manual][,gw6=IP][,tag=VLAN][,trunks=ID;ID][,firewall=0|1][,link_down=0|1][,mtu=N][,rate=MBPS]", Help: "network card"},
	{Name: "nameserver", Syntax: "IP[ IP...]", Help: "DNS servers (cloud-init for a VM)"},
	{Name: "searchdomain", Syntax: "DOMAIN", Help: "DNS search domain (cloud-init for a VM)"},
	{Name: "ipconfig", Type: pve.QEMU, Count: 32, Syntax: ipOpts, Help: "cloud-init: address of the card with the same number"},
	{Name: "ciuser", Type: pve.QEMU, Syntax: "USER", Help: "cloud-init: user name"},
	{Name: "cipassword", Type: pve.QEMU, Syntax: "PASSWORD", Help: "cloud-init: password (prefer sshkeys)"},
	{Name: "sshkeys", Type: pve.QEMU, Syntax: `"$(cat id.pub)"`, Help: "cloud-init: public SSH keys, one per line"},
	{Name: "ciupgrade", Type: pve.QEMU, Syntax: flag, Help: "cloud-init: upgrade the packages on first boot"},
	{Name: "citype", Type: pve.QEMU, Syntax: "nocloud|configdrive2|opennebula", Help: "cloud-init: format"},
	{Name: "cicustom", Type: pve.QEMU, Syntax: "[user=VOLUME][,network=VOLUME][,meta=VOLUME][,vendor=VOLUME]", Help: "cloud-init: custom files"},

	// Devices
	{Name: "vga", Type: pve.QEMU, Default: "type", Syntax: "std|virtio|virtio-gl|qxl|serial0|none|...[,memory=MIB][,clipboard=vnc]", Help: "display"},
	{Name: "hostpci", Type: pve.QEMU, Count: 16, Default: "host", Syntax: "BUS:DEV.FN|mapping=ID[,pcie=0|1][,rombar=0|1][,romfile=F][,x-vga=0|1][,mdev=TYPE][,legacy-igd=0|1][,driver=vfio|keep]", Help: "PCI passthrough"},
	{Name: "usb", Type: pve.QEMU, Count: 14, Default: "host", Syntax: "VENDOR:PRODUCT|BUS-PORT|spice|mapping=ID[,usb3=0|1]", Help: "USB passthrough"},
	{Name: "serial", Type: pve.QEMU, Count: 4, Syntax: "socket|/dev/ttyS0", Help: "serial port (socket for 'vm console')"},
	{Name: "parallel", Type: pve.QEMU, Count: 3, Syntax: "/dev/parport0", Help: "parallel port"},
	{Name: "virtiofs", Type: pve.QEMU, Count: 10, Default: "dirid", Syntax: "MAPPING[,cache=auto|always|metadata|never][,direct-io=0|1][,expose-xattr=0|1][,expose-acl=0|1]", Help: "directory shared with the node"},
	{Name: "audio0", Type: pve.QEMU, Syntax: "device=ich9-intel-hda|intel-hda|AC97[,driver=spice|none]", Help: "sound card"},
	{Name: "rng0", Type: pve.QEMU, Default: "source", Syntax: "/dev/urandom|/dev/random|/dev/hwrng[,max_bytes=N][,period=MS]", Help: "random number generator"},
	{Name: "ivshmem", Type: pve.QEMU, Syntax: "size=MIB[,name=S]", Help: "memory shared between VMs"},
	{Name: "watchdog", Type: pve.QEMU, Default: "model", Syntax: "i6300esb[,action=reset|shutdown|poweroff|pause|debug|none]", Help: "hardware watchdog"},
	{Name: "tablet", Type: pve.QEMU, Syntax: flag, Help: "USB tablet for the mouse"},
	{Name: "keyboard", Type: pve.QEMU, Syntax: "fr|en-us|de|...", Help: "keyboard layout of VNC"},
	{Name: "spice_enhancements", Type: pve.QEMU, Syntax: "[foldersharing=0|1][,videostreaming=off|all|filter]", Help: "SPICE options"},
	{Name: "dev", Type: pve.LXC, Count: 256, Default: "path", Syntax: "/dev/PATH[,mode=0660][,uid=N][,gid=N][,deny-write=0|1]", Help: "device of the node given to the container"},

	// Not configurable through this endpoint
	{Name: "lock", ReadOnly: "Proxmox manages it (see: qm unlock, pct unlock)"},
	{Name: "template", ReadOnly: "it does not convert the disks (see: qm template, pct template)"},
	{Name: "unprivileged", Type: pve.LXC, ReadOnly: "Proxmox only accepts it when the container is created"},
	{Name: "meta", ReadOnly: "Proxmox manages it"},
	{Name: "digest", ReadOnly: "Proxmox manages it"},
	{Name: "parent", ReadOnly: "Proxmox manages it"},
	{Name: "snaptime", ReadOnly: "Proxmox manages it"},
	{Name: "vmstate", Type: pve.QEMU, ReadOnly: "Proxmox manages it"},
}

// label is the name shown in the help: net[N], cores.
func (p Param) label() string {
	if p.Count > 0 {
		return p.Name + "[N]"
	}
	return p.Name
}

func (p Param) isDisk() bool { return p.Default == "file" || p.Default == "volume" }

// findParam looks up a key for a guest type. For an indexed parameter, index
// is the number after the name, -1 without one ("net").
func findParam(t pve.GuestType, key string) (p Param, index int, err error) {
	name, index := key, -1
	if m := digits.FindStringSubmatch(key); m != nil {
		n, err := strconv.Atoi(m[2])
		// "net01" is not a Proxmox key.
		if err == nil && strconv.Itoa(n) == m[2] {
			name, index = m[1], n
		}
	}
	var other pve.GuestType
	var bare *Param
	for i, p := range params {
		plain := p.Count == 0 && p.Name == key
		indexed := p.Count > 0 && p.Name == name
		if !plain && !indexed {
			continue
		}
		if p.Type != "" && p.Type != t {
			other = p.Type
			continue
		}
		if plain {
			return p, -1, nil
		}
		if index < 0 {
			bare = &params[i]
			continue
		}
		if index >= p.Count {
			return p, index, fmt.Errorf("%s: the last one is %s%d", key, p.Name, p.Count-1)
		}
		return p, index, nil
	}
	if bare != nil {
		return *bare, -1, nil
	}
	if other != "" {
		return Param{}, -1, fmt.Errorf("%s only exists for a %s, this is a %s", key, other.Short(), t.Short())
	}
	return Param{}, -1, fmt.Errorf("unknown parameter %q (see: vm config set --help)", key)
}

// paramsHelp lists the parameters for --help.
func paramsHelp(keep func(Param) bool) string {
	var b strings.Builder
	for _, p := range params {
		if p.ReadOnly != "" || !keep(p) {
			continue
		}
		who := "VM CT"
		if p.Type != "" {
			who = p.Type.Short()
		}
		fmt.Fprintf(&b, "%-18s  %-5s  %s\n%27s%s\n", p.label(), who, p.Help, "", p.Syntax)
	}
	return strings.TrimRight(b.String(), "\n")
}
