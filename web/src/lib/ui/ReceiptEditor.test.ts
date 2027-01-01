import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import type { LineItemRow, ReceiptRow, ReceiptWrite } from '#lib/types.ts';
import { queryClient } from '#lib/query/client.ts';
import ReceiptEditor from './ReceiptEditor.svelte';

const receipt: ReceiptRow = {
	id: 'receipt-1',
	confidence: 90,
	merchant_name: 'Shop A',
	merchant_address: null,
	receipt_number: null,
	date: '2026-09-10',
	time: null,
	currency: 'EUR',
	category: 'grocery',
	subtotal: '2.00',
	discount_total: '0',
	tax_total: '0',
	tip: null,
	total: '2.00',
	payment_method: 'cash',
	created_at: null,
	status: 'unverified',
	image_id: null,
	thumbnail_path: null,
	verified: false,
	user_id: null
};

function line(
	category = 'unknown',
	source: LineItemRow['category_source'] = 'unknown'
): LineItemRow {
	return {
		id: 'line-1',
		receipt_id: receipt.id,
		description: 'MUESLI',
		original_description: null,
		quantity: 1,
		unit_price: '2.00',
		total_price: '2.00',
		deposit: '0.00',
		spending_category: category,
		category_source: source,
		tags: []
	};
}

function response(body: unknown): Response {
	return new Response(JSON.stringify(body), {
		status: 200,
		headers: { 'Content-Type': 'application/json' }
	});
}

function deferred<T>() {
	let resolve!: (value: T) => void;
	const promise = new Promise<T>((done) => {
		resolve = done;
	});
	return { promise, resolve };
}

let suggestions: ReturnType<typeof deferred<Response>>[];

beforeEach(() => {
	queryClient.clear();
	suggestions = [];
	vi.stubGlobal(
		'fetch',
		vi.fn((input: RequestInfo | URL) => {
			const url = String(input);
			if (url.includes('/category-suggestion')) {
				const pending = deferred<Response>();
				suggestions.push(pending);
				return pending.promise;
			}
			if (url.endsWith('/tags/categories'))
				return Promise.resolve(
					response([{ code: 'unknown' }, { code: 'milk' }, { code: 'cheese' }])
				);
			if (url.endsWith('/tags') || url.endsWith('/collections'))
				return Promise.resolve(response([]));
			return Promise.resolve(response({}));
		})
	);
});

afterEach(() => {
	cleanup();
	queryClient.clear();
	vi.unstubAllGlobals();
});

