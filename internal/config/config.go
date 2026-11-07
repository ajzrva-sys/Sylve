// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package config

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"syscall"

	"github.com/alchemillahq/sylve/internal"
	sysctl "github.com/alchemillahq/sylve/pkg/utils/sysctl"
)

var ParsedConfig *internal.SylveConfig
var ConfigPath string

const (
	DefaultUploadMaxFileBytes           int64 = 64 << 30
	DefaultUploadRequestOverheadBytes   int64 = 1 << 20
	DefaultUploadMaxConcurrentTransfers int64 = 2
)

func ParseConfig(path string) *internal.SylveConfig {
	cfg, err := ReadConfig(path)
	if err != nil {
		log.Fatal(err)
	}

	dataPath, err := resolveDataPath(cfg.DataPath, filepath.Dir(path), false)
	if err != nil {
		log.Fatal(err)
	}
	cfg.DataPath = dataPath

	ConfigPath = path
	ParsedConfig = cfg

	if err := SetupDataPath(); err != nil {
		log.Fatal(err)
	}

	if reflect.DeepEqual(ParsedConfig.Admin, internal.BaseConfigAdmin{}) {
		log.Fatal("Admin configuration is missing or incomplete in the config file, please see config.example.json for reference")
	}

	if err := ValidateManagedVMs(ParsedConfig.ManagedVMs); err != nil {
		log.Fatal(fmt.Sprintf("managedVMs configuration is invalid: %v", err))
	}

	return ParsedConfig
}

// ValidateManagedVMs enforces the deployment requirements of the managed VMs
// integration. A disabled block is always valid. When enabled, the helper
// interpreter and manager candidate paths must be absolute and present, the
// manager helper must be owned by the service user (or root) and not writable
// by group or others, and the state root must be an existing directory owned
// by the service user (or root) that is not writable by group or others.
func ValidateManagedVMs(cfg internal.ManagedVMsConfig) error {
	if !cfg.Enabled {
		return nil
	}

	if err := validateManagedVMsInterpreter(cfg.PythonPath); err != nil {
		return err
	}
	if err := validateManagedVMsHelper(cfg.ManagerPath); err != nil {
		return err
	}
	if err := validateManagedVMsStateRoot(cfg.StateRoot); err != nil {
		return err
	}

	return nil
}

func validateManagedVMsInterpreter(pythonPath string) error {
	if !filepath.IsAbs(pythonPath) {
		return fmt.Errorf("pythonPath must be an absolute path: %q", pythonPath)
	}
	info, err := os.Stat(pythonPath)
	if err != nil {
		return fmt.Errorf("pythonPath does not exist: %q", pythonPath)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("pythonPath must be a regular file: %q", pythonPath)
	}
	return nil
}

func validateManagedVMsHelper(managerPath string) error {
	if !filepath.IsAbs(managerPath) {
		return fmt.Errorf("managerPath must be an absolute path: %q", managerPath)
	}
	info, err := os.Stat(managerPath)
	if err != nil {
		return fmt.Errorf("managerPath does not exist: %q", managerPath)
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("managerPath must be a regular file: %q", managerPath)
	}
	if info.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("managerPath must not be writable by group or others: %q", managerPath)
	}
	if err := requireServiceOwnership(info, "managerPath"); err != nil {
		return err
	}
	return nil
}

func validateManagedVMsStateRoot(stateRoot string) error {
	if !filepath.IsAbs(stateRoot) {
		return fmt.Errorf("stateRoot must be an absolute path: %q", stateRoot)
	}
	info, err := os.Stat(stateRoot)
	if err != nil {
		return fmt.Errorf("stateRoot does not exist: %q", stateRoot)
	}
	if !info.IsDir() {
		return fmt.Errorf("stateRoot must be a directory: %q", stateRoot)
	}
	if info.Mode().Perm()&0o022 != 0 {
		return fmt.Errorf("stateRoot must not be writable by group or others: %q", stateRoot)
	}
	if err := requireServiceOwnership(info, "stateRoot"); err != nil {
		return err
	}
	return nil
}

