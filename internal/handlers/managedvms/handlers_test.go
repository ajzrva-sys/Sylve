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
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/alchemillahq/sylve/internal"
	"github.com/alchemillahq/sylve/internal/handlers/middleware"
	"github.com/alchemillahq/sylve/internal/testutil"
	"github.com/gin-gonic/gin"
)

type fakeManager struct {
	inventory        *ManagedInventory
	inventoryErr     error
	inventoryCalls   int
	vm               *ManagedVMDetail
	vmErr            error
	vmCalls          int
	observation      *ManagedObservation
	observationErr   error
	observationCalls int
	operations       []ManagedOperation
	operationsErr    error
	operationsCalls  int
	operation        *ManagedOperation
	operationErr     error
	operationCalls   int
	actionResp       *ManagedActionResponse
	actionErr        error
	actionCalls      int
	lastAction       string
	lastActionUUID   string
	lastRequest      ManagedActionRequest
}

func (f *fakeManager) Inventory(ctx context.Context) (*ManagedInventory, error) {
	f.inventoryCalls++
	return f.inventory, f.inventoryErr
}

func (f *fakeManager) VM(ctx context.Context, vmUUID string) (*ManagedVMDetail, error) {
	f.vmCalls++
	return f.vm, f.vmErr
}

func (f *fakeManager) Observation(ctx context.Context, vmUUID string) (*ManagedObservation, error) {
	f.observationCalls++
	return f.observation, f.observationErr
}

func (f *fakeManager) Operations(ctx context.Context, vmUUID string) (*ManagedOperationHistory, error) {
	f.operationsCalls++
	return &ManagedOperationHistory{Operations: f.operations}, f.operationsErr
}

func (f *fakeManager) Operation(ctx context.Context, vmUUID, operationUUID string) (*ManagedOperation, error) {
	f.operationCalls++
	return f.operation, f.operationErr
}

func (f *fakeManager) Action(ctx context.Context, vmUUID string, request ManagedActionRequest) (*ManagedActionResponse, error) {
	f.actionCalls++
	f.lastAction = request.Action
	f.lastActionUUID = vmUUID
	f.lastRequest = request
	return f.actionResp, f.actionErr
}

