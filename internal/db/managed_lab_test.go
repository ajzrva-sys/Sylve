// SPDX-License-Identifier: BSD-2-Clause

package db

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/alchemillahq/sylve/internal"
)

func TestManagedVMsLabDatabaseRetainsSchemaWithoutHostEffects(t *testing.T) {
	oldGroup, oldAvahi := ensureSylveHostGroup, cleanupAvahiHost
	groupCalls, avahiCalls := 0, 0
	ensureSylveHostGroup = func() { groupCalls++ }
	cleanupAvahiHost = func() { avahiCalls++ }
	t.Cleanup(func() { ensureSylveHostGroup, cleanupAvahiHost = oldGroup, oldAvahi })
	cfg := &internal.SylveConfig{
		Environment: internal.Production,
		DataPath:    t.TempDir(),
		Admin: internal.BaseConfigAdmin{
			Email: "lab@example.invalid", Password: "private-test-password",
		},
	}
	database := SetupManagedVMsLabDatabase(cfg, false)
	connection, err := database.DB()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = connection.Close() })
	if _, err := os.Stat(filepath.Join(cfg.DataPath, "sylve.db")); err != nil {
		t.Fatalf("private persistent database was not created: %v", err)
	}
	var groups, receipts int64
	if err := database.Table("groups").Where("name = ?", "sylve_g").Count(&groups).Error; err != nil || groups != 1 {
		t.Fatalf("private default group row missing: %d, %v", groups, err)
	}
	if err := database.Table("migrations").Where("name = ?", "cleanup_stale_avahi").Count(&receipts).Error; err != nil || receipts != 0 {
		t.Fatalf("lab fabricated host cleanup receipt: %d, %v", receipts, err)
	}
	if groupCalls != 0 || avahiCalls != 0 {
		t.Fatalf("lab database setup performed host effects: group %d, avahi %d", groupCalls, avahiCalls)
	}
	// The ordinary entry point still performs its host actions. Mocks keep
	// this regression safe on the qualification host even if the guard fails.
	if err := Fixups(database); err != nil {
		t.Fatal(err)
	}
	if groupCalls != 1 || avahiCalls != 1 {
		t.Fatalf("ordinary fixups lost host setup: group %d, avahi %d", groupCalls, avahiCalls)
	}
}
