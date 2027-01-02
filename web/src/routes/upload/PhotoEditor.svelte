<script lang="ts">
	import { onMount } from 'svelte';
	import { RotateCcw, RotateCw, Settings, ExternalLink } from '@lucide/svelte';
	import { resolve } from '$app/paths';
	import { Modal } from '@tendstead/ui';
	import PhotoPreferences from '#lib/ui/PhotoPreferences.svelte';
	import { api } from '#lib/api/client.ts';

	import { correct } from '#lib/cpu.ts';
	import { t } from '#lib/i18n/index.ts';
	import {
		decodePhoto,
		drawTurned,
		FULL_PHOTO,
		PhotoTooLargeError,
		previewPhoto,
		renderEdit,
		turnedSize,
		type PhotoEdit
	} from '#lib/photo-edit.ts';

	let {
		original,
		start,
		initialSummary,
		paused,
		cpu,
		initial,
		cancel,
		apply
	}: {
		paused: boolean;
		cpu: boolean;
		original: File;
		start: File;
		initialSummary: string;
		initial?: PhotoEdit;
		cancel: () => void;
		apply: (file: File, edit: PhotoEdit, base: File, summary: string) => void;
	} = $props();
	let settingsOpen = $state(false);
	let trigger = $state<HTMLButtonElement>();
	let suggesting = $state(false);
	let failed = $state(false);
	let base = $state<File>()!;
	let summary = $state('');
	let previousEdit = $state<{
		edit: PhotoEdit;
		base: File;
		summary: string;
		image: HTMLImageElement;
	}>();

	async function suggest() {
		suggesting = true;
		failed = false;
		try {
			const result = cpu ? await correct(original) : { file: original, summary: '' };
			const decoded = await decodePhoto(result.file);
			const nextEdit = cpu
				? { ...FULL_PHOTO }
				: await api.suggestPhotoEdit(await previewPhoto(decoded));
			if (!settingsOpen || !dialog.isConnected) return;
			previousEdit = { edit: $state.snapshot(edit), base, image, summary };
			base = result.file;
			summary = result.summary;
			image = decoded;
			edit = nextEdit;
			error = '';
			settingsOpen = false;
		} catch {
			failed = true;
		} finally {
			suggesting = false;
		}
	}

	let dialog: HTMLDialogElement;
	let preview: HTMLCanvasElement = $state()!;
	let image = $state<HTMLImageElement>()!;
	let edit = $state({ ...FULL_PHOTO });
	let ready = $state(false);
	let saving = $state(false);
	let error = $state('');
	let { width, height } = $derived(ready ? turnedSize(image, edit.turns) : { width: 1, height: 1 });

	onMount(() => {
		dialog.showModal();
		edit = { ...(initial ?? FULL_PHOTO) };
		base = start;
		summary = initialSummary;
		decodePhoto(start)
			.then((decoded) => {
				image = decoded;
				ready = true;
			})
			.catch(() => {
				error = 'photoEditor.error';
			});
	});

	$effect(() => {
		if (!ready || !preview) return;
		const scale = Math.min(1, 1400 / Math.max(width, height));
		preview.width = Math.max(1, Math.round(width * scale));
		preview.height = Math.max(1, Math.round(height * scale));
		drawTurned(preview, image, edit.turns, scale);
	});

	function rotate(clockwise: boolean) {
		const { turns, l, t, r, b } = edit;
		edit = clockwise
			? { turns: (turns + 1) % 4, l: 1 - b, t: l, r: 1 - t, b: r }
			: { turns: (turns + 3) % 4, l: t, t: 1 - r, r: b, b: 1 - l };
	}

	function move(corner: string, dx: number, dy: number) {
		const minX = Math.min(1, Math.max(1 / width, 32 / preview.clientWidth));
		const minY = Math.min(1, Math.max(1 / height, 32 / preview.clientHeight));
		if (corner.includes('l')) edit.l = Math.max(0, Math.min(edit.r - minX, edit.l + dx));
		else edit.r = Math.min(1, Math.max(edit.l + minX, edit.r + dx));
		if (corner.includes('t')) edit.t = Math.max(0, Math.min(edit.b - minY, edit.t + dy));
		else edit.b = Math.min(1, Math.max(edit.t + minY, edit.b + dy));
	}

	let previous = { x: 0, y: 0 };
	function drag(event: PointerEvent, corner: string) {
		if (!(event.target as HTMLElement).hasPointerCapture(event.pointerId)) return;
		const rect = preview.getBoundingClientRect();
		move(
			corner,
			(event.clientX - previous.x) / rect.width,
			(event.clientY - previous.y) / rect.height
		);
		previous = { x: event.clientX, y: event.clientY };
	}

	async function save() {
		const settings = $state.snapshot(edit);
		saving = true;
		try {
			const file = await renderEdit(base, image, settings);
			if (dialog.isConnected) apply(file, settings, base, summary);
		} catch (cause) {
			error = cause instanceof PhotoTooLargeError ? 'submission.limits' : 'photoEditor.error';
		} finally {
			saving = false;
		}
	}
