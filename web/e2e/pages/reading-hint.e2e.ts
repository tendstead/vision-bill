import { expect, test } from '@playwright/test';
import { loginAdmin, registerUser } from '../helpers/auth';

test('an admin sees the reading hint, opens the tips and dismisses it', async ({
	page,
	context
}) => {
	await loginAdmin(context);
	let hint = true;
	await page.route('**/api/v1/system/reading-quality', (route) => {
		if (route.request().method() === 'DELETE') {
			hint = false;
			return route.fulfill({ status: 204 });
		}
		return route.fulfill({ json: { hint, receipts: 5, corrected: 2 } });
	});
	await page.goto('/');
	const text = page.getByText('2 of the last 5 reviewed receipts needed many corrections');
	await expect(text).toBeVisible();
	await page.getByRole('link', { name: 'See tips' }).click();
	await expect(page.getByRole('heading', { name: 'Improve reading results' })).toBeVisible();
	await expect(page.getByRole('row', { name: '3-5 16384' })).toBeVisible();
	await page.goBack();
	await page.getByRole('button', { name: 'Dismiss' }).click();
	await expect(text).toHaveCount(0);
});

test('other users never ask for the reading hint', async ({ page, context }) => {
	await registerUser(context, 'e2e-reading-hint');
	let asked = false;
	page.on('request', (request) => (asked ||= request.url().includes('reading-quality')));
	await page.goto('/');
	await expect(page.getByRole('heading', { name: 'Dashboard' })).toBeVisible();
	await page.waitForLoadState('networkidle');
	expect(asked).toBe(false);
});
