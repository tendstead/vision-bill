import { accountHeaders } from '../helpers/api';
import { expect, test } from '@playwright/test';
import { loginAdmin } from '../helpers/auth';
import { loadFixture } from '../helpers/fixtures';
import { stubGuard } from '../helpers/stub';
import { uploadFixture } from '../helpers/ui';

test.describe('admin: benchmarks', () => {
	stubGuard();

	test('create a run and watch it complete in the results view', async ({ page, context }) => {
		test.setTimeout(180_000);
		await loginAdmin(context);
		const receiptId = await uploadFixture(page, context, await loadFixture('a'));

		await page.goto('/benchmarks');
		await expect(page.getByRole('checkbox', { name: 'e2e-vision' })).toBeChecked();
		await page.getByPlaceholder('Comma-separated receipt UUIDs').fill(receiptId);
		await expect(
			page.getByRole('checkbox', {
				name: 'Combined and separate identical rows count as the same'
			})
		).toBeChecked();
		await page.getByRole('checkbox', { name: 'Payment method' }).uncheck();
		await page.getByRole('button', { name: 'Create benchmark' }).first().click();
		// The confirmation dialog is rendered inline (not role="dialog"),
		// so click the second "Create benchmark" button directly.
		await page.getByRole('button', { name: 'Create benchmark' }).nth(1).click();
		await expect(page).toHaveURL(/\/benchmarks\/results/);

		// The run is picked up by the benchmark worker and finishes fast
		// (the stub answers instantly; ground truth = the verified receipt).
		await expect(page.getByText('Completed', { exact: true })).toBeVisible();
		await expect(page.getByText('1 / 1')).toBeVisible({ timeout: 60_000 });
		await expect(page.getByTestId('run-picker')).toContainText('e2e-vision');
		await expect(page.getByTestId('summary-table')).toBeVisible();
		await expect(
			page.getByText(/Not checked: payment method\. Combined and separate identical rows/)
		).toBeVisible();
		await page.getByRole('button', { name: 'Load individual results' }).click();
		const individual = page.locator('summary').filter({ hasText: receiptId });
		await expect(individual).toContainText('Extraction 100.0%');
		await individual.click();
		await expect(page.getByText(/Strict:/)).toBeVisible();
		await expect(page.getByRole('row', { name: /^Merchant .* Correct$/ })).toBeVisible();
		const payment = page.getByRole('row', { name: /^Payment method / });
		await expect(payment).toContainText('Not counted');

		// Another selection is scored from the stored values, without a new run.
		await page.getByText('Try other fields to check').click();
		await page.getByRole('checkbox', { name: 'Payment method' }).check();
		await expect(payment).toContainText('Correct');
		await page.getByRole('checkbox', { name: 'Address' }).uncheck();
		await expect(page.getByRole('row', { name: /^Address / })).toContainText('Not counted');
		await page.getByRole('button', { name: "Back to the entry's own fields" }).click();
		await expect(payment).toContainText('Not counted');
		await page.getByRole('link', { name: 'Reuse these receipts and checked fields' }).click();
		await expect(page).toHaveURL(/\/benchmarks$/);
		await expect(page.getByPlaceholder('Comma-separated receipt UUIDs')).toHaveValue(receiptId);
		await expect(page.getByRole('checkbox', { name: 'Payment method' })).not.toBeChecked();
		await expect(page.getByRole('checkbox', { name: 'Merchant', exact: true })).toBeChecked();
	});

	test('add the same model again through Add models with a warning', async ({ page, context }) => {
		test.setTimeout(180_000);
		await loginAdmin(context);
		const receiptId = await uploadFixture(page, context, await loadFixture('a'));
		const run = await context.request.post('/api/v1/benchmarks', {
			headers: await accountHeaders(context.request),
			data: { model_ids: ['e2e-vision'], receipt_ids: [receiptId], label: 'first try' }
		});
		expect(run.status()).toBe(202);
		const { id } = (await run.json()) as { id: string };
		await page.goto(`/benchmarks/results?run=${id}`);
		await expect(page.getByText('1 / 1')).toBeVisible({ timeout: 60_000 });
		await page.getByTestId('add-model').getByText('Add models', { exact: true }).click();
		const warning = page.getByRole('button', { name: /Warning: e2e-vision/ });
		await warning.hover();
		await expect(page.getByRole('tooltip')).toContainText('Already in the results');
		await expect(page.getByRole('tooltip')).toContainText(
			'Are you sure you want to test it again?'
		);
		await page.getByTestId('add-model').getByRole('checkbox', { name: 'e2e-vision' }).check();
		await page.getByPlaceholder('e.g. after model update').fill('second try');
		await page.getByRole('button', { name: 'Add to benchmark' }).click();
		await expect(page.getByRole('status')).toContainText('Queued 1 model(s).');
		await expect(page.getByText('1 / 1')).toBeVisible({ timeout: 60_000 });
		// Both entries appear in the summary table without ticking anything.
		const summary = page.getByTestId('summary-table');
		await expect(summary.getByRole('row', { name: /first try/ })).toBeVisible();
		await expect(summary.getByRole('row', { name: /second try/ })).toBeVisible();
	});

	test('receipt used in a benchmark run cannot be deleted', async ({ page, context }) => {
		test.setTimeout(150_000);
		await loginAdmin(context);
		const receiptId = await uploadFixture(page, context, await loadFixture('b'));

		const run = await context.request.post('/api/v1/benchmarks', {
			headers: await accountHeaders(context.request),
			data: { model_ids: ['e2e-vision'], receipt_ids: [receiptId] }
		});
		expect(run.status()).toBe(202);

		// The benchmark FK (benchmark_tasks.receipt_id -> receipts) is committed
		// together with the run (create_run inserts run + tasks + summaries in one
		// connection), so the delete is blocked deterministically. Verify at the API
		// level rather than depending on the receipt appearing in the list, which is
		// slow and order-dependent under full-suite load.
		expect(
			(
				await context.request.delete(`/api/v1/receipts/${receiptId}`, {
					headers: await accountHeaders(context.request)
				})
			).status()
		).toBe(409);
		// The receipt must still exist (the delete was blocked).
		expect((await context.request.get(`/api/v1/receipts/${receiptId}`)).status()).toBe(200);

		// The UI still shows the receipt (it was not deleted).
		await page.goto(`/receipts/${receiptId}`);
		await expect(page.locator('#re-merchant')).toBeVisible();
	});
});
