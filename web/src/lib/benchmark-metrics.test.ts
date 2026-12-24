import { expect, it } from 'vitest';
import { comparisonWithMetric, type CompareCell, type Comparison } from './benchmark-compare';

it('compares numeric and merchant scores independently while keeping old metrics unavailable', () => {
	const cell = (run_id: string, scores: CompareCell['scores']): CompareCell => ({
		run_id,
		model_id: 'model',
		model_digest: null,
		success: true,
		score: 0.8,
		scores,
		score_delta: null,
		latency_ms: null,
		load_ms: null,
		generation_ms: null,
		attempts: 1,
		error: null,
		error_kind: null
	});
	const comparison: Comparison = {
		baseline_run_id: 'before',
		comparable: { comparable: true, reasons: [] },
		varied: [],
		runs: ['before', 'after', 'legacy'].map((id) => ({
			run: {
				id,
				benchmark_id: 'bench',
				model_digests: {},
				status: 'completed',
				model_ids: ['model'],
				receipt_ids: ['receipt'],
				label: null,
				parent_run_id: null,
				comparison_arm: null,
				created_at: ''
			},
			baseline_run_id: id === 'before' ? null : 'before',
			model_digests: {},
			summaries: [
				{
					model_id: 'model',
					model_digest: null,
					completed: 1,
					succeeded: 1,
					failed: 0,
					average_score: 0.8,
					average_confidence: null,
					average_latency_ms: null,
					council_findings: 0
				}
			],
			deltas:
				id === 'before'
					? []
					: [{ model_id: 'model', average_score: null, average_latency_ms: null, failed: 0 }]
		})),
		receipts: [
			{
				receipt_id: 'receipt',
				exists: true,
				image_id: null,
				cells: [
					cell('before', { numbers: 0.5, merchant: 1 }),
					cell('after', { numbers: 0.75, merchant: 0 }),
					cell('legacy', null)
				]
			}
		]
	};
	const numbers = comparisonWithMetric(comparison, 'numbers');
	expect(numbers.receipts[0].cells[1]).toMatchObject({ score: 0.75, score_delta: 0.25 });
	expect(numbers.runs[1].deltas[0].average_score).toBe(0.25);
	expect(numbers.runs[2].summaries[0].average_score).toBeNull();
	expect(comparisonWithMetric(comparison, 'merchant').receipts[0].cells[1].score_delta).toBe(-1);
	expect(comparisonWithMetric(comparison, 'overall')).toBe(comparison);
});
