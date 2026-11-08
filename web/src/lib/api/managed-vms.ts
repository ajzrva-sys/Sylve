/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { readManagedIntent, reconcileManagedIntent } from '$lib/types/managed-vms';
export {
	readManagedIntent,
	saveManagedIntent,
	reconcileManagedIntent
} from '$lib/types/managed-vms';

import type { APIResponse } from '$lib/types/common';
import {
	ManagedActionRequestSchema,
	ManagedActionResponseSchema,
	ManagedInventorySchema,
	ManagedObservationSchema,
	ManagedOperationSchema,
	ManagedOperationHistorySchema,
	ManagedVMDetailSchema,
	type ManagedActionResponse,
	type ManagedActionRequest,
	type ManagedInventory,
	type ManagedObservation,
	type ManagedOperation,
	type ManagedOperationHistory,
	type ManagedVMDetail
} from '$lib/types/managed-vms';
import { apiRequestResult, isAPIResponse, type NodeAPIDataRequestOptions } from '$lib/utils/http';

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
	options?: NodeAPIDataRequestOptions,
	followedOperationUuid?: string | null
): Promise<ManagedOperationHistory | APIResponse> {
	const history = await apiRequestResult(
		`/managed-vms/${uuid}/operations`,
		ManagedOperationHistorySchema,
		'GET',
		undefined,
		options
	);
	if (
		isAPIResponse(history) ||
		!followedOperationUuid ||
		history.operations.some((operation) => operation.uuid === followedOperationUuid)
	)
		return history;
	// An old pending operation may finish outside the newest-50 window. Follow
	// its authoritative single-operation projection until this view changes.
	const followed = await getManagedVMOperation(uuid, followedOperationUuid, options);
	if (isAPIResponse(followed)) return followed;
	return { ...history, operations: [...history.operations, followed] };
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
	request: ManagedActionRequest,
	options?: NodeAPIDataRequestOptions
): Promise<ManagedActionResponse | APIResponse> {
	const body = ManagedActionRequestSchema.parse(request);
	const result = await apiRequestResult(
		`/managed-vms/${uuid}/actions`,
		ManagedActionResponseSchema,
		'POST',
		body,
		options
	);
	if (isAPIResponse(result)) {
		const response = ManagedActionResponseSchema.safeParse(result.data);
		if (
			response.success &&
			response.data.rejectedBeforeAdmission &&
			response.data.operationUuid === request.operation_uuid &&
			options?.hostname
		) {
			reconcileManagedIntent(options.hostname, uuid, request, true);
			return {
				...result,
				message: 'The request was rejected before it was admitted. Refresh state and try again.',
				error: 'The request was rejected before it was admitted. Refresh state and try again.'
			};
		}
	}
	return result;
}

export async function refreshManagedIntent(
	hostname: string,
	uuid: string
): Promise<ManagedActionRequest | null> {
	const intent = readManagedIntent(hostname, uuid);
	if (!intent) return null;
	const operation = await getManagedVMOperation(uuid, intent.operation_uuid, { hostname });
	return reconcileManagedIntent(
		hostname,
		uuid,
		intent,
		!isAPIResponse(operation) &&
			['succeeded', 'failed', 'cancelled', 'reconciled'].includes(operation.phase)
	);
}
