// SPDX-License-Identifier: BSD-2-Clause
package managedvms

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"sync"
	"syscall"
	"time"

	"github.com/alchemillahq/sylve/internal"
)

const managerOutputLimit = 4 << 20

var canonicalUUID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)
var stepIdentifier = regexp.MustCompile(`^[a-z][a-z0-9-]{0,95}$`)

// ExecClient invokes only the configured interpreter/helper/root. Request data
// supplies validated identifiers, never executable names or arbitrary arguments.
type ExecClient struct {
	config           internal.ManagedVMsConfig
	admissionTimeout time.Duration
}

func NewExecClient(config internal.ManagedVMsConfig) *ExecClient {
	return &ExecClient{config: config, admissionTimeout: 5 * time.Second}
}

type nativeEnvelope struct {
	Version          *int            `json:"version"`
	Error            *int            `json:"error"`
	RecoveryRequired *bool           `json:"recovery_required"`
	Code             string          `json:"code"`
	Admitted         bool            `json:"admitted"`
	VMUUID           string          `json:"vm_uuid"`
	OperationUUID    string          `json:"operation_uuid"`
	Result           json.RawMessage `json:"result"`
}

func validEnvelope(n nativeEnvelope) bool {
	return n.Version != nil && *n.Version == 1 && n.Error != nil && (*n.Error == 0 || *n.Error == 1)
}

// limitWriter keeps memory bounded while still consuming all output. Oversized
// replies are errors, not truncated JSON accepted as a successful projection.
type limitWriter struct {
	data  bytes.Buffer
	total int64
}

func (w *limitWriter) Write(p []byte) (int, error) {
	n := len(p)
	w.total += int64(n)
	if left := managerOutputLimit - w.data.Len(); left > 0 {
		if len(p) > left {
			p = p[:left]
		}
		_, _ = w.data.Write(p)
	}
	return n, nil
}
func (c *ExecClient) argv(args ...string) []string {
	return append([]string{c.config.ManagerPath, "--root", c.config.StateRoot}, args...)
}
func commandEnvironment(cmd *exec.Cmd) {
	cmd.Env = []string{"PATH=/sbin:/bin:/usr/sbin:/usr/bin:/usr/local/bin", "LANG=C"}
}
func (c *ExecClient) read(ctx context.Context, sub, vm, operation string, target any) error {
	if (vm != "" && !canonicalUUID.MatchString(vm)) || (operation != "" && !canonicalUUID.MatchString(operation)) {
		return ErrVMNotFound
	}
	deadline := 5 * time.Second
	if sub == "observe" {
		deadline = 2 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, deadline)
	defer cancel()
	args := []string{"--web-read", sub}
	if vm != "" {
		args = append(args, "--vm", vm)
	}
	if operation != "" {
		args = append(args, "--operation-uuid", operation)
	}
	cmd := exec.CommandContext(ctx, c.config.PythonPath, c.argv(args...)...)
	commandEnvironment(cmd)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if err == syscall.ESRCH {
			return os.ErrProcessDone
		}
		return err
	}
	cmd.WaitDelay = time.Second
	var out limitWriter
	cmd.Stdout = &out
	cmd.Stderr = io.Discard
	runErr := cmd.Run()
	if out.total > managerOutputLimit {
		return ErrManagerUnavailable
	}
	var envelope nativeEnvelope
	if json.Unmarshal(out.data.Bytes(), &envelope) != nil || !validEnvelope(envelope) {
		return ErrManagerUnavailable
	}
	if *envelope.Error != 0 {
		if envelope.Code == "vm-not-found" {
			return ErrVMNotFound
		}
		return ErrManagerUnavailable
	}
	if runErr != nil {
		return ErrManagerUnavailable
	}
	if len(bytes.TrimSpace(envelope.Result)) == 0 || bytes.TrimSpace(envelope.Result)[0] != '{' || json.Unmarshal(envelope.Result, target) != nil {
		return ErrManagerUnavailable
	}
	return nil
}

