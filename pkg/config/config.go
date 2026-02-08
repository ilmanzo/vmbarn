package config

// Config is the resolved configuration used by the application logic
type Config struct {
	VM        VMConfig
	Provider  ProviderConfig
	CloudInit CloudInitConfig
}

type VMConfig struct {
	Name     string `mapstructure:"name"`
	Memory   int    `mapstructure:"memory"` // MB
	CPUs     int    `mapstructure:"cpus"`
	DiskSize int    `mapstructure:"disk_size"` // GB
	Image    string `mapstructure:"image"`
	Pool     string `mapstructure:"pool"` // Storage pool name
	SSHKey   string `mapstructure:"ssh_key"`
}

type ProviderConfig struct {
	Type     string `mapstructure:"type"`
	URI      string `mapstructure:"uri"`      // Libvirt
	Endpoint string `mapstructure:"endpoint"` // Proxmox
	Node     string `mapstructure:"node"`     // Proxmox
	Username string `mapstructure:"username"` // Proxmox
	Password string `mapstructure:"password"` // Proxmox
	Token    string `mapstructure:"token"`    // Proxmox
}

type CloudInitConfig struct {
	ScriptDir string `mapstructure:"script_dir"` // Path to directory containing scripts
	UserData  string `mapstructure:"user_data"`  // Raw user-data content
}

// Configuration File Structures

type GlobalConfig struct {
	Providers       map[string]ProviderConfig `mapstructure:"providers"`
	DefaultProvider string                    `mapstructure:"default_provider"`
	ImageAliases    map[string]string         `mapstructure:"image_aliases"`
}

type LocalConfig struct {
	VM        VMConfig        `mapstructure:"vm"`
	CloudInit CloudInitConfig `mapstructure:"cloud_init"`
	Provider  string          `mapstructure:"provider"` // Name of the provider to use
}
