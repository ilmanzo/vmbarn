package cmd

import (
	"fmt"
	"os"
	"os/exec"
	"vmbarn/pkg/provider"

	"github.com/spf13/cobra"
)

var sshCmd = &cobra.Command{
	Use:   "ssh",
	Short: "SSH into the VM",
	Run: func(cmd *cobra.Command, args []string) {
		p, err := provider.GetProvider(cfg)
		if err != nil {
			fmt.Printf("Error getting provider: %v\n", err)
			os.Exit(1)
		}

		ip, err := p.GetIP(cfg)
		if err != nil {
			fmt.Printf("Error getting IP (VM might be booting): %v\n", err)
			os.Exit(1)
		}

		fmt.Printf("Connecting to %s...\n", ip)

		// Expand SSH key path

		keyPath := cfg.VM.SSHKey

		// simple expansion

		if len(keyPath) > 2 && keyPath[:2] == "~/" {

			keyPath = os.Getenv("HOME") + keyPath[1:]

		}

		// If it ends in .pub, try to use the private key (remove extension)

		if len(keyPath) > 4 && keyPath[len(keyPath)-4:] == ".pub" {

			keyPath = keyPath[:len(keyPath)-4]

		}

		sshCmd := exec.Command("ssh", "-i", keyPath, "root@"+ip, "-o", "StrictHostKeyChecking=no", "-o", "UserKnownHostsFile=/dev/null")

		sshCmd.Stdin = os.Stdin
		sshCmd.Stdout = os.Stdout
		sshCmd.Stderr = os.Stderr
		if err := sshCmd.Run(); err != nil {
			fmt.Printf("SSH exited with error: %v\n", err)
		}
	},
}

func init() {
	rootCmd.AddCommand(sshCmd)
}