type nativeDefinition struct {
	UUID         string          `json:"vm_uuid"`
	Name         string          `json:"name"`
	Generation   uint64          `json:"generation"`
	Profile      string          `json:"profile"`
	VCPUs        int             `json:"vcpus"`
	CPUHotaddMax int             `json:"cpu_hotadd_max"`
	CPUBoot      int             `json:"cpu_boot"`
	RAMBytes     uint64          `json:"ram_bytes"`
	Deleted      bool            `json:"deleted"`
	Expanded     json.RawMessage `json:"expanded_configuration"`
	Runtime      *struct {
		Instance  string `json:"instance_uuid"`
		CPUOnline int    `json:"cpu_online"`
	} `json:"runtime"`
	LinkedIncomplete bool            `json:"linked_clone_incomplete"`
	RestorePending   json.RawMessage `json:"restore_pending"`
	RestoreRecovery  json.RawMessage `json:"restore_recovery_required"`
	Checkpoint       json.RawMessage `json:"checkpoint_head"`
}
type nativeVM struct {
	Definition nativeDefinition `json:"definition"`
	Busy       bool             `json:"lock_busy"`
}
type nativeObservationValue struct {
	State string `json:"state"`
}
type nativeObservationEntry struct {
	Generation  uint64                 `json:"generation"`
	Instance    string                 `json:"instance_uuid"`
	ObservedNS  int64                  `json:"observed_ns"`
	Observation nativeObservationValue `json:"observation"`
}
type nativeObservation struct {
	nativeObservationEntry
	Accepted  bool                    `json:"accepted"`
	Stale     bool                    `json:"stale"`
	Busy      bool                    `json:"busy"`
	Discarded bool                    `json:"discarded"`
	Previous  *nativeObservationEntry `json:"previous"`
}

func runtimeState(value string) RuntimeState {
	switch value {
	case "defined":
		return RuntimeNoManagedRuntime
	case "starting":
		return RuntimeStarting
	case "running":
		return RuntimeRunning
	case "paused":
		return RuntimePaused
	case "exited":
		return RuntimeExited
	case "recovery-required":
		return RuntimeRecoveryRequired
	default:
		return RuntimeUnknown
	}
}
func (c *ExecClient) observation(ctx context.Context, vm string, d nativeDefinition) (*ManagedObservation, error) {
	var n nativeObservation
	if err := c.read(ctx, "observe", vm, "", &n); err != nil {
		return nil, err
	}
	entry := n.nativeObservationEntry
	if !n.Accepted && n.Previous != nil {
		entry = *n.Previous
	}
	result := &ManagedObservation{State: runtimeState(entry.Observation.State), InstanceUUID: entry.Instance}
	if entry.ObservedNS > 0 {
		observed := time.Unix(0, entry.ObservedNS).UTC()
		result.ObservedAt = &observed
	}
	instance := ""
	if d.Runtime != nil {
		instance = d.Runtime.Instance
	}
	result.Available = n.Accepted && !n.Stale && !n.Busy && !n.Discarded && entry.Generation == d.Generation && entry.Instance == instance
	result.Fresh = result.Available && computeFreshness(result.ObservedAt, time.Now())
	if !result.Available {
		result.Reason = "Observation unavailable; showing the last accepted state"
	}
	return result, nil
}
func (c *ExecClient) Observation(ctx context.Context, vm string) (*ManagedObservation, error) {
	var n nativeVM
	if err := c.read(ctx, "vm", vm, "", &n); err != nil {
		return nil, err
	}
	return c.observation(ctx, vm, n.Definition)
}

type nativeStep struct {
	Name  string `json:"name"`
	Phase string `json:"phase"`
}
type nativeOperation struct {
	UUID       string       `json:"operation_uuid"`
	Action     string       `json:"action"`
	Phase      string       `json:"phase"`
	CreatedNS  int64        `json:"created_ns"`
	Damaged    bool         `json:"damaged"`
	Steps      []nativeStep `json:"steps"`
	Projection struct {
		State  string `json:"state"`
		Result struct {
			Slot       int    `json:"slot"`
			Generation int    `json:"generation"`
			STA        string `json:"sta"`
			CPUOnline  int    `json:"cpu_online"`
		} `json:"result"`
	} `json:"projection"`
}
type nativeOperations struct {
	Unresolved []nativeOperation `json:"unresolved"`
	Terminal   []nativeOperation `json:"terminal"`
	Operations []nativeOperation `json:"operations"`
	Incomplete bool              `json:"history_incomplete"`
}

