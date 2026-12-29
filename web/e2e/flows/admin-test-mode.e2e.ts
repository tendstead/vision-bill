import { expect, test } from '@playwright/test';
import { loginAdmin } from '../helpers/auth';
import { loadFixture } from '../helpers/fixtures';
import { stubGuard } from '../helpers/stub';
import { uploadFixture } from '../helpers/ui';

test.describe('admin: test mode', () => {
	stubGuard();

	test('records the model output and the corrections of new receipts', async ({
		page,
		context
	}) => {
		test.setTimeout(150_000);
		await loginAdmin(context);
		const setTestMode = async (on: boolean) => {
			await page.goto('/settings');
			await page.getByLabel('Store processing steps').setChecked(on);
			await page.getByRole('button', { name: 'Save', exact: true }).click();
			await expect(page.getByText('Settings saved.')).toBeVisible({ timeout: 15_000 });
		};
		try {
			await setTestMode(true);
			await uploadFixture(page, context, await loadFixture('a'), { verify: false });
			await page.locator('#re-merchant').fill('Corrected Shop');
			await page.getByRole('button', { name: 'Save', exact: true }).click();
			await expect(page.getByText('Changes saved')).toBeVisible({ timeout: 15_000 });

			await page.getByText('Processing steps (test mode)').click();
			await page.getByText('Original model output').click();
			const reply = page.getByRole('listitem').filter({ hasText: 'Original model output' });
			await expect(reply.locator('pre').first()).toContainText('"merchant_name"');
			await page.getByText('Your saved version').click();
			await expect(page.getByText('merchant_name: Aldi Test')).toBeVisible();
			await expect(page.getByText('merchant_name: Corrected Shop')).toBeVisible();
		} finally {
			await setTestMode(false);
		}
	});
});
