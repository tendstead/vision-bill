<script lang="ts">
	import { resolve } from '$app/paths';
	import {
		failureLabel,
		failureReason,
		formatMs,
		formatPercent,
		formatPoints,
		groupSeries,
		linearScale,
		runName,
		seriesKey,
		shortId,
		type Comparison,
		type Series
	} from '#lib/benchmark-compare.ts';
	import ChartMarker from './ChartMarker.svelte';
	import { hidePreview, showPreview } from './receipt-preview.svelte';

	let { comparison, series }: { comparison: Comparison; series: Series[] } = $props();
	const uid = $props.id();
	const groups = $derived(groupSeries(series));
	const runs = $derived(new Map(comparison.runs.map(({ run }, i) => [run.id, { run, i }])));
	const dashPatterns = ['', '7 4', '2 3', '8 3 2 3'];
	const dashes = (runId: string) => dashPatterns[(runs.get(runId)?.i ?? 0) % dashPatterns.length];
	const columns = $derived(
		comparison.receipts.map((receipt, index) => ({
			receipt,
			index,
			cells: new Map(receipt.cells.map((cell) => [seriesKey(cell.run_id, cell.model_id), cell]))
		}))
	);

	const height = 270,
		left = 48,
		right = 16,
		top = 16,
		bottom = 48;
	let containerWidth = $state(0);
	const width = $derived(Math.max(containerWidth, left + right + columns.length * 46, 260));
	const columnWidth = $derived((width - left - right) / Math.max(columns.length, 1));
	const x = (index: number) => left + (index + 0.5) * columnWidth;
	const y = linearScale(0, 1, height - bottom, top);
	const ticks = [0, 0.25, 0.5, 0.75, 1];

	const traces = $derived(
		series.map((entry) => {
			const path: string[] = [];
			let connected = false;
			for (const { index, cells } of columns) {
				const cell = cells.get(entry.key);
				if (!cell?.success || cell.score == null) {
					connected = false;
					continue;
				}
				path.push(`${connected ? 'L' : 'M'} ${x(index)} ${y(cell.score)}`);
				connected = true;
			}
			return { entry, path: path.join(' ') };
		})
	);
	let pinnedId = $state<string | null>(null);
	const pinned = $derived(columns.find(({ receipt }) => receipt.receipt_id === pinnedId));

	function pin(receipt: Comparison['receipts'][number], event: Event) {
		pinnedId = receipt.receipt_id;
		if (receipt.image_id) {
			showPreview(receipt.image_id, event.currentTarget as Element);
		} else {
			hidePreview();
		}
	}
</script>

