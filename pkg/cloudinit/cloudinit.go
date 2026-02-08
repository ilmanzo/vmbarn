package cloudinit

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"vmbarn/pkg/config"

	"github.com/kdomanski/iso9660"
	"gopkg.in/yaml.v3"
)

// GenerateISO creates a cloud-init ISO with user-data and meta-data
func GenerateISO(cfg config.Config, outputPath string) error {
	userData, err := prepareUserData(cfg)
	if err != nil {
		return err
	}

	metaData := fmt.Sprintf("instance-id: %s\nlocal-hostname: %s\n", cfg.VM.Name, cfg.VM.Name)

	writer, err := iso9660.NewWriter()
	if err != nil {
		return fmt.Errorf("failed to create iso writer: %w", err)
	}
	defer writer.Cleanup()

	if err := writer.AddFile(bytes.NewReader([]byte(userData)), "user-data"); err != nil {
		return fmt.Errorf("failed to add user-data: %w", err)
	}
	if err := writer.AddFile(bytes.NewReader([]byte(metaData)), "meta-data"); err != nil {
		return fmt.Errorf("failed to add meta-data: %w", err)
	}

	outfile, err := os.Create(outputPath)
	if err != nil {
		return fmt.Errorf("failed to create output file: %w", err)
	}
	defer outfile.Close()

	return writer.WriteTo(outfile, "cidata")
}

func prepareUserData(cfg config.Config) (string, error) {
	var userDataMap map[string]interface{}

	if cfg.CloudInit.UserData != "" {
		if err := yaml.Unmarshal([]byte(cfg.CloudInit.UserData), &userDataMap); err != nil {
			return "", fmt.Errorf("failed to parse user-data yaml: %w", err)
		}
	} else {
		userDataMap = make(map[string]interface{})
	}

	if cfg.CloudInit.ScriptDir != "" {
		scripts, err := loadScripts(cfg.CloudInit.ScriptDir)
		if err != nil {
			if !os.IsNotExist(err) {
				return "", fmt.Errorf("failed to load scripts: %w", err)
			}
			return "", fmt.Errorf("script directory not found: %w", err)
		}

		if len(scripts) > 0 {
			writeFiles, _ := userDataMap["write_files"].([]interface{})
			runCmd, _ := userDataMap["runcmd"].([]interface{})

			for _, script := range scripts {
				remotePath := fmt.Sprintf("/opt/vmbarn/scripts/%s", filepath.Base(script.Path))
				fileEntry := map[string]interface{}{
					"path":        remotePath,
					"permissions": "0755",
					"content":     script.Content,
				}
				writeFiles = append(writeFiles, fileEntry)
				runCmd = append(runCmd, remotePath)
			}

			userDataMap["write_files"] = writeFiles
			userDataMap["runcmd"] = runCmd
		}
	}

	// Inject SSH Key
	if cfg.VM.SSHKey != "" {
		keyPath := cfg.VM.SSHKey
		if keyPath[:2] == "~/" {
			keyPath = os.Getenv("HOME") + keyPath[1:]
		}
		keyContent, err := os.ReadFile(keyPath)
		if err != nil {
			return "", fmt.Errorf("failed to read ssh key %s: %w", keyPath, err)
		}

		authKeys, ok := userDataMap["ssh_authorized_keys"].([]interface{})
		if !ok {
			authKeys = []interface{}{}
		}
		authKeys = append(authKeys, string(keyContent))
		userDataMap["ssh_authorized_keys"] = authKeys
	}

	outBytes, err := yaml.Marshal(userDataMap)
	if err != nil {
		return "", err
	}

	return "#cloud-config\n" + string(outBytes), nil
}

type ScriptFile struct {
	Path    string
	Content string
}

func loadScripts(dir string) ([]ScriptFile, error) {
	var scripts []ScriptFile

	info, err := os.Stat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a directory", dir)
	}

	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			content, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			scripts = append(scripts, ScriptFile{Path: path, Content: string(content)})
		}
		return nil
	})
	return scripts, err
}
