<script lang="ts">
	import { t } from '$lib/i18n';
	import type { ReceiptWithDetails, TaxLineRow } from '$lib/types';

	let {
		tax,
		knownRates,
		canRemember,
		disabled,
		onDecision
	}: {
		tax: TaxLineRow;
		knownRates: ReceiptWithDetails['known_vat_rates'];
		canRemember: boolean;
		disabled: boolean;
		onDecision: (
			action: 'use' | 'remember' | 'correct' | 'resolve' | 'unknown',
			rate?: string
		) => void;
	} = $props();

	let knownRate = $state('');
	let enteredRate = $state('');
	let decimalRate = $derived(enteredRate.trim().replace(',', '.'));
	let validRate = $derived(/^(?:0?(?:\.\d{1,4})|0|1(?:\.0{1,4})?)$/.test(decimalRate));
	const button =
		'rounded-lg bg-secondary-container px-3 py-2 text-sm text-on-secondary-container disabled:opacity-50';
</script>

<div class="space-y-2 rounded-xl border border-outline-variant bg-surface-container-low p-4">
	<p class="font-medium">
		{#if tax.vat_review === 'unfamiliar'}
			{$t('vat.confirm', { values: { rate: tax.name } })}
		{:else}
			{$t(tax.vat_review === 'missing' ? 'vat.missing' : 'vat.ambiguous')}
		{/if}
	</p>
	<p class="text-sm text-on-surface-variant">
		{$t('vat.sourceLabel', { values: { label: tax.original_name ?? tax.name } })}
		· {$t('vat.amount', { values: { amount: tax.amount } })}
		{#if tax.extracted_rate}
			· {$t('vat.extractedRate', { values: { rate: tax.extracted_rate } })}
		{/if}
	</p>
	{#if tax.vat_review === 'unfamiliar'}
		<div class="flex flex-wrap gap-2">
			<button type="button" class={button} {disabled} onclick={() => onDecision('use')}>
				{$t('vat.use')}
			</button>
			{#if canRemember}
				<button type="button" class={button} {disabled} onclick={() => onDecision('remember')}>
					{$t('vat.remember')}
				</button>
			{/if}
		</div>
	{:else}
		<div class="flex flex-wrap items-end gap-2">
			<label class="grid gap-1 text-sm">
				{$t('vat.enterRate')}
				<input
					class="rounded-lg border border-outline-variant px-2 py-1"
					inputmode="decimal"
					bind:value={enteredRate}
					{disabled}
				/>
			</label>
			<button
				type="button"
				class={button}
				disabled={disabled || !validRate}
				onclick={() => onDecision('resolve', decimalRate)}
			>
				{$t('vat.resolve')}
			</button>
			<button type="button" class={button} {disabled} onclick={() => onDecision('unknown')}>
				{$t('vat.keepUnknown')}
			</button>
		</div>
	{/if}
	<div class="flex flex-wrap items-end gap-2">
		<label class="grid gap-1 text-sm">
			{$t('vat.knownRate')}
			<select
				class="rounded-lg border border-outline-variant px-2 py-1"
				bind:value={knownRate}
				{disabled}
			>
				<option value="">{$t('vat.select')}</option>
				{#each knownRates ?? [] as option (option.rate)}
					<option value={option.rate}>{option.label}</option>
				{/each}
			</select>
		</label>
		<button
			type="button"
			class={button}
			disabled={disabled || !knownRate}
			onclick={() => onDecision('correct', knownRate)}
		>
			{$t('vat.correct')}
		</button>
	</div>
</div>
