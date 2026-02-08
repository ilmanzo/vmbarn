package libvirt

import (
	"encoding/xml"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"vmbarn/pkg/config"
	"vmbarn/pkg/utils"

	"github.com/digitalocean/go-libvirt"
	"golang.org/x/crypto/ssh"
)

type LibvirtProvider struct {
	qemu    *libvirt.Libvirt
	storage *libvirt.Libvirt
	network *libvirt.Libvirt
}

func NewLibvirtProvider(cfg config.ProviderConfig) (*LibvirtProvider, error) {
	uri, err := url.Parse(cfg.URI)
	if err != nil {
		return nil, fmt.Errorf("invalid libvirt URI: %w", err)
	}

	// Helper to dial a socket
	dial := func(socketName string) (*libvirt.Libvirt, error) {
		var l *libvirt.Libvirt
		var c net.Conn
		var err error

		if uri.Scheme == "qemu+ssh" || uri.Scheme == "ssh" {
			user := uri.User.Username()
			if user == "" {
				user = "root"
			}
			host := uri.Host

			keyPath := os.Getenv("HOME") + "/.ssh/id_rsa"
			key, err := os.ReadFile(keyPath)
			if err != nil {
				return nil, fmt.Errorf("unable to read private key: %v", err)
			}
			signer, err := ssh.ParsePrivateKey(key)
			if err != nil {
				return nil, fmt.Errorf("unable to parse private key: %v", err)
			}

			sshConfig := &ssh.ClientConfig{
				User: user,
				Auth: []ssh.AuthMethod{
					ssh.PublicKeys(signer),
				},
				HostKeyCallback: ssh.InsecureIgnoreHostKey(),
				Timeout:         5 * time.Second,
			}

			client, err := ssh.Dial("tcp", host, sshConfig)
			if err != nil {
				return nil, fmt.Errorf("failed to dial ssh: %w", err)
			}

			// Remote always uses /var/run/libvirt/... ?
			// For remote, usually the monolithic socket is available, or we need to guess.
			// Let's assume /var/run/libvirt/ for now.
			path := "/var/run/libvirt/" + socketName
			c, err = client.Dial("unix", path)
			if err != nil {
				return nil, fmt.Errorf("failed to connect to remote sock %s: %w", path, err)
			}

		} else {
			// Local connection
			baseDir := "/var/run/libvirt"
			if uri.Path == "/session" {
				uid := os.Getuid()
				baseDir = fmt.Sprintf("/run/user/%d/libvirt", uid)
			}
			socketPath := filepath.Join(baseDir, socketName)

			c, err = net.DialTimeout("unix", socketPath, 2*time.Second)
			if err != nil {
				return nil, err // Return raw error to check for ENOENT
			}
		}

		l = libvirt.New(c)
		if err := l.Connect(); err != nil {
			c.Close()
			return nil, fmt.Errorf("failed to connect to libvirt: %w", err)
		}
		return l, nil
	}

	// 1. Try Monolithic / Proxy
	// Standard socket name for monolithic is 'libvirt-sock'
	mainConn, err := dial("libvirt-sock")
	if err == nil {
		// Success! Use for all.
		return &LibvirtProvider{
			qemu:    mainConn,
			storage: mainConn,
			network: mainConn,
		}, nil
	}

	// If failed, check if it was just "socket missing" (modular) or something else
	// But simple approach: Try modular.

	// 2. Try Modular
	p := &LibvirtProvider{}

	// QEMU
	if p.qemu, err = dial("virtqemud-sock"); err != nil {
		return nil, fmt.Errorf("failed to connect to virtqemud: %w", err)
	}

	// Storage
	if p.storage, err = dial("virtstoraged-sock"); err != nil {
		fmt.Printf("Warning: Failed to connect to storage: %v. Storage operations will fail.\n", err)
	}

	// Network
	if p.network, err = dial("virtnetworkd-sock"); err != nil {
		fmt.Printf("Warning: Failed to connect to network: %v. Network operations will fail.\n", err)
	}

	return p, nil
}

