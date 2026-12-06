// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.

// Package vmdkfile writes the VMDK descriptor and flat extent that the
// installed bhyve reader accepts as a writable VMFS disk.
package vmdkfile

import (
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
)

const sectorSize = 512

var extentLine = regexp.MustCompile(`(?m)^RW (\d+) VMFS "([^"]+)"\s*$`)

// Create writes id.vmdk and id-flat.vmdk in directory. size is the virtual
// size in bytes and must be a positive multiple of 512. The returned path is
// the descriptor, which is the file bhyve opens.
func Create(directory string, id uint, size int64) (string, error) {
	if id == 0 {
		return "", fmt.Errorf("invalid_vmdk_id")
	}
	if err := validateSize(size); err != nil {
		return "", err
	}
	if err := os.MkdirAll(directory, 0755); err != nil {
		return "", fmt.Errorf("failed_to_create_vmdk_directory: %w", err)
	}

	flatName := fmt.Sprintf("%d-flat.vmdk", id)
	descriptor := filepath.Join(directory, fmt.Sprintf("%d.vmdk", id))
	flat := filepath.Join(directory, flatName)
	if err := resizeFile(flat, size); err != nil {
		return "", err
	}
	cid, err := newCID()
	if err != nil {
		return "", err
	}
	if err := os.WriteFile(descriptor, []byte(descriptorText(cid, size/sectorSize, flatName)), 0644); err != nil {
		return "", fmt.Errorf("failed_to_write_vmdk_descriptor: %w", err)
	}
	return descriptor, nil
}

// Resize grows the flat extent and the descriptor sector count. Shrinking is rejected.
func Resize(descriptor string, size int64) error {
	if err := validateSize(size); err != nil {
		return err
	}
	text, flat, sectors, err := readDescriptor(descriptor)
	if err != nil {
		return err
	}
	if size/sectorSize < sectors {
		return fmt.Errorf("shrinking_vmdk_not_supported")
	}
	if err := resizeFile(flat, size); err != nil {
		return err
	}
	updated := extentLine.ReplaceAllString(text, fmt.Sprintf("RW %d VMFS \"%s\"", size/sectorSize, filepath.Base(flat)))
	if err := os.WriteFile(descriptor, []byte(updated), 0644); err != nil {
		return fmt.Errorf("failed_to_update_vmdk_descriptor: %w", err)
	}
	return nil
}

// RenameID moves a descriptor and its flat extent to a new storage id and
// rewrites the extent name inside the descriptor.
func RenameID(directory string, oldID, newID uint) error {
	if oldID == 0 || newID == 0 {
		return fmt.Errorf("invalid_vmdk_id")
	}
	if oldID == newID {
		return nil
	}
	oldDescriptor := filepath.Join(directory, fmt.Sprintf("%d.vmdk", oldID))
	text, flat, _, err := readDescriptor(oldDescriptor)
	if err != nil {
		return err
	}
	newFlatName := fmt.Sprintf("%d-flat.vmdk", newID)
	newFlat := filepath.Join(directory, newFlatName)
	newDescriptor := filepath.Join(directory, fmt.Sprintf("%d.vmdk", newID))
	if err := os.Rename(flat, newFlat); err != nil {
		return fmt.Errorf("failed_to_rename_vmdk_extent: %w", err)
	}
	updated := extentLine.ReplaceAllString(text, fmt.Sprintf("RW %s VMFS \"%s\"", extentSectors(text), newFlatName))
	if err := os.WriteFile(newDescriptor, []byte(updated), 0644); err != nil {
		_ = os.Rename(newFlat, flat)
		return fmt.Errorf("failed_to_write_renamed_vmdk_descriptor: %w", err)
	}
	if oldDescriptor != newDescriptor {
		if err := os.Remove(oldDescriptor); err != nil {
			return fmt.Errorf("failed_to_remove_old_vmdk_descriptor: %w", err)
		}
	}
	return nil
}

func validateSize(size int64) error {
	if size <= 0 || size%sectorSize != 0 {
		return fmt.Errorf("invalid_vmdk_size")
	}
	return nil
}

func resizeFile(path string, size int64) error {
	file, err := os.OpenFile(path, os.O_RDWR|os.O_CREATE, 0644)
	if err != nil {
		return fmt.Errorf("failed_to_open_vmdk_extent: %w", err)
	}
	defer file.Close()
	if err := file.Truncate(size); err != nil {
		return fmt.Errorf("failed_to_resize_vmdk_extent: %w", err)
	}
	return nil
}

func readDescriptor(descriptor string) (text string, flat string, sectors int64, err error) {
	raw, err := os.ReadFile(descriptor)
	if err != nil {
		return "", "", 0, fmt.Errorf("failed_to_read_vmdk_descriptor: %w", err)
	}
	match := extentLine.FindStringSubmatch(string(raw))
	if match == nil {
		return "", "", 0, fmt.Errorf("vmdk_extent_line_missing")
	}
	sectors, err = strconv.ParseInt(match[1], 10, 64)
	if err != nil || sectors <= 0 {
		return "", "", 0, fmt.Errorf("invalid_vmdk_extent_sectors")
	}
	flat = filepath.Join(filepath.Dir(descriptor), match[2])
	return string(raw), flat, sectors, nil
}

func extentSectors(text string) string {
	match := extentLine.FindStringSubmatch(text)
	if match == nil {
		return "0"
	}
	return match[1]
}

func descriptorText(cid string, sectors int64, flatName string) string {
	return fmt.Sprintf(`# Disk DescriptorFile
version=1
encoding="UTF-8"
CID=%s
parentCID=ffffffff
createType="vmfs"

# Extent description
RW %d VMFS "%s"

# The Disk Data Base
#DDB
ddb.adapterType = "lsilogic"
ddb.virtualHWVersion = "14"
`, cid, sectors, flatName)
}

func newCID() (string, error) {
	var buf [4]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", fmt.Errorf("failed_to_generate_vmdk_cid: %w", err)
	}
	return fmt.Sprintf("%08x", binary.BigEndian.Uint32(buf[:])), nil
}