<figure class="rounded-xl border border-outline-variant p-3" data-testid="chart-score-lines">
	<figcaption id="{uid}-t" class="text-sm font-medium">Accuracy by receipt</figcaption>
	<div class="mt-2 overflow-x-auto" bind:clientWidth={containerWidth}>
		<svg
			{width}
			{height}
			class="block max-w-none"
			role="group"
			aria-labelledby="{uid}-t"
			aria-describedby="{uid}-d"
		>
			<desc id="{uid}-d">
				Each numbered column is one receipt. Accuracy runs from 0 to 100 percent. Lines connect
				adjacent scores for the same model and run. Focus a receipt to read its scores.
			</desc>
			{#if pinned}
				<rect
					x={x(pinned.index) - columnWidth / 2}
					y={top}
					width={columnWidth}
					height={height - bottom - top}
					fill="currentColor"
					opacity="0.05"
					aria-hidden="true"
				/>
			{/if}
			{#each ticks as tick (tick)}
				<line
					x1={left}
					x2={width - right}
					y1={y(tick)}
					y2={y(tick)}
					stroke="currentColor"
					opacity="0.16"
				/>
				<text x={left - 8} y={y(tick) + 4} text-anchor="end" font-size="11" fill="currentColor">
					{tick * 100}%
				</text>
			{/each}
			{#each columns as { receipt, index } (receipt.receipt_id)}
				<line
					x1={x(index)}
					x2={x(index)}
					y1={top}
					y2={height - bottom}
					stroke="currentColor"
					opacity="0.12"
					stroke-dasharray="2 3"
				/>
			{/each}
			{#each traces as { entry, path } (entry.key)}
				{#if path}
					<path
						d={path}
						stroke={entry.color}
						stroke-width="2"
						stroke-dasharray={dashes(entry.runId)}
						stroke-linejoin="round"
						fill="none"
						pointer-events="none"
						aria-hidden="true"
						data-testid="accuracy-line"
					/>
				{/if}
			{/each}
			{#each columns as { receipt, index, cells } (receipt.receipt_id)}
				<!-- All markers in a column share one link, including coincident scores. -->
				<!-- svelte-ignore a11y_no_static_element_interactions -->
				<svelte:element
					this={receipt.exists ? 'a' : 'g'}
					href={receipt.exists
						? resolve('/receipts/[id]', { id: String(receipt.receipt_id) })
						: undefined}
					aria-label="Receipt {index + 1}"
					onpointerenter={(event: Event) => pin(receipt, event)}
					onpointerleave={hidePreview}
					onfocus={(event: Event) => pin(receipt, event)}
					onblur={hidePreview}
				>
					<title>Receipt {index + 1} · {shortId(receipt.receipt_id)}</title>
					{#each series as entry (entry.key)}
						{const cell = $derived(cells.get(entry.key))}
						{#if cell?.success && cell.score != null}
							<g aria-hidden="true" data-testid="accuracy-point">
								<ChartMarker
									x={x(index)}
									y={y(cell.score)}
									shape={entry.shape}
									color={entry.color}
								/>
							</g>
						{/if}
					{/each}
					<text
						x={x(index)}
						y={height - bottom + 18}
						text-anchor="middle"
						font-size="12"
						text-decoration={receipt.exists ? 'underline' : 'line-through'}
						fill="currentColor"
					>
						{index + 1}
					</text>
				</svelte:element>
			{/each}
			<text
				x={(left + width - right) / 2}
				y={height - 8}
				text-anchor="middle"
				font-size="12"
				fill="currentColor"
			>
				Receipt number
			</text>
		</svg>
	</div>
	<ul class="mt-2 flex flex-wrap gap-x-5 gap-y-2 text-xs" aria-label="Legend">
		{#each groups as [model, entries] (model)}
			<li class="max-w-full">
				<p class="break-words font-medium">{model}</p>
				<ul class="flex flex-wrap gap-x-3 gap-y-1">
					{#each entries as entry (entry.key)}
						{const run = $derived(runs.get(entry.runId)?.run)}
						<li class="inline-flex items-center gap-1.5" title={entry.label}>
							<svg width="26" height="14" viewBox="0 0 26 14" aria-hidden="true">
								<line
									x1="0"
									x2="26"
									y1="7"
									y2="7"
									stroke={entry.color}
									stroke-width="2"
									stroke-dasharray={dashes(entry.runId)}
								/>
								<ChartMarker x={13} y={7} r={3.5} shape={entry.shape} color={entry.color} />
							</svg>
							{#if comparison.runs.length > 1}{run ? runName(run) : entry.label}{/if}
						</li>
					{/each}
				</ul>
			</li>
		{/each}
	</ul>
	<div
		class="mt-2 min-h-5 text-xs text-on-surface-variant"
		aria-live="polite"
		data-testid="chart-pinned"
	>
		{#if pinned}
			<p class="font-medium">Receipt {pinned.index + 1} · {shortId(pinned.receipt.receipt_id)}</p>
			<ul class="mt-1 flex flex-wrap gap-x-4 gap-y-1">
				{#each series as entry (entry.key)}
					{const cell = $derived(pinned.cells.get(entry.key))}
					<li
						class="max-w-full break-words"
						title={cell && !cell.success ? failureReason(cell) : undefined}
					>
						{entry.label}:
						{cell?.success && cell.score != null
							? formatPercent(cell.score)
							: cell && !cell.success
								? failureLabel(cell.error_kind)
								: 'No score'}
						{#if cell?.score_delta != null}({formatPoints(cell.score_delta)} vs. baseline){/if}
						{#if cell?.latency_ms != null}· {formatMs(cell.latency_ms)}{/if}
						{#if cell?.attempts}· {cell.attempts} attempt{cell.attempts === 1 ? '' : 's'}{/if}
					</li>
				{/each}
			</ul>
		{:else if traces.some(({ path }) => path)}
			Hover or focus a receipt to see its scores.
		{:else}
			No accuracy scores for this metric yet.
		{/if}
	</div>
</figure>
