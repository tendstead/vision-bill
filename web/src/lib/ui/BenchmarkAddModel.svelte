<script lang="ts">
	import { accountFetch } from '#lib/api/account.ts';
	import { onMount } from 'svelte';
	import Icon from './Icon.svelte';
	import {
		addModelRequestBody,
		duplicateModelWarning,
		type AddModelRequestBody,
		type CompareRunInfo
	} from '#lib/benchmark-compare.ts';
	import type { ScoringOptions } from '#lib/benchmark-scoring.ts';

	type Model = { id: string; digest?: string | null };

	let {
		entries,
		activeId,
		numbersOnly: presetNumbersOnly,
		canExtend,
		appliedScoring = null,
		onSubmit
	}: {
		entries: CompareRunInfo[];
		activeId: string;
		numbersOnly: boolean;
		canExtend: boolean;
		appliedScoring?: ScoringOptions | null;
		onSubmit: (body: AddModelRequestBody) => Promise<void>;
	} = $props();

	const uid = $props.id();
	let models = $state<Model[]>([]);
	let loadError = $state('');
	let selected = $state<string[]>([]);
	let note = $state('');
	let numbersOnly = $state(false);
	let submitting = $state(false);

	// Reset the form when the active entry changes.
	$effect(() => {
		void activeId;
		numbersOnly = presetNumbersOnly;
		selected = [];
		note = '';
	});

	onMount(async () => {
		try {
			const response = await accountFetch('/api/v1/llm/models');
			if (!response.ok) throw new Error();
			models = (await response.json()) as Model[];
		} catch {
			loadError = 'Unable to load available models.';
		}
	});

	function toggleModel(id: string) {
		selected = selected.includes(id) ? selected.filter((model) => model !== id) : [...selected, id];
	}
	async function submit() {
		if (!selected.length || submitting || !canExtend) return;
		submitting = true;
		try {
			await onSubmit(
				addModelRequestBody({
					modelIds: selected,
					label: note,
					numbersOnly,
					activeNumbersOnly: presetNumbersOnly,
					appliedScoring
				})
			);
		} finally {
			submitting = false;
		}
	}
</script>

<details class="rounded-xl border border-outline-variant p-4" data-testid="add-model">
	<summary class="cursor-pointer text-sm font-medium">Add models</summary>
	<p class="mt-2 text-xs text-on-surface-variant">
		The new entry uses the same receipts, saved values and settings as the active entry.
	</p>
	{#if !canExtend}
		<p class="mt-2 text-sm text-error">Runs without stored inputs cannot be extended.</p>
	{/if}
	{#if loadError}
		<p class="mt-2 text-sm text-error" role="alert">{loadError}</p>
	{/if}
	<fieldset disabled={!canExtend} class="mt-3 space-y-2">
		{#each models as model, index (model.id)}
			{const warning = $derived(duplicateModelWarning(entries, model.id, model.digest ?? null))}
			{const tooltipId = $derived(`${uid}-warning-${index}`)}
			<div class="relative flex flex-wrap items-center gap-2">
				<label class="flex items-center gap-2 text-sm">
					<input
						type="checkbox"
						checked={selected.includes(model.id)}
						onchange={() => toggleModel(model.id)}
					/>
					{model.id}
				</label>
				{#if warning}
					<!-- Positioned at the icon, on narrow screens at the row. The explicit :hover also covers taps. -->
					<span class="group flex sm:relative">
						<button
							type="button"
							class="cursor-help rounded-full p-0.5 text-amber-700 dark:text-amber-400"
							aria-label={`Warning: ${model.id} is already in the results`}
							aria-describedby={tooltipId}
						>
							<Icon icon="alert" />
						</button>
						<span
							id={tooltipId}
							role="tooltip"
							class="pointer-events-none absolute bottom-full left-0 z-20 mb-1 hidden w-72 max-w-full rounded-lg border border-outline-variant bg-surface-container-high p-2 text-xs shadow-elevation-2 group-has-focus-visible:block sm:max-w-none [.group:hover>&]:block"
						>
							{warning}
						</span>
					</span>
				{/if}
			</div>
		{/each}
		<label class="block text-sm">
			Note (optional)
			<input
				class="mt-1 block w-full max-w-64 rounded-lg border border-outline-variant bg-surface p-2 text-sm"
				bind:value={note}
				maxlength="200"
				placeholder="e.g. after model update"
			/>
		</label>
		<label class="flex items-center gap-2 text-sm">
			<input type="checkbox" bind:checked={numbersOnly} />
			Numbers only
		</label>
		<button
			type="button"
			class="rounded-lg border border-outline-variant px-3 py-2 text-sm disabled:opacity-50"
			disabled={!selected.length || submitting || !canExtend}
			onclick={submit}
		>
			Add to benchmark
		</button>
	</fieldset>
</details>
