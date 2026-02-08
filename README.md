# vmbarn

`vmbarn` is a lightweight, "Vagrant-like" CLI tool for managing virtual machines on Libvirt (local & remote) and Proxmox (planned). It uses declarative configuration to spin up Cloud-Init enabled VMs.

## Installation

1.  **Build from source:**
    ```bash
    go build -o vmbarn
    sudo mv vmbarn /usr/local/bin/
    ```
    *(Ensure you have `libvirt-dev` headers if required by dependencies, but this project uses a pure-Go libvirt client so no CGO is needed.)*

2.  **Dependencies:**
    *   No external runtime dependencies (like `mkisofs`) are required! ISO generation is handled internally.
    *   SSH Client (for `vmbarn ssh`).

## Configuration

`vmbarn` uses a split configuration model:
1.  **Global Configuration**: Defines your infrastructure (Hypervisors/Providers).
2.  **Local Configuration**: Defines your VM (Resources, Image, Scripts).

### 1. Global Config (`~/.config/vmbarn/config.yaml`)

This file stores your provider details.

```yaml
providers:
  local-libvirt:
    type: "libvirt"
    uri: "qemu:///system"

  my-server:
    type: "libvirt"
    uri: "qemu+ssh://root@192.168.1.100/system"

default_provider: "local-libvirt"
```

### 2. Local Config (`./vmbarn.yaml`)

Run `vmbarn init` in your project directory to generate this.

```yaml
vm:
  name: "dev-machine"
  memory: 2048 # MB
  cpus: 2
  image: "https://cloud-images.ubuntu.com/minimal/releases/noble/release/ubuntu-24.04-minimal-cloudimg-amd64.img"
  ssh_key: "~/.ssh/id_rsa.pub" # Key to inject

cloud_init:
  script_dir: "./scripts"      # Directory of scripts to run on boot
  user_data: |                 # Extra cloud-init config
    #cloud-config
    packages:
      - curl
      - git

provider: "my-server"          # Optional: Override default_provider
```

## Usage

### Initialize
Create the configuration files.
```bash
vmbarn init
```

### Start VM
Downloads the image, generates cloud-init ISO, uploads volumes, and starts the VM.
```bash
vmbarn up
```

### SSH into VM
Connects to the VM.
```bash
vmbarn ssh
```

### Destroy VM
Stops and removes the VM.
```bash
vmbarn destroy
```

## Script Injection
Any executable files placed in the `scripts/` directory (configured in `vmbarn.yaml`) will be:
1.  Uploaded to the VM at `/opt/vmbarn/scripts/`.
2.  Executed automatically on first boot via Cloud-Init.

## Providers
*   **Libvirt**: Fully supported (Local Sockets & Remote SSH).
*   **Proxmox**: Planned.
