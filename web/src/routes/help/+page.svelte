<script lang="ts">
	import { resolve } from '$app/paths';
	import { session } from '#lib/auth.ts';
	import { t } from '#lib/i18n/index.ts';
	import { suggestedContext } from '#lib/model-context.ts';

	const isAdmin = $derived($session !== 'loading' && $session?.is_admin === true);
	const photoTips = ['light', 'close', 'overlap', 'crop'] as const;
	const modelTips = ['tested', 'small', 'temperature', 'thinking'] as const;
	const contextRows = [
		{ photos: '1-2', most: 2 },
		{ photos: '3-5', most: 5 },
		{ photos: '6-10', most: 10 }
	];
	const card = 'rounded-xl border border-outline-variant bg-surface-container-low p-5';
</script>

<svelte:head><title>{$t('help.title')} · Vision Bill</title></svelte:head>

<section class="max-w-2xl space-y-4">
	<div>
		<h1 class="text-2xl font-semibold">{$t('help.title')}</h1>
		<p class="mt-2 text-on-surface-variant">{$t('help.intro')}</p>
	</div>

	<section class={card}>
		<h2 class="font-semibold">{$t('help.photos.title')}</h2>
		<ul class="mt-2 list-disc space-y-1 pl-5 text-sm">
			{#each photoTips as tip (tip)}<li>{$t(`help.photos.${tip}`)}</li>{/each}
		</ul>
	</section>

	<section class={card}>
		<h2 class="font-semibold">{$t('help.context.title')}</h2>
		<p class="mt-2 text-sm">{$t('help.context.why')}</p>
		<table class="mt-3 text-left text-sm">
			<thead>
				<tr>
					<th class="py-1 pr-8 font-medium">{$t('help.context.photos')}</th>
					<th class="py-1 font-medium">{$t('help.context.size')}</th>
				</tr>
			</thead>
			<tbody>
				{#each contextRows as row (row.photos)}
					<tr class="border-t border-outline-variant">
						<td class="py-1 pr-8">{row.photos}</td>
						<td class="py-1">{suggestedContext(row.most)}</td>
					</tr>
				{/each}
			</tbody>
		</table>
		<ul class="mt-3 list-disc space-y-1 pl-5 text-sm">
			<li>{$t('help.context.ollama')}</li>
			<li>{$t('help.context.llamacpp')} <code>--ctx-size 16384</code></li>
		</ul>
	</section>

	<section class={card}>
		<h2 class="font-semibold">{$t('help.detail.title')}</h2>
		<p class="mt-2 text-sm">{$t('help.detail.why')}</p>
		<ul class="mt-2 list-disc space-y-1 pl-5 text-sm">
			<li>{$t('help.detail.ollama')}</li>
			<li>{$t('help.detail.llamacpp')} <code>--ubatch-size 1120</code></li>
		</ul>
	</section>

	<section class={card}>
		<h2 class="font-semibold">{$t('help.model.title')}</h2>
		<ul class="mt-2 list-disc space-y-1 pl-5 text-sm">
			{#each modelTips as tip (tip)}<li>{$t(`help.model.${tip}`)}</li>{/each}
		</ul>
	</section>

	<section class={card}>
		<h2 class="font-semibold">{$t('help.check.title')}</h2>
		<p class="mt-2 text-sm">{$t('help.check.text')}</p>
		{#if isAdmin}
			<p class="mt-3 flex flex-wrap gap-4 text-sm font-medium text-primary">
				<a class="underline" href={resolve('/settings')}>{$t('nav.settings')}</a>
				<a class="underline" href={resolve('/benchmarks/results')}>{$t('nav.benchmarks')}</a>
			</p>
		{/if}
	</section>
</section>
