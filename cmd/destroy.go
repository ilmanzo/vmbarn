package cmd

import (
	"fmt"
	"os"
	"vmbarn/pkg/provider"

	"github.com/spf13/cobra"
)

var destroyCmd = &cobra.Command{
	Use:   "destroy",
	Short: "Destroy the VM",
	Run: func(cmd *cobra.Command, args []string) {
		p, err := provider.GetProvider(cfg)
		if err != nil {
			fmt.Printf("Error getting provider: %v\n", err)
			os.Exit(1)
		}

		if err := p.Destroy(cfg); err != nil {
			fmt.Printf("Error destroying VM: %v\n", err)
			os.Exit(1)
		}

		fmt.Println("VM destroyed.")
	},
}

func init() {
	rootCmd.AddCommand(destroyCmd)
}
