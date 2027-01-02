import { expect, test } from '@playwright/test';
import { registerUser } from '../helpers/auth';
import { loadFixture } from '../helpers/fixtures';
import { stubGuard } from '../helpers/stub';

function textFile(name: string, text: string) {
	const bytes = new TextEncoder().encode(text);
	const b64 = btoa(String.fromCharCode(...bytes));
	return { name, mimeType: 'text/plain', buffer: Object.assign(bytes, { toString: () => b64 }) };
}

test.describe('upload page', () => {
	stubGuard();

	test('preview shows the file and remove resets the form', async ({ page, context }) => {
		await registerUser(context, 'e2e-upload');
		const fixture = await loadFixture('a');
		await page.goto('/upload');
		await page.locator('input[type="file"]').first().setInputFiles({
			name: 'a.png',
			mimeType: fixture.mimeType,
			buffer: fixture.bytes
		});
		// Preview renders the picked file (img alt is the file name).
		await expect(page.locator('img[alt="a.png"]')).toBeVisible();
		await expect(page.getByText('a.png')).toBeVisible();
		await expect(page.getByRole('button', { name: 'Upload' })).toBeEnabled();

		await page.getByRole('button', { name: 'Remove' }).click();
		await expect(page.locator('img[alt="a.png"]')).toHaveCount(0);
		await expect(page.getByRole('button', { name: 'Upload' })).toBeDisabled();
	});

	test('hints that many photos may not fit the context and still allows the upload', async ({
		page,
		context
	}) => {
		await registerUser(context, 'e2e-context');
		await page.route('**/api/v1/system/model-context', (route) =>
			route.fulfill({ json: { context_size: 8192 } })
		);
		const fixture = await loadFixture('a');
		const photo = (name: string) => ({ name, mimeType: fixture.mimeType, buffer: fixture.bytes });
		const input = page.locator('input[type="file"]').first();
		await page.goto('/upload');
		await input.setInputFiles([photo('1.png'), photo('2.png')]);
		await expect(page.locator('img[alt="2.png"]')).toBeVisible();
		await expect(page.getByText(/may not fit/)).toHaveCount(0);
		await input.setInputFiles([photo('3.png')]);
		await expect(page.getByText(/3 photos may not fit.*8192 tokens, about 16384/)).toBeVisible();
		await expect(page.getByRole('button', { name: 'Upload' })).toBeEnabled();
	});

	test('explains an analysis that failed because of the context size', async ({
		page,
		context
	}) => {
		await registerUser(context, 'e2e-context-failed');
		const id = '00000000-0000-4000-8000-000000000001';
		await page.route(`**/api/v1/images/${id}`, (route) =>
			route.fulfill({
				json: {
					id,
					status: 'failed',
					error: 'server text',
					receipt_id: null,
					context_too_small: true
				}
			})
		);
		await page.goto(`/upload?job=${id}`);
		await expect(page.getByText(/context size of the model is probably too small/)).toBeVisible();
	});

	test('mobile crop and rotation apply only to the selected upload', async ({ page, context }) => {
		await registerUser(context, 'e2e-editor');
		await page.setViewportSize({ width: 390, height: 844 });
		await page.goto('/upload');
		await page
			.locator('input[type="file"]')
			.first()
			.evaluate(async (input: HTMLInputElement) => {
				const canvas = document.createElement('canvas');
				canvas.width = 600;
				canvas.height = 400;
				const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve));
				const files = new DataTransfer();
				for (const name of ['one.png', 'two.png'])
					files.items.add(new File([blob!], name, { type: 'image/png' }));
				input.files = files.files;
				input.dispatchEvent(new Event('change', { bubbles: true }));
			});
		const edit = page.getByRole('button', { name: 'Edit photo' }).last();
		await edit.click();
		await page.getByRole('button', { name: 'Rotate right' }).click();
		const corner = page.getByRole('button', { name: 'Top left' });
		await corner.press('ArrowRight');
		const shortcut = page.getByRole('button', { name: 'Photo processing settings' });
		await shortcut.click();
		const panel = page.getByRole('dialog', { name: 'Photo processing settings' });
		await expect(panel).toBeVisible();
		await panel.getByRole('checkbox').check();
		await page.keyboard.press('Escape');
		await expect(shortcut).toBeFocused();
		await shortcut.click();
		await expect(panel.getByRole('checkbox')).toBeChecked();
		await panel.getByRole('button', { name: 'Return to editor' }).click();
		await expect(shortcut).toBeFocused();
		await page.getByRole('button', { name: 'Apply' }).click();
		const photo = page.getByAltText('two.png');
		await expect(photo).toHaveJSProperty('naturalWidth', 396);
		await edit.click();
		await page.getByRole('button', { name: 'Reset' }).click();
		await page.getByRole('dialog').getByRole('button', { name: 'Cancel' }).click();
		const upload = page.waitForResponse(
			(response) =>
				response.request().method() === 'POST' && response.url().includes('/api/v1/images')
		);
		await page.getByRole('button', { name: 'Upload', exact: true }).click();
		const response = await upload;
		expect(response.status()).toBe(202);
		const { image_id } = await response.json();
		const dimensions = await Promise.all(
			[0, 1].map(async (part) => {
				const file = await context.request.get(`/api/v1/images/${image_id}/file?part=${part}`);
				expect(file.ok()).toBeTruthy();
				// Read PNG dimensions from the stored file.
				const view = new DataView(new Uint8Array(await file.body()).buffer);
				return [view.getUint32(16), view.getUint32(20)];
			})
		);
		expect(dimensions).toEqual([
			[600, 400],
			[396, 600]
		]);
	});

	test('automatic rotation and crop is optional and remembered', async ({ page, context }) => {
		await registerUser(context, 'e2e-auto-adjust');
		await page.goto('/upload');
		// A photo taken sideways: the red top edge of the receipt points to the left.
		const pick = (name: string, marked = true) =>
			page
				.locator('input[type="file"]')
				.first()
				.evaluate(
					async (input: HTMLInputElement, { name, marked }) => {
						const canvas = document.createElement('canvas');
						canvas.width = 600;
						canvas.height = 400;
						const ctx = canvas.getContext('2d')!;
						// White paper on a dark table, inside the area the stub reports.
						ctx.fillStyle = '#402810';
						ctx.fillRect(0, 0, 600, 400);
						ctx.fillStyle = 'white';
						ctx.fillRect(90, 105, 420, 190);
						ctx.fillStyle = 'red';
						if (marked) ctx.fillRect(0, 0, 20, 400);
						const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve));
						const files = new DataTransfer();
						files.items.add(new File([blob!], name, { type: 'image/png' }));
						input.files = files.files;
						input.dispatchEvent(new Event('change', { bubbles: true }));
					},
					{ name, marked }
				);
		await pick('manual.png');
		await expect(page.getByAltText('manual.png')).toHaveJSProperty('naturalWidth', 600);
		await page.getByRole('button', { name: 'Edit photo' }).click();
		const shortcut = page.getByRole('button', { name: 'Photo processing settings' });
		await shortcut.click();
		const preference = 'Rotate and crop photos automatically';
		await page.getByLabel(preference).check();
		const popup = page.waitForEvent('popup');
		await page.getByRole('link', { name: /Go to settings/ }).click();
		const settings = await popup;
		await expect(settings).toHaveURL(/settings#autoAdjustPhotos$/);
		await expect(settings.getByLabel(preference)).toBeChecked();
		await settings.getByLabel(preference).uncheck();
		await expect(page.getByLabel(preference)).not.toBeChecked();
		await settings.close();
		await page.getByLabel(preference).check();
		await page.getByRole('button', { name: 'Apply to current photo' }).click();
		await expect(page.getByRole('button', { name: 'Undo suggestion' })).toBeVisible();
		await page.getByRole('button', { name: 'Apply', exact: true }).click();
		await expect(page.getByAltText('manual.png')).toHaveJSProperty('naturalWidth', 224);
		await pick('auto.png');
		// Turned to 400x600, then cropped to 22-78 % and 12-88 %.
		await expect(page.getByAltText('auto.png')).toHaveJSProperty('naturalWidth', 224);
		await expect(page.getByAltText('auto.png')).toHaveJSProperty('naturalHeight', 456);

		await pick('unclear.png', false);
		await expect(page.getByText('No reliable suggestion')).toBeVisible();
		await expect(page.getByAltText('unclear.png')).toHaveJSProperty('naturalWidth', 600);
		await expect(page.getByRole('button', { name: 'Upload', exact: true })).toBeEnabled();
	});

	test('unsupported file type shows the 415 message', async ({ page, context }) => {
		await registerUser(context, 'e2e-upload');
		await page.goto('/upload');
		await page
			.locator('input[type="file"]')
			.first()
			.setInputFiles(textFile('notes.txt', 'not an image'));
		await page.getByRole('button', { name: 'Upload' }).click();
		await expect(page.getByText('Unsupported image type')).toBeVisible({ timeout: 15_000 });
	});
});