func (p *LibvirtProvider) Create(cfg config.Config, isoPath string) error {
	if p.storage == nil {
		return fmt.Errorf("storage connection unavailable")
	}
	if p.qemu == nil {
		return fmt.Errorf("qemu connection unavailable")
	}

	poolName := cfg.VM.Pool
	if poolName == "" {
		poolName = "default"
	}

	// 1. Handle Base Image
	imageName := filepath.Base(cfg.VM.Image)
	baseVolName := "base-" + imageName

	// Check if base volume exists
	pool, err := p.storage.StoragePoolLookupByName(poolName)
	if err != nil {
		fmt.Printf("Debug: StoragePoolLookupByName error: %v\n", err)
		// If pool is "default" and not found, try to create it
		if poolName == "default" {
			fmt.Println("Default storage pool not found, creating...")
			poolXML := `<pool type='dir'>
  <name>default</name>
  <target>
    <path>/var/lib/libvirt/images</path>
  </target>
</pool>`
			// Create directory if not exists (requires sudo potentially, but let's try)
			if err := os.MkdirAll("/var/lib/libvirt/images", 0755); err != nil {
				// Ignore error, maybe it exists or we can't created it.
				// Libvirt might create it.
			}
			pool, err = p.storage.StoragePoolDefineXML(poolXML, 0)
			if err != nil {
				return fmt.Errorf("failed to define default pool: %w", err)
			}
			if err := p.storage.StoragePoolBuild(pool, 0); err != nil {
				// Build creates the directory
				// return fmt.Errorf("failed to build default pool: %w", err)
				// Continue, sometimes build fails if dir exists
			}
			if err := p.storage.StoragePoolCreate(pool, 0); err != nil {
				return fmt.Errorf("failed to start default pool: %w", err)
			}
			// Refresh to be safe
			// p.storage.StoragePoolRefresh(pool, 0)

			// Re-lookup to get the handle properly? No, 'pool' var is valid.
		} else {
			return fmt.Errorf("storage pool '%s' not found: %w", poolName, err)
		}
	}

	_, err = p.storage.StorageVolLookupByName(pool, baseVolName)
	if err != nil {
		// Not found, download and upload
		fmt.Println("Base image not found, downloading...")
		tmpPath := filepath.Join(os.TempDir(), imageName)
		if err := utils.DownloadFile(tmpPath, cfg.VM.Image); err != nil {
			return fmt.Errorf("failed to download image: %w", err)
		}
		defer os.Remove(tmpPath)

		// Upload
		fmt.Println("Uploading base image to libvirt...")
		f, err := os.Open(tmpPath)
		if err != nil {
			return err
		}
		defer f.Close()

		info, _ := f.Stat()
		if err := p.uploadVolume(pool, baseVolName, f, uint64(info.Size())); err != nil {
			return fmt.Errorf("failed to upload base image: %w", err)
		}
	}

	// 2. Create VM Volume (Clone)
	vmVolName := cfg.VM.Name + ".qcow2"
	fmt.Println("Creating VM volume...")

	// We need the path of the base volume.
	baseVol, err := p.storage.StorageVolLookupByName(pool, baseVolName)
	if err != nil {
		return err
	}

	baseVolXMLDesc, err := p.storage.StorageVolGetXMLDesc(baseVol, 0)
	if err != nil {
		return err
	}
	// Parse XML to get <path>...
	basePath := extractPathFromVolXML(baseVolXMLDesc)
	if basePath == "" {
		return fmt.Errorf("could not find path for base volume")
	}

	// Calculate disk size
	diskSizeGB := cfg.VM.DiskSize
	if diskSizeGB == 0 {
		diskSizeGB = 10
	}
	diskSizeBytes := uint64(diskSizeGB) * 1024 * 1024 * 1024

	vmVolXML := fmt.Sprintf(`<volume>
  <name>%s</name>
  <capacity>%d</capacity>
  <target>
    <format type='qcow2'/>
  </target>
  <backingStore>
    <path>%s</path>
    <format type='qcow2'/>
  </backingStore>
</volume>`, vmVolName, diskSizeBytes, basePath)
	// Note: capacity acts as limit.

	vmVol, err := p.storage.StorageVolCreateXML(pool, vmVolXML, 0)
	if err != nil {
		// If exists, maybe ignore?
		// For now error.
		return fmt.Errorf("failed to create vm volume: %w", err)
	}

	// 3. Upload Cloud-Init ISO
	isoVolName := cfg.VM.Name + "-cidata.iso"
	fmt.Println("Uploading cloud-init ISO...")
	isoF, err := os.Open(isoPath)
	if err != nil {
		return err
	}
	defer isoF.Close()
	isoInfo, _ := isoF.Stat()

	if err := p.uploadVolume(pool, isoVolName, isoF, uint64(isoInfo.Size())); err != nil {
		return fmt.Errorf("failed to upload iso: %w", err)
	}

	// Get paths for Domain XML
	vmVolXMLDesc, _ := p.storage.StorageVolGetXMLDesc(vmVol, 0)
	vmVolPath := extractPathFromVolXML(vmVolXMLDesc)

	isoVol, _ := p.storage.StorageVolLookupByName(pool, isoVolName)
	isoVolXMLDesc, _ := p.storage.StorageVolGetXMLDesc(isoVol, 0)
	isoVolPath := extractPathFromVolXML(isoVolXMLDesc)

	// 4. Define Domain
	domainXML := fmt.Sprintf(`<domain type='kvm'>
  <name>%s</name>
  <memory unit='MiB'>%d</memory>
  <vcpu placement='static'>%d</vcpu>
  <os>
    <type arch='x86_64' machine='q35'>hvm</type>
    <boot dev='hd'/>
  </os>
  <features>
    <acpi/>
    <apic/>
  </features>
  <cpu mode='host-passthrough'/>
  <devices>
    <emulator>/usr/bin/qemu-system-x86_64</emulator>
    <disk type='file' device='disk'>
      <driver name='qemu' type='qcow2'/>
      <source file='%s'/>
      <target dev='vda' bus='virtio'/>
    </disk>
    <disk type='file' device='cdrom'>
      <driver name='qemu' type='raw'/>
      <source file='%s'/>
      <target dev='sda' bus='sata'/>
      <readonly/>
    </disk>
    <interface type='network'>
      <source network='default'/>
      <model type='virtio'/>
    </interface>
    <console type='pty'>
      <target type='serial' port='0'/>
    </console>
    <graphics type='spice' autoport='yes'/>
  </devices>
</domain>`, cfg.VM.Name, cfg.VM.Memory, cfg.VM.CPUs, vmVolPath, isoVolPath)

	fmt.Println("Defining domain...")
	dom, err := p.qemu.DomainDefineXML(domainXML)
	if err != nil {
		return fmt.Errorf("failed to define domain: %w", err)
	}

	fmt.Println("Starting domain...")
	if err := p.qemu.DomainCreate(dom); err != nil {
		return fmt.Errorf("failed to start domain: %w", err)
	}

	return nil
}

