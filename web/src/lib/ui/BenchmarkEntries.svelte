<script lang="ts">
	import {
		candidateHint,
		candidateTooltip,
		hasInstructionChange,
		runName,
		type Candidate,
		type CompareRunInfo
	} from '#lib/benchmark-compare.ts';

	let {
		entries,
		activeId,
		shownIds,
		candidates = {},
		maxShown = 20,
		rerunning = false,
		onToggle,
		onActivate,
		onRunAgain
	}: {
		/** Oldest first. */
		entries: CompareRunInfo[];
		activeId: string;
		shownIds: string[];
		candidates?: Record<string, Candidate>;
		maxShown?: number;
		rerunning?: boolean;
		onToggle: (id: string) => void;
		onActivate: (id: string) => void;
		onRunAgain: (id: string) => void;
	} = $props();

	const runDate = (run: CompareRunInfo) => new Date(run.created_at).toLocaleString();
	const shownCount = $derived(shownIds.length + 1);
</script>

<div data-testid="benchmark-entries">
	<h2 class="text-sm font-medium">Entries</h2>
	<ul class="mt-2 space-y-2">
		{#each entries as entry (entry.id)}
			{const isActive = $derived(entry.id === activeId)}
			{const shown = $derived(isActive || shownIds.includes(entry.id))}
			{const candidate = $derived(candidates[entry.id])}
			{const unfair = $derived(hasInstructionChange(candidate))}
			{const digests = $derived(
				entry.model_ids.flatMap((model) => {
					const digest = entry.model_digests[model];
					return digest ? [{ model, digest }] : [];
				})
			)}
			<li
				class="flex flex-wrap items-center gap-x-3 gap-y-1 rounded-lg border border-outline-variant p-2 text-sm"
				title={candidate && candidate.reasons.length ? candidateTooltip(candidate) : undefined}
			>
				<input
					type="checkbox"
					checked={shown}
					disabled={isActive || (!shown && shownCount >= maxShown)}
					onchange={() => onToggle(entry.id)}
					aria-label={`Show ${entry.model_ids.join(', ')}, ${runName(entry)}`}
				/>
				<span class="min-w-0 flex-1 break-words">
					<span class="font-medium">{entry.model_ids.join(', ')}</span>
					<span class="text-on-surface-variant">
						· {runDate(entry)}
						{#if entry.label}· {entry.label}{/if}
						{#if entry.status !== 'completed'}· {entry.status}{/if}
					</span>
					{#each digests as { model, digest } (model)}
						<span class="ml-1 font-mono text-xs text-on-surface-variant" title={digest}>
							{digest.slice(0, 12)}
						</span>
					{/each}
					{#if candidate?.reasons.length}
						<span class="ml-1 text-xs text-on-surface-variant">{candidateHint(candidate)}</span>
					{/if}
					{#if unfair}
						<span class="ml-1 text-xs font-medium text-error">
							Different instructions, not a fair match
						</span>
					{/if}
				</span>
				{#if unfair}
					<button
						type="button"
						class="rounded-lg border border-outline-variant px-2 py-1 text-xs disabled:opacity-50"
						disabled={rerunning}
						onclick={() => onRunAgain(entry.id)}
					>
						Run again
					</button>
				{/if}
				<button
					type="button"
					class="rounded-lg border border-outline-variant px-2 py-1 text-xs disabled:opacity-50"
					aria-pressed={isActive}
					disabled={isActive}
					onclick={() => onActivate(entry.id)}
				>
					{isActive ? 'Active' : 'Make active'}
				</button>
			</li>
		{/each}
	</ul>
</div>
