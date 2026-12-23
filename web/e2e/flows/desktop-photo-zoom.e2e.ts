import { expect, test } from '@playwright/test';
import { loadFixture } from '../helpers/fixtures';
import { stubGuard } from '../helpers/stub';
import { uploadFixture } from '../helpers/ui';

test.describe('desktop photo', () => {
	stubGuard();

	test('the wheel zooms to the mouse and dragging moves the photo, not the page', async ({
		page,
		context
	}, testInfo) => {
		test.setTimeout(120_000);
		await page.route('**/api/v1/images/*/file*', (route) =>
			route.fulfill({
				contentType: 'image/svg+xml',
				body: '<svg xmlns="http://www.w3.org/2000/svg" width="1000" height="4000"><rect width="1000" height="4000" fill="#ece3d1"/><text x="100" y="1000" font-size="80">LONG MARKET</text></svg>'
			})
		);
		await uploadFixture(page, context, await loadFixture('a'), { verify: false });
		const photo = page.locator('[role="tabpanel"] img');
		await expect
			.poll(() => photo.evaluate((img: HTMLImageElement) => img.naturalWidth))
			.toBeGreaterThan(0);
		const box = (await photo.boundingBox())!;
		const mouse = { x: box.x + box.width * 0.75, y: box.y + box.height * 0.25 };
		await page.mouse.move(mouse.x, mouse.y);
		const pageScroll = await page.evaluate(() => window.scrollY);
		for (let i = 0; i < 6; i++) await page.mouse.wheel(0, -120);
		await expect
			.poll(async () => (await photo.boundingBox())!.width)
			.toBeCloseTo(box.width * Math.exp(6 * 0.24), 0);

		await page.mouse.down();
		const before = (await photo.boundingBox())!;
		await page.mouse.move(mouse.x - 40, mouse.y + 30, { steps: 4 });
		await page.mouse.up();
		await page.mouse.move(mouse.x, mouse.y);
		const after = (await photo.boundingBox())!;
		expect(after.y - before.y).toBeCloseTo(30, 0);
		expect(after.x - before.x).toBeLessThan(0);
		expect(await page.evaluate(() => window.scrollY)).toBe(pageScroll);
		expect(await page.evaluate(() => window.devicePixelRatio)).toBe(1);
		await page.locator('#li-0-deposit').fill('0.25');
		await page.screenshot({ path: testInfo.outputPath('desktop-zoom.png') });
		await expect(page.locator('#li-0-total')).toHaveValue('2.25');
	});
});
