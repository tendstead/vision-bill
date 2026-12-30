import { describe, expect, it } from 'vitest';
import { reviewReceiptAmounts } from './receipt-financial-review';

const line = (total_price = '20', quantity = '1', unit_price = total_price, description = '') => ({
	total_price,
	quantity,
	unit_price,
	description
});

const receipt = {
	currency: 'EUR',
	total: '20',
	subtotal: '20',
	discount_total: '0',
	tax_total: '0',
	tip: null,
	lines: [line()]
};

describe('receipt financial review', () => {
	it('accepts a matching signed sum and reacts to a corrected receipt total', () => {
		const edited = { ...receipt };
		expect(reviewReceiptAmounts(edited).total.kind).toBe('matches');
		edited.total = '18';
		expect(reviewReceiptAmounts(edited).total).toMatchObject({
			kind: 'mismatch',
			items: '20',
			printed: '18',
			difference: '2'
		});
		edited.total = '20';
		expect(reviewReceiptAmounts(edited).total.kind).toBe('matches');
	});

	it('expects the deposit of an item in its total', () => {
		const lines = [{ ...line('20', '1', '19.75'), deposit: '0.25' }];
		const review = reviewReceiptAmounts({ ...receipt, lines });
		expect(review.total.kind).toBe('matches');
		expect(review.lines[0].kind).toBe('matches');
		lines[0].deposit = '0';
		expect(reviewReceiptAmounts({ ...receipt, lines }).lines[0]).toMatchObject({
			kind: 'mismatch',
			expected: '19.75'
		});
	});

	it('explains separately printed discounts and tips', () => {
		expect(
			reviewReceiptAmounts({
				...receipt,
				total: '18',
				discount_total: '2'
			}).total
		).toMatchObject({
			kind: 'reconciled',
			difference: '2',
			adjustments: [{ kind: 'discount', amount: '-2' }]
		});
		expect(
			reviewReceiptAmounts({
				...receipt,
				total: '21',
				discount_total: '2',
				tip: '3'
			}).total
		).toMatchObject({
			kind: 'reconciled',
			adjustments: [
				{ kind: 'discount', amount: '-2' },
				{ kind: 'tip', amount: '3' }
			]
		});
	});

	it('includes signed deposits and refunds and avoids reapplying included adjustments', () => {
		const included = {
			...receipt,
			subtotal: '25',
			discount_total: '2',
			tip: '3',
			tax_total: '2',
			lines: [
				line('22'),
				line('1'),
				line('-2'),
				line('-2', '1', '-2', 'Discount'),
				line('3', '1', '3', 'Tip'),
				line('-2')
			]
		};
		expect(reviewReceiptAmounts(included).total.kind).toBe('matches');
		expect(reviewReceiptAmounts({ ...included, total: '18', tax_total: '0' }).total.kind).toBe(
			'mismatch'
		);
		expect(reviewReceiptAmounts({ ...included, total: '23', tax_total: '0' }).total.kind).toBe(
			'mismatch'
		);
	});

	it('does not reapply a discount already reflected in item prices', () => {
		expect(
			reviewReceiptAmounts({
				...receipt,
				subtotal: '22',
				discount_total: '2',
				total: '18'
			}).total.kind
		).toBe('mismatch');
	});

	it('preserves the discrepancy when printed adjustments give equally plausible explanations', () => {
		expect(
			reviewReceiptAmounts({
				...receipt,
				tax_total: '3',
				tip: '3',
				total: '23'
			}).total
		).toMatchObject({ kind: 'ambiguous', difference: '3', adjustments: [] });
	});

	it('reconciles net items with tax and gross items with a printed net subtotal', () => {
		expect(reviewReceiptAmounts({ ...receipt, tax_total: '4', total: '24' }).total).toMatchObject({
			kind: 'reconciled',
			adjustments: [{ kind: 'tax', amount: '4' }]
		});
		expect(
			reviewReceiptAmounts({
				...receipt,
				tax_total: '4',
				subtotal: '16',
				discount_total: '2',
				total: '18'
			}).total
		).toMatchObject({
			kind: 'reconciled',
			adjustments: [{ kind: 'discount', amount: '-2' }]
		});
	});

	it('keeps a discrepancy visible if the tax basis is unknown', () => {
		expect(
			reviewReceiptAmounts({ ...receipt, subtotal: '14', tax_total: '4', total: '24' }).total
		).toMatchObject({ kind: 'taxBasis', difference: '4' });
	});

	it('keeps missing values unknown while checking other lines', () => {
		expect(
			reviewReceiptAmounts({
				...receipt,
				lines: [line('', '1', '4'), line('7', '3', '2'), line('1', '', ''), line('1', '1', '')]
			})
		).toMatchObject({
			total: { kind: 'missingItems' },
			lines: [
				{ kind: 'missing' },
				{ kind: 'mismatch', expected: '6', extracted: '7', difference: '1' },
				{ kind: 'missing' },
				{ kind: 'missing' }
			]
		});
		expect(reviewReceiptAmounts({ ...receipt, total: '' }).total.kind).toBe('missingTotal');
	});

	it('sums the recorded line amounts before rounding to the currency precision', () => {
		expect(
			reviewReceiptAmounts({
				...receipt,
				currency: 'JPY',
				total: '0',
				lines: Array.from({ length: 10 }, () => line('1.5'))
			}).total
		).toMatchObject({ kind: 'mismatch', items: '15', difference: '15' });
	});

	it('rounds half away from zero and applies tolerances in currency minor units', () => {
		expect(
			reviewReceiptAmounts({ ...receipt, lines: [line('-1.02', '1.005', '-1')] }).lines[0].kind
		).toBe('matches');
		expect(
			reviewReceiptAmounts({ ...receipt, lines: [line('-1.03', '1.005', '-1')] }).lines[0]
		).toMatchObject({ kind: 'mismatch', expected: '-1.01', difference: '0.02' });
		expect(reviewReceiptAmounts({ ...receipt, total: '20.00' }).total.kind).toBe('matches');
		expect(reviewReceiptAmounts({ ...receipt, total: '19.94' }).total.kind).toBe('mismatch');
		expect(
			reviewReceiptAmounts({
				...receipt,
				currency: 'JPY',
				total: '30',
				lines: [line('30', '2', '14.5')]
			}).lines[0].kind
		).toBe('matches');
		expect(reviewReceiptAmounts({ ...receipt, currency: 'KWD', total: '19.994' }).total.kind).toBe(
			'mismatch'
		);
	});
});

