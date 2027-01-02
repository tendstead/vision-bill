<script lang="ts">
	import { vatLabel } from './vat';
	import { locale, t } from '#lib/i18n/index.ts';
	import type { TaxLineRow, VATRateOption } from '#lib/types.ts';

	let {
		tax,
		knownRates = [],
		archivedRates = [],
		canRemember,
		disabled,
		onDecision
	}: {
		tax: TaxLineRow;
		knownRates?: VATRateOption[];
		archivedRates?: VATRateOption[];
		canRemember: boolean;
		disabled: boolean;
		onDecision: (
			action:
				'use' | 'remember' | 'restore' | 'correct' | 'resolve' | 'unknown' | 'other' | 'delete',
			rate?: string
		) => void;
	} = $props();

	let choice = $state('');
	let enteredRate = $state('');
	let decimalRate = $derived(enteredRate.trim().replace(',', '.'));
	let validRate = $derived(/^(?:0?(?:\.\d{1,4})|0|1(?:\.0{1,4})?)$/.test(decimalRate));
	let unfamiliar = $derived(tax.vat_review === 'unfamiliar');
	let suggestedRate = $derived(unfamiliar && tax.rate !== null ? String(tax.rate) : '');
	let hasSuggestion = $derived(
		suggestedRate !== '' && !knownRates.some((rate) => rate.rate === suggestedRate)
	);
	let suggestionArchived = $derived(archivedRates.some((rate) => rate.rate === suggestedRate));
	let selection = $derived(
		choice === 'other' || knownRates.some((rate) => rate.rate === choice) ? choice : suggestedRate
	);
	let choseSuggestion = $derived(hasSuggestion && selection === suggestedRate);
	const button =
		'rounded-lg bg-secondary-container px-3 py-2 text-sm text-on-secondary-container disabled:opacity-50';

	function useSelection() {
		if (choseSuggestion) onDecision('use');
		else onDecision('correct', selection);
	}
</script>

<div class="space-y-3 rounded-xl border border-outline-variant bg-surface-container-low p-4">
	<p class="font-medium">
		{#if unfamiliar}
			{$t('vat.confirm', { values: { rate: vatLabel(tax.rate ?? '', $locale, $t('vat.prefix')) } })}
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
	<div class="flex flex-wrap items-end gap-2">
		<label class="grid gap-1 text-sm">
			{$t('vat.rate')}
			<select
				class={[
					'rounded-lg border bg-surface-container-lowest px-3 py-2',
					choseSuggestion ? 'border-primary' : 'border-outline-variant'
				]}
				bind:value={() => selection, (value) => (choice = value)}
				{disabled}
			>
				<option value="" disabled>{$t('vat.select')}</option>
				{#if hasSuggestion}
					<option value={suggestedRate}>
						{$t(suggestionArchived ? 'vat.archivedRate' : 'vat.suggestedRate', {
							values: { rate: vatLabel(tax.rate ?? '', $locale, $t('vat.prefix')) }
						})}
					</option>
				{/if}
				{#each knownRates as option (option.rate)}
					<option value={option.rate}>{vatLabel(option.rate, $locale, $t('vat.prefix'))}</option>
				{/each}
				<option value="other">{$t('vat.otherRate')}</option>
			</select>
		</label>
		{#if selection === 'other'}
			<label class="grid gap-1 text-sm">
				{$t('vat.enterRate')}
				<input
					class="rounded-lg border border-outline-variant bg-surface-container-lowest px-3 py-2"
					inputmode="decimal"
					bind:value={enteredRate}
					{disabled}
				/>
			</label>
			<button
				type="button"
				class={button}
				disabled={disabled || !validRate || (unfamiliar && Number(decimalRate) === tax.rate)}
				onclick={() => onDecision('resolve', decimalRate)}
			>
				{$t('vat.resolve')}
			</button>
		{:else}
			<button type="button" class={button} disabled={disabled || !selection} onclick={useSelection}>
				{$t('vat.use')}
			</button>
			{#if choseSuggestion && canRemember}
				<button
					type="button"
					class={button}
					{disabled}
					onclick={() => onDecision(suggestionArchived ? 'restore' : 'remember')}
				>
					{$t(suggestionArchived ? 'vat.restoreAndUse' : 'vat.remember')}
				</button>
			{/if}
		{/if}
		{#if tax.original_name && !/\b(vat|mwst|ust|mehrwertsteuer|umsatzsteuer|value[ -]added tax)\b/i.test(tax.original_name)}
			<button type="button" class={button} {disabled} onclick={() => onDecision('other')}>
				{$t('vat.other')}
			</button>
		{/if}
		<button type="button" class={button} {disabled} onclick={() => onDecision('delete')}>
			{$t('vat.delete')}
		</button>
		{#if !unfamiliar && tax.rate === null}
			<button type="button" class={button} {disabled} onclick={() => onDecision('unknown')}>
				{$t('vat.keepUnknown')}
			</button>
		{/if}
	</div>
</div>
