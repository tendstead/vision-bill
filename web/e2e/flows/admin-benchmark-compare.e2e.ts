import { accountHeaders } from '../helpers/api';
import { expect, test } from '@playwright/test';
import { loginAdmin } from '../helpers/auth';
import { loadFixture } from '../helpers/fixtures';
import { setStubMode, stubGuard } from '../helpers/stub';
import { uploadFixture } from '../helpers/ui';

test.describe('admin: benchmark results, comparison and failures', () => {
	stubGuard();

	test('add the same model again, compare only comparable entries, charts and receipt links', async ({
		page,
		context
	}) => {
		test.setTimeout(180_000);
		await loginAdmin(context);
		const receiptA = await uploadFixture(page, context, await loadFixture('a'));
		const receiptB = await uploadFixture(page, context, await loadFixture('b'));

		const create = async (receipt: string, label: string) => {
			const r = await context.request.post('/api/v1/benchmarks', {
				headers: await accountHeaders(context.request),
				data: { model_ids: ['e2e-vision'], receipt_ids: [receipt], label }
			});
			expect(r.status()).toBe(202);
			return ((await r.json()) as { id: string }).id;
		};
		const terminal = async (id: string) =>
			(
				(await (await context.request.get(`/api/v1/benchmarks/${id}`)).json()) as {
					terminal: number;
				}
			).terminal;
		const baselineId = await create(receiptA, 'baseline');
		await expect.poll(() => terminal(baselineId), { timeout: 60_000 }).toBe(1);
		const otherId = await create(receiptB, 'other receipts');
		await expect.poll(() => terminal(otherId), { timeout: 60_000 }).toBe(1);

		// The newest benchmark is selected; a run on other receipts is not selectable and says why.
		await page.goto('/benchmarks/results');
		await expect(page.getByTestId('run-picker')).toContainText('other receipts');
		await page.getByText('Compare with another benchmark', { exact: true }).click();
		const blocked = page
			.locator('label[data-blocked="true"]')
			.filter({ hasText: 'baseline' })
			.first();
		await expect(blocked.getByRole('checkbox')).toBeDisabled();
		await expect(blocked).toHaveAttribute('title', /Different receipt inputs/);

		// Select the baseline benchmark and add the same model again.
		const baselineBenchmark = (
			(await (await context.request.get(`/api/v1/benchmarks/${baselineId}`)).json()) as {
				run: { benchmark_id: string };
			}
		).run.benchmark_id;
		await page.getByTestId('run-picker').getByRole('combobox').selectOption(baselineBenchmark);
		await expect(page.getByRole('button', { name: 'Add to benchmark' })).toBeHidden();
		await page.getByTestId('add-model').getByText('Add models', { exact: true }).click();
		const warning = page.getByRole('button', { name: /Warning: e2e-vision/ });
		const tooltip = page.getByRole('tooltip');
		const addButton = page.getByRole('button', { name: 'Add to benchmark' });
		// Measured from the icon, because hovering may scroll the page.
		const distance = async () =>
			(await addButton.boundingBox())!.y - (await warning.boundingBox())!.y;
		const before = await distance();
		await warning.hover();
		await expect(tooltip).toContainText('Already in the results');
		await expect(tooltip).toContainText('Are you sure you want to test it again?');
		expect(await distance()).toBe(before);
		const tooltipBox = (await tooltip.boundingBox())!;
		expect(tooltipBox.y + tooltipBox.height).toBeLessThanOrEqual((await warning.boundingBox())!.y);
		// A click does not pin the tooltip; it closes when the mouse leaves the icon.
		await warning.click();
		await expect(tooltip).toBeVisible();
		await addButton.hover({ force: true });
		await expect(tooltip).toBeHidden();
		await page.keyboard.press('Shift+Tab');
		await warning.focus();
		await expect(tooltip).toBeVisible();
		await page.keyboard.press('Tab');
		await expect(tooltip).toBeHidden();
		await page.getByTestId('add-model').getByRole('checkbox', { name: 'e2e-vision' }).check();
		await page.getByPlaceholder('e.g. after model update').fill('second try');
		await page.getByRole('button', { name: 'Add to benchmark' }).click();
		await expect(page.getByRole('status')).toContainText('Queued 1 model(s).');
		await expect(page.getByText('1 / 1')).toBeVisible({ timeout: 60_000 });

		// Both entries of the benchmark are shown without ticking anything.
		await expect(page.getByTestId('benchmark-entries')).toContainText('baseline');
		await expect(page.getByTestId('benchmark-entries')).toContainText('second try');
		await expect(
			page.locator('label').filter({ hasText: 'other receipts' }).getByRole('checkbox')
		).toBeDisabled();

		await expect(page.getByTestId('comparability')).toContainText('Directly comparable');
		await expect(page).toHaveURL(/run=.*&with=/);
		await expect(page.getByTestId('summary-table')).toContainText('baseline');
		await expect(page.getByTestId('summary-table')).toContainText('second try');
		await page.getByLabel('Score to compare').selectOption('numbers');
		await expect(page.getByTestId('summary-table')).toContainText('Numbers-only accuracy');
		await expect(page.getByTestId('receipt-table')).toContainText('100.0%');
		await page.getByLabel('Score to compare').selectOption('merchant');
		await expect(page.getByTestId('summary-table')).toContainText('Merchant accuracy');
		await page.getByLabel('Score to compare').selectOption('overall');
		for (const id of [
			'chart-summary-bars',
			'chart-score-lines',
			'chart-dumbbell',
			'chart-latency',
			'receipt-table',
			'run-details'
		]) {
			await expect(page.getByTestId(id)).toBeVisible();
		}

		// In-depth details sit below the charts.
		await page.getByRole('button', { name: 'Load individual results' }).click();
		await expect(
			page.getByTestId('run-details').locator('summary').filter({ hasText: receiptA })
		).toContainText('Extraction 100.0%');

		// Receipt ids are links; hovering one shows a small thumbnail of the photo.
		const idLink = page
			.getByTestId('receipt-table')
			.getByRole('link', { name: receiptA.slice(0, 8) });
		await idLink.hover();
		await expect(page.getByTestId('receipt-preview')).toBeVisible();
		await page.mouse.move(0, 0);
		await expect(page.getByTestId('receipt-preview')).toHaveCount(0);
		// Focusing a numbered column pins the scores for that receipt.
		const column = page.getByTestId('chart-score-lines').getByRole('link', { name: 'Receipt 1' });
		await expect(column).toHaveAttribute('href', new RegExp(`/receipts/${receiptA}$`));
		await column.focus();
		await expect(page.getByTestId('chart-pinned')).toContainText(receiptA.slice(0, 8));
		await expect(page.getByTestId('chart-pinned')).toContainText('100.0%');
		await column.getByText('1', { exact: true }).click();
		await expect(page).toHaveURL(new RegExp(`/receipts/${receiptA}$`));
	});

	test('compares a numbers-only rerun with the same standard receipt', async ({
		page,
		context
	}) => {
		await loginAdmin(context);
		const receipt = await uploadFixture(page, context, await loadFixture('a'));
		const run = await context.request.post('/api/v1/benchmarks', {
			headers: await accountHeaders(context.request),
			data: { model_ids: ['e2e-vision'], receipt_ids: [receipt], label: 'Standard extraction' }
		});
		expect(run.status()).toBe(202);
		const { id } = (await run.json()) as { id: string };
		await page.goto(`/benchmarks/results?run=${id}`);
		await expect(page.getByText('1 / 1')).toBeVisible();
		await page.getByTestId('add-model').getByText('Add models', { exact: true }).click();
		await page.getByTestId('add-model').getByRole('checkbox', { name: 'e2e-vision' }).check();
		await page.getByPlaceholder('e.g. after model update').fill('Numbers experiment');
		await page.getByTestId('add-model').getByRole('checkbox', { name: 'Numbers only' }).check();
		await page.getByRole('button', { name: 'Add to benchmark' }).click();
		await expect(page.getByRole('status')).toContainText('Queued 1 model(s).');
		await expect(page.getByText('1 / 1')).toBeVisible();
		await expect(page.getByTestId('comparability')).toContainText('Extraction mode changed');
		const summary = page.getByTestId('summary-table');
		await expect(summary).toContainText('Numbers-only accuracy');
		for (const label of ['Standard extraction', 'Numbers experiment']) {
			await expect(summary.getByRole('row', { name: new RegExp(label) })).toContainText('100.0%');
		}
		await page.getByLabel('Score to compare').selectOption('merchant');
		await expect(summary).toContainText('Merchant accuracy');
		await expect(summary.getByRole('row', { name: /Numbers experiment/ })).toContainText('100.0%');
	});

	test('a model that cannot read the receipt is documented with its reason', async ({
		page,
		context
	}) => {
		test.setTimeout(120_000);
		await loginAdmin(context);
		const receipt = await uploadFixture(page, context, await loadFixture('a'));
		await setStubMode('unreadable');
		try {
			const run = await context.request.post('/api/v1/benchmarks', {
				headers: await accountHeaders(context.request),
				data: { model_ids: ['e2e-vision'], receipt_ids: [receipt] }
			});
			expect(run.status()).toBe(202);
			await page.goto('/benchmarks/results');
			const failures = page.getByTestId('failure-table');
			await expect(failures).toBeVisible({ timeout: 60_000 });
			await expect(failures).toContainText('Unreadable');
			await expect(failures).toContainText(receipt.slice(0, 8));
			await expect(failures.getByRole('link', { name: receipt.slice(0, 8) })).toBeVisible();
			await expect(page.getByTestId('receipt-table')).toContainText('unreadable');
		} finally {
			await setStubMode('ok');
		}
	});
});