func (p *LibvirtProvider) uploadVolume(pool libvirt.StoragePool, volName string, r io.Reader, size uint64) error {
	if p.storage == nil {
		return fmt.Errorf("storage connection unavailable")
	}

	// Check if vol exists
	_, err := p.storage.StorageVolLookupByName(pool, volName)
	if err == nil {
		vol, _ := p.storage.StorageVolLookupByName(pool, volName)
		p.storage.StorageVolDelete(vol, 0)
	}

	xml := fmt.Sprintf(`<volume>
  <name>%s</name>
  <capacity>%d</capacity>
  <target>
    <format type='qcow2'/>
  </target>
</volume>`, volName, size)

	if strings.HasSuffix(volName, ".iso") {
		xml = fmt.Sprintf(`<volume>
  <name>%s</name>
  <capacity>%d</capacity>
  <target>
    <format type='raw'/>
  </target>
</volume>`, volName, size)
	}

	vol, err := p.storage.StorageVolCreateXML(pool, xml, 0)
	if err != nil {
		return err
	}

	if err := p.storage.StorageVolUpload(vol, r, 0, size, 0); err != nil {
		return err
	}

	return nil
}

type VolumeXML struct {
	Target struct {
		Path string `xml:"path"`
	} `xml:"target"`
}

func extractPathFromVolXML(xmlDesc string) string {
	var vol VolumeXML
	if err := xml.Unmarshal([]byte(xmlDesc), &vol); err != nil {
		return ""
	}
	return vol.Target.Path
}

