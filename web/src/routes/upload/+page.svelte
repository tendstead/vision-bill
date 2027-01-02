<script lang="ts">
	import { goto } from '$app/navigation';
	import { page } from '$app/state';
	import { onDestroy } from 'svelte';
	import { resolve } from '$app/paths';
	import { createQuery } from '@tanstack/svelte-query';
	import { t, translate } from '#lib/i18n/index.ts';
	import { api, ApiError } from '#lib/api/client.ts';
	import { queryClient } from '#lib/query/client.ts';
	import { queryKeys } from '#lib/query/keys.ts';
	import { snackbar } from '#lib/ui/snackbar.svelte.ts';
	import Icon from '#lib/ui/Icon.svelte';
	import { correct, stages } from '#lib/cpu.ts';
	import {
		FULL_PHOTO,
		decodePhoto,
		previewPhoto,
		renderEdit,
		type PhotoEdit
	} from '#lib/photo-edit.ts';
	import { contextNeed, suggestedContext } from '#lib/model-context.ts';
	import { getPreference } from '#lib/preferences.ts';
	import PhotoEditor from './PhotoEditor.svelte';
	import SubmissionStatus from '#lib/ui/SubmissionStatus.svelte';

	const ACCEPTED_TYPES = 'image/jpeg,image/png,image/webp,image/heic,image/heif,image/gif';

	let galleryInput: HTMLInputElement | undefined = $state();
	let cameraInput: HTMLInputElement | undefined = $state();

	const ADJUST_MESSAGES = {
		waiting: 'photoEditor.autoRunning',
		failed: 'photoEditor.autoFailed',
		uncropped: 'photoEditor.autoUncropped'
	};

	type Photo = {
		original: File;
		base?: File;
		summary?: string;
		file: File;
		url: string;
		edit?: PhotoEdit;
		adjusting?: 'waiting' | 'failed' | 'uncropped';
	};
	let photos = $state<Photo[]>([]);
	let editing = $state<Photo>();

	function applyEdit(
		photo: Photo,
		file: File,
		edit: PhotoEdit,
		base = photo.original,
		summary = ''
	) {
		photo.base = base;
		photo.summary = summary;
		const url = URL.createObjectURL(file);
		URL.revokeObjectURL(photo.url);
		photo.file = file;
		photo.url = url;
		photo.edit = edit;
		photo.adjusting = undefined;
		if (editing === photo) editing = undefined;
	}

	let adjusting = $derived(photos.some((photo) => photo.adjusting === 'waiting'));
	let adjustQueue = Promise.resolve();

	function adjust(photo: Photo, flags: string) {
		photo.adjusting = 'waiting';
		// One photo at a time: the model server also has to serve analyses.
		adjustQueue = adjustQueue.then(async () => {
			if (!photos.includes(photo)) return;
			if (uiConfig.data?.photo_worker_paused) {
				photo.adjusting = undefined;
				return;
			}
			try {
				if (flags) {
					const { file, summary } = await correct(photo.original, flags);
					if (photos.includes(photo)) applyEdit(photo, file, FULL_PHOTO, file, summary);
					return;
				}
				const image = await decodePhoto(photo.original);
				const edit = await api.suggestPhotoEdit(await previewPhoto(image));
				const file = await renderEdit(photo.original, image, edit);
				if (!photos.includes(photo)) return;
				applyEdit(photo, file, edit);
				if (edit.l <= 0 && edit.t <= 0 && edit.r >= 1 && edit.b >= 1) photo.adjusting = 'uncropped';
			} catch {
				photo.adjusting = uiConfig.data?.photo_worker_paused ? undefined : 'failed';
			}
		});
	}

	let file = $derived(photos[0]?.file ?? null);
	let jobId = $derived(page.url.searchParams.get('job'));
	onDestroy(() => photos.forEach((photo) => URL.revokeObjectURL(photo.url)));
	let dragging = $state(false);
	let bypassReview = $state(false);
	let bypassReviewDefaultApplied = $state(false);
	let uploading = $state(false);
	let queued: { image_id: string; warning?: string } | null = $state(null);
	let uploadError = $state('');

	const uiConfig = createQuery(
		() => ({
			queryKey: queryKeys.uiConfig(),
			queryFn: () => api.getUiConfig(),
			staleTime: 0,
			refetchInterval: 30000
		}),
		() => queryClient
	);

	const modelContext = createQuery(
		() => ({
			queryKey: queryKeys.modelContext(),
			queryFn: () => api.getModelContext(),
			enabled: photos.length > 0,
			retry: false,
			staleTime: 60_000
		}),
		() => queryClient
	);
	const contextSize = $derived(modelContext.data?.context_size);
	const contextLow = $derived(!!contextSize && contextNeed(photos.length) > contextSize);

	$effect(() => {
		if (!bypassReviewDefaultApplied && uiConfig.data) {
			bypassReview = uiConfig.data.bypass_review_default;
			bypassReviewDefaultApplied = true;
		}
	});

	function addFiles(next: File[]) {
		if (uploading) return;
		if (photos.length + next.length > 10 || next.some((file) => file.size > 20 * 1024 * 1024)) {
			uploadError = translate('submission.limits');
			return;
		}
		photos = [
			...photos,
			...next.map((file) => ({ original: file, file, url: URL.createObjectURL(file) }))
		];
		const flags = uiConfig.data?.photo_worker ? stages() : '';
		if (
			flags ||
			(uiConfig.data &&
				!uiConfig.data.photo_worker &&
				!uiConfig.data.photo_worker_paused &&
				getPreference('autoAdjustPhotos'))
		)
			photos.slice(photos.length - next.length).forEach((photo) => adjust(photo, flags));
		queued = null;
		uploadError = '';
	}

	function removePhoto(index: number) {
		URL.revokeObjectURL(photos[index].url);
		photos = photos.filter((_, i) => i !== index);
	}

	function movePhoto(index: number, direction: number) {
		const next = [...photos];
		[next[index], next[index + direction]] = [next[index + direction], next[index]];
		photos = next;
	}

	function onFileChange(input: HTMLInputElement) {
		addFiles(Array.from(input.files ?? []));
		input.value = '';
	}

	function onDrop(event: DragEvent) {
		event.preventDefault();
		dragging = false;
		addFiles(Array.from(event.dataTransfer?.files ?? []));
	}

	function onBypassChange(event: Event) {
		const checkbox = event.currentTarget as HTMLInputElement;
		bypassReview = checkbox.checked;
	}

	async function upload() {
		if (!file || uploading || adjusting) {
			return;
		}
		uploading = true;
		uploadError = '';
		queued = null;
		try {
			const result = await api.uploadImage(
				photos.map((photo) => photo.file),
				bypassReview
			);
			if (result.status === 'pending') {
				if (photos.length > 1) {
					photos.forEach((photo) => URL.revokeObjectURL(photo.url));
					photos = [];
					await goto(resolve(`/upload?job=${result.image_id}`));
					return;
				}
				queued = { image_id: result.image_id, warning: result.warning };
				snackbar.notify('info', translate('upload.queuedTitle'));
			} else if (result.receipt_id !== undefined && result.receipt_id !== null) {
				void queryClient.invalidateQueries({ queryKey: ['receipts'] });
				void queryClient.invalidateQueries({ queryKey: ['images'] });
				await goto(resolve('/receipts/[id]', { id: String(result.receipt_id) }));
			}
		} catch (error) {
			if (error instanceof ApiError) {
				if (error.imageId) {
					await goto(resolve(`/upload?job=${error.imageId}`));
					return;
				}
				if (error.status === 415) {
					uploadError = translate('upload.errorUnsupported');
				} else if (error.status === 503) {
					uploadError = translate('upload.errorDb');
				} else {
					uploadError = translate('upload.errorGeneric');
				}
			} else {
				uploadError = translate('upload.errorGeneric');
			}
		} finally {
			uploading = false;
		}
	}

	function formatSize(bytes: number | undefined): string {
		if (bytes === undefined || bytes === null) {
			return '';
		}
		if (bytes < 1024 * 1024) {
			return `${(bytes / 1024).toFixed(0)} KB`;
		}
		return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
	}
