<script lang="ts">
	import { createQuery } from '@tanstack/svelte-query';
	import { api } from '#lib/api/client.ts';
	import { locale, t } from '#lib/i18n/index.ts';
	import { queryClient } from '#lib/query/client.ts';
	import { queryKeys } from '#lib/query/keys.ts';
	import { stepChanges, stepContent } from '#lib/processing-steps.ts';

	let { imageId }: { imageId: string } = $props();

	const query = createQuery(
		() => ({
			queryKey: queryKeys.imageSteps(imageId),
			queryFn: () => api.getImageSteps(imageId)
		}),
		() => queryClient
	);
	const steps = $derived(query.data ?? []);
	const time = $derived(
		new Intl.DateTimeFormat($locale ?? 'en', { dateStyle: 'short', timeStyle: 'medium' })
	);
	const block =
		'mt-2 max-h-96 overflow-auto rounded-lg bg-surface-container p-3 font-mono text-xs break-words whitespace-pre-wrap';
</script>

{#if steps.length > 0}
	<details class="mt-6 rounded-xl border border-outline-variant bg-surface-container-low p-4">
		<summary class="cursor-pointer font-semibold">{$t('steps.title')}</summary>
		<p class="mt-2 text-sm text-on-surface-variant">{$t('steps.hint')}</p>
		<ol class="mt-3 space-y-2">
			{#each steps as step, index (index)}
				{const changes = $derived(stepChanges(steps, index))}
				{const content = $derived(stepContent(step))}
				<li>
					<details class="rounded-lg border border-outline-variant bg-surface p-3 text-sm">
						<summary class="cursor-pointer">
							<span class="font-medium">
								{index + 1}. {$t(`steps.names.${step.name}`, { default: step.name })}
							</span>
							{#if changes}
								<span class="ml-2 text-xs text-on-surface-variant">
									{changes.before.length + changes.after.length === 0
										? $t('steps.noChanges')
										: $t('steps.changes', {
												values: { count: Math.max(changes.before.length, changes.after.length) }
											})}
								</span>
							{/if}
							<span class="ml-2 text-xs text-on-surface-variant">
								{time.format(new Date(step.created_at))}
							</span>
						</summary>
						{#if changes && changes.before.length + changes.after.length > 0}
							<p class="mt-3 text-xs text-on-surface-variant">
								{$t(
									step.name === 'saved' ? 'steps.comparedWithStored' : 'steps.comparedWithPrevious'
								)}
							</p>
							{#each [['before', changes.before], ['after', changes.after]] as const as [side, rows] (side)}
								{#if rows.length > 0}
									<p class="mt-2 text-xs font-medium">{$t(`steps.${side}`)}</p>
									<pre class={block}>{rows.join('\n')}</pre>
								{/if}
							{/each}
						{/if}
						{#if content.text}
							<pre class={block}>{content.text}</pre>
						{/if}
						{#if content.data}
							<p class="mt-3 text-xs font-medium">{$t('steps.data')}</p>
							<pre class={block}>{content.data}</pre>
						{/if}
					</details>
				</li>
			{/each}
		</ol>
	</details>
{/if}