func sampleInventory() *ManagedInventory {
	observedAt := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	return &ManagedInventory{
		Enabled: true,
		VMs: []ManagedVMSummary{
			{
				UUID:             "vm-1",
				Name:             "web",
				ConfigGeneration: 3,
				Profile:          "small",
				VCPUs:            2,
				RAMBytes:         4 << 30,
				State:            RuntimeRunning,
				InstanceUUID:     "inst-1",
				ObservedAt:       &observedAt,
				StartEligible:    false,
				ShutdownEligible: true,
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

func newHandlerTestRouter(t *testing.T, h *Handler, middlewares ...gin.HandlerFunc) *gin.Engine {
	t.Helper()

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(middlewares...)
	r.GET("/api/managed-vms", h.Inventory)
	r.GET("/api/managed-vms/:uuid", h.VM)
	r.GET("/api/managed-vms/:uuid/observation", h.Observation)
	r.GET("/api/managed-vms/:uuid/operations", h.Operations)
	r.GET("/api/managed-vms/:uuid/operations/:operationUuid", h.Operation)
	r.POST("/api/managed-vms/:uuid/actions", h.Action)
	return r
}

func enabledHandler(fake *fakeManager) *Handler {
	return &Handler{client: fake, enabled: func() bool { return true }, now: time.Now}
}

func disabledHandler(fake *fakeManager) *Handler {
	return &Handler{client: fake, enabled: func() bool { return false }, now: time.Now}
}

func decodeResponse[T any](t *testing.T, rr *httptest.ResponseRecorder) internal.APIResponse[T] {
	t.Helper()
	return testutil.DecodeJSONResponse[internal.APIResponse[T]](t, rr)
}

func TestInventoryHappyPath(t *testing.T) {
	fake := &fakeManager{inventory: sampleInventory()}
	r := newHandlerTestRouter(t, enabledHandler(fake))

	rr := testutil.PerformRequest(t, r, http.MethodGet, "/api/managed-vms", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
	}

	response := decodeResponse[ManagedInventory](t, rr)
	if response.Status != "success" {
		t.Fatalf("status = %q, want success", response.Status)
	}
	if !response.Data.Enabled {
		t.Fatal("expected inventory to report enabled")
	}
	if len(response.Data.VMs) != 1 {
		t.Fatalf("vms = %d, want 1", len(response.Data.VMs))
	}
	if response.Data.VMs[0].UUID != "vm-1" {
		t.Fatalf("vm uuid = %q, want vm-1", response.Data.VMs[0].UUID)
	}
	if fake.inventoryCalls != 1 {
		t.Fatalf("manager inventory calls = %d, want 1", fake.inventoryCalls)
	}
}

func TestInventoryDisabledDoesNotCallManager(t *testing.T) {
	fake := &fakeManager{}
	r := newHandlerTestRouter(t, disabledHandler(fake))

	rr := testutil.PerformRequest(t, r, http.MethodGet, "/api/managed-vms", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
	}

	response := decodeResponse[ManagedInventory](t, rr)
	if response.Status != "success" {
		t.Fatalf("status = %q, want success", response.Status)
	}
	if response.Data.Enabled {
		t.Fatal("expected inventory to report disabled")
	}
	if len(response.Data.VMs) != 0 {
		t.Fatalf("vms = %d, want 0", len(response.Data.VMs))
	}
	if fake.inventoryCalls != 0 {
		t.Fatal("disabled inventory must not call the manager")
	}
}

func TestInventoryManagerUnavailable(t *testing.T) {
	fake := &fakeManager{inventoryErr: ErrManagerUnavailable}
	r := newHandlerTestRouter(t, enabledHandler(fake))

	rr := testutil.PerformRequest(t, r, http.MethodGet, "/api/managed-vms", nil, nil)
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusServiceUnavailable)
	}

	response := decodeResponse[ManagedInventory](t, rr)
	if response.Message != "managed_vms_unavailable" {
		t.Fatalf("message = %q, want managed_vms_unavailable", response.Message)
	}
}

func TestVMDetailHappyPath(t *testing.T) {
	observedAt := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	fake := &fakeManager{vm: &ManagedVMDetail{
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
		},
		StartEligible:    false,
		ShutdownEligible: true,
	}}
	r := newHandlerTestRouter(t, enabledHandler(fake))

	rr := testutil.PerformRequest(t, r, http.MethodGet, "/api/managed-vms/vm-1", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
	}

	response := decodeResponse[ManagedVMDetail](t, rr)
	if response.Data.UUID != "vm-1" || response.Data.Name != "web" {
		t.Fatalf("unexpected detail: %+v", response.Data)
	}
}

func TestVMDetailNotFound(t *testing.T) {
	fake := &fakeManager{vmErr: ErrVMNotFound}
	r := newHandlerTestRouter(t, enabledHandler(fake))

	rr := testutil.PerformRequest(t, r, http.MethodGet, "/api/managed-vms/missing", nil, nil)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusNotFound)
	}

	response := decodeResponse[ManagedVMDetail](t, rr)
	if response.Message != "managed_vm_not_found" {
		t.Fatalf("message = %q, want managed_vm_not_found", response.Message)
	}
}

func TestVMDetailDisabledDoesNotCallManager(t *testing.T) {
	fake := &fakeManager{}
	r := newHandlerTestRouter(t, disabledHandler(fake))

	rr := testutil.PerformRequest(t, r, http.MethodGet, "/api/managed-vms/vm-1", nil, nil)
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusServiceUnavailable)
	}
	if fake.vmCalls != 0 {
		t.Fatal("disabled detail must not call the manager")
	}
}

func TestObservationUnavailableIsSeparateFromNotFound(t *testing.T) {
	fake := &fakeManager{observation: &ManagedObservation{
		Available: false,
		Reason:    "manager restarting",
	}}
	r := newHandlerTestRouter(t, enabledHandler(fake))

	rr := testutil.PerformRequest(t, r, http.MethodGet, "/api/managed-vms/vm-1/observation", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d (unavailable observation is not an error)", rr.Code, http.StatusOK)
	}

	response := decodeResponse[ManagedObservation](t, rr)
	if response.Data.Available {
		t.Fatal("expected unavailable observation")
	}
	if response.Data.Reason != "manager restarting" {
		t.Fatalf("reason = %q, want manager restarting", response.Data.Reason)
	}
}

func TestObservationNotFoundIs404(t *testing.T) {
	fake := &fakeManager{observationErr: ErrVMNotFound}
	r := newHandlerTestRouter(t, enabledHandler(fake))

	rr := testutil.PerformRequest(t, r, http.MethodGet, "/api/managed-vms/missing/observation", nil, nil)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusNotFound)
	}
}