func operationPhase(state string) OperationPhase {
	switch state {
	case "in-progress":
		return OperationRunning
	case "outcome-pending":
		return OperationOutcomePending
	case "committed":
		return OperationSucceeded
	case "cancelled":
		return OperationCancelled
	case "reconciled":
		return OperationReconciled
	default:
		return OperationRecoveryRequired
	}
}
func operationPending(phase OperationPhase) bool {
	return phase == OperationQueued || phase == OperationRunning || phase == OperationOutcomePending || phase == OperationRecoveryRequired
}
func projectOperation(n nativeOperation) ManagedOperation {
	phase := operationPhase(n.Projection.State)
	if n.Damaged {
		phase = OperationRecoveryRequired
	}
	action := "other"
	switch n.Action {
	case "stop":
		action = "shutdown"
	case "start", "shutdown", "cpu-add", "prepare", "cpu-capacity", "create", "define", "checkpoint", "restore", "recover", "delete", "coordinator-start", "coordinator-stop":
		action = n.Action
	}
	result := ManagedOperation{UUID: n.UUID, Action: action, Phase: phase, CreatedAt: time.Unix(0, n.CreatedNS).UTC(), Steps: []ManagedOperationStep{}}
	for _, step := range n.Steps {
		name := "manager-step"
		if stepIdentifier.MatchString(step.Name) {
			name = step.Name
		}
		p := OperationRunning
		if step.Phase == "done" {
			p = OperationSucceeded
		}
		result.Steps = append(result.Steps, ManagedOperationStep{Name: name, Phase: p})
	}
	switch phase {
	case OperationSucceeded:
		result.Outcome = "Committed"
		published := n.Projection.Result
		if published.STA != "" {
			result.Outcome = fmt.Sprintf("Published CPU slot %d, generation %d, status 0x%s",
				published.Slot, published.Generation, published.STA)
		}
	case OperationCancelled:
		result.Outcome = "Cancelled"
	case OperationReconciled:
		result.Outcome = "Reconciled by explicit recovery"
	case OperationRecoveryRequired:
		result.Outcome = "Recovery required"
		if n.Damaged {
			result.Outcome = "Journal unreadable; history incomplete"
		}
	case OperationOutcomePending:
		result.Outcome = "Native work busy; outcome pending"
	}
	return result
}
func (c *ExecClient) operations(ctx context.Context, vm, operation string) (*ManagedOperationHistory, error) {
	sub := "operations"
	if operation != "" {
		sub = "operation"
	}
	var n nativeOperations
	if err := c.read(ctx, sub, vm, operation, &n); err != nil {
		return nil, err
	}
	if operation == "" && (n.Unresolved == nil || n.Terminal == nil) {
		return nil, ErrManagerUnavailable
	}
	if operation != "" && n.Operations == nil {
		return nil, ErrManagerUnavailable
	}
	all := append(n.Unresolved, n.Terminal...)
	if operation != "" {
		all = n.Operations
	}
	result := make([]ManagedOperation, 0, len(all))
	for _, op := range all {
		result = append(result, projectOperation(op))
	}
	return &ManagedOperationHistory{Incomplete: n.Incomplete, Operations: result}, nil
}
func (c *ExecClient) Operations(ctx context.Context, vm string) (*ManagedOperationHistory, error) {
	return c.operations(ctx, vm, "")
}
func (c *ExecClient) Operation(ctx context.Context, vm, operation string) (*ManagedOperation, error) {
	all, err := c.operations(ctx, vm, operation)
	if err != nil {
		return nil, err
	}
	if len(all.Operations) != 1 {
		return nil, ErrOperationNotFound
	}
	return &all.Operations[0], nil
}
func activeSummary(ops []ManagedOperation) *ManagedOperationSummary {
	for _, op := range ops {
		if operationPending(op.Phase) {
			s := &ManagedOperationSummary{UUID: op.UUID, Action: op.Action, Phase: op.Phase, CreatedAt: op.CreatedAt}
			if len(op.Steps) > 0 {
				step := op.Steps[len(op.Steps)-1]
				s.LatestStep = &step
			}
			return s
		}
	}
	return nil
}
func present(raw json.RawMessage) bool {
	return len(raw) > 0 && string(raw) != "null" && string(raw) != "false"
}
func (c *ExecClient) VM(ctx context.Context, vm string) (*ManagedVMDetail, error) {
	var n nativeVM
	if err := c.read(ctx, "vm", vm, "", &n); err != nil {
		return nil, err
	}
	d := n.Definition
	result := &ManagedVMDetail{UUID: vm, Name: d.Name, ConfigGeneration: d.Generation, Profile: d.Profile, VCPUs: d.VCPUs, RAMBytes: d.RAMBytes, DefinitionReadable: d.UUID == vm && d.Generation > 0, EligibilityReason: "Guest is not eligible for a power action"}
	observation, err := c.observation(ctx, vm, d)
	if err != nil {
		observation = &ManagedObservation{Available: false, State: RuntimeUnknown, Reason: "Observation unavailable"}
		if d.Runtime != nil {
			observation.InstanceUUID = d.Runtime.Instance
		}
	}
	result.Observation = *observation
	ops, historyError := c.Operations(ctx, vm)
	if ops != nil {
		result.CurrentOperation = activeSummary(ops.Operations)
	}
	blocked := historyError != nil || (ops != nil && ops.Incomplete) || !result.DefinitionReadable || n.Busy || d.Deleted || result.CurrentOperation != nil
	result.Prepared = present(d.Expanded)
	result.CPUHotaddMax = d.CPUHotaddMax
	result.CPUOnline = d.VCPUs
	if d.CPUBoot > result.CPUOnline {
		result.CPUOnline = d.CPUBoot
	}
	if d.Runtime != nil && d.Runtime.CPUOnline > 0 {
		result.CPUOnline = d.Runtime.CPUOnline
	}
	result.StartEligible = !blocked && observation.Available && observation.Fresh && observation.State == RuntimeNoManagedRuntime && d.Runtime == nil && present(d.Expanded) && !d.LinkedIncomplete && !present(d.RestorePending) && !present(d.RestoreRecovery) && !present(d.Checkpoint)
	result.ShutdownEligible = !blocked && d.Runtime != nil && observation.Available && observation.Fresh && observation.State == RuntimeRunning && observation.InstanceUUID == d.Runtime.Instance
	result.CPUHotaddEligible = result.ShutdownEligible && d.CPUHotaddMax > result.CPUOnline && d.CPUHotaddMax <= 32
	switch {
	case result.CPUHotaddEligible:
		result.CPUHotaddReason = ""
	case !result.ShutdownEligible:
		result.CPUHotaddReason = "The guest must be running"
	case d.CPUHotaddMax <= 0:
		result.CPUHotaddReason = "CPU hot-add is not configured for this guest"
	default:
		result.CPUHotaddReason = "Every configured CPU slot is already published"
	}
	if historyError != nil || (ops != nil && ops.Incomplete) {
		result.EligibilityReason = "Operation history incomplete or unavailable"
	}
	if result.StartEligible || result.ShutdownEligible || result.CPUHotaddEligible {
		result.EligibilityReason = ""
	}
	return result, nil
}
func (c *ExecClient) Inventory(ctx context.Context) (*ManagedInventory, error) {
	var n struct {
		Inventory []struct {
			UUID       string `json:"vm_uuid"`
			Name       string `json:"name"`
			Generation uint64 `json:"generation"`
			Profile    string `json:"profile"`
			Instance   string `json:"instance_uuid"`
			Deleted    bool   `json:"deleted"`
			Damaged    bool   `json:"damaged"`
		} `json:"inventory"`
	}
	if err := c.read(ctx, "inventory", "", "", &n); err != nil {
		return nil, err
	}
	if n.Inventory == nil {
		return nil, ErrManagerUnavailable
	}
	result := &ManagedInventory{Enabled: true, VMs: []ManagedVMSummary{}}
	for _, row := range n.Inventory {
		if row.Deleted {
			continue
		}
		if row.Damaged {
			result.VMs = append(result.VMs, ManagedVMSummary{UUID: row.UUID, Name: row.Name, State: RuntimeUnknown, EligibilityReason: "Definition unreadable"})
			continue
		}
		d, err := c.VM(ctx, row.UUID)
		if err != nil {
			result.VMs = append(result.VMs, ManagedVMSummary{UUID: row.UUID, Name: row.Name, ConfigGeneration: row.Generation, Profile: row.Profile, InstanceUUID: row.Instance, State: RuntimeUnknown, EligibilityReason: "Guest details unavailable"})
			continue
		}
		result.VMs = append(result.VMs, ManagedVMSummary{UUID: d.UUID, Name: d.Name, ConfigGeneration: d.ConfigGeneration, Profile: d.Profile, VCPUs: d.VCPUs, CPUOnline: d.CPUOnline, CPUHotaddMax: d.CPUHotaddMax, RAMBytes: d.RAMBytes, State: d.Observation.State, InstanceUUID: d.Observation.InstanceUUID, ObservedAt: d.Observation.ObservedAt, Fresh: d.Observation.Fresh, Prepared: d.Prepared, StartEligible: d.StartEligible, ShutdownEligible: d.ShutdownEligible, CPUHotaddEligible: d.CPUHotaddEligible, CPUHotaddReason: d.CPUHotaddReason, EligibilityReason: d.EligibilityReason, CurrentOperation: d.CurrentOperation})
	}
	return result, nil
}

