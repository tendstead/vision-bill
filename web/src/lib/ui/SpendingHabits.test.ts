import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import { locale } from '#lib/i18n/index.ts';
import { session } from '#lib/auth.ts';
import SpendingHabits from './SpendingHabits.svelte';
import { tick } from 'svelte';

const localDay = (iso: string) =>
	new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeZone: 'UTC' }).format(
		new Date(iso)
	);
const preview = {
	count: 1,
	totals: [{ currency: 'EUR', amount: '7.50' }],
	merchants: ['Market', 'Bakery'],
	categories: ['Food'],
	receipts: [{ id: 'one', merchant: 'Market', date: '2026-03-01', currency: 'EUR', total: '7.50' }]
};
async function setup(lang = 'en') {
	session.set('loading');
	await locale.set(lang);
	vi.useFakeTimers();
	const fetchMock = vi.fn<typeof fetch>().mockImplementation(async () => Response.json(preview));
	vi.stubGlobal('fetch', fetchMock);
	render(SpendingHabits);
	expect(fetchMock).not.toHaveBeenCalled();
	return fetchMock;
}
const settle = async () => {
	await vi.advanceTimersByTimeAsync(400);
	await tick();
};
const change = (label: string, value: string) =>
	fireEvent.change(screen.getByLabelText(label), { target: { value } });
const input = (label: string, value: string) =>
	fireEvent.input(screen.getByLabelText(label), { target: { value } });

afterEach(() => {
	cleanup();
	vi.useRealTimers();
	vi.unstubAllGlobals();
});

it.each(['de', 'en'])('requests the current %s locale and discards late results', async (lang) => {
	const fetchMock = await setup(lang);
	await settle();
	const pending = Promise.withResolvers<Response>();
	fetchMock.mockReturnValueOnce(pending.promise);
	await fireEvent.click(screen.getByRole('button'));
	const [url, init] = fetchMock.mock.calls[1];
	expect(String(url)).toMatch(/statistics\/habits$/);
	expect(JSON.parse(String(init?.body))).toEqual({ weeks: 4, locale: lang, mode: 'habits' });
	expect(init?.method).toBe('POST');
	session.set(null);
	await tick();
	expect(init?.signal?.aborted).toBe(true);
	pending.resolve(Response.json({ count: 1, reduced: false, verdict: 'private answer' }));
	await settle();
	expect(screen.queryByText('private answer')).toBeNull();
	expect(fetchMock).toHaveBeenCalledTimes(2);
});

it('debounces filters, previews the selected receipts and sends the same payload on click', async () => {
	const fetchMock = await setup();
	await settle();
	await change('Period', 'receipts');
	await input('Last', '7');
	await change('Analysis', 'savings');
	await input('Minimum total', '1,50');
	await change('Category', 'Food');
	await fireEvent.click(screen.getByLabelText('Market'));
	await fireEvent.click(screen.getByLabelText('Bakery'));
	await settle();
	await fireEvent.click(screen.getByLabelText(new RegExp(localDay('2026-03-01'))));
	await settle();
	expect(fetchMock).toHaveBeenCalledTimes(3);
	for (const [url] of fetchMock.mock.calls) expect(String(url)).toMatch(/habits\/preview$/);
	const body = fetchMock.mock.calls[2][1]?.body;
	expect(JSON.parse(String(body))).toEqual({
		receipts: 7,
		mode: 'savings',
		locale: 'en',
		min_total: '1.50',
		category: 'Food',
		merchants: ['Market', 'Bakery'],
		receipt_ids: ['one']
	});
	fetchMock.mockResolvedValueOnce(
		Response.json({ count: 1, reduced: true, verdict: '<strong>Sample</strong>' })
	);
	await fireEvent.click(screen.getByRole('button'));
	await settle();
	expect(fetchMock.mock.calls[3][1]?.body).toEqual(body);
	expect(screen.getByText('<strong>Sample</strong>')).toBeTruthy();
	expect(screen.getByText(/Only selected groups/)).toBeTruthy();
	await change('Analysis', 'recurring');
	expect(screen.queryByText('<strong>Sample</strong>')).toBeNull();
});

it('aborts stale previews and waits for a complete date range', async () => {
	const fetchMock = await setup();
	const pending = Promise.withResolvers<Response>();
	fetchMock.mockReturnValueOnce(pending.promise);
	await settle();
	await change('Period', 'custom');
	expect(fetchMock.mock.calls[0][1]?.signal?.aborted).toBe(true);
	await input('From', '2026-01-01');
	await settle();
	expect(fetchMock).toHaveBeenCalledTimes(1);
	await input('To', '2026-02-01');
	await settle();
	expect(JSON.parse(String(fetchMock.mock.calls[1][1]?.body))).toEqual({
		date_from: '2026-01-01',
		date_to: '2026-02-01',
		locale: 'en',
		mode: 'habits'
	});
	pending.resolve(Response.json({ ...preview, count: 0 }));
	await settle();
	expect(screen.getByText(/7.50 EUR/, { selector: 'span' })).toBeTruthy();
});

it('rejects invalid totals before preview and clears receipt choices when the period changes', async () => {
	const fetchMock = await setup();
	await settle();
	await fireEvent.click(screen.getByLabelText(new RegExp(localDay('2026-03-01'))));
	await change('Period', 'months');
	await input('Minimum total', '3.01');
	await input('Maximum total', '3');
	await settle();
	expect(fetchMock).toHaveBeenCalledTimes(1);
	expect(screen.queryByLabelText(new RegExp(localDay('2026-03-01')))).toBeNull();
	await input('Maximum total', '3.01');
	await settle();
	expect(JSON.parse(String(fetchMock.mock.calls[1][1]?.body))).toEqual({
		months: 4,
		min_total: '3.01',
		max_total: '3.01',
		locale: 'en',
		mode: 'habits'
	});
});