func TestObservationFreshnessWindow(t *testing.T) {
	fixedNow := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	recent := fixedNow.Add(-10 * time.Second)
	stale := fixedNow.Add(-time.Hour)

	fake := &fakeManager{observation: &ManagedObservation{
		Available:    true,
		Fresh:        true,
		State:        RuntimeRunning,
		ObservedAt:   &recent,
		InstanceUUID: "inst-1",
	}}
	h := enabledHandler(fake)
	h.now = func() time.Time { return fixedNow }
	r := newHandlerTestRouter(t, h)

	rr := testutil.PerformRequest(t, r, http.MethodGet, "/api/managed-vms/vm-1/observation", nil, nil)
	response := decodeResponse[ManagedObservation](t, rr)
	if !response.Data.Fresh {
		t.Fatal("expected recent observation to be fresh")
	}

	fake.observation.ObservedAt = &stale
	rr = testutil.PerformRequest(t, r, http.MethodGet, "/api/managed-vms/vm-1/observation", nil, nil)
	response = decodeResponse[ManagedObservation](t, rr)
	if response.Data.Fresh {
		t.Fatal("expected stale observation to be reported as not fresh")
	}

	fake.observation.ObservedAt = nil
	rr = testutil.PerformRequest(t, r, http.MethodGet, "/api/managed-vms/vm-1/observation", nil, nil)
	response = decodeResponse[ManagedObservation](t, rr)
	if response.Data.Fresh {
		t.Fatal("expected observation without a timestamp to be reported as not fresh")
	}
}

func TestInventoryAppliesFreshness(t *testing.T) {
	fixedNow := time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC)
	stale := fixedNow.Add(-time.Hour)

	fake := &fakeManager{inventory: sampleInventory()}
	fake.inventory.VMs[0].ObservedAt = &stale
	h := enabledHandler(fake)
	h.now = func() time.Time { return fixedNow }
	r := newHandlerTestRouter(t, h)

	rr := testutil.PerformRequest(t, r, http.MethodGet, "/api/managed-vms", nil, nil)
	response := decodeResponse[ManagedInventory](t, rr)
	if response.Data.VMs[0].Fresh {
		t.Fatal("expected stale inventory observation to be reported as not fresh")
	}
}

func TestOperationsHappyPath(t *testing.T) {
	fake := &fakeManager{operations: []ManagedOperation{
		{
			UUID:      "op-1",
			Action:    "shutdown",
			Phase:     OperationSucceeded,
			CreatedAt: time.Date(2026, 11, 7, 11, 0, 0, 0, time.UTC),
			Outcome:   "graceful_shutdown",
			Steps: []ManagedOperationStep{
				{Name: "announce", Phase: OperationSucceeded},
				{Name: "power-off", Phase: OperationSucceeded},
			},
		},
	}}
	r := newHandlerTestRouter(t, enabledHandler(fake))

	rr := testutil.PerformRequest(t, r, http.MethodGet, "/api/managed-vms/vm-1/operations", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
	}

	response := decodeResponse[ManagedOperationHistory](t, rr)
	if len(response.Data.Operations) != 1 || response.Data.Operations[0].UUID != "op-1" {
		t.Fatalf("unexpected operations: %+v", response.Data)
	}
}

func TestOperationsVMNotFound(t *testing.T) {
	fake := &fakeManager{operationsErr: ErrVMNotFound}
	r := newHandlerTestRouter(t, enabledHandler(fake))

	rr := testutil.PerformRequest(t, r, http.MethodGet, "/api/managed-vms/missing/operations", nil, nil)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusNotFound)
	}
}

func TestOperationHappyPath(t *testing.T) {
	fake := &fakeManager{operation: &ManagedOperation{
		UUID:      "op-1",
		Action:    "start",
		Phase:     OperationRunning,
		CreatedAt: time.Date(2026, 11, 7, 11, 0, 0, 0, time.UTC),
		Steps: []ManagedOperationStep{
			{Name: "allocate", Phase: OperationSucceeded},
			{Name: "launch", Phase: OperationRunning},
		},
	}}
	r := newHandlerTestRouter(t, enabledHandler(fake))

	rr := testutil.PerformRequest(t, r, http.MethodGet, "/api/managed-vms/vm-1/operations/op-1", nil, nil)
	if rr.Code != http.StatusOK {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusOK)
	}

	response := decodeResponse[ManagedOperation](t, rr)
	if response.Data.UUID != "op-1" || response.Data.Action != "start" {
		t.Fatalf("unexpected operation: %+v", response.Data)
	}
}