it.each([
	['40', '1.779', '71.16'],
	['250', '0.3245', '81.13'],
	['2', '1.50', '3.00'],
	['1.25', '1.50', '1.88']
])('balances %s units at %s with printed total %s', (quantity, price, total) => {
	expect(
		reviewReceiptAmounts({ ...receipt, total, lines: [line(total, quantity, price)] })
	).toMatchObject({ total: { kind: 'matches' }, lines: [{ kind: 'matches' }] });
});

it('checks unit price edits independently of the printed bill total', () => {
	const fuel = line('71.16', '40', '1.779');
	const edited = { ...receipt, total: '71.16', lines: [fuel] };
	fuel.unit_price = '1.78';
	expect(reviewReceiptAmounts(edited)).toMatchObject({
		total: { kind: 'matches' },
		lines: [{ kind: 'mismatch', expected: '71.2', extracted: '71.16', difference: '0.04' }]
	});
	fuel.unit_price = '1.779';
	expect(reviewReceiptAmounts(edited)).toMatchObject({
		total: { kind: 'matches' },
		lines: [{ kind: 'matches' }]
	});
});

it('reports a one-cent EUR bill difference when both printed lines balance', () => {
	expect(
		reviewReceiptAmounts({
			...receipt,
			total: '73.17',
			subtotal: '73.16',
			lines: [line('71.16', '40', '1.779'), line('2.00')]
		})
	).toMatchObject({
		total: { kind: 'mismatch', items: '73.16', printed: '73.17', difference: '0.01' },
		lines: [{ kind: 'matches' }, { kind: 'matches' }]
	});
});

