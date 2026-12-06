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
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/alchemillahq/sylve/internal"
	"github.com/gin-gonic/gin"
)

const (
	// MaxRequestBodyBytes bounds managed VMs request bodies. Power actions
	// are tiny; anything larger is rejected before binding.
	MaxRequestBodyBytes int64 = 64 << 10
)

type Handler struct {
	client  ManagerClient
	enabled func() bool
	now     func() time.Time
}

func NewHandler(client ManagerClient, enabled func() bool) *Handler {
	if enabled == nil {
		enabled = func() bool { return false }
	}

	return &Handler{
		client:  client,
		enabled: enabled,
		now:     time.Now,
	}
}

func respondSuccess(c *gin.Context, status int, data any) {
	c.JSON(status, internal.APIResponse[any]{
		Status:  "success",
		Message: "success",
		Data:    data,
	})
}

func respondError(c *gin.Context, status int, code string) {
	c.JSON(status, internal.APIResponse[any]{
		Status:  "error",
		Message: code,
		Error:   code,
		Data:    nil,
	})
}

// Inventory lists managed guests. When the feature is disabled it reports
// enabled=false without invoking the manager at all.
func (h *Handler) Inventory(c *gin.Context) {
	if !h.enabled() {
		respondSuccess(c, http.StatusOK, ManagedInventory{Enabled: false, VMs: []ManagedVMSummary{}})
		return
	}

	inventory, err := h.client.Inventory(c.Request.Context())
	if err != nil {
		respondError(c, http.StatusServiceUnavailable, "managed_vms_unavailable")
		return
	}

	now := h.now()
	vms := inventory.VMs
	if vms == nil {
		vms = []ManagedVMSummary{}
	}
	for i := range vms {
		vms[i].Fresh = vms[i].Fresh && computeFreshness(vms[i].ObservedAt, now)
		if !vms[i].Fresh {
			vms[i].StartEligible = false
			vms[i].ShutdownEligible = false
		}
	}

	respondSuccess(c, http.StatusOK, ManagedInventory{
		Enabled: inventory.Enabled,
		VMs:     vms,
	})
}

func (h *Handler) VM(c *gin.Context) {
	if !h.enabled() {
		respondError(c, http.StatusServiceUnavailable, "managed_vms_disabled")
		return
	}

	detail, err := h.client.VM(c.Request.Context(), c.Param("uuid"))
	if err != nil {
		respondManagerError(c, err)
		return
	}

	detail.Observation.Fresh = detail.Observation.Fresh && detail.Observation.Available && computeFreshness(detail.Observation.ObservedAt, h.now())
	if !detail.Observation.Fresh {
		detail.ShutdownEligible = false
		detail.StartEligible = false
	}

	respondSuccess(c, http.StatusOK, detail)
}

func (h *Handler) Observation(c *gin.Context) {
	if !h.enabled() {
		respondError(c, http.StatusServiceUnavailable, "managed_vms_disabled")
		return
	}

	observation, err := h.client.Observation(c.Request.Context(), c.Param("uuid"))
	if err != nil {
		respondManagerError(c, err)
		return
	}

	// An unavailable observation is a first-class, non-error state. Only a
	// missing VM is an error.
	observation.Fresh = observation.Fresh && observation.Available && computeFreshness(observation.ObservedAt, h.now())

	respondSuccess(c, http.StatusOK, observation)
}

func (h *Handler) Operations(c *gin.Context) {
	if !h.enabled() {
		respondError(c, http.StatusServiceUnavailable, "managed_vms_disabled")
		return
	}

	operations, err := h.client.Operations(c.Request.Context(), c.Param("uuid"))
	if err != nil {
		respondManagerError(c, err)
		return
	}
	if operations == nil {
		operations = &ManagedOperationHistory{Operations: []ManagedOperation{}}
	}

	if operations.Operations == nil {
		operations.Operations = []ManagedOperation{}
	}
	respondSuccess(c, http.StatusOK, operations)
}