describe('receipt spending category editor', () => {
	it('ignores an older lookup when the description changes and uses the latest history result', async () => {
		render(ReceiptEditor, { receipt, lineItems: [line()], taxes: [], onSave: vi.fn() });
		const description = screen.getByLabelText('Description');
		await fireEvent.blur(description);
		await waitFor(() => expect(suggestions).toHaveLength(1));
		await fireEvent.input(description, { target: { value: 'MILCH' } });
		await fireEvent.blur(description);
		await waitFor(() => expect(suggestions).toHaveLength(2));
		suggestions[1].resolve(response({ category: 'milk', source: 'history' }));
		await waitFor(() =>
			expect((screen.getByLabelText('Spending category') as HTMLSelectElement).value).toBe('milk')
		);
		suggestions[0].resolve(response({ category: 'cheese', source: 'history' }));
		await waitFor(() =>
			expect((screen.getByLabelText('Spending category') as HTMLSelectElement).value).toBe('milk')
		);
	});

	it('keeps an explicit choice when history replies late and clears pending memory on merchant edit', async () => {
		const onSave = vi.fn<(write: ReceiptWrite) => void>();
		render(ReceiptEditor, { receipt, lineItems: [line()], taxes: [], onSave });
		const description = screen.getByLabelText('Description');
		await fireEvent.blur(description);
		await waitFor(() => expect(suggestions).toHaveLength(1));
		await waitFor(() => expect(screen.getByRole('option', { name: 'Milk' })).not.toBeNull());
		await fireEvent.change(screen.getByLabelText('Spending category'), {
			target: { value: 'milk' }
		});
		suggestions[0].resolve(response({ category: 'cheese', source: 'history' }));
		await waitFor(() =>
			expect(screen.getByText(/Previous purchase suggests Cheese/)).not.toBeNull()
		);
		await fireEvent.input(screen.getByLabelText('Merchant'), { target: { value: 'Shop B' } });
		expect((screen.getByLabelText('Spending category') as HTMLSelectElement).value).toBe('milk');
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect(onSave).toHaveBeenCalledOnce();
		expect(onSave.mock.calls[0][0].line_items[0]).toMatchObject({
			id: 'line-1',
			spending_category: 'milk'
		});
		expect(onSave.mock.calls[0][0].line_items[0]).not.toHaveProperty('remember_category');
		expect(onSave.mock.calls[0][0].line_items[0]).not.toHaveProperty('original_description');
	});

	it('sends memory only for an explicit category action, not a generic save', async () => {
		const onSave = vi.fn<(write: ReceiptWrite) => void>();
		render(ReceiptEditor, { receipt, lineItems: [line('milk', 'llm')], taxes: [], onSave });
		await fireEvent.input(screen.getByLabelText('Qty'), { target: { value: '2' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect(onSave.mock.calls[0][0].line_items[0]).not.toHaveProperty('remember_category');
		await fireEvent.click(screen.getByRole('button', { name: 'Remember for this item' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect(onSave.mock.calls[1][0].line_items[0]).toMatchObject({
			id: 'line-1',
			spending_category: 'milk',
			remember_category: true
		});
	});

	it('combines identical rows on request, can undo it, and saves the exact sums', async () => {
		const onSave = vi.fn<(write: ReceiptWrite) => void>();
		const lineItems = Array.from({ length: 3 }, (_, i) => [
			{
				...line(),
				id: `drink-${i}`,
				description: 'Energy',
				unit_price: '0.89',
				total_price: '0.89'
			},
			{
				...line(),
				id: `deposit-${i}`,
				description: 'Pfand',
				unit_price: '0.25',
				total_price: '0.25'
			}
		]).flat();
		render(ReceiptEditor, { props: { receipt, lineItems, taxes: [], onSave } });
		await fireEvent.click(screen.getByRole('button', { name: 'Combine all' }));
		expect(screen.getAllByLabelText('Description')).toHaveLength(2);
		await fireEvent.click(screen.getByRole('button', { name: 'Undo combining' }));
		expect(screen.getAllByLabelText('Description')).toHaveLength(6);

		await fireEvent.click(screen.getByRole('button', { name: 'Combine Energy' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		const items = onSave.mock.calls[0][0].line_items;
		expect(items).toHaveLength(4);
		expect(items[0]).toMatchObject({ id: 'drink-0', quantity: 3, total_price: '2.67' });
	});

	it('keeps the total at quantity times unit price and deposit unless turned off', async () => {
		const input = (field: string) => document.getElementById(`li-0-${field}`) as HTMLInputElement;
		const values = (...fields: string[]) => fields.map((field) => input(field).value);
		const lineItems = [{ ...line(), deposit: '0.25' }];
		const onSave = vi.fn<(write: ReceiptWrite) => void>();
		const view = render(ReceiptEditor, { props: { receipt, lineItems, taxes: [], onSave } });
		expect(values('total', 'deposit')).toEqual(['2.25', '0.25']);
		await fireEvent.click(screen.getByRole('button', { name: 'Increase quantity' }));
		expect(values('qty', 'total', 'deposit')).toEqual(['2', '4.50', '0.25']);
		await fireEvent.input(input('qty'), { target: { value: '' } });
		await fireEvent.input(input('qty'), { target: { value: '20' } });
		await fireEvent.input(input('unit'), { target: { value: '0.99' } });
		expect(values('total', 'deposit')).toEqual(['24.80', '0.25']);
		await fireEvent.input(input('deposit'), { target: { value: '0.15' } });
		expect(values('total')).toEqual(['22.80']);
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect(onSave.mock.calls[0][0].line_items[0]).toMatchObject({
			total_price: '19.80',
			deposit: '3.00'
		});
		view.unmount();

		localStorage.setItem('vb-auto-line-totals', 'false');
		render(ReceiptEditor, { props: { receipt, lineItems, taxes: [] } });
		await fireEvent.click(screen.getByRole('button', { name: 'Increase quantity' }));
		expect(values('total', 'deposit')).toEqual(['2.25', '0.25']);
		localStorage.removeItem('vb-auto-line-totals');
	});

	it('moves a separate deposit row into the item above it', async () => {
		const onSave = vi.fn<(write: ReceiptWrite) => void>();
		const deposit = {
			...line('deposit', 'llm'),
			id: 'line-2',
			description: 'Pfand',
			unit_price: '0.25',
			total_price: '0.25'
		};
		const total = { ...receipt, total: '2.25' };
		render(ReceiptEditor, {
			props: { receipt: total, lineItems: [line(), deposit], taxes: [], onSave }
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Add deposit to “MUESLI”' }));
		expect(screen.queryByText('Receipt total discrepancy')).toBeNull();
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect(onSave.mock.calls[0][0].line_items).toEqual([
			expect.objectContaining({ id: 'line-1', total_price: '2.00', deposit: '0.25' })
		]);
	});

	it('resets remembered choices and item IDs after a successful detail refresh', async () => {
		const onSave = vi.fn<(write: ReceiptWrite) => void>();
		const view = render(ReceiptEditor, {
			receipt,
			lineItems: [line('milk', 'llm')],
			taxes: [],
			onSave,
			revision: 0,
			savedRevision: 0
		});
		await fireEvent.click(screen.getByRole('button', { name: 'Remember for this item' }));
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect(onSave.mock.calls[0][0].line_items[0].remember_category).toBe(true);
		await view.rerender({
			receipt,
			lineItems: [{ ...line('milk', 'user'), id: 'server-id-2' }],
			taxes: [],
			onSave,
			revision: 1,
			savedRevision: 1
		});
		await waitFor(() => expect(screen.queryByRole('button', { name: 'Save' })).toBeNull());
		await fireEvent.input(screen.getByLabelText('Qty'), { target: { value: '2' } });
		await fireEvent.click(screen.getByRole('button', { name: 'Save' }));
		expect(onSave.mock.calls[1][0].line_items[0]).toMatchObject({
			id: 'server-id-2',
			spending_category: 'milk'
		});
		expect(onSave.mock.calls[1][0].line_items[0]).not.toHaveProperty('remember_category');
	});
});

it('refreshes financial findings and can verify with a discrepancy still present', async () => {
	const onSaveAndVerify = vi.fn<(write: ReceiptWrite) => void>();
	render(ReceiptEditor, {
		receipt: { ...receipt, subtotal: '7', total: '5' },
		lineItems: [{ ...line(), quantity: 3, total_price: '7' }],
		taxes: [],
		onSaveAndVerify
	});

	expect(screen.getByText('Receipt total discrepancy')).toBeTruthy();
	expect(screen.getByText(/Expected .*6\.00.*extracted .*7\.00/)).toBeTruthy();
	await fireEvent.input(screen.getByLabelText('Unit price'), { target: { value: '2.33' } });
	expect(screen.queryByText(/Expected .*extracted/)).toBeNull();

	await fireEvent.click(screen.getByRole('button', { name: 'Save & verify' }));
	expect(onSaveAndVerify).toHaveBeenCalledOnce();
	expect(onSaveAndVerify.mock.calls[0][0]).toMatchObject({
		total: '5',
		line_items: [{ unit_price: '2.33', total_price: '6.99' }]
	});
	expect(screen.getByText('Receipt total discrepancy')).toBeTruthy();

	await fireEvent.input(screen.getByLabelText('Discount'), { target: { value: '1.99' } });
	expect(screen.queryByText('Receipt total discrepancy')).toBeNull();
	expect(screen.getByText(/Separate discount/)).toBeTruthy();
});

it('saves and reloads a corrected fuel price without changing the printed totals', async () => {
	const onSave = vi.fn<(write: ReceiptWrite) => void>();
	const fuelReceipt = { ...receipt, subtotal: '71.16', total: '71.16' };
	const fuelLine = { ...line(), quantity: 40, unit_price: '1.78', total_price: '71.16' };
	const editor = render(ReceiptEditor, {
		receipt: fuelReceipt,
		lineItems: [fuelLine],
		taxes: [],
		onSave
	});

	expect(screen.getByText(/Expected .*71\.20.*extracted .*71\.16/)).toBeTruthy();
	expect(screen.queryByText('Receipt total discrepancy')).toBeNull();
	await fireEvent.input(screen.getByLabelText('Unit price'), { target: { value: '1.779' } });
	expect(screen.queryByText(/Expected .*extracted/)).toBeNull();
	await fireEvent.click(screen.getByRole('button', { name: 'Save' }));

	expect(onSave).toHaveBeenCalledOnce();
	const [saved] = onSave.mock.calls[0];
	expect(saved).toMatchObject({
		total: '71.16',
		line_items: [{ unit_price: '1.779', total_price: '71.16' }]
	});
	editor.unmount();
	render(ReceiptEditor, {
		receipt: fuelReceipt,
		lineItems: [{ ...fuelLine, unit_price: saved.line_items[0].unit_price }],
		taxes: [],
		onSave
	});
	expect((screen.getByLabelText('Unit price') as HTMLInputElement).value).toBe('1.779');
	expect(screen.queryByText(/Expected .*extracted/)).toBeNull();
	expect(screen.queryByText('Receipt total discrepancy')).toBeNull();
});

it('blocks both save actions until the unit price has at most four decimal places', async () => {
	render(ReceiptEditor, {
		receipt,
		lineItems: [line()],
		taxes: [],
		onSave: vi.fn(),
		onSaveAndVerify: vi.fn()
	});
	const input = screen.getByLabelText('Unit price');
	await fireEvent.input(input, { target: { value: '0.32454' } });
	const save = screen.getByRole('button', { name: 'Save' }) as HTMLButtonElement;
	const verify = screen.getByRole('button', { name: 'Save & verify' }) as HTMLButtonElement;
	expect(save.disabled).toBe(true);
	expect(verify.disabled).toBe(true);
	expect(screen.getByText(/at most four decimal places/)).toBeTruthy();

	await fireEvent.input(input, { target: { value: '-0.3245' } });
	expect(save.disabled).toBe(false);
	expect(verify.disabled).toBe(false);
});

it('reviews existing summaries live in both languages and preserves amounts on verification', async () => {
	const { locale } = await import('#lib/i18n/index.ts');
	const onSaveAndVerify = vi.fn<(write: ReceiptWrite) => void>();
	const props = {
		receipt: { ...receipt, subtotal: '119', total: '119', tax_total: '19' },
		lineItems: [{ ...line(), unit_price: '119', total_price: '119' }],
		taxes: [{ id: 't', receipt_id: receipt.id, name: 'VAT', rate: 0.19, amount: '18.99' }],
		onSaveAndVerify
	};
	const editor = render(ReceiptEditor, props);
	expect(screen.getByText(/Check net and gross.*138\.00.*119\.00.*19\.00/)).toBeTruthy();
	expect(screen.getByText(/Tax discrepancy.*0\.01/)).toBeTruthy();
	expect(screen.queryByText('Receipt total discrepancy')).toBeNull();
	await fireEvent.input(editor.container.querySelector('#re-merchant')!, {
		target: { value: 'Shop B' }
	});
	await fireEvent.click(screen.getByRole('button', { name: 'Save & verify' }));
	const [saved] = onSaveAndVerify.mock.calls[0];
	expect(saved).toMatchObject({
		subtotal: '119',
		total: '119',
		tax_total: '19',
		taxes: [{ amount: '18.99' }]
	});
	editor.unmount();
	try {
		await locale.set('de');
		const reload = render(ReceiptEditor, {
			...props,
			receipt: { ...props.receipt, subtotal: saved.subtotal }
		});
		expect(screen.getByText(/Netto und Brutto.*19,00.*MwSt/)).toBeTruthy();
		await fireEvent.input(reload.container.querySelector('#re-subtotal')!, {
			target: { value: '100' }
		});
		expect(screen.queryByText(/Netto und Brutto/)).toBeNull();
		expect(screen.getByText(/Steuerabweichung.*0,01/)).toBeTruthy();
		await fireEvent.input(reload.container.querySelector('#tax-0-amount')!, {
			target: { value: '19' }
		});
		expect(screen.queryByText(/Steuerabweichung/)).toBeNull();
	} finally {
		await locale.set('en');
	}
});

it('switches VAT language without changing the registered rate or printed evidence', async () => {
	const { locale } = await import('#lib/i18n/index.ts');
	const { container } = render(ReceiptEditor, {
		receipt,
		lineItems: [line()],
		onSave: vi.fn(),
		taxes: [
			{
				id: 'row',
				receipt_id: receipt.id,
				name: 'VAT 19%',
				original_name: 'USt. A',
				tax_kind: 'registered',
				rate: 0.19,
				amount: '0.20'
			}
		],
		knownRates: [
			{ rate: '0.19', label: 'VAT 19%' },
			{ rate: '0.07', label: 'VAT 7%' },
			{ rate: '0.085', label: 'VAT 8.5%' }
		]
	});
	const select = container.querySelector<HTMLSelectElement>('#tax-0-rate')!;
	expect(select.value).toBe('0.19');
	expect(screen.getByRole('option', { name: 'VAT 7%' })).toBeTruthy();
	try {
		await locale.set('de');
		expect(screen.getByRole('option', { name: 'MwSt. 19%' })).toBeTruthy();
		expect(screen.getByRole('option', { name: 'MwSt. 8,5%' })).toBeTruthy();
		expect(select.value).toBe('0.19');
		expect(screen.getByText(/USt\. A/)).toBeTruthy();
	} finally {
		await locale.set('en');
	}
});
