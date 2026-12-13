<script module lang="ts">
	const full = { turns: 0, l: 0, t: 0, r: 1, b: 1 };
	export type Edit = typeof full;
</script>

<script lang="ts">
	import { onMount } from 'svelte';
	import { RotateCcw, RotateCw } from '@lucide/svelte';
	import { t } from '$lib/i18n';

	let {
		original,
		initial,
		cancel,
		apply
	}: {
		original: File;
		initial?: Edit;
		cancel: () => void;
		apply: (file: File, edit: Edit) => void;
	} = $props();
	let dialog: HTMLDialogElement;
	let preview: HTMLCanvasElement = $state()!;
	let image!: HTMLImageElement;
	let edit = $state({ ...full });
	let ready = $state(false);
	let saving = $state(false);
	let error = $state('');
	let width = $derived(ready ? (edit.turns % 2 ? image.naturalHeight : image.naturalWidth) : 1);
	let height = $derived(ready ? (edit.turns % 2 ? image.naturalWidth : image.naturalHeight) : 1);

	onMount(() => {
		dialog.showModal();
		edit = { ...(initial ?? full) };
		image = new Image();
		const url = URL.createObjectURL(original);
		image.src = url;
		image
			.decode()
			.then(() => {
				ready = true;
			})
			.catch(() => {
				error = 'photoEditor.error';
			});
		return () => URL.revokeObjectURL(url);
	});

	function draw(canvas: HTMLCanvasElement, scale: number, x = 0, y = 0) {
		const ctx = canvas.getContext('2d')!;
		ctx.scale(scale, scale);
		ctx.translate(width / 2 - x, height / 2 - y);
		ctx.rotate((edit.turns * Math.PI) / 2);
		ctx.drawImage(image, -image.naturalWidth / 2, -image.naturalHeight / 2);
	}

	$effect(() => {
		if (!ready || !preview) return;
		const scale = Math.min(1, 1400 / Math.max(width, height));
		preview.width = Math.max(1, Math.round(width * scale));
		preview.height = Math.max(1, Math.round(height * scale));
		draw(preview, scale);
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
		const x = Math.round(edit.l * width),
			y = Math.round(edit.t * height);
		const w = Math.round(edit.r * width) - x,
			h = Math.round(edit.b * height) - y;
		const settings = $state.snapshot(edit);
		if (!edit.turns && w === width && h === height) {
			apply(original, settings);
			return;
		}
		saving = true;
		try {
			const canvas = document.createElement('canvas');
			canvas.width = w;
			canvas.height = h;
			draw(canvas, 1, x, y);
			const mime = original.type === 'image/png' ? 'image/png' : 'image/jpeg';
			const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, mime, 0.95));
			if (!blob) throw new Error();
			if (blob.size > 20 * 1024 * 1024) {
				error = 'submission.limits';
				return;
			}
			const name =
				original.name.replace(/\.[^.]*$/, '') + (blob.type === 'image/png' ? '.png' : '.jpg');
			if (dialog.isConnected) apply(new File([blob], name, { type: blob.type }), settings);
		} catch {
			error = 'photoEditor.error';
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
				onclick={() => rotate(false)}><RotateCcw /></button
			>
			<button
				class="p-3"
				disabled={saving}
				aria-label={$t('photoEditor.right')}
				onclick={() => rotate(true)}><RotateCw /></button
			>
			<button
				class="p-3"
				disabled={saving}
				onclick={() => {
					edit = { ...full };
					error = '';
				}}>{$t('photoEditor.reset')}</button
			>
		</div>
	{/if}
	{#if error}<p role="alert" class="my-3 text-error">{$t(error)}</p>{/if}
	<div class="mt-3 flex justify-end gap-3">
		<button class="p-3" onclick={() => dialog.close()}>{$t('common.cancel')}</button>
		<button
			class="rounded-full bg-primary px-5 py-3 text-on-primary disabled:opacity-50"
			disabled={!ready || saving}
			onclick={save}>{$t('photoEditor.apply')}</button
		>
	</div>
</dialog>
