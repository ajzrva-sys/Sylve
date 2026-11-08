/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import {
	getManagedVM,
	getManagedVMObservation,
	getManagedVMOperations
} from '$lib/api/managed-vms';
import { cachedFetch, isAPIResponse } from '$lib/utils/http';
import type { ManagedOperationHistory } from '$lib/types/managed-vms';
import type { PageLoad } from './$types';

export const ssr = false;
export const prerender = false;
export const csr = true;

export const load: PageLoad = async ({ params }) => {
	const hostname = params.node;
	const vmUuid = params.vmUuid;

	const [detailResult, observationResult, operationsResult] = await Promise.all([
		cachedFetch(
			`managed-vm-${vmUuid}`,
			async () => await getManagedVM(vmUuid, { hostname }),
			5_000,
			false,
			hostname
		),
		cachedFetch(
			`managed-vm-${vmUuid}-observation`,
			async () => await getManagedVMObservation(vmUuid, { hostname }),
			5_000,
			false,
			hostname
		),
		cachedFetch(
			`managed-vm-${vmUuid}-operations`,
			async () => await getManagedVMOperations(vmUuid, { hostname }),
			1_000,
			false,
			hostname
		)
	]);

	return {
		hostname,
		vmUuid,
		detail: detailResult && !isAPIResponse(detailResult) ? detailResult : null,
		observation: observationResult && !isAPIResponse(observationResult) ? observationResult : null,
		operations:
			operationsResult && !isAPIResponse(operationsResult)
				? (operationsResult as ManagedOperationHistory)
				: { incomplete: true, operations: [] }
	};
};
