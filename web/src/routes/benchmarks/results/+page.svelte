<script lang="ts">
	import { accountFetch } from '#lib/api/account.ts';
	import { goto, replaceState } from '$app/navigation';
	import { resolve } from '$app/paths';
	import { onMount } from 'svelte';
	import { session } from '#lib/auth.ts';
	import ReceiptLink from '#lib/ui/ReceiptLink.svelte';
	import ReceiptPreview from '#lib/ui/ReceiptPreview.svelte';
	import BenchmarkResultDetails from '#lib/ui/BenchmarkResultDetails.svelte';
	import BenchmarkScoreLines from '#lib/ui/BenchmarkScoreLines.svelte';
	import BenchmarkSummaryBars from '#lib/ui/BenchmarkSummaryBars.svelte';
	import BenchmarkDumbbell from '#lib/ui/BenchmarkDumbbell.svelte';
	import BenchmarkLatencyStrip from '#lib/ui/BenchmarkLatencyStrip.svelte';
	import ConfirmDialog from '#lib/ui/ConfirmDialog.svelte';
	import BenchmarkEntries from '#lib/ui/BenchmarkEntries.svelte';
	import BenchmarkAddModel from '#lib/ui/BenchmarkAddModel.svelte';
	import type { IndividualResult } from '#lib/benchmark-experiments.ts';
	import BenchmarkScoringControls from '#lib/ui/BenchmarkScoringControls.svelte';
	import {
		checksSomething,
		sameScoring,
		scoringSummary,
		type ScoringOptions
	} from '#lib/benchmark-scoring.ts';
	import {
		benchmarkOptionLabel,
		buildSeries,
		candidateHint,
		candidateTooltip,
		cellFor,
		comparisonWithMetric,
		defaultOthersForBenchmark,
		deltaTone,
		failureHelp,
		failureLabel,
		failureReason,
		formatMs,
		formatPercent,
		formatPoints,
		formatSignedMs,
		groupBenchmarks,
		groupSeries,
		orderForCompare,
		reasonTitle,
		runName,
		shortId,
		truncateMiddle,
		type AddModelRequestBody,
		type Candidate,
		type CompareRunInfo,
		type Comparison,
		type Issue,
		type ScoreMetric
	} from '#lib/benchmark-compare.ts';

	type Run = CompareRunInfo & {
		scoring_version: string;
	};
	type Status = {
		run: Run;
		queued: number;
		running: number;
		retrying: number;
		waiting_for_model: number;
		terminal: number;
		issues: Issue[];
	};

	let runs = $state<Run[]>([]),
		main = $state<string | null>(null),
		others = $state<string[]>([]),
		candidates = $state<Record<string, Candidate>>({}),
		status = $state<Status | null>(null),
		comparison = $state<Comparison | null>(null),
		error = $state(''),
		loaded = $state(false);

	// Admin-only page: bounce non-admins home (mirrors the /settings guard).
	$effect(() => {
		if ($session !== 'loading' && $session !== null && !$session.is_admin) {
			void goto(resolve('/'));
		}
	});

	const tone = { good: 'text-green-700 dark:text-green-400', bad: 'text-error', neutral: '' };
	const scoreLabels: Record<ScoreMetric, string> = {
		overall: 'Overall correctness',
		numbers: 'Numbers-only accuracy',
		merchant: 'Merchant accuracy'
	};
	let preferredMetric = $state<ScoreMetric>('overall');
	const hasFocusedRun = $derived(
		comparison?.runs.some((r) => r.run.experiment?.options?.numbers_only === true) ?? false
	);
	const scoreMetric = $derived(
		hasFocusedRun && preferredMetric === 'overall' ? 'numbers' : preferredMetric
	);
	const metricComparison = $derived(
		comparison ? comparisonWithMetric(comparison, scoreMetric) : null
	);
	// A weak model next to a good one is normal, so only the best score counts.
	const bestScore = $derived(
		Math.max(
			...(metricComparison?.runs ?? []).flatMap((r) =>
				r.summaries.flatMap((summary) => summary.average_score ?? [])
			)
		)
	);
	const lowScores = $derived(Number.isFinite(bestScore) && bestScore < 0.9);
	const series = $derived(comparison ? buildSeries(comparison) : []);
	const modelGroups = $derived(groupSeries(series));
	const seriesByModel = $derived(modelGroups.flatMap(([, entries]) => entries));
	const comparedRunNames = $derived(
		new Map(comparison?.runs.map(({ run }) => [run.id, runName(run)]))
	);
	const selection = $derived(main ? orderForCompare(runs, [...others, main]) : []);
	const activeRun = $derived(runs.find((r) => r.id === main));
	const benchmarks = $derived(groupBenchmarks(runs));
	const activeBenchmark = $derived(
		benchmarks.find((group) => group.entries.some((entry) => entry.id === main))
	);
	const benchmarkEntries = $derived(activeBenchmark?.entries ?? []);
	const benchmarkEntriesOldestFirst = $derived([...benchmarkEntries].reverse());
	const isSameBenchmark = (run: Run) => run.benchmark_id === activeRun?.benchmark_id;
	const selectedRuns = $derived(
		selection
			.filter((id) => id !== main)
			.flatMap((id) => {
				const run = runs.find((item) => item.id === id);
				return run && !isSameBenchmark(run) ? [run] : [];
			})
	);
	let runSearch = $state('');
	const availableRuns = $derived(
		runs.filter((run) => {
			if (run.id === main || others.includes(run.id) || isSameBenchmark(run)) return false;
			const text = [runName(run), run.id, ...run.model_ids].join(' ').toLowerCase();
			return runSearch
				.trim()
				.toLowerCase()
				.split(/\s+/)
				.every((word) => text.includes(word));
		})
	);
	const failures = $derived(
		comparison
			? comparison.receipts.flatMap((receipt) =>
					receipt.cells
						.filter((c) => !c.success)
						.map((cell) => ({
							receiptId: receipt.receipt_id,
							cell,
							series: series.find((s) => s.runId === cell.run_id && s.modelId === cell.model_id)
						}))
				)
			: []
	);
	const receiptInfo = (id: string) => comparison?.receipts.find((r) => r.receipt_id === id);
	const fmt = (value: number | null | undefined, digits = 1) =>
		value == null ? '—' : value.toFixed(digits);

	// Another field selection for the finished runs shown here. The server scores them again from
	// their stored values; null keeps each run's own selection.
	let shownScoring = $state<ScoringOptions | null>(null),
		appliedScoring = $state<ScoringOptions | null>(null);
	const ownScoring = $derived(activeRun?.experiment?.options?.scoring ?? {});
	const extraction = $derived({
		numbersOnly: activeRun?.experiment?.options?.numbers_only === true,
		includeClassification: activeRun?.experiment?.options?.include_classification !== false
	});
	const scoringQuery = () =>
		appliedScoring ? `&scoring=${encodeURIComponent(JSON.stringify(appliedScoring))}` : '';
	function showScoring(next: ScoringOptions | null) {
		shownScoring = next && !sameScoring(next, ownScoring) ? next : null;
		if (shownScoring && !checksSomething(shownScoring, extraction)) return;
		appliedScoring = shownScoring;
		void reload();
		void loadDetails(detailsOffset);
	}

	async function getJson<T>(url: string, what: string): Promise<T> {
		const response = await accountFetch(url);
		if (!response.ok) {
			const body = (await response.json().catch(() => null)) as { detail?: unknown } | null;
			throw new Error(typeof body?.detail === 'string' ? body.detail : `Unable to load ${what}.`);
		}
		return (await response.json()) as T;
	}
	const maxComparisonRuns = 20;
	const maxOtherRuns = maxComparisonRuns - 1;
	let mounted = false;
	let mainVersion = 0,
		resultsVersion = 0,
		runListVersion = 0,
		loadingResults = false;
	let candidateSignature: string | null = null;
	let requestedOthers: string[] | null = null;
	const runsSignature = () =>
		runs.map((run) => `${run.id}:${run.status}`).join(',') + scoringQuery();

	function syncUrl() {
		const query = main ? `?run=${main}${others.length ? `&with=${others.join(',')}` : ''}` : '';
		if (query === window.location.search) return;
		// resolve() is applied to the route; only the query string is appended.
		replaceState(`${resolve('/benchmarks/results')}${query}`, {});
	}
	function setOthers(ids: string[]) {
		if (ids.join(',') === others.join(',')) return;
		others = ids;
		comparison = null;
		if (detailsRun && detailsRun !== main && !others.includes(detailsRun)) {
			selectDetailsRun(main);
		}
		syncUrl();
	}
	async function loadCandidates(id: string, signature: string, current: () => boolean) {
		const list = await getJson<Candidate[]>(
			`/api/v1/benchmarks/${id}/candidates?${scoringQuery().slice(1)}`,
			'comparable runs'
		);
		if (!current()) return;
		candidates = Object.fromEntries(list.map((candidate) => [candidate.run_id, candidate]));
		candidateSignature = signature;
		const valid = [...new Set(requestedOthers ?? others)]
			.filter((other) => {
				const run = runs.find((item) => item.id === other);
				// Only entries of other benchmarks need to be selectable.
				return run && other !== id && (isSameBenchmark(run) || candidates[other]?.selectable);
			})
			.slice(0, maxOtherRuns);
		requestedOthers = null;
		setOthers(valid);
	}
	async function loadStatus(id: string, current: () => boolean) {
		const next = await getJson<Status>(`/api/v1/benchmarks/${id}`, 'the benchmark run');
		if (current() && next.run.id === id) status = next;
	}
	async function loadComparison(id: string, current: () => boolean) {
		const signature = runsSignature();
		let candidateError: unknown;
		if (candidateSignature !== signature) {
			try {
				await loadCandidates(id, signature, current);
			} catch (cause) {
				candidateError = cause;
			}
		}
		if (!current()) return;
		const next = await getJson<Comparison>(
			`/api/v1/benchmarks/compare?runs=${selection.join(',')}${scoringQuery()}`,
			'the comparison'
		);
		if (!current()) return;
		comparison = next;
		// Keep the detailed output for the displayed run up to date as its tasks finish.
		const completed = next.runs
			.find((run) => run.run.id === detailsRun)
			?.summaries.reduce((sum, model) => sum + model.completed, 0);
		if (completed !== undefined && completed !== detailsCompleted && !loadingDetails) {
			detailsCompleted = completed;
			if (loadedDetails) void loadDetails(detailsOffset);
		}
		if (candidateError) throw candidateError;
	}
	async function reload() {
		if (!main) return;
		const version = ++resultsVersion;
		const current = () => mounted && version === resultsVersion;
		loadingResults = true;
		const outcomes = await Promise.allSettled([
			loadStatus(main, current),
			loadComparison(main, current)
		]);
		if (!current()) return;
		const failed = outcomes.find((outcome) => outcome.status === 'rejected');
		error = failed
			? failed.reason instanceof Error
				? failed.reason.message
				: 'Unable to load the results.'
			: '';
		loadingResults = false;
	}
	function chooseMain(id: string | null, compareWith?: string[]) {
		if (id !== null && !runs.some((run) => run.id === id)) return;
		mainVersion++;
		main = id;
		// Undefined means the benchmark default; an array is an explicit `with`.
		others =
			id && compareWith === undefined
				? defaultOthersForBenchmark(
						groupBenchmarks(runs).find((group) => group.entries.some((entry) => entry.id === id))
							?.entries ?? [],
						id
					)
				: [];
		candidates = {};
		candidateSignature = null;
		requestedOthers = compareWith ?? null;
		shownScoring = appliedScoring = null;
		status = null;
		comparison = null;
		error = '';
		rerunNotice = '';
		rerunError = '';
		changes = [];
		confirmation = null;
		controlError = '';
		selectDetailsRun(id);
		syncUrl();
		if (id) {
			void reload();
		} else {
			resultsVersion++;
			loadingResults = false;
		}
	}
	function chooseBenchmark(benchmarkId: string) {
		const group = groupBenchmarks(runs).find((item) => item.benchmarkId === benchmarkId);
		if (group) chooseMain(group.newest.id);
	}
	function toggle(id: string) {
		if (others.includes(id)) {
			setOthers(others.filter((other) => other !== id));
		} else if (id !== main && others.length < maxOtherRuns) {
			const run = runs.find((item) => item.id === id);
			if (!run || (!isSameBenchmark(run) && !candidates[id]?.selectable)) return;
			setOthers([...others, id]);
		} else {
			return;
		}
		void reload();
	}

	// In-depth results of one run.
	let detailsVersion = 0,
		detailsCompleted: number | undefined,
		loadedDetails = false;
	let details = $state<IndividualResult[]>([]),
		detailsOffset = $state(0),
		detailsRun = $state<string | null>(null),
		loadingDetails = $state(false),
		detailsError = $state('');
	function selectDetailsRun(id: string | null) {
		detailsVersion++;
		detailsRun = id;
		details = [];
		detailsOffset = 0;
		detailsCompleted = undefined;
		loadedDetails = false;
		loadingDetails = false;
		detailsError = '';
		if (id) void loadDetails(0);
	}
	async function loadDetails(offset = 0) {
		if (!detailsRun) return;
		const version = ++detailsVersion;
		const current = () => mounted && version === detailsVersion;
		loadingDetails = true;
		detailsError = '';
		try {
			const next = await getJson<IndividualResult[]>(
				`/api/v1/benchmarks/${detailsRun}/results?limit=50&offset=${offset}${scoringQuery()}`,
				'individual results'
			);
			if (!current()) return;
			details = next;
			detailsOffset = offset;
			loadedDetails = true;
		} catch (cause) {
			if (current()) {
				detailsError =
					cause instanceof Error ? cause.message : 'Unable to load individual results.';
			}
		} finally {
			if (current()) loadingDetails = false;
		}
	}

	// Add an entry to a benchmark with the same frozen inputs.
	type Change = { receipt_id: string; change: string; detail: string };
	let rerunning = $state(false),
		changes = $state<Change[]>([]),
		rerunNotice = $state(''),
		rerunError = $state('');
	async function submitRerun(
		sourceId: string,
		body: Partial<AddModelRequestBody>,
		preserveShown: string[],
		modelCount: number
	) {
		if (rerunning) return;
		const version = mainVersion;
		const current = () => mounted && version === mainVersion;
		rerunning = true;
		rerunNotice = '';
		rerunError = '';
		changes = [];
		try {
			const response = await accountFetch(`/api/v1/benchmarks/${sourceId}/rerun`, {
				method: 'POST',
				headers: { 'Content-Type': 'application/json' },
				body: JSON.stringify(body)
			});
			const result = (await response.json().catch(() => null)) as
				(Run & { changes?: Change[]; detail?: unknown }) | null;
			if (!response.ok || !result?.id) {
				throw new Error(typeof result?.detail === 'string' ? result.detail : 'Unable to rerun.');
			}
			if (!current()) return;
			// The POST returns the created run. An older list request must not replace it.
			const { changes: receiptChanges, ...run } = result;
			runListVersion++;
			runs = [run, ...runs.filter((other) => other.id !== run.id)];
			chooseMain(run.id, preserveShown);
			changes = receiptChanges ?? [];
			rerunNotice = `Queued ${modelCount} model(s).`;
		} catch (cause) {
			if (current()) rerunError = cause instanceof Error ? cause.message : 'Unable to rerun.';
		} finally {
			if (mounted) rerunning = false;
		}
	}
	async function addModels(body: AddModelRequestBody) {
		const id = main;
		if (!id || status?.run.id !== id || !status.run.experiment) return;
		await submitRerun(id, body, [...others, id], body.model_ids.length);
	}
	async function runAgain(id: string) {
		const source = runs.find((run) => run.id === id);
		if (!source?.experiment) return;
		await submitRerun(id, {}, [...others, main ?? '', id].filter(Boolean), source.model_ids.length);
	}

	type RunAction = 'pause' | 'resume' | 'stop' | 'delete';
	let confirmation = $state<{ action: 'stop' | 'delete'; id: string } | null>(null);
	let controlling = $state(false);
	let controlError = $state('');

	async function controlRun(id: string, action: RunAction) {
		if (controlling) return;
		controlling = true;
		controlError = '';
		const version = mainVersion;
		try {
			const response = await accountFetch(
				`/api/v1/benchmarks/${id}`,
				action === 'delete'
					? { method: 'DELETE' }
					: {
							method: 'PATCH',
							headers: { 'Content-Type': 'application/json' },
							body: JSON.stringify({ action })
						}
			);
			if (!response.ok) {
				const body = (await response.json().catch(() => null)) as { detail?: unknown } | null;
				throw new Error(
					typeof body?.detail === 'string' ? body.detail : `Unable to ${action} the entry.`
				);
			}
			const updated = action === 'delete' ? null : ((await response.json()) as Run);
			if (!mounted) return;
			confirmation = null;
			runListVersion++; // Ignore a list request started before the change.
			if (updated) {
				runs = runs.map((run) => (run.id === id ? updated : run));
				if (status?.run.id === id) status = { ...status, run: updated };
			} else {
				const deleted = runs.find((run) => run.id === id);
				runs = runs.filter((run) => run.id !== id);
				if (main === id) {
					const remaining = deleted
						? groupBenchmarks(runs).find((group) => group.benchmarkId === deleted.benchmark_id)
								?.newest
						: undefined;
					chooseMain(remaining?.id ?? groupBenchmarks(runs)[0]?.newest.id ?? null);
					return;
				}
				setOthers(others.filter((other) => other !== id));
			}
			void reload();
		} catch (cause) {
			if (mounted && version === mainVersion) {
				confirmation = null;
				controlError = cause instanceof Error ? cause.message : `Unable to ${action} the entry.`;
			}
		} finally {
			if (mounted) controlling = false;
		}
	}

	async function refreshRuns() {
		const version = ++runListVersion;
		const next = await getJson<Run[]>('/api/v1/benchmarks?limit=200', 'benchmark runs');
		if (!mounted || version !== runListVersion) return;
		const previousMain = runs.find((run) => run.id === main);
		runs = next;
		if (main && !runs.some((run) => run.id === main)) {
			const remaining = previousMain
				? groupBenchmarks(runs).find((group) => group.benchmarkId === previousMain.benchmark_id)
						?.newest
				: undefined;
			chooseMain(remaining?.id ?? groupBenchmarks(runs)[0]?.newest.id ?? null);
			return;
		}
		if (!main && runs.length) {
			const query = new URLSearchParams(window.location.search);
			const wanted = query.get('run')?.trim().toLowerCase();
			const start =
				runs.find((run) => run.id === wanted)?.id ?? groupBenchmarks(runs)[0]?.newest.id;
			const withParam = query.get('with');
			chooseMain(
				start ?? null,
				withParam === null ? undefined : withParam.split(',').map((id) => id.trim().toLowerCase())
			);
		}
	}
	onMount(() => {
		mounted = true;
		let polling = false;
		void refreshRuns()
			.catch((cause) => {
				if (mounted) {
					error = cause instanceof Error ? cause.message : 'Unable to load benchmark runs.';
				}
			})
			.finally(() => {
				if (mounted) loaded = true;
			});
		const timer = window.setInterval(async () => {
			if (!loaded || polling) return;
			polling = true;
			try {
				await refreshRuns();
				if (mounted && !loadingResults) void reload();
			} catch {
				/* keep the last values; the next tick retries */
			} finally {
				polling = false;
			}
		}, 3000);
		return () => {
			mounted = false;
			window.clearInterval(timer);
		};
	});

	const show = (value: unknown) =>
		value === null || value === undefined
			? '—'
			: typeof value === 'object'
				? JSON.stringify(value)
				: String(value);
	const delta = (runId: string, model: string) =>
		metricComparison?.runs
			.find((r) => r.run.id === runId)
			?.deltas.find((d) => d.model_id === model);
	const runDate = (run: Pick<CompareRunInfo, 'created_at'>) =>
		new Date(run.created_at).toLocaleString();