func validAction(vm string, r ManagedActionRequest) bool {
	if !canonicalUUID.MatchString(vm) || !canonicalUUID.MatchString(r.OperationUUID) || r.ExpectedGeneration == 0 {
		return false
	}
	switch r.Action {
	case "start", "prepare":
		return r.ExpectedInstanceUUID == nil && r.CPUHotaddMax == nil
	case "cpu-capacity":
		return r.ExpectedInstanceUUID == nil && r.CPUHotaddMax != nil && *r.CPUHotaddMax > 1 && *r.CPUHotaddMax <= 32
	case "shutdown", "cpu-add", "recover":
		return r.ExpectedInstanceUUID != nil && canonicalUUID.MatchString(*r.ExpectedInstanceUUID) && r.CPUHotaddMax == nil
	default:
		return false
	}
}
func actionError(code string) error {
	switch code {
	case "stale-generation", "vm-lock-busy", "competing-work", "generation-mismatch", "instance-mismatch", "conflict", "operation-conflict", "busy", "competing-operation":
		return ErrActionConflict
	case "ineligible":
		return ErrActionNotEligible
	case "unknown-admission":
		return ErrAdmissionUnknown
	default:
		return ErrManagerUnavailable
	}
}

// Action starts an independent helper. The goroutine owns both drains and Wait;
// no HTTP cancellation, timeout or disconnected caller can cancel admitted work.
func (c *ExecClient) Action(_ context.Context, vm string, r ManagedActionRequest) (*ManagedActionResponse, error) {
	if !validAction(vm, r) {
		return nil, ErrActionInvalid
	}
	response := &ManagedActionResponse{OperationUUID: r.OperationUUID, Action: r.Action, Phase: OperationOutcomePending, RejectedReason: "Admission unknown; query this operation UUID"}
	payload, _ := json.Marshal(r)
	cmd := exec.Command(c.config.PythonPath, c.argv("--web-action", "--vm", vm)...)
	commandEnvironment(cmd)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Stdin = bytes.NewReader(append(payload, '\n'))
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return response, ErrManagerUnavailable
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		_ = stdout.Close()
		return response, ErrManagerUnavailable
	}
	if err = cmd.Start(); err != nil {
		_ = stdout.Close()
		_ = stderr.Close()
		return response, ErrManagerUnavailable
	}
	type admission struct {
		value *ManagedActionResponse
		err   error
	}
	replies := make(chan admission, 1)
	var once sync.Once
	publish := func(value *ManagedActionResponse, err error) { once.Do(func() { replies <- admission{value, err} }) }
	go func() {
		drained := make(chan struct{})
		go func() { _, _ = io.Copy(io.Discard, stderr); close(drained) }()
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 4096), managerOutputLimit+1)
		for scanner.Scan() {
			var n nativeEnvelope
			if json.Unmarshal(scanner.Bytes(), &n) != nil || !validEnvelope(n) {
				publish(response, ErrAdmissionUnknown)
				continue
			}
			if n.Admitted && *n.Error == 0 && n.OperationUUID == r.OperationUUID && n.VMUUID == vm {
				publish(&ManagedActionResponse{Accepted: true, OperationUUID: r.OperationUUID, Action: r.Action, Phase: OperationRunning}, nil)
				continue
			}
			if *n.Error != 0 {
				rejected := *response
				switch n.Code {
				case "stale-generation", "instance-mismatch", "conflict", "vm-lock-busy", "competing-work", "ineligible":
					if n.RecoveryRequired != nil && !*n.RecoveryRequired {
						rejected.RejectedBeforeAdmission = true
						rejected.RejectedReason = n.Code
						rejected.Phase = OperationFailed
					}
				}
				if rejected.RejectedBeforeAdmission {
					publish(&rejected, actionError(n.Code))
				} else {
					publish(response, ErrAdmissionUnknown)
				}
				continue
			}
			var duplicate struct {
				Operation  string `json:"operation_uuid"`
				VM         string `json:"vm_uuid"`
				Duplicate  bool   `json:"duplicate"`
				Phase      string `json:"phase"`
				Projection struct {
					State string `json:"state"`
				} `json:"projection"`
			}
			if json.Unmarshal(n.Result, &duplicate) == nil && duplicate.Duplicate && duplicate.Operation == r.OperationUUID && duplicate.VM == vm {
				phase := operationPhase(duplicate.Projection.State)
				if duplicate.Phase == "committed" {
					phase = OperationSucceeded
				}
				publish(&ManagedActionResponse{OperationUUID: r.OperationUUID, Action: r.Action, Phase: phase}, nil)
			}
		}
		// Scanner stops on an oversized line; still consume the remainder and reap.
		_, _ = io.Copy(io.Discard, stdout)
		<-drained
		_ = cmd.Wait()
		publish(response, ErrAdmissionUnknown)
	}()
	timer := time.NewTimer(c.admissionTimeout)
	defer timer.Stop()
	select {
	case reply := <-replies:
		return reply.value, reply.err
	case <-timer.C:
		return response, ErrAdmissionUnknown
	}
}

var _ ManagerClient = (*ExecClient)(nil)
