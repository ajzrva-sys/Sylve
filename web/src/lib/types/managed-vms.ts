/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * This software was developed by Hayzam Sherif <hayzam@alchemilla.io>
 * of Alchemilla Ventures Pvt. Ltd. <hello@alchemilla.io>,
 * under sponsorship from the FreeBSD Foundation.
 */

import { z } from 'zod/v4';

export const ManagedRuntimeStateSchema = z.enum([
	'no-managed-runtime',
	'starting',
	'running',
	'paused',
	'exited',
	'unknown',
	'recovery-required'
]);
export type ManagedRuntimeState = z.infer<typeof ManagedRuntimeStateSchema>;

export const ManagedOperationPhaseSchema = z.enum([
	'queued',
	'running',
	'succeeded',
	'failed',
	'cancelled',
	'outcome-pending',
	'recovery-required',
	'reconciled'
]);
export type ManagedOperationPhase = z.infer<typeof ManagedOperationPhaseSchema>;

export const ManagedOperationStepSchema = z.object({
	name: z.string(),
	phase: ManagedOperationPhaseSchema
});
export type ManagedOperationStep = z.infer<typeof ManagedOperationStepSchema>;

export const ManagedOperationSummarySchema = z.object({
	uuid: z.string(),
	action: z.string(),
	phase: ManagedOperationPhaseSchema,
	createdAt: z.string(),
	latestStep: ManagedOperationStepSchema.nullable()
});
export type ManagedOperationSummary = z.infer<typeof ManagedOperationSummarySchema>;

export const ManagedVMSummarySchema = z.object({
	uuid: z.string(),
	name: z.string(),
	configGeneration: z.number().int().nonnegative(),
	profile: z.string(),
	vcpus: z.number().int().nonnegative(),
	cpuOnline: z.number().int().nonnegative(),
	cpuHotaddMax: z.number().int().nonnegative(),
	ramBytes: z.number().int().nonnegative(),
	state: ManagedRuntimeStateSchema,
	instanceUuid: z.string(),
	observedAt: z.string().nullable(),
	fresh: z.boolean(),
	prepared: z.boolean(),
	startEligible: z.boolean(),
	shutdownEligible: z.boolean(),
	cpuHotaddEligible: z.boolean(),
	cpuHotaddReason: z.string(),
	eligibilityReason: z.string(),
	currentOperation: ManagedOperationSummarySchema.nullable()
});
export type ManagedVMSummary = z.infer<typeof ManagedVMSummarySchema>;

export const ManagedInventorySchema = z.object({
	enabled: z.boolean(),
	vms: z.array(ManagedVMSummarySchema)
});
export type ManagedInventory = z.infer<typeof ManagedInventorySchema>;

export const ManagedObservationSchema = z.object({
	available: z.boolean(),
	reason: z.string(),
	state: ManagedRuntimeStateSchema,
	instanceUuid: z.string(),
	observedAt: z.string().nullable(),
	fresh: z.boolean()
});
export type ManagedObservation = z.infer<typeof ManagedObservationSchema>;

export const ManagedVMDetailSchema = z.object({
	uuid: z.string(),
	name: z.string(),
	configGeneration: z.number().int().nonnegative(),
	profile: z.string(),
	vcpus: z.number().int().nonnegative(),
	cpuOnline: z.number().int().nonnegative(),
	cpuHotaddMax: z.number().int().nonnegative(),
	ramBytes: z.number().int().nonnegative(),
	definitionReadable: z.boolean(),
	definitionReason: z.string(),
	observation: ManagedObservationSchema,
	prepared: z.boolean(),
	startEligible: z.boolean(),
	shutdownEligible: z.boolean(),
	cpuHotaddEligible: z.boolean(),
	cpuHotaddReason: z.string(),
	eligibilityReason: z.string(),
	currentOperation: ManagedOperationSummarySchema.nullable()
});
export type ManagedVMDetail = z.infer<typeof ManagedVMDetailSchema>;

export const ManagedOperationSchema = z.object({
	uuid: z.string(),
	action: z.string(),
	phase: ManagedOperationPhaseSchema,
	createdAt: z.string(),
	outcome: z.string(),
	steps: z.array(ManagedOperationStepSchema)
});
export type ManagedOperation = z.infer<typeof ManagedOperationSchema>;

export const ManagedActionRequestSchema = z
	.object({
		operation_uuid: z.uuid(),
		action: z.enum(['start', 'shutdown', 'cpu-add', 'prepare', 'cpu-capacity', 'recover']),
		expected_generation: z.number().int().positive(),
		expected_instance_uuid: z.uuid().nullable(),
		cpu_hotadd_max: z.number().int().min(2).max(32).optional()
	})
	.strict()
	.superRefine((value, context) => {
		if (value.action === 'cpu-capacity' && value.cpu_hotadd_max === undefined) {
			context.addIssue({
				code: 'custom',
				path: ['cpu_hotadd_max'],
				message: 'cpu-capacity requires cpu_hotadd_max'
			});
		}
		if (value.action !== 'cpu-capacity' && value.cpu_hotadd_max !== undefined) {
			context.addIssue({
				code: 'custom',
				path: ['cpu_hotadd_max'],
				message: 'cpu_hotadd_max is only valid for cpu-capacity'
			});
		}
	});
export type ManagedActionRequest = z.infer<typeof ManagedActionRequestSchema>;

export const ManagedActionResponseSchema = z.object({
	accepted: z.boolean(),
	operationUuid: z.string(),
	action: z.string(),
	phase: ManagedOperationPhaseSchema,
	rejectedBeforeAdmission: z.boolean().default(false),
	rejectedReason: z.string()
});
export type ManagedActionResponse = z.infer<typeof ManagedActionResponseSchema>;

export const ManagedOperationHistorySchema = z.object({
	incomplete: z.boolean(),
	operations: z.array(ManagedOperationSchema)
});
export type ManagedOperationHistory = z.infer<typeof ManagedOperationHistorySchema>;

// Save before the first external action. Storage failure prevents submission;
// an uncertain response keeps the original contract for reconnect/retry.
export function managedIntentKey(hostname: string, uuid: string): string {
	return `managed-vm-intent:${encodeURIComponent(hostname)}:${uuid}`;
}
export function readManagedIntent(hostname: string, uuid: string): ManagedActionRequest | null {
	const value = sessionStorage.getItem(managedIntentKey(hostname, uuid));
	return value === null ? null : ManagedActionRequestSchema.parse(JSON.parse(value));
}
export function saveManagedIntent(
	hostname: string,
	uuid: string,
	request: ManagedActionRequest
): void {
	sessionStorage.setItem(
		managedIntentKey(hostname, uuid),
		JSON.stringify(ManagedActionRequestSchema.parse(request))
	);
}
export function sameManagedIntent(
	left: ManagedActionRequest | null,
	right: ManagedActionRequest
): boolean {
	return (
		left !== null &&
		left.operation_uuid === right.operation_uuid &&
		left.action === right.action &&
		left.expected_generation === right.expected_generation &&
		left.expected_instance_uuid === right.expected_instance_uuid &&
		left.cpu_hotadd_max === right.cpu_hotadd_max
	);
}
// An older journal response must never delete a replacement request.
export function reconcileManagedIntent(
	hostname: string,
	uuid: string,
	expected: ManagedActionRequest,
	resolved: boolean
): ManagedActionRequest | null {
	const current = readManagedIntent(hostname, uuid);
	if (!resolved || !sameManagedIntent(current, expected)) return current;
	sessionStorage.removeItem(managedIntentKey(hostname, uuid));
	return null;
}
