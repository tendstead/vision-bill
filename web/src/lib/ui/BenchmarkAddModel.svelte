<script lang="ts">
	import { onMount } from 'svelte';
	import Icon from './Icon.svelte';
	import {
		addModelRequestBody,
		duplicateModelWarning,
		type AddModelRequestBody,
		type CompareRunInfo
	} from '$lib/benchmark-compare';
	import type { ScoringOptions } from '$lib/benchmark-scoring';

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
	let openWarning = $state<string | null>(null);

	// Reset the form when the active entry changes.
	$effect(() => {
		void activeId;
		numbersOnly = presetNumbersOnly;
		selected = [];
		note = '';
		openWarning = null;
	});

	onMount(async () => {
		try {
			const response = await fetch('/api/v1/llm/models');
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

<div data-testid="add-model">
	<h2 class="text-sm font-medium">Add models</h2>
	<p class="mt-1 text-xs text-on-surface-variant">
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
			{@const warning = duplicateModelWarning(entries, model.id, model.digest ?? null)}
			{@const tooltipId = `${uid}-warning-${index}`}
			<div class="flex flex-wrap items-center gap-2">
				<label class="flex items-center gap-2 text-sm">
					<input
						type="checkbox"
						checked={selected.includes(model.id)}
						onchange={() => toggleModel(model.id)}
					/>
					{model.id}
				</label>
				{#if warning}
					<button
						type="button"
						class="rounded-full p-0.5 text-amber-700 hover:bg-surface-container dark:text-amber-400"
						aria-label={`Warning: ${model.id} is already in the results`}
						aria-describedby={openWarning === model.id ? tooltipId : undefined}
						onmouseenter={() => (openWarning = model.id)}
						onmouseleave={() => (openWarning = null)}
						onfocus={() => (openWarning = model.id)}
						onblur={() => (openWarning = null)}
						onclick={() => (openWarning = model.id)}
						onkeydown={(event) => {
							if (event.key === 'Escape') {
								openWarning = null;
								event.currentTarget.blur();
							}
						}}
					>
						<Icon icon="alert" />
					</button>
					{#if openWarning === model.id}
						<span
							id={tooltipId}
							role="tooltip"
							class="w-full max-w-full rounded-lg bg-surface-container-high p-2 text-xs shadow-elevation-2 sm:w-72"
							>{warning}</span
						>
					{/if}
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
			onclick={submit}>Add to benchmark</button
		>
	</fieldset>
</div>
