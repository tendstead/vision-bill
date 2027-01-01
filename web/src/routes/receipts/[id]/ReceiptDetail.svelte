<script lang="ts">
	import { createQuery } from '@tanstack/svelte-query';
	import { resolve } from '$app/paths';
	import { t, translate } from '#lib/i18n/index.ts';
	import { api, ApiError } from '#lib/api/client.ts';
	import { queryClient } from '#lib/query/client.ts';
	import { queryKeys } from '#lib/query/keys.ts';
	import { snackbar } from '#lib/ui/snackbar.svelte.ts';
	import ConfirmDialog from '#lib/ui/ConfirmDialog.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import ReceiptEditor from '#lib/ui/ReceiptEditor.svelte';
	import VATReview from '#lib/ui/VATReview.svelte';
	import VATRateManager from '#lib/ui/VATRateManager.svelte';
	import ProcessingSteps from '#lib/ui/ProcessingSteps.svelte';
	import ReceiptPhotos from '#lib/ui/ReceiptPhotos.svelte';
	import ReceiptWorkspace from '#lib/ui/ReceiptWorkspace.svelte';
	import type { ReceiptWrite } from '#lib/types.ts';

	let { id, viewerId }: { id: string; viewerId: string } = $props();
	const uuidPattern = /^[0-9a-f]{8}-[0-9a-f]{4}-[1-8][0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/i;
	let verifyOpen = $state(false);
	let verifying = $state(false);
	let saving = $state(false);
	let editorRevision = $state(0);
	let savedRevision = $state(0);
	let editorDirty = $state(false);

	const detail = createQuery(
		() => ({
			queryKey: [...queryKeys.receipt(id), viewerId],
			queryFn: () => api.getReceipt(id),
			enabled: uuidPattern.test(id)
		}),
		() => queryClient
	);

	let notFound = $derived(
		!uuidPattern.test(id) ||
			(detail.status === 'error' && detail.error instanceof ApiError && detail.error.status === 404)
	);
	let data = $derived(detail.data ?? null);
	let canVerify = $derived(data !== null && data.receipt.status === 'unverified');
	let pendingVAT = $derived(data?.taxes.filter((tax) => tax.vat_review) ?? []);

	async function decideVAT(
		taxId: string,
		action: Parameters<typeof api.reviewVAT>[2],
		rate?: string
	) {
		saving = true;
		try {
			await api.reviewVAT(id, taxId, action, rate);
			await refresh();
		} catch {
			snackbar.notify('error', translate('receipt.saveFailed'));
		} finally {
			saving = false;
		}
	}

	async function setVATRateArchived(rate: string, archived: boolean) {
		saving = true;
		try {
			await api.setVATRateArchived(rate, archived);
			await refresh();
		} catch {
			snackbar.notify('error', translate('receipt.saveFailed'));
		} finally {
			saving = false;
		}
	}

	async function refresh(): Promise<void> {
		const fresh = await api.getReceipt(id);
		queryClient.setQueryData([...queryKeys.receipt(id), viewerId], fresh);
		editorRevision++;
		await Promise.all([
			queryClient.invalidateQueries({ queryKey: queryKeys.receipts() }),
			fresh.receipt.image_id &&
				queryClient.invalidateQueries({ queryKey: queryKeys.imageSteps(fresh.receipt.image_id) }),
			queryClient.invalidateQueries({ queryKey: ['statistics'] })
		]);
	}

	async function saveOnly(write: ReceiptWrite) {
		saving = true;
		try {
			await api.updateReceipt(id, write);
			savedRevision++;
			snackbar.notify('success', translate('receipt.saved'));
			await refresh();
		} catch {
			snackbar.notify('error', translate('receipt.saveFailed'));
		} finally {
			saving = false;
		}
	}

	async function saveAndVerify(write: ReceiptWrite) {
		saving = true;
		try {
			await api.updateReceipt(id, write);
			savedRevision++;
			await api.verifyReceipt(id);
			snackbar.notify('success', translate('receipt.verifySuccess'));
			await refresh();
		} catch (error) {
			snackbar.notify(
				'error',
				error instanceof ApiError && error.status === 409
					? translate('receipt.verifyConflict')
					: translate('receipt.saveFailed')
			);
		} finally {
			saving = false;
		}
	}

	async function doVerify() {
		if (verifying) return;
		verifying = true;
		try {
			await api.verifyReceipt(id);
			snackbar.notify('success', translate('receipt.verifySuccess'));
			verifyOpen = false;
			await refresh();
		} catch (error) {
			snackbar.notify(
				'error',
				error instanceof ApiError && error.status === 409
					? translate('receipt.verifyConflict')
					: translate('receipt.verifyFailed')
			);
		} finally {
			verifying = false;
		}
	}
</script>

<svelte:head>
	<title>{$t('pages.receiptDetail.title', { values: { id } })} – {$t('app.name')}</title>
</svelte:head>

{#if detail.isLoading}
	<p class="text-sm text-on-surface-variant">{$t('common.loading')}</p>
{:else if notFound}
	<div class="rounded-xl border border-outline-variant bg-surface-container-low p-4 text-sm">
		<p class="font-medium">{$t('receipt.notFoundTitle')}</p>
		<p class="mt-1 text-on-surface-variant">{$t('receipt.notFoundBody')}</p>
		<a
			href={resolve('/receipts')}
			class="mt-3 inline-block rounded-lg bg-primary px-4 py-2 text-on-primary hover:opacity-90"
		>
			{$t('common.back')}
		</a>
	</div>
{:else if detail.error}
	<div
		class="rounded-xl border border-outline-variant bg-surface-container-low p-4 text-sm text-on-surface-variant"
	>
		{$t('common.error')}
	</div>
{:else if data}
	<section class="mx-auto min-w-0 max-w-6xl">
		<div class="flex items-center gap-3">
			<a
				href={resolve('/receipts')}
				class="rounded-lg p-2 text-on-surface-variant hover:bg-surface-container"
				aria-label={$t('common.back')}
			>
				<Icon icon="close" />
			</a>
			<h1 class="flex-1 truncate text-xl font-semibold">
				{data.receipt.merchant_name || $t('receipts.unknownVendor')}
			</h1>
			{#if canVerify}
				<button
					type="button"
					class="flex items-center gap-2 rounded-lg bg-primary px-4 py-2.5 text-sm font-medium text-on-primary hover:opacity-90 disabled:opacity-50"
					disabled={editorDirty || saving || verifying || pendingVAT.length > 0}
					onclick={() => (verifyOpen = true)}
				>
					<Icon icon="check" />
					{$t('receipt.verify')}
				</button>
			{:else}
				<span
					class="rounded-full bg-primary-container px-3 py-1 text-xs font-medium text-on-primary-container"
				>
					{$t('receipt.verified')}
				</span>
			{/if}
		</div>

		{#snippet edit()}
			<ReceiptEditor
				receipt={data.receipt}
				revision={editorRevision}
				{savedRevision}
				lineItems={data.line_items}
				taxes={data.taxes}
				knownRates={data.known_vat_rates}
				collectionIds={data.collection_ids}
				busy={saving || verifying}
				onSave={saveOnly}
				onSaveAndVerify={canVerify && pendingVAT.length === 0 ? saveAndVerify : undefined}
				onDirtyChange={(dirty) => (editorDirty = dirty)}
			>
				{#snippet taxReview(taxId: string)}
					{const tax = $derived(pendingVAT.find((row) => row.id === taxId))}
					{#if tax}
						{#key `${tax.id}:${tax.rate}`}
							<VATReview
								{tax}
								knownRates={data.known_vat_rates}
								archivedRates={data.archived_vat_rates}
								canRemember={data.receipt.user_id === viewerId}
								disabled={editorDirty || saving || verifying}
								onDecision={(action, rate) => decideVAT(tax.id, action, rate)}
							/>
						{/key}
					{/if}
				{/snippet}
				{#snippet taxRateManager()}
					{#if data.receipt.user_id === viewerId}
						<VATRateManager
							active={data.known_vat_rates}
							archived={data.archived_vat_rates}
							disabled={editorDirty || saving || verifying}
							onArchiveChange={setVATRateArchived}
						/>
					{/if}
				{/snippet}
			</ReceiptEditor>
		{/snippet}
		{#snippet photos()}
			{#if data.receipt.image_id !== null}
				{#key data.receipt.image_id}
					<ReceiptPhotos
						imageId={data.receipt.image_id}
						thumbnailPath={data.receipt.thumbnail_path ?? null}
						{viewerId}
						alt={data.receipt.merchant_name || $t('receipts.unknownVendor')}
					/>
				{/key}
			{/if}
		{/snippet}
		<ReceiptWorkspace {edit} photos={data.receipt.image_id === null ? undefined : photos} />
		{#if data.receipt.image_id !== null}
			<ProcessingSteps imageId={data.receipt.image_id} />
		{/if}
	</section>

	<ConfirmDialog
		open={verifyOpen}
		title={$t('receipt.verifyTitle')}
		body={$t('receipt.verifyBody')}
		confirmLabel={$t('receipt.verify')}
		busy={verifying}
		onConfirm={doVerify}
		onCancel={() => (verifyOpen = false)}
	/>
{/if}
