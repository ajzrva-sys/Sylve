<script lang="ts">
	import {
		getManagedVMsInventory,
		requestManagedVMAction,
		readManagedIntent,
		saveManagedIntent,
		refreshManagedIntent
	} from '$lib/api/managed-vms';
	import AlertDialog from '$lib/components/custom/Dialog/Alert.svelte';
	import Search from '$lib/components/custom/TreeTable/Search.svelte';
	import TreeTable from '$lib/components/custom/TreeTable.svelte';
	import Button from '$lib/components/ui/button/button.svelte';
	import { toast } from 'svelte-sonner';
	import type { Column, Row } from '$lib/types/components/tree-table';
	import type {
		ManagedInventory,
		ManagedRuntimeState,
		ManagedActionRequest,
		ManagedVMSummary
	} from '$lib/types/managed-vms';
	import { getAPIErrorMessages, isAPIResponse, updateCache } from '$lib/utils/http';
	import { renderWithIcon } from '$lib/utils/table';
	import { convertDbTime } from '$lib/utils/time';
	import { IsDocumentVisible, resource, useInterval } from 'runed';
	import { untrack } from 'svelte';
	import type { CellComponent } from 'tabulator-tables';

	interface Data {
		hostname: string;
		inventory: ManagedInventory;
	}

	let { data }: { data: Data } = $props();
	let intent = $state<ManagedActionRequest | null>(null);
	let intentError = $state<string | null>(null);

	// svelte-ignore state_referenced_locally
	let inventorySnapshot = data.inventory;
	// svelte-ignore state_referenced_locally
	const inventoryResource = resource(
		() => data.hostname,
		async (hostname, _previousHostname, { signal }) => {
			const result = await getManagedVMsInventory({ hostname, signal });
			if (hostname !== data.hostname) return inventorySnapshot;
			if (result && !isAPIResponse(result)) {
				inventorySnapshot = {
					...result,
					vms: result.vms.map((row) => {
						const previous = inventorySnapshot.vms.find(
							(vm) =>
								vm.uuid === row.uuid &&
								vm.configGeneration === row.configGeneration &&
								vm.instanceUuid === row.instanceUuid
						);
						return previous && !row.fresh && row.observedAt === null
							? { ...row, state: previous.state, observedAt: previous.observedAt }
							: row;
					})
				};
				lastError = null;
				await updateCache('managed-vms-inventory', inventorySnapshot, hostname);
				return inventorySnapshot;
			}
			// Refresh failure: keep the previously rendered inventory so rows
			// are retained, and surface the error separately.
			lastError = {
				message:
					(result && getAPIErrorMessages(result).join(', ')) || 'The manager could not be reached',
				at: new Date()
			};
			return inventorySnapshot;
		},
		{ initialValue: data.inventory }
	);
	const inventory = $derived(
		inventoryResource.current && !isAPIResponse(inventoryResource.current)
			? (inventoryResource.current as ManagedInventory)
			: inventorySnapshot
	);

	let lastError = $state<{ message: string; at: Date } | null>(null);
	let query = $state('');
	let activeRow = $state<Row[] | null>(null);
	let submittingAction = $state<'start' | 'shutdown' | null>(null);
	let confirmAction = $state<'start' | 'shutdown' | null>(null);
	let currentHostname = untrack(() => data.hostname);
	let pageGeneration = 0;

	$effect(() => {
		if (data.hostname === currentHostname) return;
		currentHostname = data.hostname;
		pageGeneration += 1;
		inventorySnapshot = data.inventory;
		inventoryResource.mutate(data.inventory);
		activeRow = null;
		query = '';
		submittingAction = null;
		confirmAction = null;
		lastError = null;
	});

	const visible = new IsDocumentVisible();
	useInterval(5_000, {
		callback: () => {
			if (visible.current && !submittingAction) {
				void inventoryResource.refetch();
			}
		}
	});

	const runtimeStateDisplay: Record<ManagedRuntimeState, [string, string]> = {
		'no-managed-runtime': ['mdi:server-off', 'text-muted-foreground'],
		starting: ['mdi:progress-clock', 'text-blue-400'],
		running: ['mdi:server-network', 'text-green-500'],
		paused: ['mdi:server-minus', 'text-amber-500'],
		exited: ['mdi:server-off', 'text-slate-400'],
		unknown: ['mdi:server-question', 'text-slate-400'],
		'recovery-required': ['mdi:server-security', 'text-red-500']
	};

	function escapeHTML(value: unknown): string {
		return String(value ?? '')
			.replace(/&/g, '&amp;')
			.replace(/</g, '&lt;')
			.replace(/>/g, '&gt;')
			.replace(/"/g, '&quot;')
			.replace(/'/g, '&#39;');
	}

	function formatRam(bytes: number): string {
		if (!Number.isFinite(bytes) || bytes <= 0) return '—';
		const gib = bytes / 1024 / 1024 / 1024;
		if (gib >= 1) return `${gib % 1 === 0 ? gib : gib.toFixed(1)} GiB`;
		return `${Math.round(bytes / 1024 / 1024)} MiB`;
	}

	function formatState(cell: CellComponent): string {
		const row = cell.getRow().getData() as {
			state: ManagedRuntimeState;
			recovery: boolean;
		};
		const [icon, color] = runtimeStateDisplay[row.state] ?? runtimeStateDisplay.unknown;
		const label =
			row.state === 'recovery-required' ? 'Recovery required' : row.state.replaceAll('-', ' ');
		return renderWithIcon(icon, label.charAt(0).toUpperCase() + label.slice(1), color);
	}

	function formatOperation(cell: CellComponent): string {
		const row = cell.getRow().getData() as { currentOperationLabel: string };
		if (!row.currentOperationLabel) return '<span class="text-muted-foreground">—</span>';
		return `<span class="text-muted-foreground">${escapeHTML(row.currentOperationLabel)}</span>`;
	}

	function formatUpdated(cell: CellComponent): string {
		const value = cell.getValue() as string | null;
		if (!value) return '<span class="text-muted-foreground">Never observed</span>';
		return `<span>${escapeHTML(convertDbTime(value))}</span>`;
	}

	function formatName(cell: CellComponent): string {
		const row = cell.getRow().getData() as { name: string; href: string; fresh: boolean };
		const staleness = row.fresh
			? ''
			: renderWithIcon('mdi:clock-alert-outline', 'stale observation', 'text-amber-500');
		return `<a class="font-medium underline-offset-2 hover:underline" href="${escapeHTML(row.href)}">${escapeHTML(row.name)}</a>${staleness}`;
	}

	const columns: Column[] = [
		{ title: 'Name', field: 'name', formatter: formatName, width: 220 },
		{ title: 'State', field: 'state', formatter: formatState, width: 170 },
		{ title: 'vCPU', field: 'vcpus', width: 80 },
		{
			title: 'RAM',
			field: 'ramBytes',
			formatter: (cell) => formatRam(Number(cell.getValue())),
			width: 110
		},
		{
			title: 'Current operation',
			field: 'currentOperationLabel',
			formatter: formatOperation,
			width: 320
		},
		{ title: 'Updated', field: 'observedAt', formatter: formatUpdated, width: 180 }
	];

	const rows = $derived.by((): Row[] =>
		inventory.vms.map((vm) => ({
			id: vm.uuid,
			name: vm.name,
			href: `/${currentHostname}/managed-vms/${vm.uuid}`,
			state: vm.state,
			vcpus: vm.cpuHotaddMax > 0 ? `${vm.cpuOnline}/${vm.cpuHotaddMax}` : vm.cpuOnline,
			ramBytes: vm.ramBytes,
			fresh: vm.fresh,
			observedAt: vm.observedAt,
			startEligible: vm.startEligible,
			shutdownEligible: vm.shutdownEligible,
			eligibilityReason: vm.eligibilityReason,
			currentOperationLabel: vm.currentOperation
				? `${vm.currentOperation.action} · ${vm.currentOperation.phase}${vm.currentOperation.latestStep ? ` · ${vm.currentOperation.latestStep.name}` : ''}`
				: ''
		}))
	);

	const selectedVM = $derived.by((): ManagedVMSummary | null => {
		const selectedRow = activeRow?.[0];
		if (!selectedRow || activeRow?.length !== 1) return null;
		return inventory.vms.find((vm) => vm.uuid === String(selectedRow.id)) ?? null;
	});

	const actionBusy = $derived(
		submittingAction !== null ||
			lastError !== null ||
			intent !== null ||
			intentError !== null ||
			Boolean(selectedVM?.currentOperation)
	);

	function openConfirm(action: 'start' | 'shutdown') {
		if (!selectedVM || actionBusy) return;
		confirmAction = action;
	}

	async function submitAction() {
		const vm = selectedVM;
		const action = confirmAction;
		if (!vm || !action || actionBusy) return;
		confirmAction = null;
		const requestHostname = data.hostname;
		const generation = pageGeneration;
		submittingAction = action;
		try {
			const request: ManagedActionRequest = {
				operation_uuid: crypto.randomUUID(),
				action,
				expected_generation: vm.configGeneration,
				expected_instance_uuid: action === 'shutdown' ? vm.instanceUuid : null
			};
			saveManagedIntent(requestHostname, vm.uuid, request);
			intent = request;
			const result = await requestManagedVMAction(vm.uuid, request, { hostname: requestHostname });
			if (data.hostname !== requestHostname || generation !== pageGeneration) return;
			if (isAPIResponse(result)) {
				toast.error(getAPIErrorMessages(result).join(', ') || `Failed to ${action} ${vm.name}`, {
					position: 'bottom-center'
				});
				await inventoryResource.refetch();
				return;
			}
			toast.success(`${action === 'start' ? 'Start' : 'Shutdown'} requested for ${vm.name}`, {
				position: 'bottom-center'
			});
			await inventoryResource.refetch();
		} catch {
			intentError =
				'Request could not be confirmed. Keep this request UUID and check its journal before retrying.';
		} finally {
			if (generation === pageGeneration) submittingAction = null;
		}
	}

	$effect(() => {
		const hostname = data.hostname;
		const uuid = selectedVM?.uuid;
		intent = null;
		intentError = null;
		if (!uuid) return;
		try {
			intent = readManagedIntent(hostname, uuid);
		} catch {
			intentError = 'Saved request could not be read. Power actions are disabled.';
		}
	});
	async function refreshIntent() {
		const hostname = data.hostname;
		const uuid = selectedVM?.uuid;
		if (!uuid) return;
		const generation = pageGeneration;
		try {
			const current = await refreshManagedIntent(hostname, uuid);
			if (
				generation === pageGeneration &&
				hostname === data.hostname &&
				uuid === selectedVM?.uuid
			) {
				intent = current;
				intentError = null;
			}
		} catch {
			intentError = 'Saved request could not be updated. Power actions are disabled.';
		}
	}
	useInterval(1_000, {
		callback: () => {
			if (visible.current) void refreshIntent();
		}
	});
	async function retryIntent() {
		const hostname = data.hostname;
		const uuid = selectedVM?.uuid;
		if (!intent || !uuid || submittingAction) return;
		const request = intent;
		const generation = pageGeneration;
		submittingAction = request.action;
		try {
			await requestManagedVMAction(uuid, request, { hostname });
		} catch {
			if (generation === pageGeneration) intentError = 'Request outcome is not yet confirmed.';
		} finally {
			if (generation === pageGeneration) submittingAction = null;
		}
		await refreshIntent();
	}
</script>

<div class="flex h-full min-h-0 flex-col gap-2 p-4">
	<div class="flex items-center justify-between gap-2">
		<div>
			<h1 class="text-lg font-semibold">Managed VMs</h1>
			<p class="text-muted-foreground text-sm">
				Guests managed by the native bhyve manager on {data.hostname}.
			</p>
		</div>
		<div class="flex items-center gap-2">
			<Search bind:query />
			{#if selectedVM}
				<Button
					variant="secondary"
					disabled={!selectedVM.startEligible || actionBusy}
					title={selectedVM.eligibilityReason || 'Start the guest'}
					onclick={() => openConfirm('start')}
				>
					Start
				</Button>
				<Button
					variant="destructive"
					disabled={!selectedVM.shutdownEligible || actionBusy}
					title={selectedVM.eligibilityReason || 'Shut the guest down'}
					onclick={() => openConfirm('shutdown')}
				>
					Shutdown
				</Button>
			{/if}
		</div>
	</div>

	{#if lastError}
		<div
			class="bg-muted text-muted-foreground flex items-center gap-2 rounded-md border px-3 py-2 text-xs"
		>
			<span class="icon-[mdi--alert-circle-outline] h-4 w-4 shrink-0"></span>
			<span>
				Refresh failed at {convertDbTime(lastError.at.toISOString())}: {lastError.message}. Showing
				the last known inventory.
			</span>
		</div>
	{/if}

	{#if !inventory.enabled}
		<div
			class="bg-muted text-muted-foreground flex flex-col items-center gap-2 rounded-md border p-8 text-sm"
		>
			<span class="icon-[mdi--server-network-off] h-8 w-8"></span>
			<span>Managed VMs are disabled on this node.</span>
			<span class="text-xs"
				>Enable the managedVMs block in the node configuration to use this feature.</span
			>
		</div>
	{:else if inventory.vms.length === 0 && !inventoryResource.loading}
		<div
			class="bg-muted text-muted-foreground flex flex-col items-center gap-2 rounded-md border p-8 text-sm"
		>
			<span class="icon-[mdi--server-outline] h-8 w-8"></span>
			<span>No managed guests are registered with the manager.</span>
		</div>
	{:else}
		<TreeTable
			data={{ rows, columns }}
			name="managed-vms-inventory"
			bind:query
			parentActiveRow={activeRow}
			multipleSelect={false}
			dataTree={false}
			initialSort={[{ column: 'name', dir: 'asc' }]}
			customPlaceholder="No managed guests"
		/>
	{/if}

	{#if intent || intentError}
		<div class="bg-muted rounded-md border px-3 py-2 text-sm" role="status">
			{#if intent}
				<p>
					Request {intent.operation_uuid}: {intent.action}. Check the journal for the confirmed
					outcome.
				</p>
				<Button
					variant="secondary"
					disabled={submittingAction !== null}
					onclick={() => retryIntent()}>Retry same request</Button
				>
			{/if}
			{#if intentError}<p>{intentError}</p>{/if}
		</div>
	{/if}

	<AlertDialog
		open={confirmAction !== null}
		title={confirmAction === 'shutdown'
			? `Shut down ${selectedVM?.name}?`
			: `Start ${selectedVM?.name}?`}
		description={confirmAction === 'shutdown'
			? `The guest "${selectedVM?.name ?? ''}" will be asked to stop gracefully. The shutdown waits up to 120 seconds for the guest to retire; if it cannot retire in time, the guest enters a recovery-required state and further power actions stay disabled until the manager recovers it.`
			: `The guest "${selectedVM?.name ?? ''}" will be started with its current configuration${selectedVM ? ` (generation ${selectedVM.configGeneration})` : ''}. Starting can take a while; the operation journal on the detail page tracks each step.`}
		confirmLabel={confirmAction === 'shutdown' ? 'Shut down' : 'Start'}
		loading={submittingAction !== null}
		actions={{
			onConfirm: () => submitAction(),
			onCancel: () => (confirmAction = null)
		}}
		onOpenChange={(open) => {
			if (!open) confirmAction = null;
		}}
	/>
</div>
