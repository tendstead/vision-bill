import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { createRawSnippet } from 'svelte';
import { afterEach, expect, it, vi } from 'vitest';
import ReceiptPhotoViewer from './ReceiptPhotoViewer.svelte';
import ReceiptWorkspace from './ReceiptWorkspace.svelte';

afterEach(() => {
	cleanup();
	vi.restoreAllMocks();
});

it('restores separate scroll positions and keeps the editor mounted during tab changes', async () => {
	let scrollY = 645;
	vi.spyOn(window, 'scrollY', 'get').mockImplementation(() => scrollY);
	const scrollTo = vi
		.spyOn(window, 'scrollTo')
		.mockImplementation((options: ScrollToOptions | number, top?: number) => {
			scrollY = (typeof options === 'number' ? top : options.top) ?? 0;
		});
	render(ReceiptWorkspace, {
		edit: createRawSnippet(() => ({ render: () => '<input aria-label="Item">' })),
		photos: createRawSnippet(() => ({ render: () => '<p>Photo content</p>' }))
	});
	const item = screen.getByRole<HTMLInputElement>('textbox', { name: 'Item' });
	await fireEvent.input(item, { target: { value: 'Unsaved item' } });
	const edit = screen.getByRole('tab', { name: 'Edit' });
	const photos = screen.getByRole('tab', { name: 'Photos' });

	await fireEvent.keyDown(edit, { key: 'ArrowRight' });
	expect(document.activeElement).toBe(photos);
	expect(photos.getAttribute('aria-selected')).toBe('true');
	expect(scrollTo).toHaveBeenLastCalledWith({ top: 0, behavior: 'instant' });
	scrollY = 210;

	await fireEvent.click(edit);
	expect(scrollTo).toHaveBeenLastCalledWith({ top: 645, behavior: 'instant' });
	expect(screen.getByRole('textbox', { name: 'Item' })).toBe(item);
	expect(item.value).toBe('Unsaved item');

	await fireEvent.click(photos);
	expect(scrollTo).toHaveBeenLastCalledWith({ top: 210, behavior: 'instant' });
});

it('consumes pinch and zoomed drag events while leaving unzoomed drag available to the page', async () => {
	render(ReceiptPhotoViewer, { src: '/synthetic.png', alt: 'Synthetic receipt' });
	const photo = screen.getByRole('img', { name: 'Synthetic receipt' });
	const frame = photo.parentElement!;
	for (const element of [photo, frame]) {
		Object.defineProperties(element, {
			clientWidth: { value: 300 },
			clientHeight: { value: 600 }
		});
	}
	vi.spyOn(frame, 'getBoundingClientRect').mockReturnValue(new DOMRect(0, 0, 300, 600));

	async function touch(type: string, points: [number, number][]) {
		const event = new TouchEvent(type, {
			bubbles: true,
			cancelable: true,
			touches: points.map(([clientX, clientY]) => ({ clientX, clientY }) as Touch)
		});
		await fireEvent(photo, event);
		return event.defaultPrevented;
	}

	await touch('touchstart', [[150, 300]]);
	expect(await touch('touchmove', [[150, 260]])).toBe(false);
	await touch('touchend', []);

	await touch('touchstart', [
		[100, 300],
		[200, 300]
	]);
	expect(
		await touch('touchmove', [
			[50, 300],
			[250, 300]
		])
	).toBe(true);
	await touch('touchend', []);
	expect(photo.style.transform).toBe('translate(0px, 0px) scale(2)');

	await touch('touchstart', [[150, 300]]);
	expect(await touch('touchmove', [[180, 280]])).toBe(true);
	await touch('touchend', []);
	expect(photo.style.transform).toBe('translate(30px, -20px) scale(2)');

	await fireEvent.click(screen.getByRole('button', { name: 'Reset photo view' }));
	expect(photo.style.transform).toBe('translate(0px, 0px) scale(1)');
});
