/**
 * SPDX-License-Identifier: BSD-2-Clause
 *
 * Copyright (c) 2026 The FreeBSD Foundation.
 *
 * Managed VMs API model validation tests. Run from web/ with:
 *   node --test tests/
 */

import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
	ManagedActionRequestSchema,
	ManagedActionResponseSchema,
	ManagedInventorySchema,
	ManagedObservationSchema,
	ManagedOperationPhaseSchema,
	ManagedOperationSchema,
	ManagedRuntimeStateSchema,
	ManagedVMSummarySchema
} from '../src/lib/types/managed-vms.ts';

const observedAt = '2026-11-07T12:00:00Z';

const validSummary = {
	uuid: 'vm-1',
	name: 'web',
	configGeneration: 3,
	profile: 'small',
	vcpus: 2,
	cpuOnline: 2,
	cpuHotaddMax: 4,
	ramBytes: 4294967296,
	state: 'running',
	instanceUuid: 'inst-1',
	observedAt,
	fresh: true,
	prepared: true,
	startEligible: false,
	shutdownEligible: true,
	cpuHotaddEligible: true,
	cpuHotaddReason: '',
	eligibilityReason: 'already running',
	currentOperation: {
		uuid: 'op-1',
		action: 'start',
		phase: 'running',
		createdAt: '2026-11-07T11:59:00Z',
		latestStep: { name: 'launch', phase: 'running' }
	}
};

test('ManagedInventorySchema accepts a valid inventory', () => {
	const parsed = ManagedInventorySchema.parse({
		enabled: true,
		vms: [validSummary]
	});
	assert.equal(parsed.enabled, true);
	assert.equal(parsed.vms[0].uuid, 'vm-1');
	assert.equal(parsed.vms[0].vcpus, 2);
});

test('ManagedInventorySchema accepts the disabled projection', () => {
	const parsed = ManagedInventorySchema.parse({ enabled: false, vms: [] });
	assert.equal(parsed.enabled, false);
	assert.equal(parsed.vms.length, 0);
});

test('ManagedInventorySchema rejects missing vms', () => {
	assert.throws(() => ManagedInventorySchema.parse({ enabled: true }));
});

test('ManagedVMSummarySchema accepts a no-managed-runtime summary', () => {
	const parsed = ManagedVMSummarySchema.parse({
		...validSummary,
		state: 'no-managed-runtime',
		instanceUuid: '',
		observedAt: null,
		fresh: false,
		currentOperation: null
	});
	assert.equal(parsed.state, 'no-managed-runtime');
	assert.equal(parsed.observedAt, null);
});

test('ManagedRuntimeStateSchema accepts all runtime states', () => {
	for (const state of [
		'no-managed-runtime',
		'starting',
		'running',
		'paused',
		'exited',
		'unknown',
		'recovery-required'
	]) {
		assert.equal(ManagedRuntimeStateSchema.parse(state), state);
	}
});

test('ManagedRuntimeStateSchema rejects operation phases', () => {
	assert.throws(() => ManagedRuntimeStateSchema.parse('succeeded'));
	assert.throws(() => ManagedRuntimeStateSchema.parse('queued'));
});

test('ManagedVMSummarySchema rejects an invalid runtime state', () => {
	assert.throws(() =>
		ManagedVMSummarySchema.parse({ ...validSummary, state: 'definitely-not-a-state' })
	);
});

test('ManagedVMSummarySchema strips fields outside the allowlist', () => {
	const parsed = ManagedVMSummarySchema.parse({
		...validSummary,
		pythonPath: '/usr/local/bin/python3',
		managerPath: '/usr/local/libexec/sylve/managed-vms-helper',
		stateRoot: '/var/db/sylve/managed-vms',
		socket: '/var/run/helper.sock',
		token: 'secret-token',
		rawOutput: 'subprocess output',
		args: ['--unsafe']
	});
	assert.equal('pythonPath' in parsed, false);
	assert.equal('managerPath' in parsed, false);
	assert.equal('stateRoot' in parsed, false);
	assert.equal('socket' in parsed, false);
	assert.equal('token' in parsed, false);
	assert.equal('rawOutput' in parsed, false);
	assert.equal('args' in parsed, false);
});

test('ManagedObservationSchema accepts an unavailable observation', () => {
	const parsed = ManagedObservationSchema.parse({
		available: false,
		reason: 'manager restarting',
		state: 'unknown',
		instanceUuid: '',
		observedAt: null,
		fresh: false
	});
	assert.equal(parsed.available, false);
	assert.equal(parsed.reason, 'manager restarting');
});

test('ManagedObservationSchema accepts an available observation', () => {
	const parsed = ManagedObservationSchema.parse({
		available: true,
		reason: '',
		state: 'running',
		instanceUuid: 'inst-1',
		observedAt,
		fresh: true
	});
	assert.equal(parsed.available, true);
	assert.equal(parsed.instanceUuid, 'inst-1');
});

test('ManagedOperationPhaseSchema accepts all phases', () => {
	for (const phase of [
		'queued',
		'running',
		'succeeded',
		'failed',
		'cancelled',
		'outcome-pending',
		'recovery-required',
		'reconciled'
	]) {
		assert.equal(ManagedOperationPhaseSchema.parse(phase), phase);
	}
});

test('ManagedOperationSchema accepts a completed operation with steps', () => {
	const parsed = ManagedOperationSchema.parse({
		uuid: 'op-1',
		action: 'shutdown',
		phase: 'succeeded',
		createdAt: '2026-11-07T11:00:00Z',
		outcome: 'graceful_shutdown',
		steps: [
			{ name: 'announce', phase: 'succeeded' },
			{ name: 'power-off', phase: 'succeeded' }
		]
	});
	assert.equal(parsed.steps.length, 2);
	assert.equal(parsed.outcome, 'graceful_shutdown');
});

test('ManagedActionRequestSchema requires the complete immutable contract', () => {
	const request = {
		operation_uuid: '11111111-1111-4111-8111-111111111111',
		action: 'start',
		expected_generation: 7,
		expected_instance_uuid: null
	};
	assert.deepEqual(ManagedActionRequestSchema.parse(request), request);
	assert.equal(
		ManagedActionRequestSchema.parse({
			...request,
			action: 'shutdown',
			expected_instance_uuid: '22222222-2222-4222-8222-222222222222'
		}).action,
		'shutdown'
	);
	for (const value of [
		{ action: 'start' },
		{ ...request, action: 'hibernate' },
		{ ...request, extra: null },
		{ ...request, expected_generation: 0 }
	])
		assert.throws(() => ManagedActionRequestSchema.parse(value));
});

test('ManagedActionResponseSchema never carries runtime state', () => {
	const parsed = ManagedActionResponseSchema.parse({
		accepted: true,
		operationUuid: 'op-9',
		action: 'start',
		phase: 'queued',
		rejectedReason: '',
		state: 'running',
		stopped: true
	});
	assert.equal('state' in parsed, false);
	assert.equal('stopped' in parsed, false);
	assert.equal(parsed.accepted, true);
	assert.equal(parsed.operationUuid, 'op-9');
});

test('ManagedActionResponseSchema accepts a rejected response', () => {
	const parsed = ManagedActionResponseSchema.parse({
		accepted: false,
		operationUuid: '',
		action: 'shutdown',
		phase: 'queued',
		rejectedReason: 'operation already in progress'
	});
	assert.equal(parsed.accepted, false);
	assert.equal(parsed.rejectedReason, 'operation already in progress');
});
