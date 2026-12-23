import { describe, expect, it } from 'vitest';
import { lineTotal, scaleAmount, stepQuantity } from './line-amounts';

describe('line amounts', () => {
	it('calculates and rounds the line total', () => {
		expect(lineTotal('20', '0.99')).toBe('19.80');
		expect(lineTotal('0.512', '1.99')).toBe('1.02');
		expect(lineTotal('2', '-0.25')).toBe('-0.50');
		expect(lineTotal('', '1')).toBeNull();
		expect(lineTotal('2', '1.')).toBeNull();
	});

	it('scales a deposit with the quantity', () => {
		expect(scaleAmount('0.25', '1', '20')).toBe('5.00');
		expect(scaleAmount('4.50', '18', '20')).toBe('5.00');
		expect(scaleAmount('0.25', '0', '2')).toBeNull();
		expect(scaleAmount('', '1', '2')).toBeNull();
	});

	it('steps the quantity by one and stays positive', () => {
		expect(stepQuantity('1', 1)).toBe('2');
		expect(stepQuantity('2.0000', -1)).toBe('1');
		expect(stepQuantity('0.512', 1)).toBe('1.512');
		expect(stepQuantity('1', -1)).toBe('1');
		expect(stepQuantity('', 1)).toBe('1');
	});
});
