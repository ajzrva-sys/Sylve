// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package managedvms

import (
	"encoding/json"
	"reflect"
	"sort"
	"testing"
	"time"
)

// projectionKeys marshals a projection value and collects every JSON key that
// appears in it, so the allowlist can be asserted exactly.
func projectionKeys(t *testing.T, value any) []string {
	t.Helper()

	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal projection: %v", err)
	}

	keys := map[string]struct{}{}
	var collect func(any, string)
	collect = func(node any, path string) {
		switch v := node.(type) {
		case map[string]any:
			for key, child := range v {
				keys[path+key] = struct{}{}
				collect(child, path+key+".")
			}
		case []any:
			for _, child := range v {
				collect(child, path)
			}
		}
	}

	var decoded any
	if err := json.Unmarshal(raw, &decoded); err != nil {
		t.Fatalf("unmarshal projection: %v", err)
	}
	collect(decoded, "")

	sorted := make([]string, 0, len(keys))
	for key := range keys {
		sorted = append(sorted, key)
	}
	sort.Strings(sorted)
	return sorted
}

func assertExactKeys(t *testing.T, value any, expected []string) {
	t.Helper()

	got := projectionKeys(t, value)
	sort.Strings(expected)
	if !reflect.DeepEqual(got, expected) {
		t.Fatalf("projection keys mismatch\n got: %v\nwant: %v", got, expected)
	}

	raw, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("marshal projection: %v", err)
	}
	text := string(raw)
	for _, forbidden := range []string{
		"pythonPath", "managerPath", "stateRoot",
		"token", "secret", "password", "socket",
		"args", "argv", "command", "rawOutput", "stdout", "stderr",
		"request", "payload",
	} {
		if containsBytes([]byte(text), forbidden) {
			t.Fatalf("projection leaked forbidden identifier %q in %s", forbidden, text)
		}
	}
}

func fullInventory() ManagedInventory {
	observedAt := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	return ManagedInventory{
		Enabled: true,
		VMs: []ManagedVMSummary{
			{
				UUID:              "vm-1",
				Name:              "web",
				ConfigGeneration:  3,
				Profile:           "small",
				VCPUs:             2,
				RAMBytes:          4 << 30,
				State:             RuntimeRunning,
				InstanceUUID:      "inst-1",
				ObservedAt:        &observedAt,
				Fresh:             true,
				StartEligible:     false,
				ShutdownEligible:  true,
				EligibilityReason: "already running",
				CurrentOperation: &ManagedOperationSummary{
					UUID:      "op-1",
					Action:    "start",
					Phase:     OperationRunning,
					CreatedAt: observedAt.Add(-time.Minute),
					LatestStep: &ManagedOperationStep{
						Name:  "launch",
						Phase: OperationRunning,
					},
				},
			},
		},
	}
}

func TestInventoryProjectionAllowlist(t *testing.T) {
	assertExactKeys(t, fullInventory(), []string{
		"enabled", "vms",
		"vms.uuid", "vms.name", "vms.configGeneration", "vms.profile",
		"vms.vcpus", "vms.cpuOnline", "vms.cpuHotaddMax", "vms.ramBytes",
		"vms.state", "vms.instanceUuid", "vms.observedAt", "vms.fresh",
		"vms.prepared", "vms.startEligible", "vms.shutdownEligible", "vms.cpuHotaddEligible", "vms.cpuHotaddReason", "vms.eligibilityReason",
		"vms.currentOperation",
		"vms.currentOperation.uuid", "vms.currentOperation.action",
		"vms.currentOperation.phase", "vms.currentOperation.createdAt",
		"vms.currentOperation.latestStep",
		"vms.currentOperation.latestStep.name", "vms.currentOperation.latestStep.phase",
	})
}

func TestDetailProjectionAllowlist(t *testing.T) {
	observedAt := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	detail := ManagedVMDetail{
		UUID:               "vm-1",
		Name:               "web",
		ConfigGeneration:   2,
		Profile:            "small",
		VCPUs:              2,
		RAMBytes:           2 << 30,
		DefinitionReadable: true,
		Observation: ManagedObservation{
			Available:    true,
			State:        RuntimeRunning,
			InstanceUUID: "inst-1",
			ObservedAt:   &observedAt,
			Fresh:        true,
		},
		StartEligible:     false,
		ShutdownEligible:  true,
		EligibilityReason: "already running",
		CurrentOperation: &ManagedOperationSummary{
			UUID:      "op-1",
			Action:    "start",
			Phase:     OperationRunning,
			CreatedAt: observedAt.Add(-time.Minute),
			LatestStep: &ManagedOperationStep{
				Name:  "launch",
				Phase: OperationRunning,
			},
		},
	}

	assertExactKeys(t, detail, []string{
		"uuid", "name", "configGeneration", "profile", "vcpus", "cpuOnline", "cpuHotaddMax", "ramBytes",
		"definitionReadable", "definitionReason",
		"observation",
		"observation.available", "observation.reason",
		"observation.state", "observation.instanceUuid",
		"observation.observedAt", "observation.fresh",
		"prepared", "startEligible", "shutdownEligible", "cpuHotaddEligible", "cpuHotaddReason", "eligibilityReason",
		"currentOperation",
		"currentOperation.uuid", "currentOperation.action",
		"currentOperation.phase", "currentOperation.createdAt",
		"currentOperation.latestStep",
		"currentOperation.latestStep.name", "currentOperation.latestStep.phase",
	})
}

func TestObservationProjectionAllowlist(t *testing.T) {
	observedAt := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	observation := ManagedObservation{
		Available:    true,
		State:        RuntimeRunning,
		InstanceUUID: "inst-1",
		ObservedAt:   &observedAt,
		Fresh:        true,
	}

	assertExactKeys(t, observation, []string{
		"available", "reason", "state", "instanceUuid", "observedAt", "fresh",
	})
}

func TestOperationProjectionAllowlist(t *testing.T) {
	operation := ManagedOperation{
		UUID:      "op-1",
		Action:    "shutdown",
		Phase:     OperationSucceeded,
		CreatedAt: time.Date(2026, 11, 7, 11, 0, 0, 0, time.UTC),
		Outcome:   "graceful_shutdown",
		Steps: []ManagedOperationStep{
			{Name: "announce", Phase: OperationSucceeded},
			{Name: "power-off", Phase: OperationSucceeded},
		},
	}

	assertExactKeys(t, operation, []string{
		"uuid", "action", "phase", "createdAt", "outcome",
		"steps", "steps.name", "steps.phase",
	})
}

func TestActionResponseProjectionAllowlist(t *testing.T) {
	response := ManagedActionResponse{
		Accepted:      true,
		OperationUUID: "op-9",
		Action:        "start",
		Phase:         OperationQueued,
	}

	assertExactKeys(t, response, []string{
		"accepted", "operationUuid", "action", "phase", "rejectedReason", "rejectedBeforeAdmission",
	})
}
