import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte';
import { tick } from 'svelte';
import { afterEach, expect, it, vi } from 'vitest';
import type { Candidate, Comparison } from '$lib/benchmark-compare';
import ResultsPage from './+page.svelte';

vi.mock('$app/navigation', () => ({
	goto: vi.fn(),
	replaceState: (url: string) => History.prototype.replaceState.call(window.history, {}, '', url)
}));

const runs = Array.from({ length: 12 }, (_, i) => ({
	id: `00000000-0000-0000-0000-${(i + 1).toString(16).padStart(12, '0')}`,
	label: `Benchmark ${i + 1}`,
	status: 'completed',
	scoring_version: `version-${i + 1}`,
	experiment: { options: { numbers_only: false } },
	model_ids: ['test model'],
	receipt_ids: ['00000000-0000-0000-0001-000000000001'],
	parent_run_id: null as string | null,
	comparison_arm: null,
	created_at: new Date(Date.UTC(2026, 3, 12 - i)).toISOString()
}));

const first = runs[0];
const second = runs[1];
const normal = (id: string) => ({
	run: runs.find((run) => run.id === id),
	terminal: 1,
	queued: 0,
	running: 0,
	retrying: 0,
	waiting_for_model: 0,
	issues: []
});

function comparison(ids: string[]): Comparison {
	return {
		baseline_run_id: ids[0],
		comparable: { comparable: true, reasons: [] },
		varied: [],
		runs: ids.map((id) => ({
			run: runs.find((run) => run.id === id)!,
			baseline_run_id: null,
			model_digests: {},
			summaries: [],
			deltas: []
		})),
		receipts: []
	};
}

const json = (data: unknown, status?: number) => Response.json(data, { status });

function renderResults(query = '', override?: (url: URL, init?: RequestInit) => unknown) {
	History.prototype.replaceState.call(window.history, {}, '', `/benchmarks/results${query}`);
	const fetch = vi.fn(async (url: string, init?: RequestInit) => {
		const u = new URL(url, window.location.href);
		const custom = override?.(u, init);
		if (custom !== undefined) return custom;
		if (u.pathname === '/api/v1/benchmarks') return json(runs);
		if (u.pathname.endsWith('/compare'))
			return json(comparison(u.searchParams.get('runs')!.split(',')));
		const [, runId, action] = u.pathname.slice('/api/v1/benchmarks'.length).split('/');
		if (action === 'candidates') {
			const candidates: Candidate[] = runs
				.filter((run) => run.id !== runId)
				.map((run) => ({ run_id: run.id, comparable: true, selectable: true, reasons: [] }));
			return json(candidates);
		}
		if (action === 'results') return json([]);
		if (action === 'rerun') return json({ detail: 'Unexpected rerun' }, 400);
		return json(normal(runId));
	});
	vi.stubGlobal('fetch', fetch);
	render(ResultsPage);
	return fetch;
}

afterEach(() => {
	cleanup();
	vi.unstubAllGlobals();
	vi.useRealTimers();
});

async function runPicker() {
	return within(await screen.findByTestId('run-picker')).getByRole('combobox');
}

it('keeps history behind a searchable picker and groups the selected runs by model', async () => {
	renderResults(`?run=${first.id}&with=${second.id}`);
	const picker = within(await screen.findByTestId('run-picker'));
	const summary = within(await screen.findByTestId('summary-table'));
	expect(summary.getAllByText('test model')).toHaveLength(1);
	expect(summary.getByRole('row', { name: /Benchmark 1\b/ })).toBeDefined();
	expect(summary.getByRole('row', { name: /Benchmark 2\b/ })).toBeDefined();
	expect(picker.getByText('Add a run').parentElement?.hasAttribute('open')).toBe(false);
	await fireEvent.click(picker.getByText('Add a run'));
	const search = picker.getByRole('searchbox', { name: 'Search runs' });
	await fireEvent.input(search, { target: { value: 'benchmark 12' } });
	expect(picker.queryByRole('checkbox', { name: /^Benchmark 11 / })).toBeNull();
	expect(picker.getByRole('checkbox', { name: /^Benchmark 12 / })).toBeDefined();
	await fireEvent.input(search, { target: { value: 'test model' } });
	expect(picker.getByRole('checkbox', { name: /^Benchmark 11 / })).toBeDefined();
});

it('shows missing results separately from extraction failures', async () => {
	const result = comparison([first.id]);
	result.runs[0].summaries.push({
		model_id: first.model_ids[0],
		model_digest: null,
		completed: 1,
		succeeded: 0,
		failed: 0,
		missing: 1,
		average_score: null,
		average_confidence: null,
		average_latency_ms: null,
		council_findings: 0
	});

	renderResults(`?run=${first.id}`, (url) =>
		url.pathname.endsWith('/compare') ? json(result) : undefined
	);
	const summary = within(await screen.findByTestId('summary-table'));
	expect(summary.getByText('Missing (1)')).toBeDefined();
	expect(summary.getByText('0 / 0')).toBeDefined();
});

