package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"vmbarn/pkg/config"

	"github.com/spf13/cobra"
	"github.com/spf13/viper"
)

var cfgFile string
var cfg config.Config

var rootCmd = &cobra.Command{
	Use:   "vmbarn",
	Short: "A simple tool to manage VMs in Libvirt and Proxmox",
	Long:  `vmbarn gives you a Vagrant-like experience for Libvirt and Proxmox, allowing you to spin up cloud images with cloud-init injection.`,
}

func Execute() {
	if err := rootCmd.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func init() {
	cobra.OnInitialize(initConfig)
	rootCmd.PersistentFlags().StringVar(&cfgFile, "config", "", "local config file (default is ./vmbarn.yaml)")
}

func initConfig() {
	// 1. Load Global Config
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Println(err)
		os.Exit(1)
	}

	globalViper := viper.NewWithOptions(viper.KeyDelimiter("::"))
	globalViper.AddConfigPath(filepath.Join(home, ".config", "vmbarn"))
	globalViper.SetConfigName("config")
	globalViper.SetConfigType("yaml")

	var globalCfg config.GlobalConfig
	if err := globalViper.ReadInConfig(); err == nil {
		if err := globalViper.Unmarshal(&globalCfg); err != nil {
			fmt.Printf("Error parsing global config: %v\n", err)
		}
	}

	// 2. Load Local Config
	localViper := viper.New()
	if cfgFile != "" {
		localViper.SetConfigFile(cfgFile)
	} else {
		localViper.AddConfigPath(".")
		localViper.SetConfigName("vmbarn")
		localViper.SetConfigType("yaml")
	}

	var localCfg config.LocalConfig
	if err := localViper.ReadInConfig(); err == nil {
		if err := localViper.Unmarshal(&localCfg); err != nil {
			fmt.Printf("Error parsing local config: %v\n", err)
		}
	} else {
		// If local config is missing and we are not running 'init', it might be an issue.
		// But for 'init' command we don't care.
		// We will validate later in commands that need it.
	}

	// 3. Resolve Final Config
	cfg.VM = localCfg.VM

	// Resolve Image Alias
	if url, ok := globalCfg.ImageAliases[cfg.VM.Image]; ok {
		cfg.VM.Image = url
	}

	cfg.CloudInit = localCfg.CloudInit

	providerName := localCfg.Provider
	if providerName == "" {
		providerName = globalCfg.DefaultProvider
	}

	// Default to a sane default if no global config exists yet,
	// to allow 'vmbarn init' to work or simple testing without global config?
	// User requested separation. If global config is missing, maybe we can support inline provider in local config?
	// The previous implementation had inline provider.
	// Let's support: if 'providers' is empty in global, look if we can find something.
	// But strictly following "separate" means we expect it in global.

	if p, ok := globalCfg.Providers[providerName]; ok {
		cfg.Provider = p
	} else {
		// Fallback: Check if user put a raw provider block in local config (backwards compatibility or convenience)
		// We need to re-unmarshal local config to check for raw provider struct?
		// Let's keep it strict for now as per request.
		// But we should handle the case where we are just running 'init' or 'help'.
	}
}