func (h *Handler) Operation(c *gin.Context) {
	if !h.enabled() {
		respondError(c, http.StatusServiceUnavailable, "managed_vms_disabled")
		return
	}

	operation, err := h.client.Operation(c.Request.Context(), c.Param("uuid"), c.Param("operationUuid"))
	if err != nil {
		respondManagerError(c, err)
		return
	}

	respondSuccess(c, http.StatusOK, operation)
}

func (h *Handler) Action(c *gin.Context) {
	if !h.enabled() {
		respondError(c, http.StatusServiceUnavailable, "managed_vms_disabled")
		return
	}

	decoder := json.NewDecoder(c.Request.Body)
	fields, err := decodeActionFields(decoder)
	if err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			respondError(c, http.StatusRequestEntityTooLarge, "request_body_too_large")
			return
		}
		respondError(c, http.StatusBadRequest, "invalid_request_body")
		return
	}
	var extra any
	required := fields["operation_uuid"] != nil && fields["action"] != nil && fields["expected_generation"] != nil && fields["expected_instance_uuid"] != nil
	for name := range fields {
		switch name {
		case "operation_uuid", "action", "expected_generation", "expected_instance_uuid", "cpu_hotadd_max":
		default:
			respondError(c, http.StatusBadRequest, "invalid_request_body")
			return
		}
	}
	capacityOnly := len(fields) == 5 && string(fields["action"]) == `"cpu-capacity"` && fields["cpu_hotadd_max"] != nil
	if decoder.Decode(&extra) != io.EOF || !required || (len(fields) != 4 && !capacityOnly) {
		respondError(c, http.StatusBadRequest, "invalid_request_body")
		return
	}
	raw, _ := json.Marshal(fields)
	var request ManagedActionRequest
	if json.Unmarshal(raw, &request) != nil || !validAction(c.Param("uuid"), request) {
		respondError(c, http.StatusBadRequest, "managed_vm_action_invalid")
		return
	}

	response, err := h.client.Action(c.Request.Context(), c.Param("uuid"), request)
	if err != nil {
		if response != nil {
			status := http.StatusServiceUnavailable
			if errors.Is(err, ErrActionConflict) || errors.Is(err, ErrActionNotEligible) {
				status = http.StatusConflict
			}
			code := "managed_vm_admission_unconfirmed"
			if response.RejectedBeforeAdmission {
				code = "managed_vm_action_rejected"
			}
			c.JSON(status, internal.APIResponse[any]{Status: "error", Message: code, Error: code, Data: response})
			return
		}
		respondManagerError(c, err)
		return
	}

	status := http.StatusOK
	if response.Accepted {
		status = http.StatusAccepted
	}
	respondSuccess(c, status, response)
}

func decodeActionFields(decoder *json.Decoder) (map[string]json.RawMessage, error) {
	start, err := decoder.Token()
	if err != nil {
		return nil, err
	}
	if start != json.Delim('{') {
		return nil, errors.New("expected request object")
	}
	fields := map[string]json.RawMessage{}
	for decoder.More() {
		key, err := decoder.Token()
		if err != nil {
			return nil, err
		}
		name, ok := key.(string)
		if !ok || fields[name] != nil {
			return nil, errors.New("duplicate request field")
		}
		var value json.RawMessage
		if err := decoder.Decode(&value); err != nil {
			return nil, err
		}
		fields[name] = value
	}
	_, err = decoder.Token()
	return fields, err
}

func respondManagerError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, ErrVMNotFound):
		respondError(c, http.StatusNotFound, "managed_vm_not_found")
	case errors.Is(err, ErrOperationNotFound):
		respondError(c, http.StatusNotFound, "managed_vm_operation_not_found")
	case errors.Is(err, ErrActionConflict):
		respondError(c, http.StatusConflict, "managed_vm_action_conflict")
	case errors.Is(err, ErrActionNotEligible):
		respondError(c, http.StatusConflict, "managed_vm_action_not_eligible")
	case errors.Is(err, ErrActionInvalid):
		respondError(c, http.StatusBadRequest, "managed_vm_action_invalid")
	case errors.Is(err, ErrManagerUnavailable):
		respondError(c, http.StatusServiceUnavailable, "managed_vms_unavailable")
	default:
		respondError(c, http.StatusServiceUnavailable, "managed_vms_unavailable")
	}
}
