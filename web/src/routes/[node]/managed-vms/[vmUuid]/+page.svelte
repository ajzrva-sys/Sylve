<script lang="ts">
	import {
		getManagedVM,
		getManagedVMObservation,
		getManagedVMOperations,
		requestManagedVMAction,
		readManagedIntent,
		saveManagedIntent,
		refreshManagedIntent
	} from '$lib/api/managed-vms';
	import AlertDialog from '$lib/components/custom/Dialog/Alert.svelte';
	import TreeTable from '$lib/components/custom/TreeTable.svelte';
	import Button from '$lib/components/ui/button/button.svelte';
	import { Badge } from '$lib/components/ui/badge/index.js';
	import { toast } from 'svelte-sonner';
	import type { Column, Row } from '$lib/types/components/tree-table';
	import type {
		ManagedOperationHistory,
		ManagedOperationPhase,
		ManagedRuntimeState,
		ManagedActionRequest,
		ManagedVMDetail
	} from '$lib/types/managed-vms';
	import { getAPIErrorMessages, isAPIResponse, updateCache } from '$lib/utils/http';
	import { renderWithIcon } from '$lib/utils/table';
	import { convertDbTime } from '$lib/utils/time';
	import { IsDocumentVisible, resource, useInterval, watch } from 'runed';
	import { untrack } from 'svelte';
	import type { CellComponent } from 'tabulator-tables';

	interface Data {
		hostname: string;
		vmUuid: string;
		detail: ManagedVMDetail | null;
		observation: ManagedVMDetail['observation'] | null;
		operations: ManagedOperationHistory;
	}

	let { data }: { data: Data } = $props();
	const pendingPhases = new Set<ManagedOperationPhase>([
		'queued',
		'running',
		'outcome-pending',
		'recovery-required'
	]);
	// svelte-ignore state_referenced_locally
	let followedOperationUuid = $state<string | null>(
		data.operations.operations.find(
			(operation) =>
				pendingPhases.has(operation.phase) &&
				/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(operation.uuid)
		)?.uuid ?? null
	);

	let intent = $state<ManagedActionRequest | null>(null);
	let intentError = $state<string | null>(null);

	// svelte-ignore state_referenced_locally
	let detailSnapshot = data.detail;
	// svelte-ignore state_referenced_locally
	const detailResource = resource(
		() => `${data.hostname}/${data.vmUuid}`,
		async (context, _previousContext, { signal }) => {
			const [hostname, vmUuid] = context.split('/');
			const result = await getManagedVM(vmUuid, { hostname, signal });
			if (context !== `${data.hostname}/${data.vmUuid}`) return null;
			if (result && !isAPIResponse(result)) {
				detailSnapshot = result;
				refreshFailures.detail = false;
				if (!Object.values(refreshFailures).some(Boolean)) lastError = null;
				await updateCache(`managed-vm-${vmUuid}`, result, hostname);
				return result;
			}
			refreshFailures.detail = true;
			lastError = {
				message:
					(result && getAPIErrorMessages(result).join(', ')) || 'The manager could not be reached',
				at: new Date()
			};
			return detailSnapshot;
		},
		{ initialValue: data.detail }
	);
	const detail = $derived(
		detailResource.current && !isAPIResponse(detailResource.current)
			? (detailResource.current as ManagedVMDetail)
			: detailSnapshot
	);

	// svelte-ignore state_referenced_locally
	let observationSnapshot = data.observation ?? {
		available: false,
		reason: 'No observation yet',
		state: 'no-managed-runtime',
		instanceUuid: '',
		observedAt: null,
		fresh: false
	};
	const observationResource = resource(
		() => `${data.hostname}/${data.vmUuid}`,
		async (context, _previousContext, { signal }) => {
			const [hostname, vmUuid] = context.split('/');
			const result = await getManagedVMObservation(vmUuid, { hostname, signal });
			if (context !== `${data.hostname}/${data.vmUuid}`) return null;
			if (result && !isAPIResponse(result)) {
				observationSnapshot =
					!result.available &&
					!result.observedAt &&
					result.instanceUuid === observationSnapshot.instanceUuid
						? { ...observationSnapshot, available: false, fresh: false, reason: result.reason }
						: result;
				refreshFailures.observation = false;
				if (!Object.values(refreshFailures).some(Boolean)) lastError = null;
				await updateCache(`managed-vm-${vmUuid}-observation`, observationSnapshot, hostname);
				return observationSnapshot;
			}
			refreshFailures.observation = true;
			lastError = {
				message:
					(result && getAPIErrorMessages(result).join(', ')) || 'The manager could not be reached',
				at: new Date()
			};
			return observationSnapshot;
		},
		{ initialValue: observationSnapshot }
	);
	const observation = $derived(
		observationResource.current && !isAPIResponse(observationResource.current)
			? (observationResource.current as ManagedVMDetail['observation'])
			: observationSnapshot
	);

	// svelte-ignore state_referenced_locally
	let operationsSnapshot = data.operations;
	// svelte-ignore state_referenced_locally
	const operationsResource = resource(
		() => `${data.hostname}/${data.vmUuid}`,
		async (context, _previousContext, { signal }) => {
			const [hostname, vmUuid] = context.split('/');
			const result = await getManagedVMOperations(
				vmUuid,
				{ hostname, signal },
				followedOperationUuid
			);
			if (context !== `${data.hostname}/${data.vmUuid}` || signal.aborted)
				return operationsSnapshot;
			if (result && !isAPIResponse(result)) {
				const active = result.operations.find(
					(operation) =>
						pendingPhases.has(operation.phase) &&
						/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(operation.uuid)
				);
				if (active) followedOperationUuid = active.uuid;
				operationsSnapshot = result;
				refreshFailures.operations = false;
				if (!Object.values(refreshFailures).some(Boolean)) lastError = null;
				await updateCache(`managed-vm-${vmUuid}-operations`, result, hostname);
				return result;
			}
			refreshFailures.operations = true;
			lastError = {
				message:
					(result && getAPIErrorMessages(result).join(', ')) || 'The manager could not be reached',
				at: new Date()
			};
			return operationsSnapshot;
		},
		{ initialValue: data.operations }
	);
	const history = $derived(
		operationsResource.current && !isAPIResponse(operationsResource.current)
			? operationsResource.current
			: operationsSnapshot
	);
	const operations = $derived(history.operations);

	let refreshFailures = $state({ detail: false, observation: false, operations: false });
	let lastError = $state<{ message: string; at: Date } | null>(null);
	let submittingAction = $state<'start' | 'shutdown' | 'cpu-add' | 'prepare' | 'cpu-capacity' | 'recover' | null>(null);
	let confirmAction = $state<'start' | 'shutdown' | 'cpu-add' | 'prepare' | 'cpu-capacity' | 'recover' | null>(null);
	let currentHostname = untrack(() => `${data.hostname}/${data.vmUuid}`);
	let pageGeneration = 0;

	$effect(() => {
		if (`${data.hostname}/${data.vmUuid}` === currentHostname) return;
		currentHostname = `${data.hostname}/${data.vmUuid}`;
		pageGeneration += 1;
		detailSnapshot = data.detail;
		observationSnapshot = data.observation ?? {
			available: false,
			reason: 'No observation yet',
			state: 'unknown',
			instanceUuid: '',
			observedAt: null,
			fresh: false
		};
		refreshFailures = { detail: false, observation: false, operations: false };
		operationsSnapshot = data.operations;
		followedOperationUuid =
			data.operations.operations.find(
				(operation) =>
					pendingPhases.has(operation.phase) &&
					/^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/.test(operation.uuid)
			)?.uuid ?? null;
		detailResource.mutate(data.detail);
		observationResource.mutate(observationSnapshot);
		operationsResource.mutate(data.operations);
		submittingAction = null;
		confirmAction = null;
		lastError = null;
	});

	const pendingOperation = $derived(
		operations.find((operation) => pendingPhases.has(operation.phase)) ?? null
	);

	watch(
		() => pendingOperation,
		(current, previous) => {
			const wasPending = Boolean(previous);
			const isPending = Boolean(current);
			if (wasPending !== isPending) {
				if (!isPending) {
					// A pending operation reached a terminal result: refetch the
					// detail and observation immediately.
					void detailResource.refetch();
					void observationResource.refetch();
				}
			}
		}
	);

	const visible = new IsDocumentVisible();
	// Observation and detail polling while the page is visible.
	useInterval(5_000, {
		callback: () => {
			if (!visible.current) return;
			void detailResource.refetch();
			void observationResource.refetch();
		}
	});
	// Journal polling while a power operation is pending.
	useInterval(1_000, {
		callback: () => {
			if (visible.current) {
				void operationsResource.refetch();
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

	function runtimeStateDisplayFor(state: ManagedRuntimeState): [string, string] {
		return runtimeStateDisplay[state] ?? runtimeStateDisplay.unknown;
	}

	const phaseDisplay: Record<ManagedOperationPhase, [string, string]> = {
		queued: ['mdi:timer-sand', 'text-blue-400'],
		running: ['mdi:progress-clock', 'text-blue-400'],
		succeeded: ['mdi:check-circle', 'text-green-500'],
		failed: ['mdi:alert-circle', 'text-red-500'],
		cancelled: ['mdi:cancel', 'text-slate-400'],
		'outcome-pending': ['mdi:progress-question', 'text-amber-500'],
		'recovery-required': ['mdi:alert-circle', 'text-red-500'],
		reconciled: ['mdi:check-circle', 'text-slate-400']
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

	function formatPhase(cell: CellComponent): string {
		const row = cell.getRow().getData() as { phase: ManagedOperationPhase };
		const [icon, color] = phaseDisplay[row.phase] ?? phaseDisplay.failed;
		return renderWithIcon(icon, row.phase.charAt(0).toUpperCase() + row.phase.slice(1), color);
	}

	function formatCreatedAt(cell: CellComponent): string {
		const value = cell.getValue() as string;
		return `<span>${escapeHTML(convertDbTime(value))}</span>`;
	}

	function formatLatestStep(cell: CellComponent): string {
		const row = cell.getRow().getData() as { latestStep: string };
		if (!row.latestStep) return '<span class="text-muted-foreground">—</span>';
		return `<span>${escapeHTML(row.latestStep)}</span>`;
	}

	function formatOutcome(cell: CellComponent): string {
		const value = cell.getValue() as string;
		if (!value) return '<span class="text-muted-foreground">—</span>';
		return `<span>${escapeHTML(value)}</span>`;
	}

	const columns: Column[] = [
		{ title: 'Operation', field: 'uuid', width: 260 },
		{ title: 'Action', field: 'action', width: 100 },
		{ title: 'Phase', field: 'phase', formatter: formatPhase, width: 130 },
		{ title: 'Created', field: 'createdAt', formatter: formatCreatedAt, width: 170 },
		{ title: 'Latest step', field: 'latestStep', formatter: formatLatestStep, width: 240 },
		{ title: 'Outcome', field: 'outcome', formatter: formatOutcome, width: 200 }
	];

	const rows = $derived.by((): Row[] =>
		operations.map((operation) => ({
			id: operation.uuid,
			uuid: operation.uuid,
			action: operation.action,
			phase: operation.phase,
			createdAt: operation.createdAt,
			latestStep:
				operation.steps.length > 0
					? `${operation.steps[operation.steps.length - 1].name} (${operation.steps[operation.steps.length - 1].phase})`
					: '',
			outcome: operation.outcome
		}))
	);

	const actionBusy = $derived(
		submittingAction !== null ||
			history.incomplete ||
			lastError !== null ||
			intent !== null ||
			intentError !== null ||
			Boolean(detail?.currentOperation) ||
			Boolean(pendingOperation)
	);

	let capacity = $state(2);
	let capacityVm = '';

	function openConfirm(action: 'start' | 'shutdown' | 'cpu-add' | 'prepare' | 'cpu-capacity' | 'recover') {
		if (!detail || actionBusy) return;
		if (action === 'start' && !detail.startEligible) return;
		if (action === 'shutdown' && !detail.shutdownEligible) return;
		if (action === 'cpu-add' && !detail.cpuHotaddEligible) return;
		if (action === 'recover' && detail.observation.state !== 'recovery-required') return;
		if (action === 'prepare' && (detail.prepared || detail.observation.state === 'running')) return;
		if (action === 'cpu-capacity' && detail.observation.state === 'running') return;
		if (action === 'cpu-capacity' && (Number(capacity) <= detail.vcpus || Number(capacity) > 32)) return;
		confirmAction = action;
	}

	async function submitAction() {
		const action = confirmAction;
		if (!detail || !action || actionBusy) return;
		confirmAction = null;
		const requestHostname = data.hostname;
		const generation = pageGeneration;
		submittingAction = action;
		try {
			const request: ManagedActionRequest = {
				operation_uuid: crypto.randomUUID(),
				action,
				expected_generation: detail.configGeneration,
				expected_instance_uuid:
					action === 'shutdown' || action === 'cpu-add' || action === 'recover'
						? observation.instanceUuid
						: null,
				...(action === 'cpu-capacity' ? { cpu_hotadd_max: Number(capacity) } : {})
			};
			saveManagedIntent(requestHostname, data.vmUuid, request);
			intent = request;
			const result = await requestManagedVMAction(data.vmUuid, request, {
				hostname: requestHostname
			});
			if (data.hostname !== requestHostname || generation !== pageGeneration) return;
			if (isAPIResponse(result)) {
				toast.error(
					getAPIErrorMessages(result).join(', ') || `Failed to ${action} ${detail.name}`,
					{
						position: 'bottom-center'
					}
				);
				await detailResource.refetch();
				await operationsResource.refetch();
				return;
			}
			const label =
				action === 'start'
					? 'Start'
					: action === 'cpu-add'
						? 'CPU add'
						: action === 'prepare'
							? 'Prepare'
							: action === 'cpu-capacity'
								? 'CPU capacity'
								: action === 'recover'
									? 'Recover'
									: 'Shutdown';
			toast.success(`${label} requested for ${detail.name}`, {
				position: 'bottom-center'
			});
			await Promise.all([
				detailResource.refetch(),
				operationsResource.refetch(),
				observationResource.refetch()
			]);
		} catch {
			intentError =
				'Request could not be confirmed. Keep this request UUID and check its journal before retrying.';
		} finally {
			if (generation === pageGeneration) submittingAction = null;
		}
	}

	$effect(() => {
		if (!detail || capacityVm === detail.uuid) return;
		capacityVm = detail.uuid;
		const next = detail.cpuHotaddMax > detail.vcpus ? detail.cpuHotaddMax : detail.vcpus + 1;
		capacity = Math.min(32, Math.max(detail.vcpus + 1, next));
	});

	$effect(() => {
		const hostname = data.hostname;
		const uuid = data.vmUuid;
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
		const uuid = data.vmUuid;
		if (!uuid) return;
		const generation = pageGeneration;
		try {
			const current = await refreshManagedIntent(hostname, uuid);
			if (generation === pageGeneration && hostname === data.hostname && uuid === data.vmUuid) {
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
		const uuid = data.vmUuid;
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

<div class="flex h-full min-h-0 flex-col gap-4 p-4">
	{#if !detail}
		<div
			class="bg-muted text-muted-foreground flex flex-col items-center gap-2 rounded-md border p-8 text-sm"
		>
			<span class="icon-[mdi--server-remove] h-8 w-8"></span>
			<span
				>The managed guest “{data.vmUuid}” is not registered with the manager on {data.hostname}.</span
			>
			<a class="underline-offset-2 hover:underline" href="/{data.hostname}/managed-vms">
				Back to the managed VMs inventory
			</a>
		</div>
	{:else}
		{#if lastError}
			<div
				class="bg-muted text-muted-foreground flex items-center gap-2 rounded-md border px-3 py-2 text-xs"
			>
				<span class="icon-[mdi--alert-circle-outline] h-4 w-4 shrink-0"></span>
				<span>
					Refresh failed at {convertDbTime(lastError.at.toISOString())}: {lastError.message}.
					Showing the last known state.
				</span>
			</div>
		{/if}

		<section aria-label="Summary" class="flex flex-col gap-3">
			<div class="flex flex-wrap items-center justify-between gap-2">
				<div class="flex items-center gap-3">
					<h1 class="text-lg font-semibold">{detail.name}</h1>
					<Badge variant="outline" class="font-mono text-xs">{detail.uuid}</Badge>
					{#if !detail.definitionReadable}
						<Badge variant="destructive" title={detail.definitionReason}>
							Definition unreadable
						</Badge>
					{/if}
				</div>
				<div class="flex items-center gap-2">
					<Button
						variant="secondary"
						disabled={detail.prepared || detail.observation.state === 'running' || actionBusy}
						title={detail.prepared ? 'This guest is already prepared' : 'Prepare disks, network, and CPU hot-add'}
						onclick={() => openConfirm('prepare')}
					>
						Prepare
					</Button>
					<Button
						variant="secondary"
						disabled={!detail.startEligible || actionBusy}
						title={detail.eligibilityReason || 'Start the guest'}
						onclick={() => openConfirm('start')}
					>
						Start
					</Button>
					<Button
						variant="destructive"
						disabled={!detail.shutdownEligible || actionBusy}
						title={detail.eligibilityReason || 'Shut the guest down'}
						onclick={() => openConfirm('shutdown')}
					>
						Shutdown
					</Button>
					{#if observation.state === 'recovery-required'}
						<Button
							variant="secondary"
							disabled={actionBusy}
							title="Ask the manager to recover this guest"
							onclick={() => openConfirm('recover')}
						>
							Recover
						</Button>
					{/if}
					<Button
						variant="secondary"
						disabled={!detail.cpuHotaddEligible || actionBusy}
						title={detail.cpuHotaddEligible
							? `Publish vCPU ${detail.cpuOnline}`
							: detail.cpuHotaddReason}
						onclick={() => openConfirm('cpu-add')}
					>
						Add CPU
					</Button>
				</div>
			</div>

			<div class="bg-card grid grid-cols-2 gap-4 rounded-md border p-4 text-sm md:grid-cols-4">
				<div>
					<div class="text-muted-foreground text-xs">Profile</div>
					<div class="mt-1 font-medium">{detail.profile || '—'}</div>
				</div>
				<div>
					<div class="text-muted-foreground text-xs">Configuration generation</div>
					<div class="mt-1 font-medium">{detail.configGeneration}</div>
				</div>
				<div>
					<div class="text-muted-foreground text-xs">vCPUs</div>
					<div class="mt-1 flex items-center gap-2 font-medium">
						<span>
							{detail.cpuOnline}{#if detail.cpuHotaddMax > detail.vcpus}
								<span class="text-muted-foreground"> / {detail.cpuHotaddMax}</span>
							{/if}
						</span>
						{#if detail.observation.state !== 'running'}
							<input
								class="border-input bg-background h-8 w-16 rounded-md border px-2 text-sm"
								type="number"
								min={detail.vcpus + 1}
								max="32"
								bind:value={capacity}
								aria-label="CPU hot-add capacity"
							/>
							<Button
								variant="outline"
								disabled={actionBusy || capacity <= detail.vcpus || capacity > 32}
								onclick={() => openConfirm('cpu-capacity')}
							>
								Set capacity
							</Button>
						{/if}
					</div>
				</div>
				<div>
					<div class="text-muted-foreground text-xs">RAM</div>
					<div class="mt-1 font-medium">{formatRam(detail.ramBytes)}</div>
				</div>
			</div>

			<div class="bg-card flex flex-wrap items-center gap-3 rounded-md border p-4 text-sm">
				<div class="flex items-center gap-2">
					<span class="text-muted-foreground text-xs">Runtime state</span>
					<span
						class="inline-flex items-center gap-1 font-medium {runtimeStateDisplayFor(
							observation.state
						)[1]}"
						title={observation.fresh ? 'Observation is fresh' : 'Observation is stale'}
					>
						<span
							class="icon-[{runtimeStateDisplayFor(observation.state)[0].replace(
								':',
								'--'
							)}] h-4 w-4"
						></span>
						{observation.state === 'recovery-required'
							? 'Recovery required'
							: observation.state.charAt(0).toUpperCase() + observation.state.slice(1)}
					</span>
					{#if !observation.fresh && observation.available}
						<Badge variant="outline" class="text-amber-500">Stale</Badge>
					{/if}
				</div>
				{#if observation.instanceUuid}
					<div class="flex items-center gap-2">
						<span class="text-muted-foreground text-xs">Instance</span>
						<span class="font-mono text-xs">{observation.instanceUuid}</span>
					</div>
				{/if}
				{#if observation.observedAt}
					<div class="flex items-center gap-2">
						<span class="text-muted-foreground text-xs">Observed</span>
						<span>{convertDbTime(observation.observedAt)}</span>
					</div>
				{/if}
				{#if !observation.available}
					<Badge variant="secondary" title={observation.reason}>Observation unavailable</Badge>
					<span class="text-muted-foreground text-xs">{observation.reason}</span>
				{/if}
				{#if detail.eligibilityReason}
					<div class="flex items-center gap-2">
						<span class="text-muted-foreground text-xs">Power actions</span>
						<span title={detail.eligibilityReason}>
							{detail.startEligible && detail.shutdownEligible
								? 'Start and shutdown available'
								: detail.startEligible
									? 'Start available · shutdown unavailable'
									: detail.shutdownEligible
										? 'Shutdown available · start unavailable'
										: 'Unavailable'}
						</span>
					</div>
				{/if}
			</div>
		</section>

		<section aria-label="Operations" id="operations" class="flex min-h-0 flex-1 flex-col gap-2">
			{#if history.incomplete}
				<p role="status" class="text-destructive text-sm">
					Operation history is incomplete. Readable records are shown; power actions are disabled.
				</p>
			{/if}
			{#if intent || intentError}
				<div role="status" class="bg-muted rounded-md border px-3 py-2 text-sm">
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
			<div class="flex items-center justify-between">
				<h2 class="text-base font-semibold">Operations</h2>
				{#if pendingOperation}
					<Badge variant="secondary">
						{pendingOperation.action} · {pendingOperation.phase}
						{#if pendingOperation.steps.length > 0}
							· {pendingOperation.steps[pendingOperation.steps.length - 1].name}
						{/if}
					</Badge>
				{/if}
			</div>
			<TreeTable
				data={{ rows, columns }}
				name={`managed-vm-${data.vmUuid}-operations`}
				multipleSelect={false}
				dataTree={false}
				initialSort={[{ column: 'createdAt', dir: 'desc' }]}
				customPlaceholder="No operations yet for this guest"
			/>
		</section>

		<AlertDialog
			open={confirmAction !== null}
			title={confirmAction === 'shutdown'
				? `Shut down ${detail.name}?`
				: confirmAction === 'recover'
					? `Recover ${detail.name}?`
				: confirmAction === 'cpu-add'
					? `Add a CPU to ${detail.name}?`
					: confirmAction === 'prepare'
						? `Prepare ${detail.name}?`
						: confirmAction === 'cpu-capacity'
							? `Set CPU capacity for ${detail.name}?`
							: `Start ${detail.name}?`}
			description={confirmAction === 'recover'
				? `The manager will recover the guest "${detail.name}" from its recovery-required state.`
				: confirmAction === 'shutdown'
				? `The guest "${detail.name}" will be asked to stop gracefully. The shutdown waits up to 120 seconds for the guest to retire; if it cannot retire in time, the guest enters a recovery-required state and further power actions stay disabled until the manager recovers it.`
				: confirmAction === 'cpu-add'
					? `vCPU ${detail.cpuOnline} is published to the running guest "${detail.name}". Publishing this slot is not the guest onlining the CPU. The CPUs already running are left in place, and this does not remove a CPU.`
					: confirmAction === 'prepare'
						? `"${detail.name}" will be prepared once: disks, network, and a CPU hot-add socket. Prepare does not run again after that.`
						: confirmAction === 'cpu-capacity'
							? `The hot-add capacity for "${detail.name}" becomes ${capacity}. The guest is stopped, so the next start uses that capacity.`
							: `The guest "${detail.name}" will be started with its current configuration (generation ${detail.configGeneration}). Starting can take a while; the operation journal below tracks each step.`}
			confirmLabel={confirmAction === 'shutdown'
				? 'Shut down'
				: confirmAction === 'recover'
					? 'Recover'
				: confirmAction === 'cpu-add'
					? 'Add CPU'
					: confirmAction === 'prepare'
						? 'Prepare'
						: confirmAction === 'cpu-capacity'
							? 'Set capacity'
							: 'Start'}
			loading={submittingAction !== null}
			actions={{
				onConfirm: () => submitAction(),
				onCancel: () => (confirmAction = null)
			}}
			onOpenChange={(open) => {
				if (!open) confirmAction = null;
			}}
		/>
	{/if}
</div>