</script>

<dialog
	bind:this={dialog}
	onclose={cancel}
	aria-labelledby="edit-title"
	class="m-auto w-[min(96vw,42rem)] rounded-2xl bg-surface p-5 text-on-surface backdrop:bg-black/60"
>
	<h2 id="edit-title" class="text-xl font-semibold">{$t('photoEditor.edit')}</h2>
	<p class="mt-1 text-sm text-on-surface-variant">{$t('photoEditor.hint')}</p>
	{#if ready}
		<div class="mx-auto my-7 relative w-fit">
			<canvas
				bind:this={preview}
				class="block max-h-[50dvh] max-w-[min(78vw,35rem)]"
				aria-label={original.name}
			></canvas>
			<div class="absolute inset-0 overflow-hidden pointer-events-none">
				<div
					class="absolute border-2 border-white shadow-[0_0_0_100vmax_rgba(0,0,0,0.55)]"
					style:inset={edit.t * 100 +
						'% ' +
						(1 - edit.r) * 100 +
						'% ' +
						(1 - edit.b) * 100 +
						'% ' +
						edit.l * 100 +
						'%'}
				></div>
			</div>
			{#each ['tl', 'tr', 'bl', 'br'] as corner (corner)}
				<button
					type="button"
					disabled={saving}
					aria-label={$t('photoEditor.' + corner)}
					class="absolute grid size-11 -translate-x-1/2 -translate-y-1/2 touch-none place-items-center cursor-move"
					style:left={(corner.includes('l') ? edit.l : edit.r) * 100 + '%'}
					style:top={(corner.includes('t') ? edit.t : edit.b) * 100 + '%'}
					onpointerdown={(event) => {
						event.currentTarget.setPointerCapture(event.pointerId);
						previous = { x: event.clientX, y: event.clientY };
					}}
					onpointermove={(event) => drag(event, corner)}
					onkeydown={(event) => {
						if (!event.key.startsWith('Arrow')) return;
						event.preventDefault();
						move(
							corner,
							event.key === 'ArrowRight' ? 0.01 : event.key === 'ArrowLeft' ? -0.01 : 0,
							event.key === 'ArrowDown' ? 0.01 : event.key === 'ArrowUp' ? -0.01 : 0
						);
					}}
				>
					<span
						class="pointer-events-none size-5 rounded-full border-2 border-white bg-primary shadow-md"
					></span>
				</button>
			{/each}
		</div>
		<div class="flex items-center justify-center gap-3 text-primary">
			<button
				class="p-3"
				disabled={saving}
				aria-label={$t('photoEditor.left')}
				onclick={() => rotate(false)}
			>
				<RotateCcw />
			</button>
			<button
				class="p-3"
				disabled={saving}
				aria-label={$t('photoEditor.right')}
				onclick={() => rotate(true)}
			>
				<RotateCw />
			</button>
			<button
				class="p-3"
				disabled={saving}
				onclick={() => {
					previousEdit = undefined;
					edit = { ...FULL_PHOTO };
					error = '';
				}}
			>
				{$t('photoEditor.reset')}
			</button>
		</div>
	{/if}
	{#if summary}<p class="text-center text-sm text-primary">{summary}</p>{/if}
	{#if base && base !== original}<button
			class="block mx-auto min-h-11 text-primary"
			disabled={saving}
			onclick={async () => {
				const decoded = await decodePhoto(original);
				previousEdit = { edit: $state.snapshot(edit), base, image, summary };
				base = original;
				image = decoded;
				edit = { ...FULL_PHOTO };
				summary = '';
			}}
		>
			{$t('photoEditor.original')}
		</button>{/if}
	{#if previousEdit}
		<button
			class="block mx-auto min-h-11 text-primary"
			onclick={() => {
				if (previousEdit) ({ edit, base, image, summary } = previousEdit);
				previousEdit = undefined;
			}}
		>
			{$t('photoEditor.undoSuggestion')}
		</button>
	{/if}
	<button
		type="button"
		class="mx-auto flex min-h-11 items-center gap-2 text-sm font-medium text-primary hover:underline"
		aria-haspopup="dialog"
		disabled={saving || suggesting}
		bind:this={trigger}
		onclick={() => {
			failed = false;
			settingsOpen = true;
		}}
	>
		<Settings size={18} aria-hidden="true" />{$t('photoEditor.settings')}
	</button>
	{#if error}<p role="alert" class="my-3 text-error">{$t(error)}</p>{/if}
	<div class="mt-3 flex justify-end gap-3">
		<button class="p-3" onclick={() => dialog.close()}>{$t('common.cancel')}</button>
		<button
			class="rounded-full bg-primary px-5 py-3 text-on-primary disabled:opacity-50"
			disabled={!ready || saving}
			onclick={save}
		>
			{$t('photoEditor.apply')}
		</button>
	</div>
</dialog>

<div class="photo-settings">
	<Modal
		title={$t('photoEditor.settings')}
		closeLabel={$t('photoEditor.back')}
		bind:open={settingsOpen}
		returnFocus={trigger}
	>
		{#if paused}<p role="status">{$t('photoWorker.paused')}</p>{:else}
			<PhotoPreferences {cpu} />
			<div class="my-4 border-y border-outline-variant py-4">
				<p class="text-sm text-on-surface-variant" id="suggest-hint">
					{$t(cpu ? 'photoEditor.cpuHint' : 'photoEditor.applyHint')}
				</p>
				<button
					class="mt-3 min-h-11 rounded-full bg-primary px-4 py-2 text-sm font-medium text-on-primary disabled:opacity-50"
					type="button"
					aria-describedby="suggest-hint"
					disabled={!ready || suggesting}
					onclick={suggest}
				>
					{suggesting ? $t('photoEditor.autoRunning') : $t('photoEditor.applyNow')}
				</button>
				{#if failed}<p class="mt-2 text-sm text-error" role="alert">
						{$t('photoEditor.autoFailed')}
					</p>{/if}
			</div>
			<a
				class="inline-flex min-h-11 items-center gap-2 text-sm text-primary hover:underline"
				href={cpu ? resolve('/settings#photo-processing') : resolve('/settings#autoAdjustPhotos')}
				target="_blank"
				rel="noopener"
			>
				<ExternalLink size={16} aria-hidden="true" />{$t('photoEditor.allSettings')}
			</a>
		{/if}
	</Modal>
</div>

<style>
	.photo-settings {
		--ts-modal-max-width: 29rem;
	}
	.photo-settings :global(dialog) {
		margin: auto;
	}
	@media (max-width: 40rem) {
		.photo-settings :global(dialog) {
			margin: auto auto 0;
			inline-size: 100%;
			max-inline-size: 100%;
			border-radius: 1.25rem 1.25rem 0 0;
			padding-bottom: max(1rem, env(safe-area-inset-bottom));
		}
	}
</style>
