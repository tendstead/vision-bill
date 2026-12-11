import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import type { TaxLineRow } from '$lib/types';
import VATReview from './VATReview.svelte';

const tax: TaxLineRow = {
	id: 'tax',
	receipt_id: 'receipt',
	name: 'VAT 8%',
	original_name: 'MwSt A',
	extracted_rate: '8%',
	rate: 0.08,
	amount: '1.23',
	vat_review: 'unfamiliar'
};
const knownRates = [{ rate: '0.07', label: 'VAT 7%' }];

afterEach(cleanup);

it('shows the evidence and sends the selected resolution for an unfamiliar rate', async () => {
	const onDecision = vi.fn();
	render(VATReview, { tax, knownRates, canRemember: true, disabled: false, onDecision });
	expect(screen.getByText('Is VAT 8% correct for this receipt?')).toBeTruthy();
	expect(
		screen.getByText(/Extracted label: MwSt A.*Tax amount: 1.23.*Extracted rate: 8%/)
	).toBeTruthy();
	await fireEvent.click(screen.getByRole('button', { name: 'Use for this receipt' }));
	expect(onDecision).toHaveBeenLastCalledWith('use');
	await fireEvent.click(screen.getByRole('button', { name: 'Use and save to my VAT profile' }));
	expect(onDecision).toHaveBeenLastCalledWith('remember');
	await fireEvent.change(screen.getByRole('combobox'), { target: { value: '0.07' } });
	await fireEvent.click(screen.getByRole('button', { name: 'Use selected rate' }));
	expect(onDecision).toHaveBeenLastCalledWith('correct', '0.07');
});

it('requires a resolved rate before showing profile confirmation', async () => {
	const onDecision = vi.fn();
	render(VATReview, {
		tax: { ...tax, name: 'MwSt A', vat_review: 'ambiguous', extracted_rate: '1', rate: null },
		knownRates,
		canRemember: true,
		disabled: false,
		onDecision
	});
	expect(screen.queryByRole('button', { name: 'Use and save to my VAT profile' })).toBeNull();
	const resolve = screen.getByRole<HTMLButtonElement>('button', { name: 'Set rate' });
	expect(resolve.disabled).toBe(true);
	await fireEvent.input(screen.getByRole('textbox'), { target: { value: '0,01' } });
	await fireEvent.click(resolve);
	expect(onDecision).toHaveBeenCalledWith('resolve', '0.01');
	await fireEvent.click(screen.getByRole('button', { name: 'Keep rate unknown' }));
	expect(onDecision).toHaveBeenLastCalledWith('unknown');
});