func TestOperationNotFound(t *testing.T) {
	fake := &fakeManager{operationErr: ErrOperationNotFound}
	r := newHandlerTestRouter(t, enabledHandler(fake))

	rr := testutil.PerformRequest(t, r, http.MethodGet, "/api/managed-vms/vm-1/operations/missing", nil, nil)
	if rr.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusNotFound)
	}

	response := decodeResponse[ManagedOperation](t, rr)
	if response.Message != "managed_vm_operation_not_found" {
		t.Fatalf("message = %q, want managed_vm_operation_not_found", response.Message)
	}
}

func TestActionStartHappyPath(t *testing.T) {
	fake := &fakeManager{actionResp: &ManagedActionResponse{
		Accepted:      true,
		OperationUUID: "op-9",
		Action:        "start",
		Phase:         OperationQueued,
	}}
	r := newHandlerTestRouter(t, enabledHandler(fake))

	rr := testutil.PerformJSONRequest(t, r, http.MethodPost, "/api/managed-vms/11111111-1111-4111-8111-111111111111/actions", []byte(`{"operation_uuid":"33333333-3333-4333-8333-333333333333","action":"start","expected_generation":1,"expected_instance_uuid":null}`))
	if rr.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d: %s", rr.Code, http.StatusAccepted, rr.Body.String())
	}

	response := decodeResponse[ManagedActionResponse](t, rr)
	if !response.Data.Accepted || response.Data.OperationUUID != "op-9" {
		t.Fatalf("unexpected action response: %+v", response.Data)
	}
	if fake.lastAction != "start" || fake.lastActionUUID != "11111111-1111-4111-8111-111111111111" {
		t.Fatalf("manager invoked with action=%q uuid=%q, want start/vm-1", fake.lastAction, fake.lastActionUUID)
	}
}

func TestActionCPUAddReachesManager(t *testing.T) {
	fake := &fakeManager{actionResp: &ManagedActionResponse{
		Accepted:      true,
		OperationUUID: "op-9",
		Action:        "cpu-add",
		Phase:         OperationQueued,
	}}
	r := newHandlerTestRouter(t, enabledHandler(fake))

	rr := testutil.PerformJSONRequest(t, r, http.MethodPost, "/api/managed-vms/11111111-1111-4111-8111-111111111111/actions", []byte(`{"operation_uuid":"33333333-3333-4333-8333-333333333333","action":"cpu-add","expected_generation":1,"expected_instance_uuid":"44444444-4444-4444-8444-444444444444"}`))
	if rr.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d: %s", rr.Code, http.StatusAccepted, rr.Body.String())
	}
	if fake.lastAction != "cpu-add" {
		t.Fatalf("manager action = %q, want cpu-add", fake.lastAction)
	}
}

func TestActionPrepareReachesManager(t *testing.T) {
	fake := &fakeManager{actionResp: &ManagedActionResponse{
		Accepted: true, OperationUUID: "op-9", Action: "prepare", Phase: OperationQueued,
	}}
	r := newHandlerTestRouter(t, enabledHandler(fake))
	rr := testutil.PerformJSONRequest(t, r, http.MethodPost, "/api/managed-vms/11111111-1111-4111-8111-111111111111/actions", []byte(`{"operation_uuid":"33333333-3333-4333-8333-333333333333","action":"prepare","expected_generation":1,"expected_instance_uuid":null}`))
	if rr.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d: %s", rr.Code, http.StatusAccepted, rr.Body.String())
	}
	if fake.lastAction != "prepare" {
		t.Fatalf("manager action = %q, want prepare", fake.lastAction)
	}
}

