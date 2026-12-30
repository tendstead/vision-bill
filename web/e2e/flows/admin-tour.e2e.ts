import { expect, test } from '@playwright/test';
import { loginAdmin, registerUser } from '../helpers/auth';

test('personal settings omit the receipt tour', async ({ page, context }) => {
	await registerUser(context, 'tour');
	await page.goto('/settings');
	await expect(page.getByRole('heading', { name: 'Settings' })).toBeVisible();
	await expect(page.locator('#tour')).toHaveCount(0);
});

test('admins can explore all lessons without saving settings', async ({ page, context }) => {
	await loginAdmin(context);
	const writes: string[] = [];
	page.on('request', (req) => {
		if (req.method() === 'PUT') writes.push(req.url());
	});
	await page.goto('/settings');
	const tour = page.locator('#tour');
	await tour.locator(':scope > summary').click();
	await tour.getByText('Why might 4096 tokens be too few?').click();
	await expect(tour.getByText(/try 16384 tokens/)).toBeVisible();
	for (const name of ['Review', 'History', 'Benchmarks', 'Tips']) {
		await tour.getByRole('button', { name: 'Next', exact: true }).click();
		await expect(tour.getByRole('button', { name, exact: true })).toHaveAttribute(
			'aria-current',
			'step'
		);
		await expect(tour.locator('details')).not.toHaveAttribute('open');
	}
	await tour.getByRole('button', { name: 'Start again' }).click();
	await expect(tour.getByRole('button', { name: 'Photos' })).toHaveAttribute(
		'aria-current',
		'step'
	);
	expect(writes).toEqual([]);
});