it('requires a separate adjustment to reconcile the EUR bill to the cent', () => {
	const adjusted = { ...receipt, tax_total: '0.04', total: '20.04' };
	expect(reviewReceiptAmounts(adjusted).total).toMatchObject({
		kind: 'reconciled',
		adjustments: [{ kind: 'tax', amount: '0.04' }]
	});
	expect(reviewReceiptAmounts({ ...adjusted, total: '20.05' }).total.kind).toBe('mismatch');
});

describe('independent summary checks', () => {
	const sample = {
		...receipt,
		subtotal: '100',
		tax_total: '19',
		total: '119',
		lines: [line('119')],
		taxLines: [
			{ name: 'VAT', rate: '0.07', amount: '7' },
			{ name: 'VAT', rate: '0.19', amount: '11' },
			{ name: 'City tax', amount: '1' },
			{ name: 'Total tax', amount: '19' }
		]
	};
	it('keeps gross items separate from the conditional net calculation', () => {
		expect(reviewReceiptAmounts({ ...sample, subtotal: '119' })).toMatchObject({
			total: { kind: 'matches' },
			summary: { kind: 'mismatch', expected: '138', difference: '19' }
		});
		expect(reviewReceiptAmounts(sample)).toMatchObject({
			summary: { kind: 'matches' },
			taxes: { kind: 'matches' }
		});
		const edited = { ...sample, taxLines: [...sample.taxLines, { amount: '0.01' }] };
		expect(reviewReceiptAmounts(edited)).toMatchObject({
			summary: { kind: 'matches' },
			taxes: { kind: 'mismatch', difference: '0.01' }
		});
		expect(
			reviewReceiptAmounts({ ...edited, subtotal: '90', lines: [line('20', '2')] })
		).toMatchObject({
			lines: [{ kind: 'mismatch' }],
			total: { kind: 'taxBasis' },
			summary: { kind: 'mismatch' },
			taxes: { kind: 'mismatch' }
		});
	});
	it('distinguishes missing data from explicit zero and works without items', () => {
		expect(reviewReceiptAmounts({ ...sample, subtotal: null }).summary.kind).toBe('missing');
		expect(reviewReceiptAmounts({ ...sample, tax_total: '' })).toMatchObject({
			summary: { kind: 'missing' },
			taxes: { kind: 'missing' }
		});
		expect(
			reviewReceiptAmounts({ ...sample, taxLines: [{ amount: '19' }, { amount: null }] }).taxes.kind
		).toBe('missing');
		expect(
			reviewReceiptAmounts({ ...receipt, lines: [], taxLines: [{ amount: '0' }] })
		).toMatchObject({
			summary: { kind: 'matches' },
			taxes: { kind: 'matches' },
			total: { kind: 'missingItems' }
		});
		expect(reviewReceiptAmounts({ ...sample, lines: [] }).summary.kind).toBe('matches');
	});
	it('counts only separate adjustments and leaves competing bases unresolved', () => {
		const adjusted = { ...sample, discount_total: '5', tip: '2' };
		for (const total of ['116', '119', '114', '121'])
			expect(reviewReceiptAmounts({ ...adjusted, total }).summary.kind).toBe('matches');
		expect(reviewReceiptAmounts({ ...adjusted, tip: '5' }).summary.kind).toBe('ambiguous');
	});
	it('rounds complete signed sums and flags one minor unit', () => {
		expect(
			reviewReceiptAmounts({
				...sample,
				subtotal: '-100',
				tax_total: '-19',
				total: '-119',
				taxLines: [{ amount: '-18.995' }, { amount: '-0.005' }]
			})
		).toMatchObject({ summary: { kind: 'matches' }, taxes: { kind: 'matches' } });
		for (const [currency, total, difference] of [
			['JPY', '120', '1'],
			['KWD', '119.001', '0.001'],
			['USD', '119.01', '0.01']
		]) {
			expect(reviewReceiptAmounts({ ...sample, currency, total }).summary).toMatchObject({
				kind: 'mismatch',
				difference
			});
		}
		expect(
			reviewReceiptAmounts({ ...sample, subtotal: '99.995', tax_total: '19.005' }).summary.kind
		).toBe('matches');
	});
});
