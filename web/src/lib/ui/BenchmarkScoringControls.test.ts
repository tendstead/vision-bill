import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, expect, it } from 'vitest';
import BenchmarkScoringControls from './BenchmarkScoringControls.svelte';

afterEach(cleanup);

const box = (name: string) => screen.getByRole<HTMLInputElement>('checkbox', { name });

it('selects whole groups and single fields', async () => {
	render(BenchmarkScoringControls, { scoring: {} });
	expect(box('Line items').checked).toBe(true);
	await fireEvent.click(box('Quantity'));
	expect(box('Line items').indeterminate).toBe(true);
	expect(box('Unit price').checked).toBe(true);
	await fireEvent.click(box('Line items'));
	expect(box('Quantity').checked).toBe(true);
	await fireEvent.click(box('Line items'));
	expect(box('Unit price').checked).toBe(false);
	expect(box('Total').checked).toBe(true);
});

it('offers merging card payments only while the payment method is checked', async () => {
	render(BenchmarkScoringControls, { scoring: {} });
	const merge = box('Credit card and debit card count as the same');
	await fireEvent.click(merge);
	expect(merge.checked).toBe(true);
	await fireEvent.click(box('Payment method'));
	expect(merge.disabled).toBe(true);
});

it('offers merging identical rows only while a line item field is checked', async () => {
	render(BenchmarkScoringControls, { scoring: {} });
	const merge = box('Combined and separate identical rows count as the same');
	await fireEvent.click(merge);
	expect(merge.checked).toBe(true);
	await fireEvent.click(box('Line items'));
	expect(merge.disabled).toBe(true);
});

it('disables fields that the run does not extract', () => {
	render(BenchmarkScoringControls, { scoring: {}, numbersOnly: true });
	expect(box('Address').disabled).toBe(true);
	expect(box('Categories and tags').disabled).toBe(true);
	expect(box('Total').disabled).toBe(false);
});
