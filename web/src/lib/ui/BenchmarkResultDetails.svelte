<script lang="ts">
	import { resolve } from '$app/paths';
	import BenchmarkFieldResults from '#lib/ui/BenchmarkFieldResults.svelte';
	import type { IndividualResult } from '#lib/benchmark-experiments.ts';
	let { results }: { results: IndividualResult[] } = $props();
	const percent = (value: number | null | undefined) =>
		value == null ? '—' : `${(value * 100).toFixed(1)}%`;
	const json = (value: unknown) => JSON.stringify(value, null, 2);
</script>

<div class="mt-4 space-y-3">
	{#each results as result (`${result.model_id}:${result.receipt_id}`)}
		<details class="rounded-xl border border-outline-variant p-4">
			<summary class="cursor-pointer text-sm">
				<strong>{result.model_id}</strong> · {result.receipt_id} · {result.success
					? result.scores?.normalized == null && result.scores?.numbers != null
						? `Numbers ${percent(result.scores.numbers)}`
						: `Extraction ${percent(result.scores?.normalized)}`
					: result.error_kind === 'missing'
						? 'Missing'
						: 'Failed'}
			</summary>
			<p class="mt-3 text-sm">
				Receipt:
				<a
					class="font-mono underline"
					href={resolve('/receipts/[id]', { id: String(result.receipt_id) })}
				>
					{result.receipt_id}
				</a>
			</p>
			{#if result.error}<p class="mt-3 text-sm text-error">{result.error}</p>{/if}
			{#if result.success}
				<p class="mt-3 text-sm">
					{#if result.scores?.numbers != null}
						Numbers: {percent(result.scores.numbers)} · Merchant: {percent(result.scores.merchant)} ·
					{/if}
					Strict: {percent(result.scores?.strict)} · Classification: {percent(
						result.scores?.classification
					)} · Missing rows: {result.rows?.missing ?? 0} · Extra rows: {result.rows?.extra ?? 0}
				</p>
				{#if result.fields}<BenchmarkFieldResults fields={result.fields} />{/if}
			{/if}
			<details class="mt-3">
				<summary class="cursor-pointer text-sm">Processing details</summary>
				<pre class="mt-2 overflow-x-auto whitespace-pre-wrap text-xs">{json(result.metadata)}</pre>
			</details>
			{#if result.success}<details class="mt-3">
					<summary class="cursor-pointer text-sm">Verified and extracted JSON</summary>
					<div class="mt-2 grid gap-3 sm:grid-cols-2">
						<pre class="overflow-x-auto whitespace-pre-wrap text-xs">{json(result.expected)}</pre>
						<pre class="overflow-x-auto whitespace-pre-wrap text-xs">{json(result.actual)}</pre>
					</div>
				</details>{/if}
		</details>
	{/each}
</div>
