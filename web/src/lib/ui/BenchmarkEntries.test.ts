import { cleanup, fireEvent, render, screen, within } from '@testing-library/svelte';
import { afterEach, expect, it, vi } from 'vitest';
import type { Candidate, CompareRunInfo } from '#lib/benchmark-compare.ts';
import BenchmarkEntries from './BenchmarkEntries.svelte';

afterEach(cleanup);

const entry = (id: string, extra: Partial<CompareRunInfo> = {}): CompareRunInfo => ({
	id,
	benchmark_id: 'bench',
	model_digests: {},
	status: 'completed',
	model_ids: ['m1'],
	receipt_ids: ['r1'],
	label: null,
	parent_run_id: null,
	comparison_arm: null,
	created_at: '2026-04-10T10:00:00Z',
	...extra
});

const entries = [
	entry('old', { label: 'First', model_digests: { m1: 'abcdef1234567890' } }),
	entry('new', { status: 'running', created_at: '2026-04-12T10:00:00Z' })
];

it('lists entries oldest first with note, status and truncated digest', () => {
	render(BenchmarkEntries, {
		entries,
		activeId: 'new',
		shownIds: ['old'],
		onToggle: vi.fn(),
		onActivate: vi.fn(),
		onRunAgain: vi.fn()
	});
	const list = screen.getByTestId('benchmark-entries');
	const rows = within(list).getAllByRole('listitem');
	expect(rows).toHaveLength(2);
	expect(rows[0].textContent).toContain('First');
	expect(rows[0].textContent).toContain('abcdef123456');
	expect(rows[0].textContent).not.toContain('abcdef1234567890');
	expect(rows[1].textContent).toContain('running');
	expect(within(rows[1]).getByRole('checkbox')).toHaveProperty('disabled', true);
	expect(within(rows[1]).getByRole('button', { name: 'Active' }).getAttribute('aria-pressed')).toBe(
		'true'
	);
});

it('toggles visibility and activation, and marks unfair entries with Run again', async () => {
	const onToggle = vi.fn();
	const onActivate = vi.fn();
	const onRunAgain = vi.fn();
	const candidates: Record<string, Candidate> = {
		old: {
			run_id: 'old',
			comparable: false,
			selectable: false,
			reasons: [{ code: 'prompt_changed', message: 'Prompt differs', run_ids: ['old'] }]
		}
	};
	render(BenchmarkEntries, {
		entries,
		activeId: 'new',
		shownIds: [],
		candidates,
		onToggle,
		onActivate,
		onRunAgain
	});
	const rows = screen.getAllByRole('listitem');
	expect(rows[0].textContent).toContain('Different instructions, not a fair match');
	expect(rows[0].textContent).toContain('Prompt changed');
	expect(rows[0].getAttribute('title')).toContain('Prompt differs');
	await fireEvent.click(within(rows[0]).getByRole('checkbox'));
	expect(onToggle).toHaveBeenCalledWith('old');
	await fireEvent.click(within(rows[0]).getByRole('button', { name: 'Make active' }));
	expect(onActivate).toHaveBeenCalledWith('old');
	await fireEvent.click(within(rows[0]).getByRole('button', { name: 'Run again' }));
	expect(onRunAgain).toHaveBeenCalledWith('old');
});
