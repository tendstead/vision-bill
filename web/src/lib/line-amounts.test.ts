import { describe, expect, it } from 'vitest';
import { depositPerUnit, lineTotal, stepQuantity } from './line-amounts';

describe('line amounts', () => {
	it('calculates and rounds the line total', () => {
		expect(lineTotal('20', '0.99')).toBe('19.80');
		expect(lineTotal('0.512', '1.99')).toBe('1.02');
		expect(lineTotal('2', '-0.25')).toBe('-0.50');
		expect(lineTotal('', '1')).toBeNull();
		expect(lineTotal('2', '1.')).toBeNull();
	});

	it('splits the deposit of a row into units', () => {
		expect(depositPerUnit('5.00', '20')).toBe('0.25');
		expect(depositPerUnit('1.5', '1.0000')).toBe('1.50');
		expect(depositPerUnit('0.50', '3')).toBe('0.1667');
		expect(depositPerUnit('0.25', '0')).toBeNull();
		expect(depositPerUnit('', '1')).toBeNull();
	});

	it('steps the quantity by one and stays positive', () => {
		expect(stepQuantity('1', 1)).toBe('2');
		expect(stepQuantity('2.0000', -1)).toBe('1');
		expect(stepQuantity('0.512', 1)).toBe('1.512');
		expect(stepQuantity('1', -1)).toBe('1');
		expect(stepQuantity('', 1)).toBe('1');
	});
});
