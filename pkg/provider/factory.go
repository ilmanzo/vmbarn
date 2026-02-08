package provider

import (
	"fmt"
	"vmbarn/pkg/config"
	"vmbarn/pkg/provider/libvirt"
	// "vmbarn/pkg/provider/proxmox"
)

func GetProvider(cfg config.Config) (Provider, error) {
	switch cfg.Provider.Type {
	case "libvirt":
		return libvirt.NewLibvirtProvider(cfg.Provider)
	case "proxmox":
		return nil, fmt.Errorf("proxmox not implemented yet")
		// return proxmox.NewProxmoxProvider(cfg.Provider)
	default:
		return nil, fmt.Errorf("unknown provider: %s", cfg.Provider.Type)
	}
}
