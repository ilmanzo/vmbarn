package provider

import "vmbarn/pkg/config"

type Provider interface {
	Create(cfg config.Config, isoPath string) error
	Start(cfg config.Config) error
	Stop(cfg config.Config) error
	Destroy(cfg config.Config) error
	Status(cfg config.Config) (string, error)
	GetIP(cfg config.Config) (string, error)
}
