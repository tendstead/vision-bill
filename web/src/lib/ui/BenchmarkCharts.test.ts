import { cleanup, fireEvent, render, screen } from '@testing-library/svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { buildSeries, type CompareCell, type Comparison } from '#lib/benchmark-compare.ts';
import BenchmarkScoreLines from './BenchmarkScoreLines.svelte';
import BenchmarkDumbbell from './BenchmarkDumbbell.svelte';
import BenchmarkLatencyStrip from './BenchmarkLatencyStrip.svelte';
import BenchmarkSummaryBars from './BenchmarkSummaryBars.svelte';

beforeEach(() => {
	vi.stubGlobal(
		'ResizeObserver',
		class {
			observe() {}
			unobserve() {}
		}
	);
});
afterEach(() => {
	cleanup();
	vi.unstubAllGlobals();
});

// Markers carry an aria-label; the row labels are plain links to the same receipts.
const markers = () => screen.getAllByRole('link').filter((l) => l.hasAttribute('aria-label'));
const rowLabels = () => screen.getAllByRole('link').filter((l) => !l.hasAttribute('aria-label'));

const R1 = '11111111-1111-1111-1111-111111111111';
const R2 = '22222222-2222-2222-2222-222222222222';
const cell = (
	run: string,
	receipt: string,
	score: number | null,
	extra: Partial<CompareCell> = {}
): CompareCell => ({
	run_id: run,
	model_id: 'm1',
	model_digest: null,
	success: score !== null,
	score,
	scores: null,
	score_delta: null,
	latency_ms: 1000,
	load_ms: null,
	generation_ms: null,
	attempts: 1,
	error: null,
	error_kind: null,
	...extra
});
const info = (id: string, label: string) => ({
	id,
	benchmark_id: 'bench',
	model_digests: {},
	status: 'completed',
	model_ids: ['m1'],
	receipt_ids: [R1, R2],
	label,
	parent_run_id: null,
	comparison_arm: null,
	created_at: ''
});
const summary = (score: number, failed: number) => [
	{
		model_id: 'm1',
		model_digest: null,
		completed: 2,
		succeeded: 2 - failed,
		failed,
		average_score: score,
		average_confidence: 90,
		council_findings: 0,
		average_latency_ms: 1200
	}
];
const comparison: Comparison = {
	baseline_run_id: 'a',
	comparable: { comparable: true, reasons: [] },
	varied: [],
	runs: [
		{
			run: info('a', 'before'),
			baseline_run_id: null,
			model_digests: {},
			summaries: summary(0.5, 0),
			deltas: []
		},
		{
			run: info('b', 'after'),
			baseline_run_id: 'a',
			model_digests: {},
			summaries: summary(0.9, 1),
			deltas: []
		}
	],
	receipts: [
		{
			receipt_id: R1,
			exists: true,
			image_id: 'img1',
			cells: [
				cell('a', R1, 0.5),
				cell('b', R1, 0.9, { score_delta: 0.4, load_ms: 300, generation_ms: 600, latency_ms: 950 })
			]
		},
		{
			receipt_id: R2,
			exists: true,
			image_id: null,
			cells: [cell('a', R2, 0.8), cell('b', R2, null, { error: 'TimeoutError' })]
		}
	]
};
const series = buildSeries(comparison);

