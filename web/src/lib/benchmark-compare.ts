import type { ScoringOptions } from './benchmark-scoring';
// Types and pure helpers for the benchmark compare page and its SVG charts.

export type CompareCell = {
	run_id: string;
	model_id: string;
	model_digest: string | null;
	success: boolean;
	score: number | null;
	scores: Record<string, number | null> | null;
	score_delta: number | null;
	latency_ms: number | null;
	load_ms: number | null;
	generation_ms: number | null;
	attempts: number;
	error: string | null;
	error_kind: FailureKind | null;
};
export type FailureKind =
	| 'timeout'
	| 'unreadable'
	| 'invalid_response'
	| 'context_too_small'
	| 'inputs_changed'
	| 'missing'
	| 'error';
export type CompareSummary = {
	model_id: string;
	model_digest: string | null;
	completed: number;
	succeeded: number;
	failed: number;
	missing?: number;
	average_score: number | null;
	average_confidence: number | null;
	average_latency_ms: number | null;
	council_findings: number;
};
export type CompareRunInfo = {
	id: string;
	status: string;
	model_ids: string[];
	receipt_ids: string[];
	label: string | null;
	parent_run_id: string | null;
	comparison_id?: string | null;
	comparison_arm: string | null;
	created_at: string;
	experiment?: {
		options?: {
			numbers_only?: boolean;
			include_classification?: boolean;
			scoring?: ScoringOptions;
		};
	} | null;
};
export type CompareRun = {
	run: CompareRunInfo;
	baseline_run_id: string | null;
	model_digests: Record<string, string | null>;
	summaries: CompareSummary[];
	deltas: {
		model_id: string;
		average_score: number | null;
		average_latency_ms: number | null;
		failed: number | null;
	}[];
};
export type CompareReceipt = {
	receipt_id: string;
	exists: boolean;
	image_id: string | null;
	cells: CompareCell[];
};
export type Comparison = {
	baseline_run_id: string;
	comparable: {
		comparable: boolean;
		reasons: { code: string; message: string; run_ids: string[]; model_id?: string }[];
	};
	varied: { field: string; values: Record<string, unknown> }[];
	runs: CompareRun[];
	receipts: CompareReceipt[];
};

/** Okabe-Ito palette: distinguishable with the common colour-vision deficiencies. */
export const PALETTE = [
	'#0072B2',
	'#E69F00',
	'#009E73',
	'#CC79A7',
	'#D55E00',
	'#56B4E9',
	'#B8A400',
	'#777777'
];
export const SHAPES = [
	'circle',
	'square',
	'diamond',
	'triangle',
	'triangle-down',
	'pentagon',
	'hexagon',
	'star',
	'plus',
	'cross'
] as const;
export type Shape = (typeof SHAPES)[number];

export type Series = {
	key: string;
	runId: string;
	modelId: string;
	label: string;
	color: string;
	shape: Shape;
};

export const seriesKey = (runId: string, modelId: string) => `${runId}|${modelId}`;
export const shortId = (id: string) => id.slice(0, 8);
export const runName = (run: CompareRunInfo) =>
	run.label ??
	run.comparison_arm ??
	(run.experiment?.options?.numbers_only
		? `Numbers only · #${shortId(run.id)}`
		: `#${shortId(run.id)}`);

/** Model colors and run markers are shared across charts. */
export function buildSeries(cmp: Comparison): Series[] {
	const models = [...new Set(cmp.runs.flatMap((r) => r.run.model_ids))];
	const out: Series[] = [];
	for (const [runIndex, r] of cmp.runs.entries()) {
		for (const model of r.run.model_ids) {
			const index = models.indexOf(model);
			// Keep the established palette, then spread additional models around the hue circle.
			const color =
				PALETTE[index] ?? `hsl(${((index - PALETTE.length) * 137.508 + 15) % 360} 65% 42%)`;
			const label =
				models.length === 1
					? runName(r.run)
					: cmp.runs.length === 1
						? model
						: `${model} · ${runName(r.run)}`;
			out.push({
				key: seriesKey(r.run.id, model),
				runId: r.run.id,
				modelId: model,
				label,
				color,
				shape: SHAPES[runIndex % SHAPES.length]
			});
		}
	}
	return out;
}

export function groupSeries(series: Series[]) {
	const groups = new Map<string, Series[]>();
	for (const entry of series) {
		const group = groups.get(entry.modelId);
		if (group) group.push(entry);
		else groups.set(entry.modelId, [entry]);
	}
	return [...groups.entries()];
}

export function cellFor(
	receipt: CompareReceipt,
	runId: string,
	modelId: string
): CompareCell | undefined {
	return receipt.cells.find((c) => c.run_id === runId && c.model_id === modelId);
}

export type ScoreMetric = 'overall' | 'numbers' | 'merchant';

