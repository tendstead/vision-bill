import { devices, expect, test, type Page } from '@playwright/test';
import type { ReceiptWithDetails, User } from '../src/lib/types';

test.use({ ...devices['Pixel 7'] });

const first = '00000000-0000-4000-8000-000000000001';
const second = '00000000-0000-4000-8000-000000000002';

function receipt(id: string, user: User): ReceiptWithDetails {
	const name =
		id === second ? 'Corner Market' : user.id === '0' ? 'Long Market' : 'Second Account Market';
	return {
		receipt: {
			id,
			image_id: id,
			user_id: user.id,
			merchant_name: name,
			merchant_address: null,
			receipt_number: null,
			confidence: 99,
			date: '2026-01-15',
			time: null,
			currency: 'EUR',
			category: 'grocery',
			subtotal: '36.00',
			discount_total: '0.00',
			tax_total: '0.00',
			tip: null,
			total: '36.00',
			payment_method: 'cash',
			created_at: null,
			status: 'unverified',
			verified: false,
			thumbnail_path: null
		},
		line_items: Array.from({ length: 18 }, (_, i) => ({
			id: String(i),
			receipt_id: id,
			description: `Market item ${i + 1}`,
			original_description: null,
			quantity: 1,
			unit_price: '2.00',
			total_price: '2.00',
			deposit: '0.00',
			spending_category: 'unknown',
			category_source: 'unknown',
			tags: []
		})),
		taxes: [],
		collection_ids: [],
		image_path: null
	};
}

async function mockApi(page: Page) {
	const users = ['reviewer-a', 'reviewer-b'].map((username, i) => ({
		id: String(i),
		username,
		is_admin: false,
		can_see_all: false
	}));
	let user: User | undefined = users[0];
	await page.route('**/api/v1/**', async (route) => {
		const url = new URL(route.request().url());
		const [, resource, id, operation] = url.pathname.slice('/api/v1'.length).split('/');
		switch (resource) {
			case 'auth':
				if (id === 'logout') {
					user = undefined;
					return route.fulfill({ status: 204 });
				}
				if (id === 'login') user = users[1];
				return user
					? route.fulfill({ json: user })
					: route.fulfill({ status: 401, json: { detail: 'Signed out' } });
			case 'receipts':
				if (!user) return route.fulfill({ status: 401 });
				return route.fulfill({
					json: id
						? receipt(id, user)
						: [receipt(first, user).receipt, receipt(second, user).receipt]
				});
			case 'images':
				if (operation === 'file') {
					const part = Number(url.searchParams.get('part') ?? 0);
					const rows = Array.from(
						{ length: 24 },
						(_, i) =>
							`<text x="35" y="${165 + i * 33}">Market item ${i + 1} ..................... 2.00</text>`
					).join('');
					return route.fulfill({
						contentType: 'image/svg+xml',
						body: `<svg xmlns="http://www.w3.org/2000/svg" width="360" height="1000">
							<rect width="360" height="1000" fill="#ece3d1"/>
							<g font-family="monospace" font-size="12" fill="#262423">
								<text x="35" y="65" font-size="26">LONG MARKET</text>
								<text x="35" y="105" font-size="16">Receipt section ${part + 1}</text>
								${rows}
							</g></svg>`
					});
				}
				if (id) return route.fulfill({ json: { id, additional_images: [{}, {}] } });
				break;
			case 'system':
				return route.fulfill({ json: { registration_open: false, bypass_review_default: false } });
			case 'collections':
				if (id === 'active') return route.fulfill({ status: 204 });
				break;
		}
		return route.fulfill({ json: [] });
	});
}

