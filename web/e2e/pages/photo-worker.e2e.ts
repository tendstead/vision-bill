import { expect, test } from '@playwright/test';
import { loginAdmin } from '../helpers/auth';

test('admin manages the bundled photo worker and processes a local preview', async ({
	page,
	context
}) => {
	await loginAdmin(context);
	const path = '/api/v1/system/photo-worker';
	const previous = await (await context.request.get(path)).json();
	try {
		await page.goto('/settings');
		const group = page.getByRole('group', { name: 'Photo worker' });
		await group.getByRole('button', { name: 'On demand' }).click();
		await expect(group.getByText('Idle', { exact: true })).toBeVisible();
		const result = await page.evaluate(async () => {
			const c = document.createElement('canvas');
			c.width = 320;
			c.height = 480;
			const g = c.getContext('2d')!;
			g.fillStyle = 'white';
			g.fillRect(0, 0, 320, 480);
			g.fillStyle = 'black';
			g.fillText('Test receipt', 20, 60);
			const blob = await new Promise<Blob>((resolve) => c.toBlob((b) => resolve(b!)));
			const res = await fetch('/api/v1/images/correct?stages=rdu', {
				method: 'POST',
				headers: { 'X-Photo-Preview': '1' },
				body: blob
			});
			return {
				status: res.status,
				type: res.headers.get('content-type'),
				size: (await res.blob()).size
			};
		});
		expect(result.status).toBe(200);
		expect(result.type).toBe('image/png');
		expect(result.size).toBeGreaterThan(0);
		await expect(group.getByText('Running', { exact: true })).toBeVisible({ timeout: 10000 });
		await group.getByRole('button', { name: 'Stop' }).click();
		await expect(group.getByText('Disabled', { exact: true })).toBeVisible();
		await group.getByRole('button', { name: 'Start', exact: true }).click();
		await expect(group.getByText('Running', { exact: true })).toBeVisible({ timeout: 15000 });
		await group.getByRole('button', { name: 'Restart' }).click();
		await expect(group.getByRole('button', { name: 'Restart' })).toBeEnabled();
	} finally {
		expect((await context.request.put(path, { data: { mode: previous.mode } })).ok()).toBeTruthy();
	}
});

test('admin sees which resources limit automatic correction', async ({ page, context }) => {
	await loginAdmin(context);
	await page.route('**/system/photo-worker', (route) =>
		route.fulfill({
			json: {
				mode: 'on_demand',
				state: 'waiting',
				enabled: false,
				available_mib: 1024,
				required_mib: 1792,
				cpu_cores: 0.5,
				rss_mib: 0,
				peak_mib: 0,
				exits: 0
			}
		})
	);
	await page.goto('/settings');
	const group = page.getByRole('group', { name: 'Photo worker' });
	await expect(group.getByText(/Free another 768 MiB/)).toBeVisible();
	await expect(group.getByText(/fewer than 2 cores/)).toBeVisible();
	await expect(group.getByRole('button', { name: 'Start', exact: true })).toBeDisabled();
	await expect(group.getByRole('button', { name: 'Stop' })).toBeEnabled();
});
