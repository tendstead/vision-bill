import { accountHeaders } from '../helpers/api';
import { expect, test } from '@playwright/test';
import { registerUser } from '../helpers/auth';
import { loadFixture } from '../helpers/fixtures';
import { stubGuard } from '../helpers/stub';
import { confirmDialog, uploadFixture, waitForSnackbar } from '../helpers/ui';

test.describe('statistics + dashboard', () => {
	stubGuard();

	test('empty states on both pages', async ({ page, context }) => {
		await registerUser(context, 'e2e-stats');
		await page.goto('/');
		await expect(page.getByText('No verified receipts yet')).toBeVisible();
		await expect(page.getByRole('region', { name: 'Needs review' })).toBeHidden();
		await page.goto('/statistics');
		await expect(page.getByText('No statistics yet')).toBeVisible();
		await expect(page.getByText('No collections yet')).toBeVisible();
	});

	test('dashboard links directly to the remaining unverified receipt', async ({
		page,
		context
	}) => {
		const fixture = await loadFixture('a');
		const receiptId = await uploadFixture(page, context, fixture, { verify: false });
		await page.goto('/');

		const review = page.getByRole('region', { name: 'Needs review' });
		const receipt = review.getByRole('link', { name: new RegExp(fixture.expected.merchant_name) });
		await expect(receipt).toBeVisible();
		await expect(review.getByRole('link', { name: 'View all unverified receipts' })).toBeHidden();
		await receipt.click();
		await expect(page).toHaveURL(new RegExp(`/receipts/${receiptId}$`));
		await page.getByRole('button', { name: 'Verify' }).click();
		await confirmDialog(page, 'Verify receipt?', 'Verify');
		await waitForSnackbar(page, 'Receipt verified');
		await expect(page.getByRole('button', { name: 'Verify' })).toBeHidden();
		await page.getByRole('link', { name: 'Dashboard', exact: true }).click();
		await expect(review).toBeHidden();
	});

	test('dashboard caps the list and links to the unverified filter', async ({ page, context }) => {
		const fixture = await loadFixture('a');
		const verifiedFixture = await loadFixture('b');
		await uploadFixture(page, context, verifiedFixture);
		for (let index = 0; index < 6; index += 1) {
			await uploadFixture(page, context, fixture, { verify: false });
		}
		await page.goto('/');
		const review = page.getByRole('region', { name: 'Needs review' });
		await expect(review.getByRole('listitem')).toHaveCount(5);
		await review.getByRole('link', { name: 'View all unverified receipts' }).click();
		await expect(page.getByRole('button', { name: 'Unverified', exact: true })).toHaveAttribute(
			'aria-pressed',
			'true'
		);
		await expect(page.getByText(fixture.expected.merchant_name, { exact: true })).toHaveCount(6);
		const verifiedMerchant = page.getByText(verifiedFixture.expected.merchant_name, {
			exact: true
		});
		await expect(verifiedMerchant).toBeHidden();
		const all = page.getByRole('button', { name: 'All statuses', exact: true });
		await all.click();
		await expect(all).toHaveAttribute('aria-pressed', 'true');
		await expect(verifiedMerchant).toBeVisible();
		await page.goBack();
		await expect(page.getByRole('button', { name: 'Unverified', exact: true })).toHaveAttribute(
			'aria-pressed',
			'true'
		);
	});

	test('populated statistics render all sections', async ({ page, context }) => {
		test.setTimeout(120_000);
		await uploadFixture(page, context, await loadFixture('a'));
		await page.goto('/statistics');
		for (const label of [
			'Verified receipts',
			'Total spend',
			'Spend by category',
			'Spend by merchant',
			'Spend by payment method',
			'Spend by weekday',
			'Weekly spending'
		]) {
			await expect(page.getByText(label).first()).toBeVisible();
		}
	});

	test('collection filter changes the data', async ({ page, context }) => {
		test.setTimeout(150_000);
		await registerUser(context, 'e2e-stats-coll');
		// Navigate to authenticate the page (cookie is shared between
		// context.request and the browser context).
		await page.goto('/collections');

		// Use page.request so the session cookie is available.
		const collResp = await page.request.post('/api/v1/collections', {
			headers: await accountHeaders(page.request),
			data: { name: 'Stats Coll', color: '#2563EB', start_date: null, end_date: null }
		});
		const collBody = (await collResp.json()) as { id: string };
		const collectionId = collBody.id;

		const receiptId = await uploadFixture(page, context, await loadFixture('a'));

		await page.goto('/statistics');
		const picker = page.getByRole('combobox', { name: 'All collections' });
		const option = page.getByRole('listbox').getByRole('option', { name: 'Stats Coll' });
		await picker.click();
		await option.click();
		// The receipt is not (yet) in the collection: filtered stats are empty.
		await expect(page.getByText('No statistics yet')).toBeVisible();

		// Assign the receipt via page.request (has session cookie).
		await page.request.post(`/api/v1/collections/${collectionId}/receipts/${receiptId}`, {
			headers: await accountHeaders(page.request)
		});
		// Re-navigate to pick up the updated data with the collection filter.
		await page.goto('/statistics');
		await picker.click();
		await option.click();
		await expect(page.getByText('Total spend')).toBeVisible();
	});

	test('multi-currency groups (EUR + USD)', async ({ page, context }) => {
		test.setTimeout(150_000);
		await uploadFixture(page, context, await loadFixture('a'));
		await uploadFixture(page, context, await loadFixture('c'));
		await page.goto('/');
		await expect(page.getByText('Last 12 weeks').first()).toBeVisible();
		await expect(page.getByText('€3.86')).toBeVisible();
		await expect(page.getByText('$5.50').first()).toBeVisible();
	});
});
