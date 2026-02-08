package libvirt

import (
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
	conn *libvirt.Libvirt
}

func NewLibvirtProvider(cfg config.ProviderConfig) (*LibvirtProvider, error) {
	uri, err := url.Parse(cfg.URI)
	if err != nil {
		return nil, fmt.Errorf("invalid libvirt URI: %w", err)
	}

	var l *libvirt.Libvirt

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

		c, err := client.Dial("unix", "/var/run/libvirt/libvirt-sock")
		if err != nil {
			return nil, fmt.Errorf("failed to connect to remote libvirt sock: %w", err)
		}

		l = libvirt.New(c)

	} else {
		c, err := net.DialTimeout("unix", "/var/run/libvirt/libvirt-sock", 2*time.Second)
		if err != nil {
			return nil, fmt.Errorf("failed to dial local libvirt: %w", err)
		}
		l = libvirt.New(c)
	}

	if err := l.Connect(); err != nil {
		return nil, fmt.Errorf("failed to connect to libvirt: %w", err)
	}

	return &LibvirtProvider{conn: l}, nil
}

func (p *LibvirtProvider) Create(cfg config.Config, isoPath string) error {
	poolName := "default"

	// 1. Handle Base Image
	imageName := filepath.Base(cfg.VM.Image)
	baseVolName := "base-" + imageName

	// Check if base volume exists
	pool, err := p.conn.StoragePoolLookupByName(poolName)
	if err != nil {
		return fmt.Errorf("storage pool '%s' not found: %w", poolName, err)
	}

	_, err = p.conn.StorageVolLookupByName(pool, baseVolName)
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
	// We can't use StorageVolCreateXMLFrom nicely without complex XML.
	// Simpler: Create a new volume backed by the base volume?
	// Or just copy? Copy is slow.
	// Let's use qcow2 backing chain if possible.
	// <volume><name>...</name><target><format type='qcow2'/></target><backingStore><path>...</path><format type='qcow2'/></backingStore></volume>
	// We need the path of the base volume.
	baseVol, err := p.conn.StorageVolLookupByName(pool, baseVolName)
	if err != nil {
		return err
	}

	// Get base vol path
	// We need to dump XML to find the path? Or use StorageVolGetPath?
	// StorageVolGetPath is not in the go-libvirt simple methods?
	// Usually we use XML to get the path.
	baseVolXMLDesc, err := p.conn.StorageVolGetXMLDesc(baseVol, 0)
	if err != nil {
		return err
	}
	// Parse XML to get <path>...
	basePath := extractPathFromVolXML(baseVolXMLDesc)
	if basePath == "" {
		return fmt.Errorf("could not find path for base volume")
	}

	vmVolXML := fmt.Sprintf(`<volume>
  <name>%s</name>
  <capacity>10737418240</capacity>
  <target>
    <format type='qcow2'/>
  </target>
  <backingStore>
    <path>%s</path>
    <format type='qcow2'/>
  </backingStore>
</volume>`, vmVolName, basePath)
	// Note: capacity 10GB hardcoded for now, or use same as base?
	// If backing store is used, capacity acts as limit.
	// Let's assume 10G or config.

	vmVol, err := p.conn.StorageVolCreateXML(pool, vmVolXML, 0)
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
	vmVolXMLDesc, _ := p.conn.StorageVolGetXMLDesc(vmVol, 0)
	vmVolPath := extractPathFromVolXML(vmVolXMLDesc)

	isoVol, _ := p.conn.StorageVolLookupByName(pool, isoVolName)
	isoVolXMLDesc, _ := p.conn.StorageVolGetXMLDesc(isoVol, 0)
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
	dom, err := p.conn.DomainDefineXML(domainXML)
	if err != nil {
		return fmt.Errorf("failed to define domain: %w", err)
	}

	fmt.Println("Starting domain...")
	if err := p.conn.DomainCreate(dom); err != nil {
		return fmt.Errorf("failed to start domain: %w", err)
	}

	return nil
}

func (p *LibvirtProvider) uploadVolume(pool libvirt.StoragePool, volName string, r io.Reader, size uint64) error {

	// Check if vol exists

	_, err := p.conn.StorageVolLookupByName(pool, volName)

	if err == nil {

		vol, _ := p.conn.StorageVolLookupByName(pool, volName)

		p.conn.StorageVolDelete(vol, 0)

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

	vol, err := p.conn.StorageVolCreateXML(pool, xml, 0)

	if err != nil {

		return err

	}

	if err := p.conn.StorageVolUpload(vol, r, 0, size, 0); err != nil {

		return err

	}

	return nil

}

func extractPathFromVolXML(xmlDesc string) string {

	// Poor man's XML parsing

	start := strings.Index(xmlDesc, "<path>")

	if start == -1 {

		return ""

	}

	start += 6

	end := strings.Index(xmlDesc[start:], "</path>")

	if end == -1 {

		return ""

	}

	return xmlDesc[start : start+end]

}

func (p *LibvirtProvider) Start(cfg config.Config) error { return nil }

func (p *LibvirtProvider) Stop(cfg config.Config) error { return nil }

func (p *LibvirtProvider) Destroy(cfg config.Config) error {

	// 1. Destroy Domain

	dom, err := p.conn.DomainLookupByName(cfg.VM.Name)

	if err != nil {

		return err

	}

	p.conn.DomainDestroy(dom) // Stop

	p.conn.DomainUndefine(dom) // Undefine

	// 2. Delete Volumes?

	// Usually vagrant destroy deletes volumes too.

	return nil

}

func (p *LibvirtProvider) Status(cfg config.Config) (string, error) { return "", nil }

func (p *LibvirtProvider) GetIP(cfg config.Config) (string, error) {

	// Look for DHCP leases

	// We need the network name. 'default'

	net, err := p.conn.NetworkLookupByName("default")

	if err != nil {

		return "", err

	}

	leases, _, err := p.conn.NetworkGetDhcpLeases(net, nil, 0, 0)

	if err != nil {

		return "", err

	}

	for _, lease := range leases {

		if len(lease.Hostname) > 0 && lease.Hostname[0] == cfg.VM.Name {

			return lease.Ipaddr, nil

		}

	}

	return "", fmt.Errorf("ip not found")

}
