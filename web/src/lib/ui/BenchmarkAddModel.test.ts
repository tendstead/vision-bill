import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import type { CompareRunInfo } from '$lib/benchmark-compare';
import BenchmarkAddModel from './BenchmarkAddModel.svelte';

afterEach(() => {
	cleanup();
	vi.unstubAllGlobals();
});

const entry: CompareRunInfo = {
	id: 'old',
	benchmark_id: 'bench',
	status: 'completed',
	model_ids: ['m1'],
	receipt_ids: ['r1'],
	label: null,
	parent_run_id: null,
	comparison_arm: null,
	created_at: '2026-04-10T10:00:00Z',
	model_digests: { m1: 'aaa111' }
};

function stubModels(
	models: unknown[] = [
		{ id: 'm1', digest: 'aaa111' },
		{ id: 'm2', digest: null }
	]
) {
	vi.stubGlobal(
		'fetch',
		vi.fn(async () => Response.json(models))
	);
}

it('loads models once, none preselected, and submits the add-model body', async () => {
	stubModels();
	const onSubmit = vi.fn(async () => {});
	render(BenchmarkAddModel, {
		entries: [entry],
		activeId: 'old',
		numbersOnly: false,
		canExtend: true,
		onSubmit
	});
	const m1 = await screen.findByRole('checkbox', { name: 'm1' });
	expect(m1).toHaveProperty('checked', false);
	expect(screen.getByRole('button', { name: 'Add to benchmark' })).toHaveProperty('disabled', true);
	await fireEvent.click(m1);
	await fireEvent.input(screen.getByPlaceholderText('e.g. after model update'), {
		target: { value: 'after update' }
	});
	await fireEvent.click(screen.getByRole('button', { name: 'Add to benchmark' }));
	await waitFor(() => expect(onSubmit).toHaveBeenCalledTimes(1));
	expect(onSubmit).toHaveBeenCalledWith({
		model_ids: ['m1'],
		label: 'after update',
		experiment: {}
	});
});

it('sends numbers_only only when changed and scoring when applied', async () => {
	stubModels();
	const onSubmit = vi.fn(async () => {});
	render(BenchmarkAddModel, {
		entries: [],
		activeId: 'old',
		numbersOnly: false,
		canExtend: true,
		appliedScoring: { ignore: ['total'] },
		onSubmit
	});
	await fireEvent.click(await screen.findByRole('checkbox', { name: 'm2' }));
	await fireEvent.click(screen.getByRole('checkbox', { name: 'Numbers only' }));
	await fireEvent.click(screen.getByRole('button', { name: 'Add to benchmark' }));
	await waitFor(() => expect(onSubmit).toHaveBeenCalledTimes(1));
	expect(onSubmit).toHaveBeenCalledWith({
		model_ids: ['m2'],
		experiment: { numbers_only: true, scoring: { ignore: ['total'] } }
	});
});

it('shows the duplicate warning on focus and Escape closes it, without confirmation', async () => {
	stubModels();
	render(BenchmarkAddModel, {
		entries: [entry],
		activeId: 'old',
		numbersOnly: false,
		canExtend: true,
		onSubmit: vi.fn(async () => {})
	});
	const warning = await screen.findByRole('button', { name: /Warning: m1/ });
	expect(screen.queryByRole('tooltip')).toBeNull();
	await fireEvent.focus(warning);
	const tooltip = screen.getByRole('tooltip');
	expect(tooltip.textContent).toContain('Already in the results');
	expect(tooltip.textContent).toContain('The model has not changed since then.');
	expect(warning.getAttribute('aria-describedby')).toBe(tooltip.id);
	// A tap enters, focuses and clicks; the tooltip must stay open.
	await fireEvent.mouseEnter(warning);
	await fireEvent.click(warning);
	expect(screen.getByRole('tooltip')).toBeTruthy();
	await fireEvent.keyDown(warning, { key: 'Escape' });
	expect(screen.queryByRole('tooltip')).toBeNull();
	// The checkbox stays usable and no dialog appears.
	await fireEvent.click(screen.getByRole('checkbox', { name: 'm1' }));
	expect(screen.getByRole('checkbox', { name: 'm1' })).toHaveProperty('checked', true);
	expect(screen.queryByRole('dialog')).toBeNull();
});

it('disables the section when the entry cannot be extended and shows load errors', async () => {
	stubModels();
	render(BenchmarkAddModel, {
		entries: [],
		activeId: 'old',
		numbersOnly: false,
		canExtend: false,
		onSubmit: vi.fn(async () => {})
	});
	await screen.findByRole('checkbox', { name: 'm1' });
	expect(screen.getByText('Runs without stored inputs cannot be extended.')).toBeTruthy();
	expect(screen.getByRole('button', { name: 'Add to benchmark' })).toHaveProperty('disabled', true);

	cleanup();
	vi.stubGlobal(
		'fetch',
		vi.fn(async () => new Response(null, { status: 500 }))
	);
	render(BenchmarkAddModel, {
		entries: [],
		activeId: 'old',
		numbersOnly: false,
		canExtend: true,
		onSubmit: vi.fn(async () => {})
	});
	expect(await screen.findByText('Unable to load available models.')).toBeTruthy();
});