describe('benchmark charts', () => {
	it('accuracy: numbered receipt columns share their scores on focus', async () => {
		render(BenchmarkScoreLines, { comparison, series });
		expect(screen.getAllByTestId('accuracy-point')).toHaveLength(3);
		const axisLink = screen.getByRole('link', { name: 'Receipt 1' });
		expect(axisLink.getAttribute('href')).toContain(`/receipts/${R1}`);
		expect(screen.getByText('Receipt number')).toBeTruthy();
		expect(screen.getByText('100%')).toBeTruthy();
		expect(screen.getByTestId('chart-pinned').textContent).toContain('Hover or focus');
		await fireEvent.focus(axisLink);
		const pinned = screen.getByTestId('chart-pinned').textContent ?? '';
		expect(pinned).toContain('11111111');
		expect(pinned).toContain('after');
		expect(pinned).toContain('90.0%');
		expect(pinned).toContain('50.0%');
		expect(pinned).toContain('+40.0 pp');
		expect(screen.getByRole('group').getAttribute('aria-labelledby')).toBeTruthy();
	});

	it('accuracy: traces share X coordinates, use model colors, and break at unscored receipts', () => {
		const receipts = [R1, R2, 'r3', 'r4'];
		const scores = [0.8, null, 0.6, 0];
		const sample: Comparison = {
			...comparison,
			runs: [
				{
					...comparison.runs[0],
					run: { ...info('a', 'run'), model_ids: ['m1', 'm2'], receipt_ids: receipts }
				}
			],
			receipts: receipts.map((id, i) => ({
				receipt_id: id,
				exists: true,
				image_id: null,
				cells: [cell('a', id, scores[i]), cell('a', id, 0.5, { model_id: 'm2' })]
			}))
		};
		const models = buildSeries(sample);
		render(BenchmarkScoreLines, { comparison: sample, series: models });
		const paths = screen.getAllByTestId('accuracy-line');
		const geometry = (path: Element) => path.getAttribute('d')?.trim().split(/\s+/);
		const first = geometry(paths[0])!;
		const second = geometry(paths[1])!;
		expect(first.filter((part) => part === 'M')).toHaveLength(2);
		expect(first.filter((part) => part === 'L')).toHaveLength(1);
		expect(second.filter((part) => part === 'L')).toHaveLength(3);
		expect(first[1]).toBe(second[1]);
		expect(first[4]).toBe(second[7]);
		expect(Number(first[2])).toBeLessThan(Number(second[2]));
		expect(Number(first[8])).toBeGreaterThan(Number(second[2]));
		expect(paths.map((path) => path.getAttribute('stroke'))).toEqual(models.map((s) => s.color));
		expect(
			screen
				.getByRole('link', { name: 'Receipt 2' })
				.querySelectorAll('[data-testid="accuracy-point"]')
		).toHaveLength(1);
		expect(
			screen
				.getByRole('link', { name: 'Receipt 4' })
				.querySelectorAll('[data-testid="accuracy-point"]')
		).toHaveLength(2);
	});

	it('dumbbell: one line per comparable receipt, improvements and totals labelled', () => {
		render(BenchmarkDumbbell, { comparison, series });
		// Receipt 2 failed in the later run, so only receipt 1 is paired.
		const links = markers();
		expect(links).toHaveLength(1);
		expect(links[0].getAttribute('href')).toContain(R1);
		expect(rowLabels()).toHaveLength(1);
		expect(screen.getByText('+40.0 pp')).toBeTruthy();
	});

	it('dumbbell: says so when nothing can be paired', () => {
		render(BenchmarkDumbbell, { comparison: { ...comparison, receipts: [] }, series });
		expect(screen.getByText(/No receipt has a score/)).toBeTruthy();
	});

	it('latency strip: links per marker and explains the load split', () => {
		render(BenchmarkLatencyStrip, { comparison, series });
		expect(markers()).toHaveLength(4); // the failed cell still has a latency
		expect(rowLabels()).toHaveLength(2);
		expect(screen.getByText(/Pale bar: model load time/)).toBeTruthy();
		cleanup();
		render(BenchmarkLatencyStrip, {
			comparison: {
				...comparison,
				receipts: comparison.receipts.map((r) => ({
					...r,
					cells: r.cells.map((c) => ({ ...c, load_ms: null, generation_ms: null }))
				}))
			},
			series
		});
		expect(screen.getByText(/reports no load\/generation split/)).toBeTruthy();
	});

	it('summary bars: score, latency and failures per series with text values', () => {
		render(BenchmarkSummaryBars, { comparison, series });
		const root = screen.getByTestId('chart-summary-bars');
		expect(root.textContent).toContain('50.0%');
		expect(root.textContent).toContain('90.0%');
		expect(root.textContent).toContain('1200 ms');
		expect(screen.getAllByRole('img')).toHaveLength(1);
		expect(root.textContent).toContain('Failures');
	});
});

describe('receipt preview', () => {
	it('deleted receipts are not linked and show no preview', () => {
		const gone: Comparison = {
			...comparison,
			receipts: comparison.receipts.map((r) =>
				r.receipt_id === R2 ? { ...r, exists: false, image_id: null } : r
			)
		};
		render(BenchmarkScoreLines, { comparison: gone, series });
		expect(screen.getAllByRole('link')).toHaveLength(1);
		expect(screen.getByRole('link', { name: 'Receipt 1' })).toBeTruthy();
		expect(screen.queryByRole('link', { name: 'Receipt 2' })).toBeNull();
	});
});
