<script lang="ts">
	import { t } from '$lib/i18n';

	let { src, alt, fallbackSrc }: { src: string; alt: string; fallbackSrc?: string } = $props();
	let originalFailed = $state(false);
	let viewport: HTMLDivElement;
	let photo: HTMLImageElement;
	let scale = $state(1);
	let x = $state(0);
	let y = $state(0);
	let dragging = $state(false);
	const maxScale = 8;
	type Point = { x: number; y: number };
	type Gesture = { count: number; center: Point; distance: number };

	function clamp(value: number, limit: number) {
		return Math.max(-limit, Math.min(limit, value));
	}

	function setView(nextScale: number, nextX: number, nextY: number) {
		scale = nextScale;
		x = clamp(nextX, Math.max(0, (photo.clientWidth * scale - viewport.clientWidth) / 2));
		y = clamp(nextY, Math.max(0, (photo.clientHeight * scale - viewport.clientHeight) / 2));
	}

	function reset() {
		setView(1, 0, 0);
	}

	/** A position relative to the center of the frame, the origin of the view. */
	function fromCenter(clientX: number, clientY: number): Point {
		const bounds = viewport.getBoundingClientRect();
		return {
			x: clientX - bounds.left - bounds.width / 2,
			y: clientY - bounds.top - bounds.height / 2
		};
	}

	/** Zooms while the spot of the photo under `point` stays in place. */
	function zoomAt(point: Point, factor: number) {
		const nextScale = Math.min(maxScale, Math.max(1, scale * factor));
		const ratio = nextScale / scale;
		setView(nextScale, point.x - (point.x - x) * ratio, point.y - (point.y - y) * ratio);
	}

	function mouseGestures(node: HTMLDivElement) {
		let lastZoom = -Infinity;
		let last: Point | undefined;

		function wheel(event: WheelEvent) {
			// The whole photo is visible: leave scrolling down to the page, but not
			// within the wheel movement that has just zoomed out.
			if (scale === 1 && event.deltaY >= 0 && event.timeStamp - lastZoom > 300) return;
			event.preventDefault();
			lastZoom = event.timeStamp;
			const pixels = event.deltaMode === WheelEvent.DOM_DELTA_LINE ? 40 : 1;
			// A trackpad pinch arrives as a wheel event with ctrlKey and small steps.
			const speed = event.ctrlKey ? 0.01 : 0.002;
			const change = Math.max(-0.3, Math.min(0.3, -event.deltaY * pixels * speed));
			zoomAt(fromCenter(event.clientX, event.clientY), Math.exp(change));
		}

		function down(event: PointerEvent) {
			if (event.pointerType === 'touch' || event.button !== 0 || scale === 1) return;
			last = { x: event.clientX, y: event.clientY };
			dragging = true;
			node.setPointerCapture(event.pointerId);
		}

		function move(event: PointerEvent) {
			if (!last) return;
			setView(scale, x + event.clientX - last.x, y + event.clientY - last.y);
			last = { x: event.clientX, y: event.clientY };
		}

		function end() {
			last = undefined;
			dragging = false;
		}

		node.addEventListener('wheel', wheel, { passive: false });
		node.addEventListener('pointerdown', down);
		node.addEventListener('pointermove', move);
		node.addEventListener('lostpointercapture', end);
		return {
			destroy() {
				node.removeEventListener('wheel', wheel);
				node.removeEventListener('pointerdown', down);
				node.removeEventListener('pointermove', move);
				node.removeEventListener('lostpointercapture', end);
			}
		};
	}

	function touchGestures(node: HTMLDivElement) {
		let previous: Gesture | undefined;

		function read(touches: TouchList): Gesture | undefined {
			const first = touches[0];
			if (!first) return;
			const second = touches[1] ?? first;
			return {
				count: Math.min(touches.length, 2),
				center: fromCenter(
					(first.clientX + second.clientX) / 2,
					(first.clientY + second.clientY) / 2
				),
				distance: Math.hypot(first.clientX - second.clientX, first.clientY - second.clientY)
			};
		}

		function start(event: TouchEvent) {
			previous = read(event.touches);
			if (previous?.count === 2 && event.cancelable) event.preventDefault();
		}

		function move(event: TouchEvent) {
			const next = read(event.touches);
			const start = previous;
			previous = next;
			if (!start || !next || start.count !== next.count) return;
			if (next.count === 1 && scale === 1) return;
			if (!event.cancelable) return;
			event.preventDefault();
			const nextScale =
				start.distance > 0
					? Math.min(maxScale, Math.max(1, (scale * next.distance) / start.distance))
					: scale;
			const ratio = nextScale / scale;
			setView(
				nextScale,
				next.center.x - (start.center.x - x) * ratio,
				next.center.y - (start.center.y - y) * ratio
			);
		}

		function end(event: TouchEvent) {
			previous = read(event.touches);
		}

		node.addEventListener('touchstart', start, { passive: false });
		node.addEventListener('touchmove', move, { passive: false });
		node.addEventListener('touchend', end);
		node.addEventListener('touchcancel', end);
		return {
			destroy() {
				node.removeEventListener('touchstart', start);
				node.removeEventListener('touchmove', move);
				node.removeEventListener('touchend', end);
				node.removeEventListener('touchcancel', end);
			}
		};
	}
</script>

<div class="sticky top-12 z-10 mb-2 flex flex-wrap gap-2 bg-surface py-1 lg:static">
	<button
		type="button"
		class="min-h-11 rounded-lg border border-outline-variant px-3 text-sm disabled:opacity-50"
		onclick={() => zoomAt({ x: 0, y: 0 }, 1.5)}
		disabled={scale === maxScale}>{$t('receipt.zoomPhoto')}</button
	>
	<button
		type="button"
		class="min-h-11 rounded-lg border border-outline-variant px-3 text-sm disabled:opacity-50"
		onclick={reset}
		disabled={scale === 1}>{$t('receipt.resetPhoto')}</button
	>
</div>
<div
	bind:this={viewport}
	use:touchGestures
	use:mouseGestures
	class="overflow-clip rounded-xl border border-outline-variant bg-surface-container"
	style:cursor={scale === 1 ? 'zoom-in' : dragging ? 'grabbing' : 'grab'}
	style:touch-action={scale > 1 ? 'none' : 'pan-y'}
>
	<img
		bind:this={photo}
		src={originalFailed && fallbackSrc ? fallbackSrc : src}
		loading="lazy"
		onerror={() => (originalFailed = true)}
		{alt}
		draggable="false"
		class="mx-auto block h-auto max-w-full select-none object-contain lg:max-h-[calc(100dvh-14rem)]"
		style:transform={`translate(${x}px, ${y}px) scale(${scale})`}
	/>
</div>
