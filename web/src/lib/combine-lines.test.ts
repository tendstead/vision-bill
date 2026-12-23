import { describe, expect, it } from 'vitest';
import { combineLines, identicalLines } from './combine-lines';

function line(
	description: string,
	unit: string,
	total = unit,
	quantity = '1',
	tags: string[] = []
) {
	return {
		id: `${description}-${total}`,
		description,
		quantity,
		unit_price: unit,
		total_price: total,
		deposit: '',
		spending_category: 'unknown',
		tags
	};
}

describe('combining identical receipt lines', () => {
	it('combines 20 drinks and their interleaved deposits into two rows', () => {
		const lines = Array.from({ length: 20 }, () => [
			line('Energy Drink', '0.89'),
			line('Pfand', '0.25')
		]).flat();
		const result = combineLines(lines, identicalLines(lines));
		expect(result.map((r) => [r.description, r.quantity, r.unit_price, r.total_price])).toEqual([
			['Energy Drink', '20', '0.89', '17.80'],
			['Pfand', '20', '0.25', '5.00']
		]);
	});

	it('ignores spacing, case and trailing zeros but not a different price', () => {
		const lines = [
			line('Energy  Drink', '0.89'),
			line('energy drink ', '0.8900', '1.78', '2'),
			line('Energy Drink', '0.79'),
			line('Bread', '2.49')
		];
		expect(identicalLines(lines)).toEqual([[0, 1]]);
		const result = combineLines(lines, [[0, 1]]);
		expect(result).toHaveLength(3);
		expect(result[0]).toMatchObject({ quantity: '3', total_price: '2.67' });
	});

	it('keeps charges and returned deposits apart and adds negative amounts', () => {
		const lines = [
			line('Pfand', '0.25'),
			line('Pfand', '-0.25'),
			line('Pfand', '-0.25', '-0.50', '2')
		];
		expect(identicalLines(lines)).toEqual([[1, 2]]);
		expect(combineLines(lines, [[1, 2]])[1]).toMatchObject({
			quantity: '3',
			total_price: '-0.75'
		});
	});

	it('adds weights exactly, merges tags and leaves the input unchanged', () => {
		const lines = [
			line('Bananas', '1.99', '1.02', '0.512', ['fruit']),
			line('Bananas', '1.99', '0.20', '0.1', ['fruit', 'food'])
		];
		const [result] = combineLines(lines, identicalLines(lines));
		expect(result).toMatchObject({ quantity: '0.612', total_price: '1.22' });
		expect(result.tags).toEqual(['fruit', 'food']);
		expect(lines[0].quantity).toBe('0.512');
	});

	it('leaves rows without a name or with unreadable amounts alone', () => {
		expect(
			identicalLines([line('', '1.00'), line('', '1.00'), line('A', ''), line('A', '')])
		).toEqual([]);
	});

	it('adds up the deposits of combined rows', () => {
		const drink = { ...line('Energy', '0.89'), deposit: '0.25' };
		const [combined] = combineLines([drink, drink, line('Energy', '0.89')], [[0, 1, 2]]);
		expect(combined).toMatchObject({ quantity: '3', total_price: '2.67', deposit: '0.50' });
	});
});