</script>

<svelte:head>
	<title>{$t('pages.upload.title')} – {$t('app.name')}</title>
</svelte:head>

<section class="mx-auto max-w-2xl">
	<h1 class="text-2xl font-semibold">{$t('pages.upload.title')}</h1>
	{#if jobId}
		<SubmissionStatus id={jobId} />
	{:else}
		<p class="mt-3 text-sm text-on-surface-variant">{$t('submission.captureHint')}</p>

		{#if queued}
			<div
				class="mt-4 flex flex-col gap-3 rounded-xl border border-outline-variant bg-secondary-container p-4 sm:flex-row sm:items-center sm:justify-between"
				role="status"
			>
				<div class="flex items-start gap-3">
					<Icon icon="queue" />
					<div>
						<p class="font-medium text-on-secondary-container">{$t('upload.queuedTitle')}</p>
						<p class="text-sm text-on-secondary-container/80">{$t('upload.queuedBody')}</p>
					</div>
				</div>
				<a
					href={resolve('/queue')}
					class="rounded-lg bg-secondary px-4 py-2.5 text-center text-sm font-medium text-on-secondary hover:opacity-90"
				>
					{$t('upload.openQueue')}
				</a>
			</div>
		{/if}

		{#if editing}
			{const photo = $derived(editing)}
			<PhotoEditor
				original={photo.original}
				initial={photo.edit}
				start={photo.base ?? photo.original}
				initialSummary={photo.summary ?? ''}
				cpu={!!uiConfig.data?.photo_worker}
				paused={!!uiConfig.data?.photo_worker_paused}
				cancel={() => (editing = undefined)}
				apply={(file, edit, base, summary) => applyEdit(photo, file, edit, base, summary)}
			/>
		{/if}
		{#if uiConfig.data?.photo_worker_paused}<p role="status" class="my-3 text-sm">
				{$t('photoWorker.paused')}
			</p>{/if}
		<!-- Dropzone / preview -->
		{#each photos as photo, index (photo.url)}
			<div
				class="mt-4 overflow-hidden rounded-xl border border-outline-variant bg-surface-container-low"
			>
				<img
					src={photo.url}
					alt={photo.file.name}
					class="max-h-80 w-full bg-surface-container object-contain"
				/>
				<div class="flex flex-wrap items-center justify-between gap-2 p-3">
					<div class="min-w-0 w-full sm:w-auto sm:flex-1">
						<p class="truncate text-sm font-medium">{index + 1}. {photo.file.name}</p>
						<p class="text-xs text-on-surface-variant">{formatSize(photo.file.size)}</p>
						{#if photo.summary}<p class="text-sm font-semibold text-primary">
								{photo.summary}
							</p>{/if}
						{#if photo.adjusting}
							<p
								class="text-xs {photo.adjusting === 'failed'
									? 'text-error'
									: 'text-on-surface-variant'}"
								role="status"
							>
								{$t(ADJUST_MESSAGES[photo.adjusting])}
							</p>
						{/if}
					</div>
					<button
						type="button"
						class="flex items-center gap-1.5 rounded-lg px-2 py-3 text-sm text-primary"
						disabled={uploading || photo.adjusting === 'waiting'}
						onclick={() => (editing = photo)}
					>
						<Icon icon="edit" />{$t('photoEditor.edit')}
					</button>
					<button
						type="button"
						class="rounded-lg p-2 disabled:opacity-30"
						aria-label={$t('submission.moveUp')}
						disabled={uploading || index === 0}
						onclick={() => movePhoto(index, -1)}
					>
						↑
					</button>
					<button
						type="button"
						class="rounded-lg p-2 disabled:opacity-30"
						aria-label={$t('submission.moveDown')}
						disabled={uploading || index === photos.length - 1}
						onclick={() => movePhoto(index, 1)}
					>
						↓
					</button>
					<button
						type="button"
						class="flex items-center gap-1.5 rounded-lg px-3 py-2 text-sm text-on-surface-variant hover:bg-error-container hover:text-on-error-container"
						disabled={uploading}
						onclick={() => removePhoto(index)}
					>
						<Icon icon="trash" />
						{$t('common.remove')}
					</button>
				</div>
			</div>
		{/each}
		<div
			class="mt-4 flex flex-col items-center justify-center gap-3 rounded-xl border-2 border-dashed border-outline-variant bg-surface-container-low p-8 text-center
				{dragging ? 'border-primary bg-primary-container/20' : ''}"
			role="group"
			ondragover={(e) => {
				e.preventDefault();
				dragging = true;
			}}
			ondragleave={() => (dragging = false)}
			ondrop={onDrop}
		>
			<Icon icon="upload" />
			<p class="text-sm text-on-surface-variant">{$t('upload.dropHint')}</p>
			<div class="flex flex-wrap items-center justify-center gap-2">
				<button
					type="button"
					class="flex items-center gap-2 rounded-lg bg-primary px-4 py-2.5 text-sm font-medium text-on-primary hover:opacity-90"
					onclick={() => galleryInput?.click()}
					disabled={uploading}
				>
					<Icon icon="upload" />
					{$t('upload.chooseFile')}
				</button>
				<button
					type="button"
					class="flex items-center gap-2 rounded-lg bg-secondary-container px-4 py-2.5 text-sm font-medium text-on-secondary-container hover:opacity-90"
					onclick={() => cameraInput?.click()}
					disabled={uploading}
				>
					<Icon icon="camera" />
					{$t('upload.takePhoto')}
				</button>
			</div>
			<input
				bind:this={galleryInput}
				multiple
				type="file"
				accept={ACCEPTED_TYPES}
				class="hidden"
				aria-hidden="true"
				tabindex={-1}
				onchange={(e) => onFileChange(e.currentTarget as HTMLInputElement)}
			/>
			<input
				bind:this={cameraInput}
				type="file"
				accept={ACCEPTED_TYPES}
				capture="environment"
				class="hidden"
				aria-hidden="true"
				tabindex={-1}
				onchange={(e) => onFileChange(e.currentTarget as HTMLInputElement)}
			/>
		</div>

		{#if uploadError}
			<p class="mt-3 flex items-center gap-2 text-sm text-error" role="alert">
				<Icon icon="alert" />
				{uploadError}
			</p>
		{/if}

		<div class="mt-4 rounded-xl border border-outline-variant bg-surface-container-low p-4">
			<label class="flex cursor-pointer items-start gap-3">
				<input
					type="checkbox"
					class="mt-1 size-4"
					checked={bypassReview}
					disabled={uploading}
					onchange={onBypassChange}
				/>
				<span>
					<span class="block text-sm font-medium">{$t('upload.bypassLabel')}</span>
					<span class="block text-xs text-on-surface-variant">{$t('upload.bypassHint')}</span>
				</span>
			</label>
		</div>

		{#if photos.length > 0 && contextLow}
			<p
				class="mt-4 rounded-lg bg-warning-container p-3 text-sm text-on-warning-container"
				role="status"
			>
				{$t('upload.contextLow', {
					values: {
						photos: photos.length,
						size: String(contextSize),
						suggested: String(suggestedContext(photos.length))
					}
				})}
			</p>
		{/if}

		<button
			type="button"
			class="mt-4 w-full rounded-lg bg-primary px-4 py-3 text-sm font-medium text-on-primary hover:opacity-90 disabled:opacity-50"
			disabled={!file || uploading || adjusting}
			onclick={upload}
		>
			{#if uploading}
				<span class="inline-flex items-center gap-2">
					<span class="animate-spin"><Icon icon="refresh" /></span>
					{$t('upload.uploading', { values: { file: file ? file.name : '' } })}
				</span>
			{:else}
				{$t('upload.upload')}
			{/if}
		</button>

		{#if uploading}
			<div
				class="mt-3 rounded-xl border border-primary/30 bg-primary-container/40 p-4"
				role="status"
				aria-live="polite"
			>
				<p class="text-sm font-medium text-on-primary-container">{$t('upload.processingTitle')}</p>
				<p class="mt-1 text-xs text-on-primary-container/80">{$t('upload.processingBody')}</p>
				<div
					class="mt-3 h-2 overflow-hidden rounded-full bg-primary/15"
					role="progressbar"
					aria-label={$t('upload.processingTitle')}
				>
					<div class="analysis-progress h-full rounded-full bg-primary"></div>
				</div>
			</div>
		{/if}
	{/if}
</section>

<style>
	.analysis-progress {
		width: 35%;
		animation: analysis-progress 1.6s ease-in-out infinite;
	}

	@keyframes analysis-progress {
		from {
			transform: translateX(-110%);
		}
		to {
			transform: translateX(320%);
		}
	}

	@media (prefers-reduced-motion: reduce) {
		.analysis-progress {
			animation: none;
			width: 100%;
			opacity: 0.55;
		}
	}
</style>