/** Use the selected receipt score in the same tables and charts as the overall score. */
export function comparisonWithMetric(comparison: Comparison, metric: ScoreMetric): Comparison {
	if (metric === 'overall') return comparison;

	const baselines = new Map(comparison.runs.map((r) => [r.run.id, r.baseline_run_id]));
	const totals = new Map<string, { sum: number; count: number }>();
	const receipts = comparison.receipts.map((receipt) => {
		const cells = new Map(
			receipt.cells.map((cell) => [seriesKey(cell.run_id, cell.model_id), cell])
		);
		return {
			...receipt,
			cells: receipt.cells.map((cell) => {
				const score = cell.success ? (cell.scores?.[metric] ?? null) : null;
				const key = seriesKey(cell.run_id, cell.model_id);
				if (score !== null) {
					const total = totals.get(key) ?? { sum: 0, count: 0 };
					total.sum += score;
					total.count++;
					totals.set(key, total);
				}
				const baseline = baselines.get(cell.run_id);
				const baselineCell = baseline ? cells.get(seriesKey(baseline, cell.model_id)) : undefined;
				const before = baselineCell?.success ? (baselineCell.scores?.[metric] ?? null) : null;
				return {
					...cell,
					score,
					score_delta: score !== null && before !== null ? score - before : null
				};
			})
		};
	});
	const average = (runID: string | null, modelID: string) => {
		const total = runID === null ? undefined : totals.get(seriesKey(runID, modelID));
		return total ? total.sum / total.count : null;
	};
	return {
		...comparison,
		receipts,
		runs: comparison.runs.map((r) => ({
			...r,
			summaries: r.summaries.map((summary) => ({
				...summary,
				average_score: average(r.run.id, summary.model_id)
			})),
			deltas: r.deltas.map((delta) => {
				const score = average(r.run.id, delta.model_id);
				const before = average(r.baseline_run_id, delta.model_id);
				return {
					...delta,
					average_score: score !== null && before !== null ? score - before : null
				};
			})
		}))
	};
}

export const formatPercent = (v: number | null | undefined, digits = 1) =>
	v == null ? '—' : `${(v * 100).toFixed(digits)}%`;
/** Score differences are shown in percentage points. */
export const formatPoints = (v: number | null | undefined) =>
	v == null ? '—' : `${v > 0 ? '+' : ''}${(v * 100).toFixed(1)} pp`;
export const formatMs = (v: number | null | undefined) =>
	v == null
		? '—'
		: v >= 10_000
			? `${(v / 1000).toFixed(1)} s`
			: v < 10
				? `${Number(v.toFixed(1))} ms`
				: `${Math.round(v)} ms`;
export const formatSignedMs = (v: number | null | undefined) =>
	v == null ? '—' : `${v > 0 ? '+' : ''}${formatMs(v)}`;

/** Higher scores are better; for latency and failures lower is better. */
export function deltaTone(delta: number | null | undefined, higherIsBetter: boolean) {
	if (delta == null || Math.abs(delta) < 1e-9) return 'neutral' as const;
	return delta > 0 === higherIsBetter ? ('good' as const) : ('bad' as const);
}

export function linearScale(d0: number, d1: number, r0: number, r1: number) {
	const span = d1 - d0 || 1;
	return (v: number) => r0 + ((v - d0) / span) * (r1 - r0);
}

/** "Nice" tick values from 0 to at least max. */
export function niceTicks(max: number, target = 5): number[] {
	if (!(max > 0)) return [0, 1];
	const raw = max / target;
	const mag = 10 ** Math.floor(Math.log10(raw));
	const step = [1, 2, 5, 10].map((m) => m * mag).find((s) => s >= raw) ?? raw;
	const out: number[] = [];
	for (let i = 0; i < 100; i++) {
		const v = Number((i * step).toPrecision(12));
		out.push(v);
		if (v >= max - 1e-9) break;
	}
	return out;
}

export type DumbbellRow = {
	receiptId: string;
	seriesKey: string;
	modelId: string;
	runId: string;
	baselineRunId: string;
	from: number;
	to: number;
	delta: number;
};

/** Previous and current score of the same model on one line per receipt. */
export function dumbbellRows(cmp: Comparison): DumbbellRow[] {
	const rows: DumbbellRow[] = [];
	for (const r of cmp.runs) {
		if (!r.baseline_run_id) continue;
		for (const model of r.run.model_ids) {
			for (const receipt of cmp.receipts) {
				const to = cellFor(receipt, r.run.id, model);
				const from = cellFor(receipt, r.baseline_run_id, model);
				if (to?.score == null || from?.score == null) continue;
				rows.push({
					receiptId: receipt.receipt_id,
					seriesKey: seriesKey(r.run.id, model),
					modelId: model,
					runId: r.run.id,
					baselineRunId: r.baseline_run_id,
					from: from.score,
					to: to.score,
					delta: to.score - from.score
				});
			}
		}
	}
	return rows;
}

