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
