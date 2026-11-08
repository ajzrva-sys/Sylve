// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2025 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package main

import (
	"errors"
	"fmt"
	"net"
	"path/filepath"

	"github.com/alchemillahq/sylve/internal"
	"github.com/alchemillahq/sylve/internal/db/models"

	"gorm.io/gorm"
)

type basicSettingsLookup func() (models.BasicSettings, error)

func shouldStartOperationalRuntime(labMode bool, lookup basicSettingsLookup) (bool, models.BasicSettings, error) {
	if lookup == nil {
		return false, models.BasicSettings{}, fmt.Errorf("basic_settings_lookup_required")
	}

	settings, err := lookup()
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return false, models.BasicSettings{}, nil
		}

		return false, models.BasicSettings{}, fmt.Errorf("failed_to_fetch_basic_settings: %w", err)
	}

	return settings.Initialized && !labMode, settings, nil
}

func validateManagedVMsLab(enabled bool, cfg *internal.SylveConfig) error {
	if !enabled {
		return nil
	}
	ip := net.ParseIP(cfg.IP)
	if ip == nil || !ip.IsLoopback() || !cfg.ManagedVMs.Enabled {
		return fmt.Errorf("managed-vms-lab requires a loopback IP and enabled managedVMs")
	}
	if !filepath.IsAbs(cfg.DataPath) || filepath.Clean(cfg.DataPath) == "/var/db/sylve" {
		return fmt.Errorf("managed-vms-lab requires a separate absolute dataPath")
	}
	return nil
}

// Lab startup initializes only authentication in its private database. The
// ordinary initializer owns host keys, modules, sysctls and bootstrap actions.
func initializeDaemonStartup(labMode bool, secret func() error, host func() error) error {
	if labMode {
		return secret()
	}
	return host()
}

func markOperationalStartupComplete(database *gorm.DB) error {
	if database == nil {
		return fmt.Errorf("database_required")
	}

	result := database.Model(&models.BasicSettings{}).
		Where("id = ? AND initialized = ?", 1, true).
		Update("restarted", true)
	if result.Error != nil {
		return fmt.Errorf("failed_to_mark_sylve_restarted: %w", result.Error)
	}
	if result.RowsAffected != 1 {
		return fmt.Errorf("initialized_basic_settings_not_found")
	}

	return nil
}