const REASON_TEXT: Record<string, string> = {
	model_digest_changed: 'Model updated',
	dataset_changed: 'Different receipt inputs',
	prompt_changed: 'Prompt changed',
	prompt_variant_changed: 'Extraction mode changed',
	schema_changed: 'Validation schema changed',
	model_digest_unverified: 'Model identity unverified',
	scoring_changed: 'Scoring version changed',
	council_policy_changed: 'Council policy changed',
	run_incomplete: 'Run not finished',
	run_stopped: 'Run stopped',
	legacy_run: 'Run without stored results'
};
export const reasonTitle = (code: string) => REASON_TEXT[code] ?? code;

/** The default selection: the newest run and its parent chain (or the previous run). */
export function defaultSelection(
	runs: { id: string; parent_run_id: string | null }[],
	limit = 4
): string[] {
	if (runs.length === 0) return [];
	const byId = new Map(runs.map((r) => [r.id, r]));
	const chain: string[] = [];
	let cur: string | null = runs[0].id;
	while (cur && byId.has(cur) && !chain.includes(cur) && chain.length < limit) {
		chain.push(cur);
		cur = byId.get(cur)?.parent_run_id ?? null;
	}
	if (chain.length < 2 && runs.length > 1) chain.push(runs[1].id);
	// The oldest run is the baseline (compare treats the first id as baseline).
	return chain.reverse();
}

export type Candidate = {
	run_id: string;
	comparable: boolean;
	selectable: boolean;
	reasons: { code: string; message: string; run_ids: string[]; model_id?: string }[];
};
export type Issue = {
	model_id: string;
	receipt_id: string;
	status: string;
	attempts: number;
	retry_at: string | null;
	reason: string;
};

const FAILURE_TEXT: Record<FailureKind, string> = {
	timeout: 'Timed out',
	unreadable: 'Unreadable',
	invalid_response: 'Invalid response',
	context_too_small: 'Context too small',
	inputs_changed: 'Inputs changed',
	missing: 'Missing',
	error: 'Error'
};
const FAILURE_HELP: Record<FailureKind, string> = {
	timeout: 'The model did not finish within the run timeout.',
	unreadable: 'The model reported that the photo is not readable as a receipt.',
	invalid_response: 'The model kept answering with output that is not a valid receipt.',
	context_too_small:
		'The prompt and photo did not fit into the context window of the model server. Raise its context size (for example num_ctx or the server -c flag) or use a smaller photo.',
	inputs_changed: 'The photo, prompt or schema changed after the run was created.',
	missing: 'The model was unavailable after three checks. Remaining receipts were skipped.',
	error: 'The request failed.'
};
export const failureLabel = (kind: FailureKind | null | undefined) => FAILURE_TEXT[kind ?? 'error'];
export const failureHelp = (kind: FailureKind | null | undefined) => FAILURE_HELP[kind ?? 'error'];

/** Tooltip text for a run that cannot be selected next to the main run. */
export const candidateTooltip = (c: Candidate) =>
	c.reasons
		.map((r) => `${reasonTitle(r.code)}${r.model_id ? ` (${r.model_id})` : ''}: ${r.message}`)
		.join('\n');
/** Short visible hint next to a run in the picker. */
export const candidateHint = (c: Candidate) =>
	[...new Set(c.reasons.map((r) => reasonTitle(r.code)))].join(', ');

/** Selected runs in baseline-first order (oldest first). `runs` is newest first. */
export function orderForCompare(runs: { id: string }[], ids: string[]): string[] {
	const age = (id: string) => runs.findIndex((r) => r.id === id);
	return [...new Set(ids)].sort((a, b) => age(b) - age(a));
}

/** The recorded reason, with a readable text for the bare messages older versions stored. */
export function failureReason(cell: Pick<CompareCell, 'error' | 'error_kind'>): string {
	if (!cell.error) return 'No reason was recorded (run created by an older version).';
	if (cell.error === 'TimeoutError')
		return 'TimeoutError: the model did not finish within the run timeout.';
	return cell.error;
}

/** Shortens a long label in the middle so both its start and its end stay readable. */
export function truncateMiddle(text: string, max: number): string {
	if (text.length <= max) return text;
	const keep = max - 1;
	const head = Math.ceil(keep * 0.6);
	return `${text.slice(0, head)}…${text.slice(text.length - (keep - head))}`;
}

/** Width in px of a label column for the given (already truncated) labels. */
export function labelColumnWidth(labels: string[], charPx: number, min: number, max: number) {
	const longest = Math.max(0, ...labels.map((l) => l.length));
	return Math.min(max, Math.max(min, Math.ceil(longest * charPx) + 16));
}