func requireServiceOwnership(info os.FileInfo, label string) error {
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return nil
	}

	euid := uint32(os.Geteuid())
	if stat.Uid != euid && stat.Uid != 0 {
		return fmt.Errorf("%s must be owned by the service user or root (owner uid %d): %q", label, stat.Uid, info.Name())
	}

	return nil
}

// ReadConfig decodes a Sylve configuration without mutating global state or
// creating directories, which lets CLI clients discover a running daemon.
func ReadConfig(path string) (*internal.SylveConfig, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open config: %w", err)
	}
	defer file.Close()

	cfg := &internal.SylveConfig{
		ZFS: internal.ZFSConfig{
			Tune: true,
		},
	}
	if err := json.NewDecoder(file).Decode(cfg); err != nil {
		return nil, fmt.Errorf("decode config: %w", err)
	}
	return cfg, nil
}

// DataPathFromConfig resolves the configured data path without creating it.
func DataPathFromConfig(path string) (string, error) {
	cfg, err := ReadConfig(path)
	if err != nil {
		return "", err
	}
	return resolveDataPath(cfg.DataPath, filepath.Dir(path), false)
}

func IsPAMEnabled() bool {
	if ParsedConfig == nil {
		return false
	}

	return ParsedConfig.Auth.EnablePAM
}

func IsRunningInJail() bool {
	val, err := sysctl.GetInt64("security.jail.jailed")
	if err != nil {
		return false
	}

	return val == 1
}

func IsDevFSDisabled() bool {
	if ParsedConfig != nil && ParsedConfig.Jails.DisableDevFS {
		return true
	}

	if IsRunningInJail() {
		return true
	}

	return false
}

func GetUploadsConfig() internal.UploadsConfig {
	uploads := internal.UploadsConfig{
		MaxFileBytes:           DefaultUploadMaxFileBytes,
		MaxConcurrentTransfers: DefaultUploadMaxConcurrentTransfers,
	}

	if ParsedConfig != nil {
		if ParsedConfig.Uploads.MaxFileBytes > 0 {
			uploads.MaxFileBytes = ParsedConfig.Uploads.MaxFileBytes
		}
		if ParsedConfig.Uploads.MaxConcurrentTransfers > 0 {
			uploads.MaxConcurrentTransfers = ParsedConfig.Uploads.MaxConcurrentTransfers
		}
	}

	return uploads
}

func GetDataPath() (string, error) {
	configuredPath := ""
	if ParsedConfig != nil {
		configuredPath = ParsedConfig.DataPath
	}

	dataPath, err := resolveDataPath(configuredPath, "", true)
	if err != nil {
		return "", err
	}
	if ParsedConfig != nil {
		ParsedConfig.DataPath = dataPath
	}
	return dataPath, nil
}

func resolveDataPath(configuredPath, configDir string, create bool) (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("failed to get current working directory: %w", err)
	}

	dataPath := ""
	// Explicit override for testing/packaging.
	if v, ok := os.LookupEnv("SYLVE_DATA_PATH"); ok {
		v = strings.TrimSpace(v)
		if v != "" {
			if !filepath.IsAbs(v) {
				v = filepath.Join(cwd, v)
			}
			dataPath = v
		}
	}

	if dataPath == "" && strings.TrimSpace(configuredPath) != "" {
		dataPath = strings.TrimSpace(configuredPath)
		if !filepath.IsAbs(dataPath) {
			if configDir == "" {
				configDir = cwd
			}
			dataPath = filepath.Join(configDir, dataPath)
		}
	}

	if dataPath == "" {
		// The port must set this as the default, we will fall back to it if the config file doesn't specify a path.
		dataPath = filepath.Join(cwd, "data")
		if runtime.GOOS == "freebsd" && os.Geteuid() == 0 {
			dataPath = "/var/db/sylve"
		}
	}

	if create {
		if err := os.MkdirAll(dataPath, 0755); err != nil {
			return "", fmt.Errorf("failed to create data directory: %w", err)
		}
	}

	return dataPath, nil
}

