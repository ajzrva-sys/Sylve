// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/alchemillahq/sylve/internal"
)

func writeManagedVMsConfig(t *testing.T, content string) string {
	t.Helper()

	configPath := filepath.Join(t.TempDir(), "config.json")
	if err := os.WriteFile(configPath, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return configPath
}

// validManagedVMsConfig builds an enabled configuration whose paths all
// satisfy validation, so tests can break exactly one requirement at a time.
func validManagedVMsConfig(t *testing.T) internal.ManagedVMsConfig {
	t.Helper()

	root := t.TempDir()
	pythonPath := filepath.Join(root, "python3")
	if err := os.WriteFile(pythonPath, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatalf("write python interpreter: %v", err)
	}
	managerPath := filepath.Join(root, "managed-vms-helper")
	if err := os.WriteFile(managerPath, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatalf("write manager helper: %v", err)
	}
	stateRoot := filepath.Join(root, "state")
	if err := os.Mkdir(stateRoot, 0o700); err != nil {
		t.Fatalf("mkdir state root: %v", err)
	}

	return internal.ManagedVMsConfig{
		Enabled:     true,
		PythonPath:  pythonPath,
		ManagerPath: managerPath,
		StateRoot:   stateRoot,
	}
}

func TestManagedVMsDefaultsDisabled(t *testing.T) {
	configPath := writeManagedVMsConfig(t, `{}`)

	cfg, err := ReadConfig(configPath)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if cfg.ManagedVMs.Enabled {
		t.Fatal("expected managedVMs to default to disabled")
	}
}

func TestValidateManagedVMsDisabledSkipsPathChecks(t *testing.T) {
	cfg := internal.ManagedVMsConfig{
		Enabled:     false,
		PythonPath:  "relative/python",
		ManagerPath: "",
		StateRoot:   "",
	}

	if err := ValidateManagedVMs(cfg); err != nil {
		t.Fatalf("disabled managedVMs must not be validated: %v", err)
	}
}

func TestValidateManagedVMsRequiresAbsolutePythonPath(t *testing.T) {
	cfg := validManagedVMsConfig(t)
	cfg.PythonPath = "usr/local/bin/python3"

	if err := ValidateManagedVMs(cfg); err == nil {
		t.Fatal("expected relative pythonPath to be rejected")
	} else if !strings.Contains(err.Error(), "pythonPath") {
		t.Fatalf("error must name pythonPath: %v", err)
	}
}

func TestValidateManagedVMsRequiresAbsoluteManagerPath(t *testing.T) {
	cfg := validManagedVMsConfig(t)
	cfg.ManagerPath = "usr/local/libexec/managed-vms-helper"

	if err := ValidateManagedVMs(cfg); err == nil {
		t.Fatal("expected relative managerPath to be rejected")
	} else if !strings.Contains(err.Error(), "managerPath") {
		t.Fatalf("error must name managerPath: %v", err)
	}
}

func TestValidateManagedVMsRequiresAbsoluteStateRoot(t *testing.T) {
	cfg := validManagedVMsConfig(t)
	cfg.StateRoot = "var/db/sylve/managed-vms"

	if err := ValidateManagedVMs(cfg); err == nil {
		t.Fatal("expected relative stateRoot to be rejected")
	} else if !strings.Contains(err.Error(), "stateRoot") {
		t.Fatalf("error must name stateRoot: %v", err)
	}
}

func TestValidateManagedVMsRequiresExistingPythonPath(t *testing.T) {
	cfg := validManagedVMsConfig(t)
	cfg.PythonPath = filepath.Join(t.TempDir(), "missing-python")

	if err := ValidateManagedVMs(cfg); err == nil {
		t.Fatal("expected missing pythonPath to be rejected")
	} else if !strings.Contains(err.Error(), "pythonPath") {
		t.Fatalf("error must name pythonPath: %v", err)
	}
}

func TestValidateManagedVMsRequiresExistingManagerPath(t *testing.T) {
	cfg := validManagedVMsConfig(t)
	cfg.ManagerPath = filepath.Join(t.TempDir(), "missing-helper")

	if err := ValidateManagedVMs(cfg); err == nil {
		t.Fatal("expected missing managerPath to be rejected")
	} else if !strings.Contains(err.Error(), "managerPath") {
		t.Fatalf("error must name managerPath: %v", err)
	}
}

func TestValidateManagedVMsRequiresExistingStateRoot(t *testing.T) {
	cfg := validManagedVMsConfig(t)
	cfg.StateRoot = filepath.Join(t.TempDir(), "missing-root")

	if err := ValidateManagedVMs(cfg); err == nil {
		t.Fatal("expected missing stateRoot to be rejected")
	} else if !strings.Contains(err.Error(), "stateRoot") {
		t.Fatalf("error must name stateRoot: %v", err)
	}
}

func TestValidateManagedVMsRequiresStateRootDirectory(t *testing.T) {
	cfg := validManagedVMsConfig(t)
	cfg.StateRoot = filepath.Join(t.TempDir(), "state-root-file")
	if err := os.WriteFile(cfg.StateRoot, []byte("not a directory"), 0o600); err != nil {
		t.Fatalf("write state root file: %v", err)
	}

	if err := ValidateManagedVMs(cfg); err == nil {
		t.Fatal("expected non-directory stateRoot to be rejected")
	} else if !strings.Contains(err.Error(), "stateRoot") {
		t.Fatalf("error must name stateRoot: %v", err)
	}
}

func TestValidateManagedVMsRejectsGroupWritableStateRoot(t *testing.T) {
	cfg := validManagedVMsConfig(t)
	if err := os.Chmod(cfg.StateRoot, 0o775); err != nil {
		t.Fatalf("chmod state root: %v", err)
	}

	if err := ValidateManagedVMs(cfg); err == nil {
		t.Fatal("expected group/world-writable stateRoot to be rejected")
	}
}

func TestValidateManagedVMsRejectsWorldWritableManagerPath(t *testing.T) {
	cfg := validManagedVMsConfig(t)
	if err := os.Chmod(cfg.ManagerPath, 0o666); err != nil {
		t.Fatalf("chmod manager helper: %v", err)
	}

	if err := ValidateManagedVMs(cfg); err == nil {
		t.Fatal("expected group/world-writable managerPath to be rejected")
	}
}

func TestValidateManagedVMsRejectsForeignOwnedManagerPath(t *testing.T) {
	cfg := validManagedVMsConfig(t)

	foreignUID := uint32(os.Geteuid()) + 1
	if err := os.Chown(cfg.ManagerPath, int(foreignUID), -1); err != nil {
		t.Skipf("cannot create foreign-owned file without root: %v", err)
	}

	if err := ValidateManagedVMs(cfg); err == nil {
		t.Fatal("expected foreign-owned managerPath to be rejected")
	}
}

func TestValidateManagedVMsAcceptsValidConfiguration(t *testing.T) {
	cfg := validManagedVMsConfig(t)

	if err := ValidateManagedVMs(cfg); err != nil {
		t.Fatalf("expected valid managedVMs config to pass: %v", err)
	}
}
