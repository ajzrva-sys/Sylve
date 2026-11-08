import { test } from 'node:test';
import assert from 'node:assert/strict';
import {
	managedIntentKey,
	readManagedIntent,
	saveManagedIntent,
	reconcileManagedIntent
} from '../src/lib/types/managed-vms.ts';

const request = {
	operation_uuid: '11111111-1111-4111-8111-111111111111',
	action: 'start',
	expected_generation: 7,
	expected_instance_uuid: null
};

test('request storage preserves UUID and complete contract across reconnect and local failures', () => {
	const values = new Map();
	globalThis.sessionStorage = {
		getItem: (key) => values.get(key) ?? null,
		setItem: (key, value) => values.set(key, value),
		removeItem: (key) => values.delete(key)
	};
	saveManagedIntent('bsd', 'vm-a', request);
	assert.deepEqual(readManagedIntent('bsd', 'vm-a'), request);
	assert.equal(readManagedIntent('other', 'vm-a'), null);
	assert.equal(readManagedIntent('bsd', 'vm-b'), null);
	sessionStorage.setItem = () => {
		throw new Error('storage full');
	};
	assert.throws(() => saveManagedIntent('bsd', 'vm-a', { ...request, expected_generation: 8 }));
	assert.deepEqual(readManagedIntent('bsd', 'vm-a'), request);
	sessionStorage.removeItem = () => {
		throw new Error('local clear failed');
	};
	assert.throws(() => reconcileManagedIntent('bsd', 'vm-a', request, true));
	assert.deepEqual(readManagedIntent('bsd', 'vm-a'), request);
	values.set(managedIntentKey('bsd', 'vm-a'), '{damaged');
	assert.throws(() => readManagedIntent('bsd', 'vm-a'));
	delete globalThis.sessionStorage;
});

test('a delayed terminal response cannot clear a replacement full contract', async () => {
	const values = new Map();
	globalThis.sessionStorage = {
		getItem: (key) => values.get(key) ?? null,
		setItem: (key, value) => values.set(key, value),
		removeItem: (key) => values.delete(key)
	};
	saveManagedIntent('bsd', 'vm-a', request);
	const old = readManagedIntent('bsd', 'vm-a');
	let resolve;
	const journal = new Promise((done) => {
		resolve = done;
	});
	const pending = (async () => {
		await journal;
		return reconcileManagedIntent('bsd', 'vm-a', old, true);
	})();
	const replacement = {
		...request,
		operation_uuid: '22222222-2222-4222-8222-222222222222',
		expected_generation: 8
	};
	saveManagedIntent('bsd', 'vm-a', replacement);
	resolve();
	assert.deepEqual(await pending, replacement);
	assert.deepEqual(readManagedIntent('bsd', 'vm-a'), replacement);
	assert.deepEqual(reconcileManagedIntent('bsd', 'vm-a', replacement, false), replacement);
	assert.equal(reconcileManagedIntent('bsd', 'vm-a', replacement, true), null);
	delete globalThis.sessionStorage;
});