</script>

<svelte:head><title>Benchmarks · Vision Bill</title></svelte:head>
<section class="mx-auto max-w-6xl">
	<div class="flex flex-wrap items-start justify-between gap-3">
		<div>
			<h1 class="text-2xl font-semibold">Benchmarks</h1>
			<p class="mt-1 text-sm text-on-surface-variant">
				Local-model evaluation results; select further entries to compare.
			</p>
		</div>
		<a
			class="rounded-lg bg-error px-4 py-2.5 text-sm font-medium text-on-error"
			href={resolve('/benchmarks')}
		>
			Create benchmark
		</a>
	</div>
	{#if error}<p class="mt-4 text-sm text-error" role="alert">{error}</p>{/if}
	{#if loaded && runs.length === 0}<div
			class="mt-6 rounded-xl border border-dashed border-outline-variant p-8 text-center text-sm text-on-surface-variant"
		>
			No benchmarks yet.
		</div>{/if}

	{#if main}
		<div class="mt-6 rounded-xl border border-outline-variant p-4" data-testid="run-picker">
			<label class="block max-w-2xl text-sm font-medium">
				Benchmark
				<select
					class="mt-1 block w-full rounded-lg border border-outline-variant bg-surface p-2"
					value={activeBenchmark?.benchmarkId ?? ''}
					onchange={(event) => chooseBenchmark(event.currentTarget.value)}
				>
					{#each benchmarks as group (group.benchmarkId)}<option value={group.benchmarkId}>
							{benchmarkOptionLabel(group)}
						</option>{/each}
				</select>
			</label>
			{#if activeRun}
				<p class="mt-2 text-xs text-on-surface-variant">{activeRun.model_ids.join(', ')}</p>
			{/if}
			{#if benchmarkEntriesOldestFirst.length}
				<div class="mt-4">
					<BenchmarkEntries
						entries={benchmarkEntriesOldestFirst}
						activeId={main}
						shownIds={others}
						{candidates}
						maxShown={maxComparisonRuns}
						{rerunning}
						onToggle={toggle}
						onActivate={(id) => chooseMain(id, main ? [...others, main] : others)}
						onRunAgain={runAgain}
					/>
				</div>
			{/if}
			{#snippet comparisonRun(run: Run, selected: boolean)}
				{const c = $derived(candidates[run.id])}
				{const blocked = $derived(!c?.selectable)}
				{const disabled = $derived(!selected && (blocked || others.length === maxOtherRuns))}
				{const differentModels = $derived(
					run.model_ids.length !== activeRun?.model_ids.length ||
						run.model_ids.some((model) => !activeRun?.model_ids.includes(model))
				)}
				<label
					class="flex items-start gap-2 text-sm {disabled ? 'opacity-60' : ''}"
					title={c && c.reasons.length ? candidateTooltip(c) : ''}
					data-blocked={blocked}
				>
					<input type="checkbox" {disabled} checked={selected} onchange={() => toggle(run.id)} />
					<span>
						<span class="font-medium">{runName(run)}</span>
						<span class="text-on-surface-variant">
							· {runDate(run)} · {run.receipt_ids.length} receipts
							{#if run.id === comparison?.baseline_run_id}
								· Baseline{/if}
							{#if differentModels}
								· {run.model_ids.join(', ')}{/if}
						</span>
						{#if c?.reasons.length}
							<span class="ml-1 text-xs {blocked ? 'text-error' : 'text-on-surface-variant'}">
								{candidateHint(c)}
							</span>
						{/if}
					</span>
				</label>
			{/snippet}
			{#if selectedRuns.length}
				<fieldset class="mt-4 space-y-1">
					<legend class="text-sm font-medium">Comparing with</legend>
					{#each selectedRuns as run (run.id)}
						{@render comparisonRun(run, true)}
					{/each}
				</fieldset>
			{/if}
			{#if availableRuns.length || selectedRuns.length}
				<details class="mt-4">
					<summary class="cursor-pointer text-sm font-medium">
						Compare with another benchmark
					</summary>
					<label class="mt-2 block max-w-sm text-sm">
						<span class="sr-only">Search runs</span>
						<input
							type="search"
							class="w-full rounded-lg border border-outline-variant bg-surface p-2"
							placeholder="Search by model or run"
							bind:value={runSearch}
						/>
					</label>
					<p class="mt-2 text-xs text-on-surface-variant">
						Up to {maxComparisonRuns} entries, including the active entry.
						{#if others.length === maxOtherRuns}
							Deselect an entry to add another.{/if}
					</p>
					<div class="mt-2 max-h-56 space-y-1 overflow-y-auto">
						{#each availableRuns as run (run.id)}
							{@render comparisonRun(run, false)}
						{:else}
							<p class="text-sm text-on-surface-variant">No matching entries to add.</p>
						{/each}
					</div>
				</details>
			{/if}
		</div>
	{/if}

	{#if status}
		{const numbersOnly = $derived(status.run.experiment?.options?.numbers_only === true)}
		{const run = $derived(status.run)}
		{const active = $derived(run.status === 'queued' || run.status === 'running')}
		<div class="mt-4 flex flex-wrap gap-2" role="group" aria-label="Benchmark controls">
			{#if active || run.status === 'paused'}
				<button
					type="button"
					class="rounded-lg border border-outline-variant px-3 py-2 text-sm disabled:opacity-50"
					disabled={controlling}
					onclick={() => controlRun(run.id, active ? 'pause' : 'resume')}
				>
					{active ? 'Pause entry' : 'Resume entry'}
				</button>
				<button
					type="button"
					class="rounded-lg border border-outline-variant px-3 py-2 text-sm disabled:opacity-50"
					disabled={controlling}
					onclick={() => (confirmation = { action: 'stop', id: run.id })}
				>
					Stop entry
				</button>
			{/if}
			<button
				type="button"
				class="rounded-lg border border-outline-variant px-3 py-2 text-sm text-error disabled:opacity-50"
				disabled={controlling}
				onclick={() => (confirmation = { action: 'delete', id: run.id })}
			>
				Delete entry
			</button>
		</div>
		{#if controlError}<p class="mt-2 text-sm text-error" role="alert">{controlError}</p>{/if}
		<div class="mt-4 rounded-xl bg-surface-container p-4 text-sm">
			<p>
				Scoring version: {status.run.scoring_version}. {status.run.experiment
					? numbersOnly
						? 'Numbers-only extraction.'
						: 'Standard extraction.'
					: 'Historical scoring; no stored individual outputs.'}
				{#if status.run.experiment}{scoringSummary(status.run.experiment.options?.scoring)}{/if}
			</p>
			<div class="mt-3">
				<BenchmarkAddModel
					entries={benchmarkEntries}
					activeId={run.id}
					{numbersOnly}
					canExtend={!!status.run.experiment}
					{appliedScoring}
					onSubmit={addModels}
				/>
				<a
					class="mt-3 inline-block text-sm underline"
					href={resolve('/benchmarks')}
					onclick={(event) => {
						event.preventDefault();
						if (!status || status.run.id !== main) return;
						window.sessionStorage.setItem(
							'benchmark-reuse-receipts',
							status.run.receipt_ids.join(',')
						);
						window.sessionStorage.setItem(
							'benchmark-reuse-scoring',
							JSON.stringify(appliedScoring ?? ownScoring)
						);
						void goto(resolve('/benchmarks'));
					}}
				>
					Reuse these receipts and checked fields
				</a>
			</div>
			{#if rerunNotice}<p class="mt-2 text-xs" role="status">{rerunNotice}</p>{/if}
			{#if rerunError}<p class="mt-2 text-xs text-error" role="alert">{rerunError}</p>{/if}
			{#if changes.length}<div class="mt-2 text-xs" data-testid="rerun-changes">
					<p class="font-medium">
						Receipts changed since the original entry (the frozen values are still used):
					</p>
					<ul class="list-disc pl-5">
						{#each changes as c, i (`${c.receipt_id}:${c.change}:${i}`)}<li>
								<ReceiptLink
									receiptId={c.receipt_id}
									imageId={receiptInfo(c.receipt_id)?.image_id ?? null}
									exists={receiptInfo(c.receipt_id)?.exists ?? true}
								/>
								— {c.change.replaceAll('_', ' ')}: {c.detail}
							</li>{/each}
					</ul>
				</div>{/if}
			{#if status.run.experiment}<details class="mt-2">
					<summary class="cursor-pointer">Entry settings</summary>
					<pre class="mt-2 overflow-x-auto whitespace-pre-wrap text-xs">{JSON.stringify(
							status.run.experiment,
							null,
							2
						)}</pre>
				</details>{/if}
		</div>
		<div class="mt-5 grid gap-3 sm:grid-cols-2 lg:grid-cols-5">
			<div class="rounded-xl bg-surface-container p-4">
				<p class="text-xs text-on-surface-variant">Completed</p>
				<p class="text-xl font-semibold">
					{status.terminal} / {status.run.receipt_ids.length * status.run.model_ids.length}
				</p>
			</div>
			<div class="rounded-xl bg-surface-container p-4">
				<p class="text-xs text-on-surface-variant">Queued</p>
				<p class="text-xl font-semibold">{status.queued}</p>
			</div>
			<div class="rounded-xl bg-surface-container p-4">
				<p class="text-xs text-on-surface-variant">Running</p>
				<p class="text-xl font-semibold">{status.running}</p>
			</div>
			<div class="rounded-xl bg-surface-container p-4">
				<p class="text-xs text-on-surface-variant">Retrying</p>
				<p class="text-xl font-semibold">{status.retrying}</p>
			</div>
			<div class="rounded-xl bg-surface-container p-4">
				<p class="text-xs text-on-surface-variant">Waiting</p>
				<p class="text-xl font-semibold">{status.waiting_for_model}</p>
			</div>
		</div>
		{#if status.issues.length}
			<div
				class="mt-4 rounded-xl border border-amber-600 bg-amber-50 p-4 text-sm text-amber-950 dark:bg-amber-950 dark:text-amber-100"
				data-testid="run-issues"
			>
				<p class="font-medium">Not finished yet — and why</p>
				<ul class="mt-1 list-disc space-y-1 pl-5">
					{#each status.issues as issue (`${issue.model_id}:${issue.receipt_id}`)}
						<li>
							<strong>{issue.model_id}</strong> ·
							<ReceiptLink
								receiptId={issue.receipt_id}
								imageId={receiptInfo(issue.receipt_id)?.image_id ?? null}
								exists={receiptInfo(issue.receipt_id)?.exists ?? true}
							/>
							· {issue.status.replaceAll('_', ' ')}, {issue.attempts} attempt(s){issue.retry_at
								? `, next try ${new Date(issue.retry_at).toLocaleTimeString()}`
								: ''}: {issue.reason}
						</li>
					{/each}
				</ul>
			</div>
		{/if}
	{/if}

	{#if comparison && metricComparison}
		{#if lowScores}
			<p
				class="mt-5 rounded-lg bg-warning-container p-3 text-sm text-on-warning-container"
				role="status"
			>
				The best result here is only {formatPercent(bestScore)}. Some settings may improve this.
				<a class="font-medium underline" href={resolve('/help')}>See tips</a>
			</p>
		{/if}
		{#if activeRun?.experiment}
			{const liveSummaries = $derived(
				metricComparison.runs.flatMap((r) =>
					r.summaries.map((summary) => ({ run: r.run, summary }))
				)
			)}
			<details class="mt-5 rounded-xl border border-outline-variant p-4" data-testid="live-scoring">
				<summary class="cursor-pointer text-sm font-medium">Try other fields to check</summary>
				<p class="mt-2 text-sm text-on-surface-variant">
					The scores on this page follow your selection right away, without running the model again.
					The finished entries keep their own fields; a new entry uses the ones selected here.
				</p>
				<div
					class="sticky top-0 z-10 mt-3 flex flex-wrap items-center gap-x-4 gap-y-1 rounded-lg bg-surface-container p-3 text-sm"
					aria-live="polite"
				>
					<span>{scoreLabels[scoreMetric]}:</span>
					{#each liveSummaries as { run: liveRun, summary } (liveRun.id + summary.model_id)}
						{const duplicate = $derived(
							liveSummaries.filter((item) => item.summary.model_id === summary.model_id).length > 1
						)}
						<span>
							{#if liveSummaries.length > 1}{summary.model_id}{#if duplicate}
									· {liveRun.label ?? runDate(liveRun)}{/if}{/if}
							<strong>{formatPercent(summary.average_score)}</strong>
						</span>
					{/each}
					{#if shownScoring}
						<button class="underline" type="button" onclick={() => showScoring(null)}>
							Back to the entry's own fields
						</button>
					{/if}
				</div>
				<div class="mt-3">
					<BenchmarkScoringControls
						bind:scoring={() => shownScoring ?? ownScoring, showScoring}
						numbersOnly={extraction.numbersOnly}
						includeClassification={extraction.includeClassification}
					/>
				</div>
			</details>
		{/if}
		{#if comparison.runs.length > 1}
			<div
				class="mt-5 rounded-xl border p-4 text-sm {comparison.comparable.comparable
					? 'border-green-700 bg-green-50 text-green-950 dark:bg-green-950 dark:text-green-100'
					: 'border-amber-600 bg-amber-50 text-amber-950 dark:bg-amber-950 dark:text-amber-100'}"
				data-testid="comparability"
			>
				{#if comparison.comparable.comparable}
					<p class="font-medium">Directly comparable</p>
					<p class="mt-1">
						Same receipt inputs, model digests, prompt and schema, scoring version and council
						policy.
					</p>
				{:else}
					<p class="font-medium">Not directly comparable</p>
					<ul class="mt-1 list-disc space-y-1 pl-5">
						{#each comparison.comparable.reasons as reason (`${reason.code}:${reason.model_id ?? ''}`)}
							<li>
								<strong>{reasonTitle(reason.code)}</strong>{reason.model_id
									? ` (${reason.model_id})`
									: ''}: {reason.message}. Runs: {reason.run_ids
									.map((id) => `#${shortId(id)}`)
									.join(', ')}
							</li>
						{/each}
					</ul>
				{/if}
			</div>
		{/if}

		{#if comparison.varied.length}
			<div class="mt-4 overflow-x-auto rounded-xl border border-outline-variant">
				<table class="w-full text-left text-sm" data-testid="varied-settings">
					<caption class="bg-surface-container p-2 text-left text-xs text-on-surface-variant">
						Settings that differ between the runs
					</caption>
					<thead class="text-xs text-on-surface-variant">
						<tr>
							<th class="p-2">Setting</th>{#each comparison.runs as r (r.run.id)}<th class="p-2">
									{runName(r.run)}
								</th>{/each}
						</tr>
					</thead>
					<tbody>
						{#each comparison.varied as v (v.field)}
							<tr class="border-t border-outline-variant">
								<td class="p-2 font-medium">{v.field}</td>{#each comparison.runs as r (r.run.id)}<td
										class="p-2 font-mono text-xs"
									>
										{show(v.values[r.run.id])}
									</td>{/each}
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}

		<div class="mt-5">
			<label class="text-sm font-medium">
				Score to compare
				<select
					class="ml-1 rounded-lg border border-outline-variant bg-surface p-2"
					value={scoreMetric}
					onchange={(event) => (preferredMetric = event.currentTarget.value as ScoreMetric)}
				>
					{#if !hasFocusedRun}<option value="overall">{scoreLabels.overall}</option>{/if}
					<option value="numbers">{scoreLabels.numbers}</option>
					<option value="merchant">{scoreLabels.merchant}</option>
				</select>
			</label>
			{#if scoreMetric !== 'overall'}
				<p class="mt-1 text-xs text-on-surface-variant">
					{scoreMetric === 'numbers'
						? 'Scores amounts, tax rates, and line-item quantities and prices.'
						: 'Scores the extracted merchant name.'}
					Averages use successful results with a recorded score.
				</p>
			{/if}
		</div>

		<div class="mt-5 overflow-x-auto rounded-xl border border-outline-variant">
			<table class="w-full text-left text-sm" data-testid="summary-table">
				<caption class="bg-surface-container p-2 text-left text-xs text-on-surface-variant">
					Totals{comparison.runs.length > 1
						? '; differences are against the baseline run (score in percentage points)'
						: ''}
				</caption>
				<thead class="text-xs text-on-surface-variant">
					<tr>
						<th class="p-2">Run</th><th class="p-2">Digest</th><th class="p-2">
							{scoreLabels[scoreMetric]}
						</th>{#if comparison.runs.length > 1}<th class="p-2">Δ</th>{/if}<th class="p-2">
							Confidence
						</th><th class="p-2">Latency</th>{#if comparison.runs.length > 1}<th class="p-2">
								Δ
							</th>{/if}<th class="p-2">Success / failed</th>{#if comparison.runs.length > 1}<th
								class="p-2"
							>
								Δ
							</th>{/if}<th class="p-2">Council</th>
					</tr>
				</thead>
				{#each modelGroups as [model, modelSeries] (model)}
					<tbody>
						<tr class="bg-surface-container">
							<th scope="rowgroup" colspan={comparison.runs.length > 1 ? 10 : 7} class="p-2">
								{model}
							</th>
						</tr>
						{#each modelSeries as s (s.key)}
							{const run = $derived(metricComparison.runs.find((r) => r.run.id === s.runId))}
							{const sum = $derived(run?.summaries.find((m) => m.model_id === s.modelId))}
							{const d = $derived(delta(s.runId, s.modelId))}
							<tr class="border-t border-outline-variant">
								<th scope="row" class="p-2 font-medium">
									{run ? runName(run.run) : s.label}
									{#if s.runId === comparison.baseline_run_id && comparison.runs.length > 1}
										<span class="ml-1 text-xs font-normal text-on-surface-variant">Baseline</span>
									{/if}
									{#if run}
										<span class="block text-xs font-normal text-on-surface-variant">
											{runDate(run.run)}
										</span>
									{/if}
								</th>
								<td class="p-2 font-mono text-xs">
									{run?.model_digests[s.modelId]?.slice(0, 12) ?? '—'}
								</td>
								<td class="p-2">{formatPercent(sum?.average_score)}</td>
								{#if comparison.runs.length > 1}<td
										class="p-2 {tone[deltaTone(d?.average_score, true)]}"
									>
										{formatPoints(d?.average_score)}
									</td>{/if}
								<td class="p-2">
									{sum?.average_confidence == null ? '—' : `${fmt(sum.average_confidence)}%`}
								</td>
								<td class="p-2">{formatMs(sum?.average_latency_ms)}</td>
								{#if comparison.runs.length > 1}<td
										class="p-2 {tone[deltaTone(d?.average_latency_ms, false)]}"
									>
										{formatSignedMs(d?.average_latency_ms)}
									</td>{/if}
								<td class="p-2">
									{sum ? `${sum.succeeded} / ${sum.failed}` : '—'}
									{#if sum?.missing}
										<span
											class="block text-xs text-on-surface-variant"
											title={failureHelp('missing')}
										>
											Missing ({sum.missing})
										</span>
									{/if}
								</td>
								{#if comparison.runs.length > 1}<td class="p-2 {tone[deltaTone(d?.failed, false)]}">
										{d?.failed == null ? '—' : d.failed > 0 ? `+${d.failed}` : d.failed}
									</td>{/if}
								<td class="p-2">{sum?.council_findings ?? 0} findings</td>
							</tr>
						{/each}
					</tbody>
				{/each}
			</table>
		</div>

		{#if comparison.receipts.some((r) => r.cells.length)}
			<div class="mt-5 space-y-5">
				<BenchmarkScoreLines comparison={metricComparison} {series} />
				<BenchmarkSummaryBars comparison={metricComparison} {series} />
				{#if comparison.runs.length > 1}<BenchmarkDumbbell
						comparison={metricComparison}
						{series}
					/>{/if}
				<BenchmarkLatencyStrip {comparison} {series} />
			</div>
		{:else}
			<p class="mt-5 text-sm text-on-surface-variant">No stored results yet to chart.</p>
		{/if}

		{#if failures.length}
			<div class="mt-6 overflow-x-auto rounded-xl border border-outline-variant">
				<table class="w-full text-left text-sm" data-testid="failure-table">
					<caption class="bg-surface-container p-2 text-left text-xs text-on-surface-variant">
						Failed and skipped tasks
					</caption>
					<thead class="text-xs text-on-surface-variant">
						<tr>
							<th class="p-2">Receipt</th><th class="p-2">Model / run</th><th class="p-2">
								Kind
							</th><th class="p-2">Reason</th><th class="p-2">Time</th><th class="p-2">Attempts</th>
						</tr>
					</thead>
					<tbody>
						{#each failures as f (`${f.cell.run_id}:${f.cell.model_id}:${f.receiptId}`)}
							<tr class="border-t border-outline-variant align-top">
								<td class="p-2">
									<ReceiptLink
										receiptId={f.receiptId}
										imageId={receiptInfo(f.receiptId)?.image_id ?? null}
										exists={receiptInfo(f.receiptId)?.exists ?? true}
									/>
								</td>
								<td class="p-2">{f.series?.label ?? f.cell.model_id}</td>
								<td class="p-2" title={failureHelp(f.cell.error_kind)}>
									<span
										class="whitespace-nowrap rounded bg-surface-container px-1.5 py-0.5 text-xs text-error"
									>
										{failureLabel(f.cell.error_kind)}
									</span>
								</td>
								<td class="p-2 text-xs">{failureReason(f.cell)}</td>
								<td class="whitespace-nowrap p-2">{formatMs(f.cell.latency_ms)}</td>
								<td class="p-2">{f.cell.attempts}</td>
							</tr>
						{/each}
					</tbody>
				</table>
			</div>
		{/if}

		<div class="mt-6 overflow-x-auto rounded-xl border border-outline-variant">
			<table class="w-full text-left text-sm" data-testid="receipt-table">
				<caption class="bg-surface-container p-2 text-left text-xs text-on-surface-variant">
					{scoreLabels[scoreMetric]} per receipt
				</caption>
				<colgroup span="1"></colgroup>
				{#each modelGroups as [model, entries] (model)}
					<colgroup span={entries.length}></colgroup>
				{/each}
				<thead class="text-xs text-on-surface-variant">
					<tr>
						<th class="p-2" rowspan="2" scope="col">Receipt</th>
						{#each modelGroups as [model, entries] (model)}
							<th class="max-w-40 break-words p-2" colspan={entries.length} scope="colgroup">
								{model}
							</th>
						{/each}
					</tr>
					<tr>
						{#each seriesByModel as s (s.key)}
							<th class="max-w-40 break-words p-2 font-normal" scope="col" title={s.label}>
								{truncateMiddle(comparedRunNames.get(s.runId) ?? s.label, 36)}
							</th>
						{/each}
					</tr>
				</thead>
				<tbody>
					{#each metricComparison.receipts as receipt, index (receipt.receipt_id)}
						<tr class="border-t border-outline-variant">
							<td class="p-2 whitespace-nowrap">
								<span class="mr-2 text-xs text-on-surface-variant tabular-nums">{index + 1}.</span>
								<ReceiptLink
									receiptId={receipt.receipt_id}
									imageId={receiptInfo(receipt.receipt_id)?.image_id ?? null}
									exists={receiptInfo(receipt.receipt_id)?.exists ?? true}
								/>
							</td>
							{#each seriesByModel as s (s.key)}
								{const cell = $derived(cellFor(receipt, s.runId, s.modelId))}
								<td class="p-2">
									{#if !cell}—{:else if !cell.success}<span
											class="text-error"
											title={failureReason(cell)}
										>
											{failureLabel(cell.error_kind).toLowerCase()}
										</span>{:else}{formatPercent(
											cell.score
										)}{#if cell.score_delta != null && Math.abs(cell.score_delta) > 1e-9}
											<span class="ml-1 text-xs {tone[deltaTone(cell.score_delta, true)]}">
												{formatPoints(cell.score_delta)}
											</span>{/if}{/if}
								</td>
							{/each}
						</tr>
					{/each}
				</tbody>
			</table>
		</div>

		{#if comparison.runs.some((r) => r.run.model_ids.length)}
			<div class="mt-8" data-testid="run-details">
				<h2 class="text-lg font-semibold">Entry details</h2>
				<div class="mt-2 flex flex-wrap items-center gap-3">
					{#if selection.length > 1}
						<label class="text-sm">
							Entry
							<select
								class="ml-1 rounded-lg border border-outline-variant bg-surface p-1.5"
								value={detailsRun}
								onchange={(event) => selectDetailsRun(event.currentTarget.value)}
							>
								{#each comparison.runs as r (r.run.id)}<option value={r.run.id}>
										{runName(r.run)}
									</option>{/each}
							</select>
						</label>
					{/if}
					<button
						class="rounded-lg border border-outline-variant px-3 py-2 text-sm"
						disabled={loadingDetails}
						onclick={() => loadDetails(detailsOffset)}
					>
						Load individual results
					</button>
					<button
						class="text-sm underline"
						disabled={loadingDetails || detailsOffset === 0}
						onclick={() => loadDetails(Math.max(0, detailsOffset - 50))}
					>
						Previous 50
					</button>
					<button
						class="text-sm underline"
						disabled={loadingDetails || details.length < 50}
						onclick={() => loadDetails(detailsOffset + 50)}
					>
						Next 50
					</button>
				</div>
				{#if detailsError}<p class="mt-2 text-sm text-error" role="alert">{detailsError}</p>{/if}
				<BenchmarkResultDetails results={details} />
			</div>
		{/if}
	{/if}
</section>

{#if confirmation}
	{const pending = $derived(confirmation)}
	{const deleting = $derived(pending.action === 'delete')}
	<ConfirmDialog
		open
		title={deleting ? 'Delete entry?' : 'Stop entry?'}
		body={deleting
			? 'This permanently deletes the entry and its results and stops any work in progress.'
			: 'This ends the entry and keeps the results it has already recorded.'}
		confirmLabel={deleting ? 'Delete entry' : 'Stop entry'}
		busy={controlling}
		onConfirm={() => controlRun(pending.id, pending.action)}
		onCancel={() => (confirmation = null)}
	/>
{/if}
<ReceiptPreview />
