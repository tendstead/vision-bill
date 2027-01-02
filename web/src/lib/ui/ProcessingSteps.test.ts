import { cleanup, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import { stepChanges } from '#lib/processing-steps.ts';
import { queryClient } from '#lib/query/client.ts';
import type { ProcessingStep } from '#lib/types.ts';
import ProcessingSteps from './ProcessingSteps.svelte';

const milk = {
	description: 'Milk',
	quantity: '1',
	unit_price: '1.5',
	total_price: '1.5',
	deposit: '0',
	spending_category: 'dairy',
	tags: []
};

function step(name: string, data: Record<string, unknown>): ProcessingStep {
	return { name, data, created_at: '2026-01-02T10:00:00Z' };
}

function receipt(name: string, total: string, items = [milk]) {
	return step(name, { merchant_name: 'Shop', total, line_items: items, taxes: [] });
}

afterEach(() => {
	cleanup();
	queryClient.clear();
	vi.unstubAllGlobals();
});

it('compares amounts by value and repeated rows one by one', () => {
	const steps = [
		receipt('settled', '3', [milk, milk]),
		receipt('stored', '3.00', [{ ...milk, unit_price: '1.5000', total_price: '1.50' }])
	];
	const changes = stepChanges(steps, 1);
	expect(changes?.before).toEqual(['1 × Milk | 1.5 → 1.5 | dairy']);
	expect(changes?.after).toEqual([]);
});

it('compares every edit with the receipt as first stored', () => {
	const steps = [receipt('stored', '1'), receipt('saved', '2'), receipt('saved', '3')];
	expect(stepChanges(steps, 2)).toMatchObject({ before: ['total: 1'], after: ['total: 3'] });
});

it('shows the unchanged reply and names unknown steps as they are', async () => {
	const reply = '```json\n{"total": 1}\n```';
	vi.stubGlobal(
		'fetch',
		vi.fn(async () =>
			Response.json([step('reply', { attempt: 1, text: reply }), step('future', { a: 1 })])
		)
	);
	const { container } = render(ProcessingSteps, { imageId: 'a' });
	expect(await screen.findByText(/Original model output/)).toBeDefined();
	expect(screen.getByText(/2\. future/)).toBeDefined();
	expect(container.querySelector('pre')?.textContent).toBe(reply);
});

it('shows nothing without recorded steps', async () => {
	const fetch = vi.fn(async () => Response.json([]));
	vi.stubGlobal('fetch', fetch);
	const { container } = render(ProcessingSteps, { imageId: 'b' });
	await waitFor(() => expect(fetch).toHaveBeenCalled());
	expect(container.querySelector('details')).toBeNull();
});
