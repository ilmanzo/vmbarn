package cmd

import (
	"fmt"
	"os"
	"path/filepath"
	"vmbarn/pkg/cloudinit"
	"vmbarn/pkg/provider"

	"github.com/spf13/cobra"
)

var upCmd = &cobra.Command{
	Use:   "up",
	Short: "Create and start the VM",
	Run: func(cmd *cobra.Command, args []string) {
		// 1. Generate Cloud-Init ISO
		fmt.Println("Generating Cloud-Init ISO...")
		tmpDir := os.TempDir()
		isoPath := filepath.Join(tmpDir, cfg.VM.Name+"-cidata.iso")
		if err := cloudinit.GenerateISO(cfg, isoPath); err != nil {
			fmt.Printf("Error generating ISO: %v\n", err)
			os.Exit(1)
		}
		defer os.Remove(isoPath)

		// 2. Get Provider
		p, err := provider.GetProvider(cfg)
		if err != nil {
			fmt.Printf("Error getting provider: %v\n", err)
			os.Exit(1)
		}

		// 3. Create VM
		fmt.Println("Creating VM...")
		if err := p.Create(cfg, isoPath); err != nil {
			fmt.Printf("Error creating VM: %v\n", err)
			os.Exit(1)
		}

		fmt.Println("VM created successfully!")
	},
}

func init() {
	rootCmd.AddCommand(upCmd)
}
