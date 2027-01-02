<script lang="ts">
	import { createQuery } from '@tanstack/svelte-query';
	import { api } from '#lib/api/client.ts';
	import { t } from '#lib/i18n/index.ts';
	import { queryClient } from '#lib/query/client.ts';
	import { queryKeys } from '#lib/query/keys.ts';
	import type { PhotoWorkerStatus } from '#lib/types.ts';

	let { locked }: { locked: boolean } = $props();
	let pending = $state(false);
	let failed = $state(false);
	const key = queryKeys.photoWorker();
	const worker = createQuery(
		() => ({
			queryKey: key,
			queryFn: () => api.getPhotoWorker(),
			refetchInterval: 5000,
			enabled: !pending,
			staleTime: 0
		}),
		() => queryClient
	);
	const status = $derived(worker.data);
	async function change(mode: PhotoWorkerStatus['mode']) {
		if (pending) return;
		pending = true;
		failed = false;
		try {
			await queryClient.cancelQueries({ queryKey: key });
			const result = await api.setPhotoWorker(mode);
			queryClient.setQueryData(key, result);
			await queryClient.invalidateQueries({ queryKey: queryKeys.uiConfig() });
		} catch {
			failed = true;
		} finally {
			pending = false;
		}
	}
</script>

<fieldset
	class="mt-6 max-w-2xl rounded-xl border border-outline-variant bg-surface-container-low p-5"
	disabled={pending}
>
	<legend class="px-1 font-semibold">{$t('photoWorker.title')}</legend>
	{#if worker.error}
		<p role="alert" class="text-sm text-error">{$t('photoWorker.load')}</p>
	{:else if status}
		<p
			class={['font-medium', { 'text-error': status.state === 'oom' }]}
			role={status.state === 'oom' ? 'alert' : 'status'}
		>
			{$t('photoWorker.' + status.state)}
		</p>
		<p class="mt-1 text-sm text-balance text-on-surface-variant">
			{$t('photoWorker.stats', {
				values: { rss: status.rss_mib, peak: status.peak_mib, exits: status.exits }
			})}
		</p>
		{const low = $derived(status.available_mib < status.required_mib)}
		<div class="my-3 space-y-1 border-y border-outline-variant py-3 text-sm">
			<p class={{ 'text-error font-medium': low }}>
				{#if status.available_mib < 0}
					{$t('photoWorker.unknown')}
				{:else}
					{$t(status.state === 'running' ? 'photoWorker.reserve' : 'photoWorker.free', {
						values: { free: status.available_mib, required: status.required_mib }
					})}
					{#if low}
						<span class="block">
							{$t('photoWorker.short', {
								values: { amount: status.required_mib - status.available_mib }
							})}
						</span>
					{/if}
				{/if}
			</p>
			<p class={{ 'font-medium': status.cpu_cores < 2 }}>
				{#if status.cpu_cores < 0}
					{$t('photoWorker.cpuUnknown')}
				{:else}
					{$t('photoWorker.cpu', { values: { cores: status.cpu_cores } })}
					{#if status.cpu_cores < 2}<span class="block">{$t('photoWorker.slow')}</span>{/if}
				{/if}
			</p>
		</div>
		<p class="text-sm">{$t('photoWorker.hint')}</p>
		{#if locked}<p class="mt-2 text-sm">{$t('photoWorker.locked')}</p>{/if}
		<div class="mt-4 flex flex-wrap gap-2">
			{#each ['on_demand', 'always', 'disabled'] as const as mode (mode)}
				<button
					type="button"
					class="min-h-11 rounded-full border border-outline px-4 text-sm font-medium aria-pressed:bg-primary aria-pressed:text-on-primary disabled:opacity-60"
					aria-pressed={status.mode === mode}
					disabled={locked || status.mode === mode || (mode === 'always' && low)}
					onclick={() => change(mode)}
				>
					{$t(
						'photoWorker.' +
							(mode === 'on_demand' ? 'onDemand' : mode === 'always' ? 'start' : 'stop')
					)}
				</button>
			{/each}
			{#if status.mode !== 'disabled' && status.state !== 'idle' && status.state !== 'waiting'}
				<button
					type="button"
					class="min-h-11 rounded-full px-4 text-sm font-medium text-primary"
					disabled={low}
					onclick={() => change(status.mode)}
				>
					{$t(status.enabled ? 'photoWorker.restart' : 'photoWorker.retry')}
				</button>
			{/if}
		</div>
	{:else}
		<p>{$t('common.loading')}</p>
	{/if}
	{#if failed}<p class="mt-2 text-sm text-error" role="alert">{$t('photoWorker.error')}</p>{/if}
</fieldset>
