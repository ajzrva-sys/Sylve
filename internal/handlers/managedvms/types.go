// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package managedvms

import (
	"context"
	"errors"
	"time"
)

// ObservationFreshnessWindow is how long an observation timestamp remains
// fresh in the browser-visible projection. Freshness is always recomputed
// server-side from the timestamp; a manager can never assert freshness.
const ObservationFreshnessWindow = 30 * time.Second

// RuntimeState is the observed runtime state of a managed guest. It is
// intentionally distinct from operation phase: a completed start request
// alone never establishes Running, and Stopped is only shown after the
// manager verifies retirement.
type RuntimeState string

const (
	RuntimeNoManagedRuntime RuntimeState = "no-managed-runtime"
	RuntimeStarting         RuntimeState = "starting"
	RuntimeRunning          RuntimeState = "running"
	RuntimePaused           RuntimeState = "paused"
	RuntimeExited           RuntimeState = "exited"
	RuntimeUnknown          RuntimeState = "unknown"
	RuntimeRecoveryRequired RuntimeState = "recovery-required"
)

// OperationPhase is the lifecycle phase of a power operation. The first three
// values are pending phases; succeeded, failed and cancelled are terminal.
type OperationPhase string

const (
	OperationQueued           OperationPhase = "queued"
	OperationRunning          OperationPhase = "running"
	OperationSucceeded        OperationPhase = "succeeded"
	OperationFailed           OperationPhase = "failed"
	OperationCancelled        OperationPhase = "cancelled"
	OperationOutcomePending   OperationPhase = "outcome-pending"
	OperationRecoveryRequired OperationPhase = "recovery-required"
	OperationReconciled       OperationPhase = "reconciled"
)

// ValidPowerActions are the only actions a request may name. cpu-add publishes
// the next dormant vCPU on a running guest. It does not change placement.
var ValidPowerActions = map[string]struct{}{
	"start":        {},
	"shutdown":     {},
	"cpu-add":      {},
	"prepare":      {},
	"cpu-capacity": {},
}

// The projection types below are the browser-visible allowlist. They carry
// nothing else: no package paths, tokens, sockets, raw request arguments or
// raw subprocess output.

type ManagedOperationStep struct {
	Name  string         `json:"name"`
	Phase OperationPhase `json:"phase"`
}

type ManagedOperationSummary struct {
	UUID       string                `json:"uuid"`
	Action     string                `json:"action"`
	Phase      OperationPhase        `json:"phase"`
	CreatedAt  time.Time             `json:"createdAt"`
	LatestStep *ManagedOperationStep `json:"latestStep"`
}

type ManagedVMSummary struct {
	UUID              string                   `json:"uuid"`
	Name              string                   `json:"name"`
	ConfigGeneration  uint64                   `json:"configGeneration"`
	Profile           string                   `json:"profile"`
	VCPUs             int                      `json:"vcpus"`
	CPUOnline         int                      `json:"cpuOnline"`
	CPUHotaddMax      int                      `json:"cpuHotaddMax"`
	RAMBytes          uint64                   `json:"ramBytes"`
	State             RuntimeState             `json:"state"`
	InstanceUUID      string                   `json:"instanceUuid"`
	ObservedAt        *time.Time               `json:"observedAt"`
	Fresh             bool                     `json:"fresh"`
	Prepared          bool                     `json:"prepared"`
	StartEligible     bool                     `json:"startEligible"`
	ShutdownEligible  bool                     `json:"shutdownEligible"`
	CPUHotaddEligible bool                     `json:"cpuHotaddEligible"`
	CPUHotaddReason   string                   `json:"cpuHotaddReason"`
	EligibilityReason string                   `json:"eligibilityReason"`
	CurrentOperation  *ManagedOperationSummary `json:"currentOperation"`
}

type ManagedInventory struct {
	Enabled bool               `json:"enabled"`
	VMs     []ManagedVMSummary `json:"vms"`
}

type ManagedObservation struct {
	Available    bool         `json:"available"`
	Reason       string       `json:"reason"`
	State        RuntimeState `json:"state"`
	InstanceUUID string       `json:"instanceUuid"`
	ObservedAt   *time.Time   `json:"observedAt"`
	Fresh        bool         `json:"fresh"`
}

