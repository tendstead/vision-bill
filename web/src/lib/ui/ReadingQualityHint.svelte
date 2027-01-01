<script lang="ts">
	import { createQuery } from '@tanstack/svelte-query';
	import { resolve } from '$app/paths';
	import { api } from '#lib/api/client.ts';
	import { session } from '#lib/auth.ts';
	import { t, translate } from '#lib/i18n/index.ts';
	import { queryClient } from '#lib/query/client.ts';
	import { queryKeys } from '#lib/query/keys.ts';
	import { snackbar } from '#lib/ui/snackbar.svelte.ts';

	const isAdmin = $derived($session !== 'loading' && $session?.is_admin === true);
	const quality = createQuery(
		() => ({
			queryKey: queryKeys.readingQuality(),
			queryFn: () => api.getReadingQuality(),
			enabled: isAdmin,
			retry: false
		}),
		() => queryClient
	);

	let dismissing = $state(false);
	async function dismiss() {
		dismissing = true;
		try {
			await api.resetReadingQuality();
			await queryClient.invalidateQueries({ queryKey: queryKeys.readingQuality() });
		} catch {
			snackbar.notify('error', translate('readingHint.dismissFailed'));
		} finally {
			dismissing = false;
		}
	}
</script>

{#if isAdmin && quality.data?.hint}
	<div
		class="mt-4 flex flex-wrap items-center justify-between gap-3 rounded-lg bg-warning-container p-3 text-sm text-on-warning-container"
		role="status"
	>
		<p>
			{$t('readingHint.text', {
				values: { corrected: quality.data.corrected, receipts: quality.data.receipts }
			})}
		</p>
		<div class="flex gap-4">
			<a class="font-medium underline" href={resolve('/help')}>{$t('readingHint.tips')}</a>
			<button
				type="button"
				class="font-medium underline disabled:opacity-60"
				title={$t('readingHint.dismissHint')}
				disabled={dismissing}
				onclick={dismiss}
			>
				{$t('readingHint.dismiss')}
			</button>
		</div>
	</div>
{/if}
