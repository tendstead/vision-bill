<script lang="ts">
	import { onDestroy, untrack } from 'svelte';
	import { api, ApiError, type HabitsFilter, type HabitsPreview } from '$lib/api/client';
	import type { Collection } from '$lib/types';
	import { session } from '$lib/auth';
	import { locale, t } from '$lib/i18n';

	let { collections = [] }: { collections?: Collection[] } = $props();
	const field =
		'mt-1 block w-full min-w-0 rounded-lg border border-outline-variant bg-surface-container-lowest p-2';
	const limits = { weeks: 52, months: 24, receipts: 200 };
	let unit = $state<keyof typeof limits | 'custom'>('weeks');
	let count = $state(4);
	let from = $state('');
	let to = $state('');
	let mode = $state<HabitsFilter['mode']>('habits');
	let question = $state('');
	const missingQuestion = $derived(mode === 'question' && !question.trim());
	let product = $state('');
	let collection = $state('');
	let category = $state('');
	let minimum = $state('');
	let maximum = $state('');
	let merchants = $state<string[]>([]);
	let selected = $state<string[]>([]);
	let options = $state.raw<HabitsPreview>();
	let preview = $state.raw<HabitsPreview>();
	let failed = $state(false);
	let retry = $state(0);
	let active = $state<AbortController>();
	let result = $state<Awaited<ReturnType<typeof api.analyseHabits>>>();
	let error = $state('');

	let choices = $state.raw<HabitsPreview['receipts']>([]);
	function clearSelection() {
		choices = [];
		selected = [];
	}
	function cents(value: string) {
		const [whole, fraction = ''] = value.split(/[.,]/);
		return BigInt(whole + fraction.padEnd(2, '0'));
	}
	const amount = /^[0-9]{1,12}([.,][0-9]{1,2})?$/;
	const valid = $derived(
		(unit === 'custom'
			? from && to && from <= to
			: Number.isInteger(count) && count >= 1 && count <= limits[unit]) &&
			(!minimum || amount.test(minimum)) &&
			(!maximum || amount.test(maximum)) &&
			(!minimum || !maximum || cents(minimum) <= cents(maximum))
	);
	const filter = $derived<HabitsFilter>({
		...(unit === 'custom' ? { date_from: from, date_to: to } : { [unit]: count }),
		mode,
		locale: $locale === 'de' ? 'de' : 'en',
		merchants: merchants.length ? [...merchants] : undefined,
		category: category || undefined,
		collection_id: collection || undefined,
		min_total: minimum.replace(',', '.') || undefined,
		max_total: maximum.replace(',', '.') || undefined,
		product: product.trim() || undefined,
		receipt_ids: selected.length ? [...selected] : undefined
	});

	function reset() {
		active?.abort();
		active = undefined;
		result = undefined;
		error = '';
	}
	onDestroy(reset);

	$effect(() => {
		void retry;
		untrack(reset);
		preview = undefined;
		failed = false;
		if (!$session) {
			question = '';
			options = undefined;
			clearSelection();
			return;
		}
		if (!valid) return;
		const request = filter;
		const controller = new AbortController();
		const timer = setTimeout(async () => {
			try {
				const data = await api.previewHabits(request, controller.signal);
				if (!controller.signal.aborted) {
					preview = options = data;
					choices = data.receipts ?? [];
				}
			} catch {
				if (!controller.signal.aborted) failed = true;
			}
		}, 300);
		return () => {
			clearTimeout(timer);
			controller.abort();
		};
	});

	async function analyse() {
		if (active || !preview?.count || missingQuestion) return;
		reset();
		const controller = new AbortController();
		active = controller;
		try {
			const response = await api.analyseHabits(
				mode === 'question' ? { ...filter, question: question.trim() } : filter,
				controller.signal
			);
			if (!controller.signal.aborted) result = response;
		} catch (e) {
			if (controller.signal.aborted) return;
			const status = e instanceof ApiError ? e.status : 0;
			error = status === 409 ? 'duplicate' : status === 413 ? 'context' : 'error';
		} finally {
			if (active === controller) active = undefined;
		}
	}
