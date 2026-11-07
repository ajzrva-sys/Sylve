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
	'cancelled'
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
	ramBytes: z.number().int().nonnegative(),
	state: ManagedRuntimeStateSchema,
	instanceUuid: z.string(),
	observedAt: z.string().nullable(),
	fresh: z.boolean(),
	startEligible: z.boolean(),
	shutdownEligible: z.boolean(),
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
	ramBytes: z.number().int().nonnegative(),
	definitionReadable: z.boolean(),
	definitionReason: z.string(),
	observation: ManagedObservationSchema,
	startEligible: z.boolean(),
	shutdownEligible: z.boolean(),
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

export const ManagedActionRequestSchema = z.object({
	action: z.enum(['start', 'shutdown'])
});
export type ManagedActionRequest = z.infer<typeof ManagedActionRequestSchema>;

export const ManagedActionResponseSchema = z.object({
	accepted: z.boolean(),
	operationUuid: z.string(),
	action: z.string(),
	phase: ManagedOperationPhaseSchema,
	rejectedReason: z.string()
});
export type ManagedActionResponse = z.infer<typeof ManagedActionResponseSchema>;
