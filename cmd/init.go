package cmd

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/spf13/cobra"
)

var initCmd = &cobra.Command{
	Use:   "init",
	Short: "Create sample configuration files",
	Long: `Creates a sample local 'vmbarn.yaml'.
If the global configuration (~/.config/vmbarn/config.yaml) does not exist, it will also create a sample one.`,
	Run: func(cmd *cobra.Command, args []string) {
		// 1. Create Local Config
		localContent := `vm:
  name: "dev-machine"
  memory: 2048
  cpus: 2
  disk_size: 20 # GB
  image: "https://cloud-images.ubuntu.com/minimal/releases/noble/release/ubuntu-24.04-minimal-cloudimg-amd64.img"
  # pool: "default"
  ssh_key: "~/.ssh/id_rsa.pub"

cloud_init:
  script_dir: "./scripts"
  user_data: |
    #cloud-config
    packages:
      - curl
      - git

# provider: "local-libvirt" # Optional: Override default provider from global config
`
		if _, err := os.Stat("vmbarn.yaml"); err == nil {
			fmt.Println("vmbarn.yaml already exists")
		} else {
			err := os.WriteFile("vmbarn.yaml", []byte(localContent), 0644)
			if err != nil {
				fmt.Printf("Error creating vmbarn.yaml: %v\n", err)
			} else {
				fmt.Println("Created vmbarn.yaml")
			}
		}

		// Create script dir
		if _, err := os.Stat("scripts"); os.IsNotExist(err) {
			os.Mkdir("scripts", 0755)
		}

		// 2. Create Global Config
		home, err := os.UserHomeDir()
		if err != nil {
			fmt.Printf("Error getting home directory: %v\n", err)
			return
		}
		configDir := filepath.Join(home, ".config", "vmbarn")
		configFile := filepath.Join(configDir, "config.yaml")

		if _, err := os.Stat(configFile); err == nil {
			fmt.Printf("Global config %s already exists\n", configFile)
			return
		}

		if err := os.MkdirAll(configDir, 0755); err != nil {
			fmt.Printf("Error creating config dir: %v\n", err)
			return
		}

		globalContent := `providers:
  session-libvirt:
    type: "libvirt"
    uri: "qemu:///session"

  system-libvirt:
      type: "libvirt"
      uri: "qemu:///system"

  # remote-server:
  #   type: "libvirt"
  #   uri: "qemu+ssh://user@192.168.1.50/system"

default_provider: "system-libvirt"

image_aliases:
  ubuntu-24.04: "https://cloud-images.ubuntu.com/minimal/releases/noble/release/ubuntu-24.04-minimal-cloudimg-amd64.img"
  debian-12: "https://cloud.debian.org/images/cloud/bookworm/latest/debian-12-generic-amd64.qcow2"
`
		err = os.WriteFile(configFile, []byte(globalContent), 0644)
		if err != nil {
			fmt.Printf("Error creating global config: %v\n", err)
			return
		}
		fmt.Printf("Created global config at %s\n", configFile)
	},
}

func init() {
	rootCmd.AddCommand(initCmd)
}
