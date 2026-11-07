/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import type { APIResponse } from '$lib/types/common';
import {
	ManagedActionRequestSchema,
	ManagedActionResponseSchema,
	ManagedInventorySchema,
	ManagedObservationSchema,
	ManagedOperationSchema,
	ManagedVMDetailSchema,
	type ManagedActionResponse,
	type ManagedInventory,
	type ManagedObservation,
	type ManagedOperation,
	type ManagedVMDetail
} from '$lib/types/managed-vms';
import { apiRequestResult, type NodeAPIDataRequestOptions } from '$lib/utils/http';
import { z } from 'zod/v4';

/**
 * Lists managed guests for the selected node. When the feature is disabled
 * the server answers with enabled=false without consulting the manager, so
 * an APIResponse here means the manager itself could not be reached.
 */
export async function getManagedVMsInventory(
	options?: NodeAPIDataRequestOptions
): Promise<ManagedInventory | APIResponse> {
	return await apiRequestResult('/managed-vms', ManagedInventorySchema, 'GET', undefined, options);
}

export async function getManagedVM(
	uuid: string,
	options?: NodeAPIDataRequestOptions
): Promise<ManagedVMDetail | APIResponse> {
	return await apiRequestResult(
		`/managed-vms/${uuid}`,
		ManagedVMDetailSchema,
		'GET',
		undefined,
		options
	);
}

export async function getManagedVMObservation(
	uuid: string,
	options?: NodeAPIDataRequestOptions
): Promise<ManagedObservation | APIResponse> {
	return await apiRequestResult(
		`/managed-vms/${uuid}/observation`,
		ManagedObservationSchema,
		'GET',
		undefined,
		options
	);
}

export async function getManagedVMOperations(
	uuid: string,
	options?: NodeAPIDataRequestOptions
): Promise<ManagedOperation[] | APIResponse> {
	return await apiRequestResult(
		`/managed-vms/${uuid}/operations`,
		z.array(ManagedOperationSchema),
		'GET',
		undefined,
		options
	);
}

export async function getManagedVMOperation(
	uuid: string,
	operationUuid: string,
	options?: NodeAPIDataRequestOptions
): Promise<ManagedOperation | APIResponse> {
	return await apiRequestResult(
		`/managed-vms/${uuid}/operations/${operationUuid}`,
		ManagedOperationSchema,
		'GET',
		undefined,
		options
	);
}

/**
 * Requests a power action. The server validates eligibility and rejects
 * duplicate or conflicting operations with a 409; the client mirrors the
 * action allowlist through the request schema.
 */
export async function requestManagedVMAction(
	uuid: string,
	action: 'start' | 'shutdown',
	options?: NodeAPIDataRequestOptions
): Promise<ManagedActionResponse | APIResponse> {
	const body = ManagedActionRequestSchema.parse({ action });
	return await apiRequestResult(
		`/managed-vms/${uuid}/actions`,
		ManagedActionResponseSchema,
		'POST',
		body,
		options
	);
}