func TestActionCPUCapacityReachesManager(t *testing.T) {
	fake := &fakeManager{actionResp: &ManagedActionResponse{
		Accepted: true, OperationUUID: "op-9", Action: "cpu-capacity", Phase: OperationQueued,
	}}
	r := newHandlerTestRouter(t, enabledHandler(fake))
	rr := testutil.PerformJSONRequest(t, r, http.MethodPost, "/api/managed-vms/11111111-1111-4111-8111-111111111111/actions", []byte(`{"operation_uuid":"33333333-3333-4333-8333-333333333333","action":"cpu-capacity","expected_generation":1,"expected_instance_uuid":null,"cpu_hotadd_max":4}`))
	if rr.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d: %s", rr.Code, http.StatusAccepted, rr.Body.String())
	}
	if fake.lastAction != "cpu-capacity" || fake.lastRequest.CPUHotaddMax == nil || *fake.lastRequest.CPUHotaddMax != 4 {
		t.Fatalf("manager request = %+v", fake.lastRequest)
	}
}

func TestActionCPUCapacityRequiresMaximum(t *testing.T) {
	fake := &fakeManager{}
	r := newHandlerTestRouter(t, enabledHandler(fake))
	rr := testutil.PerformJSONRequest(t, r, http.MethodPost, "/api/managed-vms/11111111-1111-4111-8111-111111111111/actions", []byte(`{"operation_uuid":"33333333-3333-4333-8333-333333333333","action":"cpu-capacity","expected_generation":1,"expected_instance_uuid":null}`))
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusBadRequest)
	}
	if fake.actionCalls != 0 {
		t.Fatal("cpu-capacity without a maximum must not reach the manager")
	}
}

func TestActionCPUAddRequiresInstance(t *testing.T) {
	fake := &fakeManager{}
	r := newHandlerTestRouter(t, enabledHandler(fake))

	rr := testutil.PerformJSONRequest(t, r, http.MethodPost, "/api/managed-vms/11111111-1111-4111-8111-111111111111/actions", []byte(`{"operation_uuid":"33333333-3333-4333-8333-333333333333","action":"cpu-add","expected_generation":1,"expected_instance_uuid":null}`))
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusBadRequest)
	}
	if fake.actionCalls != 0 {
		t.Fatal("cpu-add without an instance must not reach the manager")
	}
}

func TestActionRecoverReachesManager(t *testing.T) {
	fake := &fakeManager{actionResp: &ManagedActionResponse{
		Accepted: true, OperationUUID: "op-9", Action: "recover", Phase: OperationQueued,
	}}
	r := newHandlerTestRouter(t, enabledHandler(fake))
	body := []byte(`{"operation_uuid":"33333333-3333-4333-8333-333333333333","action":"recover","expected_generation":1,"expected_instance_uuid":"44444444-4444-4444-8444-444444444444"}`)
	rr := testutil.PerformJSONRequest(t, r, http.MethodPost, "/api/managed-vms/11111111-1111-4111-8111-111111111111/actions", body)
	if rr.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d: %s", rr.Code, http.StatusAccepted, rr.Body.String())
	}
	if fake.actionCalls != 1 || fake.lastAction != "recover" || fake.lastRequest.ExpectedInstanceUUID == nil {
		t.Fatalf("manager request = %+v calls=%d", fake.lastRequest, fake.actionCalls)
	}
}

func TestActionRecoverExtraFieldDoesNotReachManager(t *testing.T) {
	fake := &fakeManager{}
	r := newHandlerTestRouter(t, enabledHandler(fake))
	body := []byte(`{"operation_uuid":"33333333-3333-4333-8333-333333333333","action":"recover","expected_generation":1,"expected_instance_uuid":"44444444-4444-4444-8444-444444444444","note":"extra"}`)
	rr := testutil.PerformJSONRequest(t, r, http.MethodPost, "/api/managed-vms/11111111-1111-4111-8111-111111111111/actions", body)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusBadRequest)
	}
	if fake.actionCalls != 0 {
		t.Fatal("recover with an extra field must not reach the manager")
	}
}

func TestActionRecoverWithoutInstanceDoesNotReachManager(t *testing.T) {
	fake := &fakeManager{}
	r := newHandlerTestRouter(t, enabledHandler(fake))
	body := []byte(`{"operation_uuid":"33333333-3333-4333-8333-333333333333","action":"recover","expected_generation":1,"expected_instance_uuid":null}`)
	rr := testutil.PerformJSONRequest(t, r, http.MethodPost, "/api/managed-vms/11111111-1111-4111-8111-111111111111/actions", body)
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusBadRequest)
	}
	if fake.actionCalls != 0 {
		t.Fatal("recover rejected by the action validator must not reach the manager")
	}
}

