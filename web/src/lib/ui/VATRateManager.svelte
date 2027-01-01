<script lang="ts">
	import { vatLabel } from './vat';
	import { locale, t } from '#lib/i18n/index.ts';
	import type { VATRateOption } from '#lib/types.ts';

	let {
		active = [],
		archived = [],
		disabled,
		onArchiveChange
	}: {
		active?: VATRateOption[];
		archived?: VATRateOption[];
		disabled: boolean;
		onArchiveChange: (rate: string, archived: boolean) => void;
	} = $props();
</script>

{#snippet rates(options: VATRateOption[], archived: boolean)}
	{#if options.length > 0}
		<div class="space-y-2">
			<p class="text-sm font-medium">{$t(archived ? 'vat.archivedRates' : 'vat.activeRates')}</p>
			<ul class="flex flex-wrap gap-2">
				{#each options as option (option.rate)}
					<li>
						<button
							type="button"
							class="rounded-lg border border-outline-variant px-3 py-2 text-sm hover:bg-surface-container-high disabled:opacity-50"
							{disabled}
							onclick={() => onArchiveChange(option.rate, !archived)}
						>
							{$t(archived ? 'vat.restoreRate' : 'vat.archiveRate', {
								values: { rate: vatLabel(option.rate, $locale, $t('vat.prefix')) }
							})}
						</button>
					</li>
				{/each}
			</ul>
		</div>
	{/if}
{/snippet}

<details class="mt-4 border-t border-outline-variant pt-3">
	<summary class="cursor-pointer text-sm font-medium">{$t('vat.manageRates')}</summary>
	<div class="mt-3 space-y-3">
		{@render rates(active, false)}
		{@render rates(archived, true)}
	</div>
</details>
