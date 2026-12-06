// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.

package vmdkfile

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCreateAndResize(t *testing.T) {
	dir := t.TempDir()
	descriptor, err := Create(dir, 7, 1024*1024)
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(descriptor) != "7.vmdk" {
		t.Fatalf("descriptor = %s", descriptor)
	}
	text, err := os.ReadFile(descriptor)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), "# Disk DescriptorFile") ||
		!strings.Contains(string(text), `RW 2048 VMFS "7-flat.vmdk"`) ||
		!strings.Contains(string(text), `createType="vmfs"`) {
		t.Fatalf("descriptor = %s", text)
	}
	info, err := os.Stat(filepath.Join(dir, "7-flat.vmdk"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != 1024*1024 {
		t.Fatalf("extent size = %d", info.Size())
	}

	if err := Resize(descriptor, 2*1024*1024); err != nil {
		t.Fatal(err)
	}
	text, err = os.ReadFile(descriptor)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), `RW 4096 VMFS "7-flat.vmdk"`) {
		t.Fatalf("resized descriptor = %s", text)
	}
	info, err = os.Stat(filepath.Join(dir, "7-flat.vmdk"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Size() != 2*1024*1024 {
		t.Fatalf("resized extent = %d", info.Size())
	}
	if err := Resize(descriptor, 1024*1024); err == nil {
		t.Fatal("shrink succeeded")
	}
}

func TestRenameID(t *testing.T) {
	dir := t.TempDir()
	if _, err := Create(dir, 3, 512); err != nil {
		t.Fatal(err)
	}
	if err := RenameID(dir, 3, 9); err != nil {
		t.Fatal(err)
	}
	text, err := os.ReadFile(filepath.Join(dir, "9.vmdk"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), `RW 1 VMFS "9-flat.vmdk"`) {
		t.Fatalf("renamed descriptor = %s", text)
	}
	if _, err := os.Stat(filepath.Join(dir, "9-flat.vmdk")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "3.vmdk")); !os.IsNotExist(err) {
		t.Fatalf("old descriptor still present: %v", err)
	}
}