it('compares periods and exposes the calculated delta independently of the verdict', async () => {
	const fetchMock = await setup();
	await change('Analysis', 'period');
	await settle();
	fetchMock.mockResolvedValueOnce(
		Response.json({
			count: 2,
			verdict: 'Stable',
			metrics: [
				{ group: 'period_second_minus_first', currency: 'EUR', amount: '0.00', receipts: 2 }
			]
		})
	);
	await fireEvent.click(screen.getByRole('button'));
	await settle();
	expect(JSON.parse(String(fetchMock.mock.calls.at(-1)?.[1]?.body)).mode).toBe('period');
	expect(screen.getByText('0.00 EUR')).toBeTruthy();
});

it('keeps question drafts local until submission and clears stale answers', async () => {
	const fetchMock = await setup();
	await change('Analysis', 'question');
	await settle();
	const button = screen.getByRole('button') as HTMLButtonElement;
	expect(button.disabled).toBe(true);
	const question = 'Which store did I visit most?';
	await input('Your question', question);
	await settle();
	expect(fetchMock).toHaveBeenCalledTimes(1);
	expect(JSON.parse(String(fetchMock.mock.calls[0][1]?.body))).not.toHaveProperty('question');
	fetchMock.mockResolvedValueOnce(Response.json({ count: 1, verdict: 'Market answer' }));
	await fireEvent.click(button);
	await settle();
	expect(JSON.parse(String(fetchMock.mock.calls[1][1]?.body))).toMatchObject({
		mode: 'question',
		question
	});
	expect(screen.getByText('Market answer')).toBeTruthy();
	await input('Your question', 'Something else?');
	expect(screen.queryByText('Market answer')).toBeNull();
});

it('labels a price observed on one receipt and one shopping day', async () => {
	const fetchMock = await setup();
	await change('Analysis', 'prices');
	await settle();
	fetchMock.mockResolvedValueOnce(
		Response.json({
			count: 2,
			verdict: 'Stable',
			metrics: [
				{
					group: 'first_day_unit_price',
					label: 'Tea | 2026-03-01',
					currency: 'EUR',
					amount: '2.5000',
					receipts: 1,
					distinct_days: 1
				}
			]
		})
	);
	await fireEvent.click(screen.getByRole('button'));
	await settle();
	expect(screen.getByText('Tea | ' + localDay('2026-03-01'))).toBeTruthy();
	expect(screen.getByText('1 receipt · 1 day')).toBeTruthy();
});

it('selects exact products at different stores, without sending search terms for analysis', async () => {
	const fetchMock = await setup();
	const coffee = { merchant: 'Market', description: 'Coffee' };
	const other = { merchant: 'Bakery', description: 'Dark roast' };
	fetchMock.mockImplementation(async () =>
		Response.json({
			...preview,
			products: [coffee, other, { merchant: 'Market', description: 'Coffee filter' }]
		})
	);
	await change('Analysis', 'prices');
	await input('Find products', 'coffee');
	await settle();
	expect(JSON.parse(String(fetchMock.mock.calls.at(-1)?.[1]?.body)).product_search).toBe('coffee');
	const submit = screen.getByRole('button', { name: 'Analyse selection' }) as HTMLButtonElement;
	expect(submit.disabled).toBe(true);
	await fireEvent.click(screen.getByRole('button', { name: /Coffee · Market/ }));
	await input('Find products', 'roast');
	await settle();
	await fireEvent.click(screen.getByRole('button', { name: /Dark roast · Bakery/ }));
	await fireEvent.click(screen.getByLabelText('Treat as one product'));
	await settle();
	fetchMock.mockResolvedValueOnce(Response.json({ count: 1, reduced: false, verdict: 'Stable' }));
	await fireEvent.click(submit);
	const [url, req] = fetchMock.mock.calls.at(-1)!;
	expect(String(url)).toMatch(/habits$/);
	expect(JSON.parse(String(req?.body))).toEqual({
		mode: 'prices',
		weeks: 4,
		locale: 'en',
		products: [coffee, other],
		group_products: true
	});
});

it('shows dated prices even when the answer omits them', async () => {
	const fetchMock = await setup();
	await change('Analysis', 'prices');
	await settle();
	fetchMock.mockResolvedValueOnce(
		Response.json({
			count: 2,
			reduced: false,
			verdict: 'On 2026-03-01 and 2026-03-15. Keep 2026-02-30, SKU2026-03-01 and 03/04/26.',
			metrics: [
				{
					group: 'unit_price_change',
					label: 'Tea',
					amount: '1.0000',
					currency: 'EUR',
					receipts: 2,
					distinct_days: 2,
					history: {
						up: 1,
						down: 0,
						flat: 0,
						percent: '50.00',
						points: [
							{ date: '2026-03-01', price: '2.0000', store: 'Mart' },
							{ date: '2026-03-15', price: '3.0000', store: 'Shop' }
						]
					}
				}
			]
		})
	);
	await fireEvent.click(screen.getByRole('button', { name: 'Analyse selection' }));
	await settle();
	expect(screen.getByText(localDay('2026-03-15'))).toBeTruthy();
	expect(
		screen.getByText(
			`On ${localDay('2026-03-01')} and ${localDay('2026-03-15')}. Keep 2026-02-30, SKU2026-03-01 and 03/04/26.`
		)
	).toBeTruthy();
	expect(screen.getByText(/Only two purchase dates/)).toBeTruthy();
});