func TestActionRejectsUnknownActionBeforeManager(t *testing.T) {
	fake := &fakeManager{}
	r := newHandlerTestRouter(t, enabledHandler(fake))

	rr := testutil.PerformJSONRequest(t, r, http.MethodPost, "/api/managed-vms/11111111-1111-4111-8111-111111111111/actions", []byte(`{"operation_uuid":"33333333-3333-4333-8333-333333333333","action":"hibernate","expected_generation":1,"expected_instance_uuid":null}`))
	if rr.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusBadRequest)
	}

	response := decodeResponse[ManagedActionResponse](t, rr)
	if response.Message != "managed_vm_action_invalid" {
		t.Fatalf("message = %q, want managed_vm_action_invalid", response.Message)
	}
	if fake.actionCalls != 0 {
		t.Fatal("invalid action must not reach the manager")
	}
}

func TestActionConflict(t *testing.T) {
	fake := &fakeManager{actionErr: ErrActionConflict}
	r := newHandlerTestRouter(t, enabledHandler(fake))

	rr := testutil.PerformJSONRequest(t, r, http.MethodPost, "/api/managed-vms/11111111-1111-4111-8111-111111111111/actions", []byte(`{"operation_uuid":"33333333-3333-4333-8333-333333333333","action":"shutdown","expected_generation":1,"expected_instance_uuid":"44444444-4444-4444-8444-444444444444"}`))
	if rr.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusConflict)
	}

	response := decodeResponse[ManagedActionResponse](t, rr)
	if response.Message != "managed_vm_action_conflict" {
		t.Fatalf("message = %q, want managed_vm_action_conflict", response.Message)
	}
}

func TestActionNotEligible(t *testing.T) {
	fake := &fakeManager{actionErr: ErrActionNotEligible}
	r := newHandlerTestRouter(t, enabledHandler(fake))

	rr := testutil.PerformJSONRequest(t, r, http.MethodPost, "/api/managed-vms/11111111-1111-4111-8111-111111111111/actions", []byte(`{"operation_uuid":"33333333-3333-4333-8333-333333333333","action":"start","expected_generation":1,"expected_instance_uuid":null}`))
	if rr.Code != http.StatusConflict {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusConflict)
	}

	response := decodeResponse[ManagedActionResponse](t, rr)
	if response.Message != "managed_vm_action_not_eligible" {
		t.Fatalf("message = %q, want managed_vm_action_not_eligible", response.Message)
	}
}

func TestActionVMNotFound(t *testing.T) {
	fake := &fakeManager{actionErr: ErrVMNotFound}
	r := newHandlerTestRouter(t, enabledHandler(fake))

	rr := testutil.PerformJSONRequest(t, r, http.MethodPost, "/api/managed-vms/22222222-2222-4222-8222-222222222222/actions", []byte(`{"operation_uuid":"33333333-3333-4333-8333-333333333333","action":"start","expected_generation":1,"expected_instance_uuid":null}`))
	if rr.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusNotFound)
	}
}

func TestActionDisabledDoesNotCallManager(t *testing.T) {
	fake := &fakeManager{}
	r := newHandlerTestRouter(t, disabledHandler(fake))

	rr := testutil.PerformJSONRequest(t, r, http.MethodPost, "/api/managed-vms/11111111-1111-4111-8111-111111111111/actions", []byte(`{"operation_uuid":"33333333-3333-4333-8333-333333333333","action":"start","expected_generation":1,"expected_instance_uuid":null}`))
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusServiceUnavailable)
	}

	response := decodeResponse[ManagedActionResponse](t, rr)
	if response.Message != "managed_vms_disabled" {
		t.Fatalf("message = %q, want managed_vms_disabled", response.Message)
	}
	if fake.actionCalls != 0 {
		t.Fatal("disabled action must not call the manager")
	}
}

func TestActionRequestBodyLimit(t *testing.T) {
	fake := &fakeManager{}
	r := newHandlerTestRouter(
		t,
		enabledHandler(fake),
		middleware.LimitRequestBody(MaxRequestBodyBytes),
	)

	oversized := make([]byte, MaxRequestBodyBytes+1)
	for i := range oversized {
		oversized[i] = 'x'
	}
	payload, err := json.Marshal(map[string]string{"action": "start", "padding": string(oversized)})
	if err != nil {
		t.Fatalf("marshal payload: %v", err)
	}

	rr := testutil.PerformJSONRequest(t, r, http.MethodPost, "/api/managed-vms/11111111-1111-4111-8111-111111111111/actions", payload)
	if rr.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusRequestEntityTooLarge)
	}

	response := decodeResponse[ManagedActionResponse](t, rr)
	if response.Message != "request_body_too_large" {
		t.Fatalf("message = %q, want request_body_too_large", response.Message)
	}
}

