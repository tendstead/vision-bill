<script lang="ts">
	import { createQuery } from '@tanstack/svelte-query';
	import { api } from '#lib/api/client.ts';
	import { queryClient } from '#lib/query/client.ts';
	import { t } from '#lib/i18n/index.ts';
	import ReceiptPhotoViewer from './ReceiptPhotoViewer.svelte';

	let {
		imageId,
		viewerId,
		alt,
		thumbnailPath
	}: { imageId: string; viewerId: string; alt: string; thumbnailPath: string | null } = $props();
	const image = createQuery(
		() => ({ queryKey: ['image', imageId, viewerId], queryFn: () => api.getImage(imageId) }),
		() => queryClient
	);
	let count = $derived(1 + (image.data?.additional_images?.length ?? 0));
	let selected = $state(0);
	let part = $derived(Math.min(selected, count - 1));
</script>

{#if count > 1}
	<div class="mb-2">
		<p class="mb-1 text-sm font-medium" aria-live="polite">
			{$t('receipt.photoPosition', { values: { number: part + 1, total: count } })}
		</p>
		<div class="flex flex-wrap gap-2" role="group" aria-label={$t('submission.photos')}>
			{#each Array.from({ length: count }, (_, i) => i) as index (index)}
				<button
					type="button"
					class={[
						'min-h-11 rounded-lg border border-outline-variant px-3 text-sm',
						{ 'bg-primary-container text-on-primary-container': part === index }
					]}
					aria-pressed={part === index}
					onclick={() => (selected = index)}
				>
					{$t('submission.photo', { values: { number: index + 1 } })}
				</button>
			{/each}
		</div>
	</div>
{/if}
{#key part}
	<ReceiptPhotoViewer
		src={api.imageFileUrl(imageId, part)}
		{alt}
		fallbackSrc={part === 0 && thumbnailPath ? api.imageThumbUrl(imageId) : undefined}
	/>
{/key}