it('pauses, resumes, stops and confirms deletion of a selected run', async () => {
	let state = 'queued';
	let deleted = false;
	const selected = () => ({ ...first, status: state });
	const fetch = renderResults(`?run=${first.id}`, (url, init) => {
		if (url.pathname === '/api/v1/benchmarks') return json(deleted ? [] : [selected()]);
		if (url.pathname !== `/api/v1/benchmarks/${first.id}`) return undefined;
		if (init?.method === 'PATCH') {
			const action = JSON.parse(String(init.body)).action;
			state = action === 'pause' ? 'paused' : action === 'resume' ? 'queued' : 'stopped';
			return json(selected());
		}
		if (init?.method === 'DELETE') {
			deleted = true;
			return new Response(null, { status: 204 });
		}
		return json({ ...normal(first.id), run: selected() });
	});

	await fireEvent.click(await screen.findByRole('button', { name: 'Pause run' }));
	await fireEvent.click(await screen.findByRole('button', { name: 'Resume run' }));
	await fireEvent.click(await screen.findByRole('button', { name: 'Stop run' }));
	const stop = within(await screen.findByRole('dialog', { name: 'Stop benchmark?' }));
	expect(state).toBe('queued');
	await fireEvent.click(stop.getByRole('button', { name: 'Stop run' }));
	await waitFor(() => expect(state).toBe('stopped'));
	await waitFor(() => expect(screen.queryByRole('button', { name: 'Pause run' })).toBeNull());

	await fireEvent.click(screen.getByRole('button', { name: 'Delete run' }));
	let remove = within(await screen.findByRole('dialog', { name: 'Delete benchmark?' }));
	await fireEvent.click(remove.getByRole('button', { name: 'Cancel' }));
	expect(fetch.mock.calls.some(([, init]) => init?.method === 'DELETE')).toBe(false);
	await fireEvent.click(screen.getByRole('button', { name: 'Delete run' }));
	remove = within(await screen.findByRole('dialog', { name: 'Delete benchmark?' }));
	await fireEvent.click(remove.getByRole('button', { name: 'Delete run' }));
	expect(await screen.findByText('No benchmark runs yet.')).toBeDefined();
	expect(window.location.search).toBe('');
});

it('normalizes the URL and caps the comparison at nine additional runs', async () => {
	const unknown = '00000000-0000-0000-0000-000000000000';
	const extra = [
		'oops',
		unknown,
		first.id,
		second.id,
		second.id,
		...runs.slice(2).map((run) => run.id)
	];
	const fetch = renderResults(`?run=invalid&with=${extra.join(',')}`);
	const picker = within(await screen.findByTestId('run-picker'));
	await picker.findByText(/10.*runs/i);
	await waitFor(() => {
		const url = new URL(window.location.href);
		expect(url.searchParams.get('run')).toBe(first.id);
		expect(url.searchParams.get('with')?.split(',')).toEqual(
			runs.slice(1, 10).map((run) => run.id)
		);
	});
	await fireEvent.click(picker.getByText('Add a run'));
	expect(picker.getByRole('checkbox', { name: /^Benchmark 11 / })).toHaveProperty('disabled', true);
	expect(picker.getByRole('checkbox', { name: /^Benchmark 10 / })).toHaveProperty(
		'disabled',
		false
	);
	const compareCalls = fetch.mock.calls.filter(([url]) => url.includes('/compare?'));
	expect(compareCalls).not.toHaveLength(0);
	for (const [url] of compareCalls) {
		const ids = new URL(url, window.location.href).searchParams.get('runs')!.split(',');
		expect(ids).toHaveLength(10);
		expect(new Set(ids)).toEqual(new Set(runs.slice(0, 10).map((run) => run.id)));
	}
	await fireEvent.click(picker.getByRole('checkbox', { name: /^Benchmark 10 / }));
	const available = picker.getByRole('checkbox', { name: /^Benchmark 11 / });
	expect(available).toHaveProperty('disabled', false);
	await fireEvent.click(available);
	expect(available).toHaveProperty('checked', true);
	expect(picker.getByRole('checkbox', { name: /^Benchmark 12 / })).toHaveProperty('disabled', true);
});

it('hides and rejects the previous rerun action while the selected run status loads', async () => {
	const pending = Promise.withResolvers<Response>();
	const fetch = renderResults('', (url) =>
		url.pathname.endsWith(`/${second.id}`) ? pending.promise : undefined
	);
	const button = await screen.findByRole('button', { name: 'Rerun with the same inputs' });
	await fireEvent.change(await runPicker(), { target: { value: second.id } });
	await fireEvent.click(button);
	expect(fetch.mock.calls.filter(([, init]) => init?.method === 'POST')).toEqual([]);
	expect(screen.queryByText(/version-1\b/)).toBeNull();
	pending.resolve(json(normal(second.id)));
	await screen.findByText(/version-2\b/);
});

