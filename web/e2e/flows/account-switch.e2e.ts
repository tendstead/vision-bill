import { expect, test } from '@playwright/test';
import { loginAs, registerUser, uniqueUsername } from '../helpers/auth';
import { loadFixture } from '../helpers/fixtures';
import { stubGuard } from '../helpers/stub';
import { uploadFixture } from '../helpers/ui';

stubGuard();

for (const action of ['save', 'verify', 'delete', 'upload', 'save then verify']) {
	test(`shared cookie rejects stale ${action}`, async ({ page, context }) => {
		test.setTimeout(120_000);
		const a = await registerUser(context);
		const fixture = await loadFixture('a');
		const id = await uploadFixture(page, context, fixture, { verify: false });
		const path = '/api/v1/receipts/' + id;
		const detail = async () => (await context.request.get(path)).json();
		const before = await detail();
		const file = '/api/v1/images/' + before.receipt.image_id + '/file';
		const original = await (await context.request.get(file)).body();
		const other = await context.newPage();
		await other.goto('/healthz');
		// Use the second tab's API directly to simulate a missed storage event.
		async function switchSession() {
			const status = await other.evaluate(
				async (username) =>
					(
						await fetch('/api/v1/auth/register', {
							method: 'POST',
							headers: { 'Content-Type': 'application/json' },
							body: JSON.stringify({ username, password: 'e2e-pw-12345' })
						})
					).status,
				uniqueUsername('switch')
			);
			expect(status).toBe(201);
		}
		let button = 'Save';
		if (action === 'delete') {
			await page.goto('/receipts');
			await page.getByRole('button', { name: 'Remove' }).click();
			button = 'Delete';
		} else if (action === 'verify') {
			await page.getByRole('button', { name: 'Verify' }).click();
			await expect(page.getByRole('dialog')).toBeVisible();
			button = 'Verify';
		} else if (action === 'upload') {
			await page.goto('/upload');
			await page
				.locator('input[type=file]')
				.first()
				.setInputFiles({ name: 'second.png', buffer: fixture.bytes, mimeType: fixture.mimeType });
			button = 'Upload';
			// Pause after the UI prepares the upload, before the browser attaches cookies.
			await page.exposeFunction('switchBeforeUpload', switchSession);
			await page.evaluate(() => {
				const send = window.fetch;
				window.fetch = async (input, init) => {
					if (init?.body instanceof FormData) {
						await (
							window as typeof window & { switchBeforeUpload(): Promise<void> }
						).switchBeforeUpload();
					}
					return send(input, init);
				};
			});
		} else {
			await page.locator('#re-merchant').fill('Edited by A');
			if (action === 'save then verify') {
				button = 'Save & verify';
				await page.route(
					'**' + path,
					async (route) => {
						const response = await route.fetch();
						expect(response.status()).toBe(200);
						await switchSession();
						await route.fulfill({ response });
					},
					{ times: 1 }
				);
			}
		}
		if (action !== 'save then verify' && action !== 'upload') await switchSession();
		const rejected = page.waitForResponse(
			(r) => r.request().method() !== 'GET' && r.status() === 412
		);
		const root = action === 'delete' || action === 'verify' ? page.getByRole('dialog') : page;
		await root.getByRole('button', { name: button, exact: true }).click();
		const response = await rejected;
		expect(response.request().headers()['x-expected-account']).toBe(before.receipt.user_id);
		expect(new URL(response.url()).pathname).toBe(
			action === 'upload' ? '/api/v1/images' : path + (action.includes('verify') ? '/verify' : '')
		);
		await expect(page).toHaveURL(/\/$/);
		await expect(page.locator('#re-merchant')).toHaveCount(0);
		for (const list of ['images', 'receipts']) {
			expect(await (await context.request.get('/api/v1/' + list)).json()).toEqual([]);
		}
		await loginAs(context, a);
		const after = await detail();
		expect(after.receipt.status).toBe(before.receipt.status);
		expect(after.receipt.merchant_name).toBe(
			action === 'save then verify' ? 'Edited by A' : before.receipt.merchant_name
		);
		expect(await (await context.request.get(file)).body()).toEqual(original);
		expect(await (await context.request.get('/api/v1/images')).json()).toHaveLength(1);
	});
}