func TestActionResponseNeverEstablishesRuntimeState(t *testing.T) {
	fake := &fakeManager{actionResp: &ManagedActionResponse{
		Accepted:      true,
		OperationUUID: "op-1",
		Action:        "start",
		Phase:         OperationQueued,
	}}
	r := newHandlerTestRouter(t, enabledHandler(fake))

	rr := testutil.PerformJSONRequest(t, r, http.MethodPost, "/api/managed-vms/11111111-1111-4111-8111-111111111111/actions", []byte(`{"operation_uuid":"33333333-3333-4333-8333-333333333333","action":"start","expected_generation":1,"expected_instance_uuid":null}`))
	if rr.Code != http.StatusAccepted {
		t.Fatalf("status = %d, want %d", rr.Code, http.StatusAccepted)
	}

	body := rr.Body.Bytes()
	for _, forbidden := range []string{"\"state\"", "\"running\"", "\"stopped\"", "\"starting\"", "\"paused\"", "\"exited\""} {
		if bytesContains(body, forbidden) {
			t.Fatalf("action response must not establish runtime state, found %s in %s", forbidden, body)
		}
	}
}

func bytesContains(haystack []byte, needle string) bool {
	return len(needle) > 0 && len(haystack) >= len(needle) && containsBytes(haystack, needle)
}

func containsBytes(haystack []byte, needle string) bool {
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if string(haystack[i:i+len(needle)]) == needle {
			return true
		}
	}
	return false
}

func TestActionUnknownAdmissionCarriesOriginalUUIDWithout202(t *testing.T) {
	fake := &fakeManager{actionErr: ErrAdmissionUnknown, actionResp: &ManagedActionResponse{OperationUUID: clientOp, Action: "start", Phase: OperationOutcomePending}}
	r := newHandlerTestRouter(t, enabledHandler(fake))
	payload := `{"operation_uuid":"` + clientOp + `","action":"start","expected_generation":7,"expected_instance_uuid":null}`
	rr := testutil.PerformJSONRequest(t, r, http.MethodPost, "/api/managed-vms/"+clientVM+"/actions", []byte(payload))
	if rr.Code != http.StatusServiceUnavailable {
		t.Fatalf("status %d: %s", rr.Code, rr.Body.String())
	}
	response := decodeResponse[ManagedActionResponse](t, rr)
	if response.Data.OperationUUID != clientOp || response.Data.Accepted {
		t.Fatal(response)
	}
}
func TestActionRejectsIncompleteExtraDuplicateAndTrailingContract(t *testing.T) {
	valid := `{"operation_uuid":"` + clientOp + `","action":"start","expected_generation":7,"expected_instance_uuid":null}`
	for _, body := range []string{`{"action":"start"}`, valid[:len(valid)-1] + `,"extra":null}`, valid[:len(valid)-1] + `,"action":"start"}`, valid + ` {}`, `null`} {
		fake := &fakeManager{}
		r := newHandlerTestRouter(t, enabledHandler(fake))
		rr := testutil.PerformJSONRequest(t, r, http.MethodPost, "/api/managed-vms/"+clientVM+"/actions", []byte(body))
		if rr.Code != http.StatusBadRequest || fake.actionCalls != 0 {
			t.Fatalf("invalid contract invoked manager %d %s", rr.Code, rr.Body.String())
		}
	}
}
func TestObservationUnavailableOrFutureIsNeverFresh(t *testing.T) {
	now := time.Now()
	future := now.Add(time.Minute)
	for _, observation := range []ManagedObservation{{Available: false, Fresh: true, ObservedAt: &now}, {Available: true, Fresh: true, ObservedAt: &future}} {
		fake := &fakeManager{observation: &observation}
		h := enabledHandler(fake)
		h.now = func() time.Time { return now }
		r := newHandlerTestRouter(t, h)
		rr := testutil.PerformRequest(t, r, http.MethodGet, "/api/managed-vms/vm-1/observation", nil, nil)
		if decodeResponse[ManagedObservation](t, rr).Data.Fresh {
			t.Fatal("invalid freshness")
		}
	}
}