func (p *LibvirtProvider) Start(cfg config.Config) error { return nil }

func (p *LibvirtProvider) Stop(cfg config.Config) error { return nil }

func (p *LibvirtProvider) Destroy(cfg config.Config) error {
	// 1. Destroy Domain
	if p.qemu != nil {
		dom, err := p.qemu.DomainLookupByName(cfg.VM.Name)
		if err == nil {
			// Only try to destroy if domain exists
			if err := p.qemu.DomainDestroy(dom); err != nil {
				// Domain might be already shut down, continue
				// fmt.Printf("Warning: Failed to destroy domain: %v\n", err)
			}
			if err := p.qemu.DomainUndefine(dom); err != nil {
				return fmt.Errorf("failed to undefine domain: %w", err)
			}
		} else {
			// Domain doesn't exist, maybe just volumes left
			fmt.Println("Domain not found, checking volumes...")
		}
	}

	// 2. Delete Volumes
	if p.storage != nil {
		poolName := cfg.VM.Pool
		if poolName == "" {
			poolName = "default"
		}
		pool, err := p.storage.StoragePoolLookupByName(poolName)
		if err != nil {
			// If pool not found, we can't delete volumes.
			// fmt.Printf("Warning: Pool '%s' not found, skipping volume deletion.\n", poolName)
			return nil
		}

		// Delete VM Volume
		vmVolName := cfg.VM.Name + ".qcow2"
		if vol, err := p.storage.StorageVolLookupByName(pool, vmVolName); err == nil {
			if err := p.storage.StorageVolDelete(vol, 0); err != nil {
				fmt.Printf("Warning: Failed to delete volume %s: %v\n", vmVolName, err)
			} else {
				fmt.Printf("Deleted volume %s\n", vmVolName)
			}
		}

		// Delete Cloud-Init ISO
		isoVolName := cfg.VM.Name + "-cidata.iso"
		if vol, err := p.storage.StorageVolLookupByName(pool, isoVolName); err == nil {
			if err := p.storage.StorageVolDelete(vol, 0); err != nil {
				fmt.Printf("Warning: Failed to delete ISO %s: %v\n", isoVolName, err)
			} else {
				fmt.Printf("Deleted ISO %s\n", isoVolName)
			}
		}
	}

	return nil
}

func (p *LibvirtProvider) Status(cfg config.Config) (string, error) { return "", nil }

func (p *LibvirtProvider) GetIP(cfg config.Config) (string, error) {
	if p.network == nil {
		return "", fmt.Errorf("network connection unavailable")
	}

	timeout := time.After(2 * time.Minute)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()

	// Look for DHCP leases
	// We need the network name. 'default'
	net, err := p.network.NetworkLookupByName("default")
	if err != nil {
		return "", err
	}

	fmt.Print("Waiting for IP...")
	for {
		select {
		case <-timeout:
			fmt.Println()
			return "", fmt.Errorf("timeout waiting for IP")
		case <-ticker.C:
			leases, _, err := p.network.NetworkGetDhcpLeases(net, nil, 0, 0)
			if err != nil {
				continue
			}

			for _, lease := range leases {
				if len(lease.Hostname) > 0 && lease.Hostname[0] == cfg.VM.Name {
					fmt.Println()
					return lease.Ipaddr, nil
				}
			}
			fmt.Print(".")
		}
	}
}
