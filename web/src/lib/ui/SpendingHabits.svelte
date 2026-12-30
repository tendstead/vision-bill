<script lang="ts">
	import { onDestroy } from 'svelte';
	import { api, ApiError } from '$lib/api/client';
	import { session } from '$lib/auth';
	import { locale, t } from '$lib/i18n';

	let unit = $state<'weeks' | 'receipts'>('weeks');
	let count = $state(4);
	let active = $state<AbortController>();
	let result = $state<Awaited<ReturnType<typeof api.analyseHabits>>>();
	let error = $state('');

	function reset() {
		active?.abort();
		active = undefined;
		result = undefined;
		error = '';
	}
	const unsubscribe = session.subscribe(reset);
	onDestroy(() => {
		unsubscribe();
		reset();
	});

	async function analyse() {
		if (active) return;
		reset();
		const controller = new AbortController();
		active = controller;
		try {
			const response = await api.analyseHabits(
				unit,
				count,
				$locale === 'de' ? 'de' : 'en',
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
	<p class="text-sm text-on-surface-variant">{$t('habits.note')}</p>
	<form
		class="mt-3 flex flex-wrap items-center gap-2"
		onsubmit={(e) => {
			e.preventDefault();
			void analyse();
		}}
	>
		<label
			>{$t('habits.last')}
			<input
				class="w-20 rounded-lg border border-outline-variant bg-surface-container-lowest p-2"
				type="number"
				min="1"
				max={unit === 'weeks' ? 52 : 200}
				required
				bind:value={count}
				disabled={!!active}
				oninput={reset}
			/>
		</label>
		<select
			aria-label={$t('habits.weeks') + ' / ' + $t('habits.receipts')}
			class="rounded-lg border border-outline-variant bg-surface-container-lowest p-2"
			bind:value={unit}
			disabled={!!active}
			onchange={() => {
				reset();
				count = unit === 'weeks' ? 4 : 20;
			}}
		>
			<option value="weeks">{$t('habits.weeks')}</option>
			<option value="receipts">{$t('habits.receipts')}</option>
		</select>
		{#if active}
			<span role="status">{$t('habits.busy')}</span>
			<button type="button" class="p-2 text-primary" onclick={reset}>{$t('common.cancel')}</button>
		{:else}
			<button
				type="submit"
				class="rounded-full bg-primary px-4 py-2 text-sm font-medium text-on-primary"
				>{$t('habits.action')}</button
			>
		{/if}
	</form>
	<div aria-live="polite">
		{#if error}<p class="mt-3 text-error">{$t('habits.' + error)}</p>
		{:else if result}
			{#if result.count}
				<p class="mt-3 text-sm text-on-surface-variant">
					{$t('habits.summary', { values: { count: result.count } })}
					{result.reduced ? $t('habits.reduced') : ''}
				</p>
				<p class="mt-2 whitespace-pre-wrap break-words">{result.verdict}</p>
			{:else}<p class="mt-3">{$t('habits.empty')}</p>{/if}
		{/if}
	</div>
</section>