it('discards delayed status and comparison from a poll when switching main runs', async () => {
	vi.useFakeTimers({ toFake: ['setInterval', 'clearInterval'] });
	const pendingStatus = Promise.withResolvers<Response>();
	const pendingComparison = Promise.withResolvers<Response>();
	let polling = false;
	const fetch = renderResults('', (url) => {
		if (!polling) return;
		if (url.pathname.endsWith(`/${first.id}`)) return pendingStatus.promise;
		if (url.searchParams.get('runs') === first.id) return pendingComparison.promise;
	});
	await screen.findByTestId('summary-table');
	await vi.advanceTimersByTimeAsync(0);
	polling = true;
	await vi.advanceTimersByTimeAsync(3000);
	await waitFor(() =>
		expect(
			fetch.mock.calls.filter(([url]) => url.includes(`/compare?runs=${first.id}`))
		).toHaveLength(2)
	);
	await fireEvent.change(await runPicker(), { target: { value: second.id } });
	await screen.findByText(/version-2\b/);
	await within(await screen.findByTestId('summary-table')).findByText('Benchmark 2');
	pendingStatus.resolve(json(normal(first.id)));
	pendingComparison.resolve(json(comparison([first.id])));
	await new Promise((resolve) => setTimeout(resolve, 0));
	await tick();
	expect(screen.queryByText(/version-1\b/)).toBeNull();
	expect(screen.getByTestId('summary-table').textContent).toContain('Benchmark 2');
	expect(screen.getByTestId('summary-table').textContent).not.toContain('Benchmark 1');
});

it('does not restore a run’s delayed individual results after that run is unchecked', async () => {
	const pending = Promise.withResolvers<Response>();
	renderResults(`?run=${first.id}&with=${second.id}`, (url) =>
		url.pathname.endsWith(`/${second.id}/results`) ? pending.promise : undefined
	);
	const details = within(await screen.findByTestId('run-details'));
	await fireEvent.change(details.getByRole('combobox'), { target: { value: second.id } });
	const selected = within(screen.getByTestId('run-picker')).getByRole('checkbox', {
		name: /^Benchmark 2 /
	});
	expect(selected).toHaveProperty('checked', true);
	await fireEvent.click(selected);
	pending.resolve(
		json([{ model_id: 'Stale model', receipt_id: first.receipt_ids[0], success: true }])
	);
	await new Promise((resolve) => setTimeout(resolve, 0));
	await tick();
	expect(screen.queryByText('Stale model')).toBeNull();
});

it('starts a Numbers-only rerun with its completed parent already selected for comparison', async () => {
	const child = {
		...first,
		parent_run_id: second.id,
		experiment: { options: { numbers_only: true } }
	};
	const fetch = renderResults(`?run=${second.id}`, (url) => {
		if (url.pathname.endsWith(`/${second.id}/rerun`)) return json({ ...child, changes: [] }, 202);
		if (url.pathname.endsWith(`/${first.id}/candidates`)) {
			return json([
				{
					run_id: second.id,
					comparable: false,
					selectable: true,
					reasons: [
						{ code: 'prompt_variant_changed', message: 'Prompt differs', run_ids: [second.id] }
					]
				}
			]);
		}
		if (url.pathname.endsWith(`/${first.id}`)) return json({ ...normal(first.id), run: child });
	});
	const rerun = await screen.findByRole('button', { name: 'Rerun with Numbers-only extraction' });
	await fireEvent.click(rerun);
	await screen.findByRole('button', { name: 'Rerun with standard extraction' });
	expect(
		fetch.mock.calls
			.filter(([, init]) => init?.method === 'POST')
			.map(([url, init]) => [url, JSON.parse(init?.body as string)])
	).toEqual([[`/api/v1/benchmarks/${second.id}/rerun`, { experiment: { numbers_only: true } }]]);
	await waitFor(() => {
		const url = new URL(window.location.href);
		expect(url.searchParams.get('run')).toBe(first.id);
		expect(url.searchParams.get('with')).toBe(second.id);
	});
	expect(await screen.findByTestId('summary-table')).toBeDefined();
});

it('keeps the user’s new main run when a previous rerun submission finishes', async () => {
	const pending = Promise.withResolvers<Response>();
	const fetch = renderResults('', (url) =>
		url.pathname.endsWith(`/${first.id}/rerun`) ? pending.promise : undefined
	);
	const rerun = await screen.findByRole('button', { name: 'Rerun with the same inputs' });
	await fireEvent.click(rerun);
	expect(fetch.mock.calls.filter(([, init]) => init?.method === 'POST')).toHaveLength(1);

	await fireEvent.change(await runPicker(), { target: { value: second.id } });
	await screen.findByText(/version-2\b/);
	const child = { ...runs[2], parent_run_id: first.id };
	pending.resolve(json({ ...child, changes: [] }, 202));

	await waitFor(() =>
		expect(screen.getByRole('button', { name: 'Rerun with the same inputs' })).toHaveProperty(
			'disabled',
			false
		)
	);
	expect(await runPicker()).toHaveProperty('value', second.id);
	expect(new URL(window.location.href).searchParams.get('run')).toBe(second.id);
	expect(screen.queryByText(/Queued rerun/)).toBeNull();
});