func SetupDataPath() error {
	dataPath, err := GetDataPath()
	if err != nil {
		return fmt.Errorf("failed to get data path: %w", err)
	}

	dirs := []string{
		dataPath,
		filepath.Join(dataPath, "vms"),
		filepath.Join(dataPath, "jails"),
		filepath.Join(dataPath, "raft"),
		filepath.Join(dataPath, "downloads"),
		filepath.Join(dataPath, "downloads", "torrents"),
		filepath.Join(dataPath, "downloads", "http"),
		filepath.Join(dataPath, "downloads", "path"),
		filepath.Join(dataPath, "downloads", "extracted"),
		filepath.Join(dataPath, "downloads", "uploads"),
	}

	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0755); err != nil {
			return fmt.Errorf("failed to create directory %s: %w", dir, err)
		}
	}

	return nil
}

func GetDownloadsPath(dType string) string {
	dataPath, err := GetDataPath()
	if err != nil {
		log.Fatal(err)
	}

	switch dType {
	case "torrents":
		return filepath.Join(dataPath, "downloads", "torrents")
	case "http":
		return filepath.Join(dataPath, "downloads", "http")
	case "path":
		return filepath.Join(dataPath, "downloads", "path")
	case "extracted":
		return filepath.Join(dataPath, "downloads", "extracted")
	case "uploads":
		return filepath.Join(dataPath, "downloads", "uploads")
	}

	return filepath.Join(dataPath, "downloads")
}

func GetVMsPath() (string, error) {
	dataPath, err := GetDataPath()
	if err != nil {
		return "", fmt.Errorf("failed to get data path: %w", err)
	}

	vmsPath := filepath.Join(dataPath, "vms")

	return vmsPath, nil
}

func GetJailsPath() (string, error) {
	dataPath, err := GetDataPath()
	if err != nil {
		return "", fmt.Errorf("failed to get data path: %w", err)
	}

	jailsPath := filepath.Join(dataPath, "jails")

	return jailsPath, nil
}

func GetRaftPath() (string, error) {
	dataPath, err := GetDataPath()
	if err != nil {
		return "", fmt.Errorf("failed to get data path: %w", err)
	}

	raftPath := filepath.Join(dataPath, "raft")

	return raftPath, nil
}

func ResetForcePasswordReset() error {
	if ParsedConfig.Admin.ForcePasswordReset {
		ParsedConfig.Admin.ForcePasswordReset = false
	}

	return writeConfig()
}

func writeConfig() error {
	directory := filepath.Dir(ConfigPath)
	file, err := os.CreateTemp(directory, ".sylve-config-*")
	if err != nil {
		return fmt.Errorf("failed to create temporary config file: %w", err)
	}
	temporaryPath := file.Name()
	defer os.Remove(temporaryPath)

	mode := os.FileMode(0644)
	if info, statErr := os.Stat(ConfigPath); statErr == nil {
		mode = info.Mode().Perm()
	}
	if err := file.Chmod(mode); err != nil {
		file.Close()
		return fmt.Errorf("failed to set temporary config permissions: %w", err)
	}

	encoder := json.NewEncoder(file)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(ParsedConfig); err != nil {
		file.Close()
		return fmt.Errorf("failed to write config file: %w", err)
	}
	if err := file.Sync(); err != nil {
		file.Close()
		return fmt.Errorf("failed to sync config file: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("failed to close config file: %w", err)
	}
	if err := os.Rename(temporaryPath, ConfigPath); err != nil {
		return fmt.Errorf("failed to replace config file: %w", err)
	}

	return nil
}

func ResetRaftReset() error {
	if ParsedConfig.Raft.Reset {
		ParsedConfig.Raft.Reset = false
	}

	return writeConfig()
}
