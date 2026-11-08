// SPDX-License-Identifier: BSD-2-Clause
//
// Copyright (c) 2026 The FreeBSD Foundation.
//
// This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
// of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
// under sponsorship from the FreeBSD Foundation.

package managedvms

import "context"

// StubClient is the production manager client wiring until the native
// manager side lands. It implements ManagerClient and reports the manager as
// unavailable for every call, which surfaces as a stable 503 through the
// API. Production code always goes through the ManagerClient interface, so
// swapping in the real helper requires no route or handler changes.
type StubClient struct{}

func NewStubClient() *StubClient {
	return &StubClient{}
}

func (s *StubClient) Inventory(ctx context.Context) (*ManagedInventory, error) {
	return nil, ErrManagerUnavailable
}

func (s *StubClient) VM(ctx context.Context, vmUUID string) (*ManagedVMDetail, error) {
	return nil, ErrManagerUnavailable
}

func (s *StubClient) Observation(ctx context.Context, vmUUID string) (*ManagedObservation, error) {
	return nil, ErrManagerUnavailable
}

func (s *StubClient) Operations(ctx context.Context, vmUUID string) (*ManagedOperationHistory, error) {
	return nil, ErrManagerUnavailable
}

func (s *StubClient) Operation(ctx context.Context, vmUUID, operationUUID string) (*ManagedOperation, error) {
	return nil, ErrManagerUnavailable
}

func (s *StubClient) Action(ctx context.Context, vmUUID string, request ManagedActionRequest) (*ManagedActionResponse, error) {
	return nil, ErrManagerUnavailable
}
