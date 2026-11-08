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
	"strings"
	"testing"

	"github.com/alchemillahq/sylve/internal"
	"github.com/alchemillahq/sylve/internal/db/models"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
)

func TestManagedVMsLabSkipsHostEffectsAndOperationalWorkers(t *testing.T) {
	secretErr := errors.New("private auth save failed")
	called := 0
	if err := initializeDaemonStartup(true, func() error { return nil }, func() error {
		t.Fatal("successful lab startup reached host keys/modules/sysctls/bootstrap")
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	err := initializeDaemonStartup(true, func() error {
		called++
		return secretErr
	}, func() error {
		t.Fatal("lab startup reached host keys/modules/sysctls/bootstrap")
		return nil
	})
	if !errors.Is(err, secretErr) || called != 1 {
		t.Fatalf("private authentication failure was not returned: %v, calls %d", err, called)
	}
	enabled, settings, err := shouldStartOperationalRuntime(true, func() (models.BasicSettings, error) {
		return models.BasicSettings{Initialized: true, Restarted: true}, nil
	})
	if err != nil || enabled || !settings.Initialized {
		t.Fatalf("lab mode enabled host workers or lost private settings: %v, %+v, %v", enabled, settings, err)
	}
	if err := initializeDaemonStartup(false, func() error {
		t.Fatal("ordinary startup was replaced by lab authentication")
		return nil
	}, func() error { return secretErr }); !errors.Is(err, secretErr) {
		t.Fatalf("ordinary startup error not preserved: %v", err)
	}
}

func TestManagedVMsLabRequiresExplicitIsolatedConfig(t *testing.T) {
	cfg := &internal.SylveConfig{IP: "127.0.0.1", DataPath: "/bhyve-esxi-lab/sylve/state", ManagedVMs: internal.ManagedVMsConfig{Enabled: true}}
	if err := validateManagedVMsLab(true, cfg); err != nil {
		t.Fatal(err)
	}
	for _, ip := range []string{"0.0.0.0", "10.0.0.150", "localhost", ""} {
		copy := *cfg
		copy.IP = ip
		if err := validateManagedVMsLab(true, &copy); err == nil {
			t.Fatalf("accepted non-loopback lab IP %q", ip)
		}
	}
	copy := *cfg
	copy.ManagedVMs.Enabled = false
	if err := validateManagedVMsLab(true, &copy); err == nil {
		t.Fatal("accepted disabled manager")
	}
	for _, path := range []string{"/var/db/sylve", "/var/db/./sylve", "relative"} {
		copy := *cfg
		copy.DataPath = path
		if err := validateManagedVMsLab(true, &copy); err == nil {
			t.Fatalf("accepted shared or relative data path %q", path)
		}
	}
	if err := validateManagedVMsLab(false, &internal.SylveConfig{}); err != nil {
		t.Fatalf("normal startup config was restricted: %v", err)
	}
}

func TestShouldStartOperationalRuntimeMissingLookup(t *testing.T) {
	_, _, err := shouldStartOperationalRuntime(false, nil)
	if err == nil {
		t.Fatalf("expected error when lookup is nil")
	}

	if !strings.Contains(err.Error(), "basic_settings_lookup_required") {
		t.Fatalf("expected missing lookup error, got: %v", err)
	}
}

func TestShouldStartOperationalRuntimeNoBasicSettingsYet(t *testing.T) {
	enabled, settings, err := shouldStartOperationalRuntime(false, func() (models.BasicSettings, error) {
		return models.BasicSettings{}, gorm.ErrRecordNotFound
	})
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if enabled {
		t.Fatalf("expected advanced startup workers to stay disabled when settings are missing")
	}
	if settings.Initialized || settings.Restarted {
		t.Fatalf("expected zero-value settings when basic settings are missing, got %+v", settings)
	}
}

func TestShouldStartOperationalRuntimeUsesInitializedSnapshot(t *testing.T) {
	cases := []struct {
		name     string
		settings models.BasicSettings
		enabled  bool
	}{
		{
			name: "initialized false restarted false",
			settings: models.BasicSettings{
				Initialized: false,
				Restarted:   false,
			},
			enabled: false,
		},
		{
			name: "initialized true restarted false",
			settings: models.BasicSettings{
				Initialized: true,
				Restarted:   false,
			},
			enabled: true,
		},
		{
			name: "initialized false restarted true",
			settings: models.BasicSettings{
				Initialized: false,
				Restarted:   true,
			},
			enabled: false,
		},
		{
			name: "initialized true restarted true",
			settings: models.BasicSettings{
				Initialized: true,
				Restarted:   true,
			},
			enabled: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			enabled, settings, err := shouldStartOperationalRuntime(false, func() (models.BasicSettings, error) {
				return tc.settings, nil
			})
			if err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if enabled != tc.enabled {
				t.Fatalf("expected enabled=%t, got %t", tc.enabled, enabled)
			}
			if settings.Initialized != tc.settings.Initialized || settings.Restarted != tc.settings.Restarted {
				t.Fatalf("expected settings %+v, got %+v", tc.settings, settings)
			}
		})
	}
}

func TestShouldStartOperationalRuntimeLookupFailure(t *testing.T) {
	lookupErr := errors.New("db_timeout")

	enabled, _, err := shouldStartOperationalRuntime(false, func() (models.BasicSettings, error) {
		return models.BasicSettings{}, lookupErr
	})
	if err == nil {
		t.Fatalf("expected error, got nil")
	}
	if enabled {
		t.Fatalf("expected advanced startup workers disabled on lookup failure")
	}
	if !strings.Contains(err.Error(), "failed_to_fetch_basic_settings") {
		t.Fatalf("expected wrapped lookup error, got: %v", err)
	}
	if !errors.Is(err, lookupErr) {
		t.Fatalf("expected wrapped error %v, got %v", lookupErr, err)
	}
}

func TestMarkOperationalStartupComplete(t *testing.T) {
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	if err := database.AutoMigrate(&models.BasicSettings{}); err != nil {
		t.Fatalf("migrate basic settings: %v", err)
	}
	if err := database.Create(&models.BasicSettings{
		ID:          1,
		Initialized: true,
		Restarted:   false,
	}).Error; err != nil {
		t.Fatalf("create basic settings: %v", err)
	}

	if err := markOperationalStartupComplete(database); err != nil {
		t.Fatalf("mark startup complete: %v", err)
	}

	var settings models.BasicSettings
	if err := database.First(&settings, 1).Error; err != nil {
		t.Fatalf("reload basic settings: %v", err)
	}
	if !settings.Restarted {
		t.Fatalf("expected restarted to be true")
	}

	if err := markOperationalStartupComplete(database); err != nil {
		t.Fatalf("expected repeated marker to be harmless, got %v", err)
	}
}

func TestMarkOperationalStartupCompleteRejectsUninitializedSettings(t *testing.T) {
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	if err := database.AutoMigrate(&models.BasicSettings{}); err != nil {
		t.Fatalf("migrate basic settings: %v", err)
	}
	if err := database.Create(&models.BasicSettings{ID: 1}).Error; err != nil {
		t.Fatalf("create basic settings: %v", err)
	}

	if err := markOperationalStartupComplete(database); err == nil {
		t.Fatalf("expected uninitialized settings to be rejected")
	}
}
