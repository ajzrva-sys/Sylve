/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { getManagedVMsInventory } from '$lib/api/managed-vms';
import { isAPIResponse, cachedFetch } from '$lib/utils/http';
import type { ManagedInventory } from '$lib/types/managed-vms';
import type { PageLoad } from './$types';

export const ssr = false;
export const prerender = false;
export const csr = true;

export const load: PageLoad = async ({ params }) => {
	const hostname = params.node;
	const result = await cachedFetch(
		'managed-vms-inventory',
		async () => await getManagedVMsInventory({ hostname }),
		5_000,
		false,
		hostname
	);

	return {
		hostname,
		inventory:
			result && !isAPIResponse(result) ? result : ({ enabled: false, vms: [] } as ManagedInventory)
	};
};