type ManagedVMDetail struct {
	UUID               string                   `json:"uuid"`
	Name               string                   `json:"name"`
	ConfigGeneration   uint64                   `json:"configGeneration"`
	Profile            string                   `json:"profile"`
	VCPUs              int                      `json:"vcpus"`
	CPUOnline          int                      `json:"cpuOnline"`
	CPUHotaddMax       int                      `json:"cpuHotaddMax"`
	RAMBytes           uint64                   `json:"ramBytes"`
	DefinitionReadable bool                     `json:"definitionReadable"`
	DefinitionReason   string                   `json:"definitionReason"`
	Observation        ManagedObservation       `json:"observation"`
	Prepared           bool                     `json:"prepared"`
	StartEligible      bool                     `json:"startEligible"`
	ShutdownEligible   bool                     `json:"shutdownEligible"`
	CPUHotaddEligible  bool                     `json:"cpuHotaddEligible"`
	CPUHotaddReason    string                   `json:"cpuHotaddReason"`
	EligibilityReason  string                   `json:"eligibilityReason"`
	CurrentOperation   *ManagedOperationSummary `json:"currentOperation"`
}

type ManagedOperation struct {
	UUID      string                 `json:"uuid"`
	Action    string                 `json:"action"`
	Phase     OperationPhase         `json:"phase"`
	CreatedAt time.Time              `json:"createdAt"`
	Outcome   string                 `json:"outcome"`
	Steps     []ManagedOperationStep `json:"steps"`
}

type ManagedOperationHistory struct {
	Incomplete bool               `json:"incomplete"`
	Operations []ManagedOperation `json:"operations"`
}

type ManagedActionResponse struct {
	Accepted                bool           `json:"accepted"`
	OperationUUID           string         `json:"operationUuid"`
	Action                  string         `json:"action"`
	Phase                   OperationPhase `json:"phase"`
	RejectedBeforeAdmission bool           `json:"rejectedBeforeAdmission"`
	RejectedReason          string         `json:"rejectedReason"`
}

// ManagedActionRequest is retained unchanged by the browser until its journal
// resolves. A retry must use the same UUID and the same complete contract.
type ManagedActionRequest struct {
	OperationUUID        string  `json:"operation_uuid"`
	Action               string  `json:"action"`
	ExpectedGeneration   uint64  `json:"expected_generation"`
	ExpectedInstanceUUID *string `json:"expected_instance_uuid"`
	CPUHotaddMax         *int    `json:"cpu_hotadd_max,omitempty"`
}

// Sentinel errors returned by manager client implementations. The handlers
// map them onto stable HTTP statuses and API error codes.
var (
	ErrManagerUnavailable = errors.New("managed VMs manager unavailable")
	ErrVMNotFound         = errors.New("managed VM not found")
	ErrOperationNotFound  = errors.New("managed VM operation not found")
	ErrActionConflict     = errors.New("a power operation is already in progress")
	ErrActionNotEligible  = errors.New("guest is not eligible for the requested action")
	ErrActionInvalid      = errors.New("unsupported power action")
	ErrAdmissionUnknown   = errors.New("managed VM admission unknown")
)

// ManagerClient is the interface production code calls for every managed VMs
// request. Request data never supplies command paths or roots; the client is
// constructed from configuration alone. Until the manager side lands,
// production wiring points at the stub helper that reports unavailability.
type ManagerClient interface {
	Inventory(ctx context.Context) (*ManagedInventory, error)
	VM(ctx context.Context, vmUUID string) (*ManagedVMDetail, error)
	Observation(ctx context.Context, vmUUID string) (*ManagedObservation, error)
	Operations(ctx context.Context, vmUUID string) (*ManagedOperationHistory, error)
	Operation(ctx context.Context, vmUUID, operationUUID string) (*ManagedOperation, error)
	Action(ctx context.Context, vmUUID string, request ManagedActionRequest) (*ManagedActionResponse, error)
}

// computeFreshness derives the projection's freshness flag from the observed
// timestamp and the current time.
func computeFreshness(observedAt *time.Time, now time.Time) bool {
	if observedAt == nil || observedAt.IsZero() {
		return false
	}

	age := now.Sub(*observedAt)
	return age >= 0 && age <= ObservationFreshnessWindow
}