</script>

<section class="mt-4 rounded-xl border border-outline-variant p-4">
	<h2 class="text-lg font-semibold">{$t('habits.title')}</h2>
	<p class="mt-1 text-sm text-on-surface-variant">{$t('habits.note')}</p>
	<fieldset disabled={!!active} class="mt-3 min-w-0 space-y-3 text-sm">
		<label class="block"
			>{$t('habits.mode')}
			<select class={field} bind:value={mode}>
				{#each ['habits', 'savings', 'recurring', 'period', 'stores', 'frequency', 'unusual', 'prices', 'question'] as value (value)}
					<option {value}>{$t('habits.' + (value === 'period' ? 'comparePeriod' : value))}</option>
				{/each}
			</select>
		</label>
		{#if ['period', 'stores', 'frequency', 'unusual', 'prices', 'question'].includes(mode)}
			<p class="text-on-surface-variant">{$t('habits.' + mode + 'Hint')}</p>
		{/if}
		{#if mode === 'question'}
			<label class="block"
				>{$t('habits.ask')}
				<textarea
					class={field}
					rows="3"
					maxlength="500"
					required
					bind:value={question}
					oninput={reset}
					placeholder={$t('habits.example')}></textarea>
			</label>
		{/if}
		<div oninput={clearSelection} onchange={clearSelection} class="space-y-3">
			<div class="grid grid-cols-2 gap-3 sm:grid-cols-3">
				<label class={unit === 'custom' ? 'col-span-2 sm:col-span-1' : ''}
					>{$t('habits.period')}
					<select
						class={field}
						bind:value={unit}
						onchange={(e) => (count = e.currentTarget.value === 'receipts' ? 20 : 4)}
					>
						{#each ['weeks', 'months', 'receipts', 'custom'] as value (value)}
							<option {value}>{$t('habits.' + value)}</option>
						{/each}
					</select></label
				>
				{#if unit === 'custom'}
					<label class="min-w-0"
						>{$t('habits.from')}<input
							class={field}
							type="date"
							bind:value={from}
							max={to}
						/></label
					>
					<label class="min-w-0"
						>{$t('habits.to')}<input class={field} type="date" bind:value={to} min={from} /></label
					>
				{:else}
					<label
						>{$t('habits.last')}<input
							class={field}
							type="number"
							min="1"
							max={limits[unit]}
							bind:value={count}
						/></label
					>
				{/if}
			</div>
			<details>
				<summary class="cursor-pointer py-2 font-medium text-primary"
					>{$t('habits.filters')}</summary
				>
				<div class="grid gap-3 sm:grid-cols-2">
					<label class="min-w-0"
						>{$t('habits.collection')}
						<select class={field} bind:value={collection}>
							<option value="">{$t('statistics.collectionAll')}</option>
							{#each collections as c (c.id)}<option value={c.id}>{c.name}</option>{/each}
						</select></label
					>
					<label class="min-w-0"
						>{$t('habits.category')}
						<select class={field} bind:value={category}>
							<option value="">{$t('habits.all')}</option>
							{#each options?.categories ?? [] as c (c)}<option value={c}>{c}</option>{/each}
						</select></label
					>
					<label
						>{$t('habits.min')}<input
							class={field}
							inputmode="decimal"
							bind:value={minimum}
						/></label
					>
					<label
						>{$t('habits.max')}<input
							class={field}
							inputmode="decimal"
							bind:value={maximum}
						/></label
					>
					<label class="sm:col-span-2"
						>{$t('habits.product')}<input
							class={field}
							type="search"
							maxlength="255"
							bind:value={product}
						/></label
					>
				</div>
				{#if options?.merchants?.length}
					<fieldset class="mt-3">
						<legend>{$t('habits.merchants')} ({merchants.length}/50)</legend>
						<div class="grid max-h-40 gap-x-3 overflow-y-auto sm:grid-cols-2">
							{#each options.merchants as merchant (merchant)}
								<label class="flex items-center gap-2 py-2 wrap-anywhere"
									><input
										type="checkbox"
										value={merchant}
										disabled={merchants.length >= 50 && !merchants.includes(merchant)}
										bind:group={merchants}
									/>{merchant}</label
								>
							{/each}
						</div>
					</fieldset>
				{/if}
			</details>
		</div>
		<details>
			<summary class="cursor-pointer py-2 font-medium text-primary"
				>{$t('habits.choose')} ({selected.length})</summary
			>
			<p class="text-on-surface-variant">{$t('habits.hint')}</p>
			<div class="max-h-52 overflow-y-auto">
				{#each choices as row (row.id)}
					<label class="flex items-center gap-2 py-2 wrap-anywhere"
						><input type="checkbox" value={row.id} bind:group={selected} />{row.date} · {row.merchant}
						· {row.total}
						{row.currency}</label
					>
				{/each}
			</div>
		</details>
	</fieldset>
	<div
		class="mt-3 flex flex-wrap items-center justify-between gap-3 border-t border-outline-variant pt-3"
	>
		<div role="status" class="flex flex-wrap gap-3 text-sm">
			{#if !valid}{$t('habits.invalid')}
			{:else if failed}{$t('habits.failed')}<button
					type="button"
					class="text-primary"
					onclick={() => retry++}>{$t('habits.retry')}</button
				>
			{:else if !preview}{$t('habits.loading')}
			{:else if preview.count}
				<strong>{$t('habits.matches', { values: { count: preview.count } })}</strong>
				{#each preview.totals ?? [] as total (total.currency)}<span
						>{total.amount} {total.currency}</span
					>{/each}
			{:else}{$t('habits.empty')}{/if}
		</div>
		{#if active}
			<span role="status">{$t('habits.busy')}</span>
			<button type="button" class="p-2 text-primary" onclick={reset}>{$t('common.cancel')}</button>
		{:else}
			<button
				type="button"
				disabled={!preview?.count || missingQuestion}
				onclick={analyse}
				class="rounded-full bg-primary px-4 py-2 text-sm font-medium text-on-primary disabled:opacity-50"
				>{$t('habits.action')}</button
			>
		{/if}
	</div>
	<div aria-live="polite">
		{#if error}<p class="mt-3 text-error">{$t('habits.' + error)}</p>
		{:else if result}
			{#if result.count}
				<p class="mt-3 text-sm text-on-surface-variant">
					{$t('habits.summary', { values: { count: result.count } })}
					{result.reduced ? $t('habits.reduced') : ''}
				</p>
				{#if result.metrics?.length}
					<details class="mt-3 text-sm">
						<summary class="cursor-pointer font-medium text-primary">{$t('habits.figures')}</summary
						>
						<dl class="mt-2 divide-y divide-outline-variant">
							{#each result.metrics as metric, i (i)}
								<div class="flex flex-wrap justify-between gap-2 py-2">
									<dt class="min-w-0 wrap-anywhere">
										{$t('habits.' + metric.group)}
										{#if metric.label}<span class="block text-on-surface-variant"
												>{metric.label}</span
											>{/if}
										<span class="block text-xs text-on-surface-variant"
											>{$t('habits.observations', {
												values: { receipts: metric.receipts, days: metric.distinct_days ?? 0 }
											})}</span
										>
									</dt>
									<dd class="font-medium tabular-nums">
										{metric.amount}
										{metric.group === 'mean_gap_days' ? $t('habits.days') : metric.currency}
									</dd>
								</div>
							{/each}
						</dl>
					</details>
				{/if}
				<p class="mt-2 whitespace-pre-wrap break-words">{result.verdict}</p>
			{:else}<p class="mt-3">{$t('habits.empty')}</p>{/if}
		{/if}
	</div>
</section>