test('restores both views through repeated mobile switching and supports photo gestures', async ({
	page,
	context
}, testInfo) => {
	await mockApi(page);
	await page.goto(`/receipts/${first}`);
	const edit = page.getByRole('tab', { name: 'Edit', exact: true });
	const photos = page.getByRole('tab', { name: 'Photos', exact: true });
	const item = page.getByPlaceholder('Description').nth(8);
	const scroll = () => page.evaluate(() => window.scrollY);
	await expect(edit).toHaveAttribute('aria-selected', 'true');
	await item.scrollIntoViewIfNeeded();
	await item.fill('Edited market item');
	await item.blur();
	const editScroll = await scroll();
	expect(editScroll).toBeGreaterThan(500);
	await expect(photos).toBeInViewport({ ratio: 0.95 });
	await page.screenshot({ path: testInfo.outputPath('mobile-edit.png') });
	await photos.tap();
	await page.getByRole('button', { name: 'Photo 2', exact: true }).tap();
	await expect(page.getByText('Photo 2 of 3')).toBeVisible();
	const photo = page.getByRole('img', { name: 'Long Market' });
	await expect
		.poll(() => photo.evaluate((img: HTMLImageElement) => img.naturalWidth))
		.toBeGreaterThan(0);
	const transform = () => photo.evaluate((img) => getComputedStyle(img).transform);
	const zoom = () =>
		photo.evaluate((img) => new DOMMatrixReadOnly(getComputedStyle(img).transform).a);
	const gestureOrigin = () =>
		photo.evaluate((img) => {
			const frame = img.parentElement!.getBoundingClientRect();
			const top = Math.max(frame.top, 120);
			const bottom = Math.min(frame.bottom, window.innerHeight - 80);
			return { x: Math.round(frame.left + frame.width / 2), y: Math.round((top + bottom) / 2) };
		});
	const client = await context.newCDPSession(page);
	const touch = (type: 'touchStart' | 'touchMove' | 'touchEnd', points: [number, number][]) =>
		client.send('Input.dispatchTouchEvent', {
			type,
			touchPoints: points.map(([x, y], id) => ({ x, y, id }))
		});
	const expectVerticalTouchAllowed = () =>
		expect(photo.locator('..')).toHaveCSS('touch-action', 'pan-y');
	await expectVerticalTouchAllowed();
	await page.evaluate(() => window.scrollTo({ top: 150, behavior: 'instant' }));
	const photoScroll = await scroll();
	expect(photoScroll).toBeGreaterThan(0);
	expect(photoScroll).toBeLessThan(editScroll);

	const { x, y } = await gestureOrigin();
	await touch('touchStart', [
		[x - 40, y],
		[x + 40, y]
	]);
	await touch('touchMove', [
		[x - 60, y],
		[x + 60, y]
	]);
	await touch('touchMove', [
		[x - 75, y],
		[x + 75, y]
	]);
	await touch('touchEnd', []);
	await expect.poll(zoom, { message: 'The pinch increases the photo scale' }).toBeGreaterThan(1.4);
	const zoomed = await transform();
	await touch('touchStart', [[x, y]]);
	await touch('touchMove', [[x + 15, y + 20]]);
	await touch('touchMove', [[x + 30, y + 45]]);
	await touch('touchEnd', []);
	await expect
		.poll(transform, { message: 'The drag translates the zoomed photo' })
		.not.toBe(zoomed);
	await expect.poll(zoom).toBeGreaterThan(1.4);
	expect(await scroll()).toBe(photoScroll);
	const panned = await transform();
	await page.evaluate(() => window.scrollTo(0, 0));
	await page.screenshot({ path: testInfo.outputPath('mobile-photos.png') });
	await page.evaluate((top) => window.scrollTo(0, top), photoScroll);

	for (let i = 0; i < 2; i++) {
		await edit.tap();
		await expect.poll(scroll).toBe(editScroll);
		await expect(item).toHaveValue('Edited market item');
		await photos.tap();
		await expect.poll(scroll).toBe(photoScroll);
		await expect(page.getByText('Photo 2 of 3')).toBeVisible();
		await expect.poll(transform).toBe(panned);
	}

	await touch('touchStart', [
		[x - 75, y],
		[x + 75, y]
	]);
	await touch('touchMove', [
		[x - 40, y],
		[x + 40, y]
	]);
	await touch('touchMove', [
		[x - 15, y],
		[x + 15, y]
	]);
	await touch('touchEnd', []);
	await expect.poll(transform).toBe('matrix(1, 0, 0, 1, 0, 0)');
	await expectVerticalTouchAllowed();
	await page.evaluate(() => window.scrollTo(0, 0));
	await page.getByRole('button', { name: 'Photo 3', exact: true }).tap();
	await expect(page.getByText('Photo 3 of 3')).toBeVisible();
	await expect(photo).toHaveAttribute('src', /part=2$/);
	await expect
		.poll(() => photo.evaluate((img: HTMLImageElement) => img.naturalWidth))
		.toBeGreaterThan(0);
});

test('clears local review state when navigating between receipts and switching accounts', async ({
	page
}) => {
	await mockApi(page);
	await page.goto(`/receipts/${first}`);
	const merchant = page.locator('#re-merchant');
	const photos = page.getByRole('tab', { name: 'Photos', exact: true });
	const edit = page.getByRole('tab', { name: 'Edit', exact: true });
	await merchant.fill('Unsaved account A');
	await photos.tap();
	await page.getByRole('button', { name: 'Photo 3', exact: true }).tap();
	await page.getByRole('link', { name: 'Back' }).tap();
	await page.getByText('Corner Market', { exact: true }).tap();
	await expect(edit).toHaveAttribute('aria-selected', 'true');
	await expect(merchant).toHaveValue('Corner Market');
	await photos.tap();
	await expect(page.getByText('Photo 1 of 3')).toBeVisible();

	await page.getByRole('link', { name: 'Back' }).tap();
	await page.getByText('Long Market', { exact: true }).tap();
	await expect(merchant).toHaveValue('Long Market');
	await merchant.fill('Private unsaved text');
	await photos.tap();
	await page.getByRole('button', { name: 'Photo 2', exact: true }).tap();
	await page.getByRole('button', { name: 'Menu', exact: true }).tap();
	await page.getByRole('button', { name: 'Sign out' }).tap();
	await page.getByLabel('Username').fill('reviewer-b');
	await page.getByLabel('Password').fill('synthetic-password');
	await page.getByRole('button', { name: 'Sign in', exact: true }).tap();
	await expect(page).toHaveURL(/\/$/);
	await page
		.getByRole('navigation', { name: 'Mobile navigation' })
		.getByRole('link', { name: 'Receipts', exact: true })
		.tap();
	await page.getByText('Second Account Market', { exact: true }).tap();
	await expect(merchant).toHaveValue('Second Account Market');
	await expect(edit).toHaveAttribute('aria-selected', 'true');
	await photos.tap();
	await expect(page.getByText('Photo 1 of 3')).toBeVisible();
});