test('a suspended worker immediately leaves the original ready for upload', async ({
	page,
	context
}) => {
	await registerUser(context, 'e2e-photo-paused');
	let paused = false;
	let calls = 0;
	await page.route('**/api/v1/system/ui-config', (route) =>
		route.fulfill({
			json: {
				photo_worker: !paused,
				photo_worker_paused: paused,
				registration_open: true,
				bypass_review_default: false
			}
		})
	);
	await page.route('**/images/correct?*', (route) => {
		calls++;
		paused = true;
		return route.fulfill({ status: 503 });
	});
	await page.goto('/upload');
	const fixture = await loadFixture('a');
	await page
		.locator('input[type=file]')
		.first()
		.setInputFiles(
			['one.png', 'two.png'].map((name) => ({
				name,
				mimeType: fixture.mimeType,
				buffer: fixture.bytes
			}))
		);
	await expect(page.getByText(/Automatic photo correction is unavailable/)).toBeVisible({
		timeout: 4000
	});
	await expect(page.getByRole('button', { name: 'Upload', exact: true })).toBeEnabled();
	await expect(page.getByAltText('one.png')).toBeVisible();
	await expect(page.getByAltText('two.png')).toBeVisible();
	expect(calls).toBe(1);
});

test('CPU photo edits use the selected stages and preserve the original on failure', async ({
	page,
	context
}) => {
	await registerUser(context, 'e2e-cpu');
	await page.route('**/api/v1/system/ui-config', (route) =>
		route.fulfill({
			json: { photo_worker: true, registration_open: true, bypass_review_default: false }
		})
	);
	const calls: string[] = [];
	await page.route('**/images/correct?*', async (route) => {
		const stages = new URL(route.request().url()).searchParams.get('stages')!;
		calls.push(stages);
		if (stages === 'rdu') return route.fulfill({ status: 503 });
		await route.fulfill({
			status: 200,
			body: route.request().postDataBuffer()!,
			contentType: 'image/png',
			headers: { 'X-Deskew': '2' }
		});
	});
	await page.goto('/upload');
	const fixture = await loadFixture('a');
	await page
		.locator('input[type=file]')
		.first()
		.setInputFiles({ name: 'sample.png', mimeType: fixture.mimeType, buffer: fixture.bytes });
	await expect(page.getByText('2° ↺')).toBeVisible();
	await page.getByRole('button', { name: 'Edit photo' }).click();
	await page.getByRole('button', { name: 'Photo processing settings' }).click();
	await page.getByLabel('Unwarp').check();
	await page.getByRole('button', { name: 'Apply to current photo' }).click();
	await expect(page.getByRole('alert')).toBeVisible();
	await page.getByRole('button', { name: 'Return to editor' }).click();
	await page.getByRole('button', { name: 'Original', exact: true }).click();
	await page.getByRole('button', { name: 'Apply', exact: true }).click();
	await expect(page.getByAltText('sample.png')).toBeVisible();
	expect(calls).toEqual(['rd', 'rdu']);
});
