<script lang="ts">
	import {
		Compass,
		Camera,
		ReceiptText,
		History,
		FlaskConical,
		Lightbulb,
		ArrowUpRight,
		ArrowRight,
		ArrowLeft
	} from '@lucide/svelte';
	import { resolve } from '$app/paths';
	import { t } from '#lib/i18n/index.ts';
	import { suggestedContext } from '#lib/model-context.ts';

	const lessons = [
		{ id: 'photos', icon: Camera, href: '/upload', label: 'nav.upload' },
		{ id: 'review', icon: ReceiptText, href: '/receipts', label: 'nav.receipts' },
		{ id: 'history', icon: History, href: '/receipts', label: 'nav.receipts' },
		{
			id: 'compare',
			icon: FlaskConical,
			href: '/benchmarks/results',
			label: 'nav.benchmarks'
		},
		{ id: 'tips', icon: Lightbulb, href: '/help', label: 'help.title' }
	] as const;
	let index = $state(0);
	const lesson = $derived(lessons[index]);
</script>

<details id="tour" class="rounded-xl border border-outline-variant bg-surface-container-low p-4">
	<summary class="cursor-pointer font-semibold text-primary">
		<Compass class="inline" size={18} />
		{$t('tour.nav')} · {$t('tour.title')}
	</summary>
	<div class="mt-4 space-y-4">
		<p class="text-sm text-on-surface-variant">{$t('tour.intro')}</p>
		<div role="group" aria-label={$t('tour.nav')} class="grid grid-cols-5 gap-1 sm:gap-2">
			{#each lessons as item, i (item.id)}
				<button
					type="button"
					onclick={() => (index = i)}
					aria-current={index === i ? 'step' : undefined}
					aria-label={$t('tour.' + item.id + '.name')}
					class="flex min-h-12 flex-col items-center justify-center gap-2 rounded-xl bg-surface-container py-3 text-sm hover:underline aria-[current=step]:bg-primary aria-[current=step]:text-on-primary"
				>
					<item.icon size={21} /><span class="hidden sm:block">
						{$t('tour.' + item.id + '.name')}
					</span>
				</button>
			{/each}
		</div>
		<article class="rounded-2xl border border-outline-variant bg-surface p-4">
			<div aria-live="polite">
				<div class="flex items-center gap-2 text-sm font-medium text-primary">
					<lesson.icon size={18} />{$t('tour.' + lesson.id + '.name')} · {index + 1} / {lessons.length}
				</div>
				<h2 class="mt-3 text-xl font-semibold">{$t('tour.' + lesson.id + '.title')}</h2>
				<p class="mt-2 max-w-prose leading-relaxed">{$t('tour.' + lesson.id + '.body')}</p>
			</div>
			{#key lesson.id}
				<details class="my-5 rounded-xl border border-outline-variant bg-surface-container-low p-4">
					<summary class="cursor-pointer font-medium text-primary">
						{$t('tour.' + lesson.id + '.question')}
					</summary>
					<p class="mt-3 border-t border-outline-variant pt-3 leading-relaxed">
						{$t('tour.' + lesson.id + '.answer', {
							values: { tokens: String(suggestedContext(3)) }
						})}
					</p>
				</details>
			{/key}
			<a
				class="inline-flex items-center gap-1 font-medium text-primary underline underline-offset-4"
				target="_blank"
				rel="noopener noreferrer"
				href={resolve(lesson.href)}
			>
				{$t(lesson.label)}
				<ArrowUpRight size={17} />
			</a>
		</article>
		<div class="flex items-center justify-between">
			{#if index > 0}<button
					type="button"
					class="inline-flex items-center gap-2 py-3 text-primary"
					onclick={() => index--}
				>
					<ArrowLeft size={18} />{$t('tour.back')}
				</button>{/if}
			<button
				type="button"
				class="ml-auto inline-flex items-center gap-2 rounded-full bg-primary px-5 py-3 font-medium text-on-primary"
				onclick={() => (index = (index + 1) % lessons.length)}
			>
				{index === lessons.length - 1 ? $t('tour.restart') : $t('tour.next')}
				<ArrowRight size={18} />
			</button>
		</div>
	</div>
</details>
