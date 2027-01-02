import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, expect, it } from 'vitest';
import type { FieldResult } from '#lib/benchmark-scoring.ts';
import BenchmarkFieldResults from './BenchmarkFieldResults.svelte';

afterEach(cleanup);

const result = (
	path: string,
	expected: unknown,
	actual: unknown,
	status: FieldResult['status'],
	counted = true
): FieldResult => ({ path, field: path.replace(/\[.*\]/, ''), expected, actual, status, counted });

const fields = [
	result('merchant_name', 'Shop', 'Shop', 'correct'),
	result('payment_method', 'debit_card', 'credit_card', 'wrong', false),
	result('total', '3.57', '9.99', 'wrong'),
	result('line_items[0].description', 'Milk', 'Milk', 'correct'),
	result('line_items[0].total_price', '1.50', '1.00', 'wrong'),
	result('line_items[1].description', 'Bread', null, 'missing')
];

it('shows saved and read values with their result', () => {
	render(BenchmarkFieldResults, { fields });
	expect(screen.getByText('2 of 5')).toBeTruthy();
	const row = (name: string) => screen.getByRole('row', { name });
	expect(row('Merchant Shop Shop Correct')).toBeTruthy();
	expect(row('Payment method debit card credit card Not counted')).toBeTruthy();
	expect(row('Total 3.57 9.99 Wrong')).toBeTruthy();
	expect(screen.getByText('saved: 1.50')).toBeTruthy();
	expect(screen.getByText('Row on your receipt that the model did not read')).toBeTruthy();
});

it('can show only the counted mistakes', async () => {
	render(BenchmarkFieldResults, { fields });
	await fireEvent.click(screen.getByRole('checkbox', { name: 'Show only mistakes' }));
	expect(screen.queryByText('Merchant')).toBeNull();
	expect(screen.queryByText('Payment method')).toBeNull();
	expect(screen.getByText('9.99')).toBeTruthy();
	expect(screen.getByText('Bread')).toBeTruthy();
});
