<script lang="ts">
	import {
		checksSomething,
		fieldApplies,
		SCORED_GROUPS,
		type ScoredGroup,
		type ScoringOptions
	} from '#lib/benchmark-scoring.ts';
	let {
		scoring = $bindable(),
		numbersOnly = false,
		includeClassification = true
	}: { scoring: ScoringOptions; numbersOnly?: boolean; includeClassification?: boolean } = $props();

	const run = $derived({ numbersOnly, includeClassification });
	const ignored = $derived(scoring.ignore ?? []);
	const available = (group: ScoredGroup) => group.fields.filter((f) => fieldApplies(group, f, run));
	const checkedCount = (group: ScoredGroup) =>
		available(group).filter((f) => !ignored.includes(f.name)).length;
	function check(names: string[], checked: boolean) {
		const rest = ignored.filter((name) => !names.includes(name));
		scoring = { ...scoring, ignore: checked ? rest : [...rest, ...names] };
	}
</script>

<fieldset class="rounded-xl border border-outline-variant p-4">
	<legend class="px-1 font-medium">Fields to check</legend>
	<p class="text-xs text-on-surface-variant">
		Only checked fields count towards the scores. Your saved receipts and what the model is asked
		for stay the same.
	</p>
	<div class="mt-3 grid gap-4 sm:grid-cols-2">
		{#each SCORED_GROUPS as group (group.title)}
			{const fields = $derived(available(group))}
			{const count = $derived(checkedCount(group))}
			<div role="group" aria-label={group.title}>
				<label class="flex items-center gap-2 text-sm font-medium">
					<input
						type="checkbox"
						checked={count > 0 && count === fields.length}
						indeterminate={count > 0 && count < fields.length}
						disabled={fields.length === 0}
						onchange={(e) =>
							check(
								fields.map((f) => f.name),
								e.currentTarget.checked
							)}
					/>
					{group.title}
				</label>
				<div class="mt-1 ml-6 space-y-1">
					{#each group.fields as field (field.name)}
						{const applies = $derived(fieldApplies(group, field, run))}
						<label class={['flex items-center gap-2 text-sm', { 'opacity-50': !applies }]}>
							<input
								type="checkbox"
								checked={applies && !ignored.includes(field.name)}
								disabled={!applies}
								onchange={(e) => check([field.name], e.currentTarget.checked)}
							/>
							{field.label}
						</label>
						{#if field.name === 'payment_method'}
							<label class="ml-6 flex items-center gap-2 text-sm">
								<input
									type="checkbox"
									checked={scoring.merge_card_payments === true}
									disabled={!applies || ignored.includes(field.name)}
									onchange={(e) =>
										(scoring = { ...scoring, merge_card_payments: e.currentTarget.checked })}
								/>
								Credit card and debit card count as the same
							</label>
						{/if}
					{/each}
					{#if group.title === 'Line items'}
						<label class="flex items-start gap-2 pt-1 text-sm">
							<input
								type="checkbox"
								class="mt-1"
								checked={scoring.merge_identical_rows === true}
								disabled={count === 0}
								onchange={(e) =>
									(scoring = { ...scoring, merge_identical_rows: e.currentTarget.checked })}
							/>
							Combined and separate identical rows count as the same
						</label>
					{/if}
				</div>
			</div>
		{/each}
	</div>
	{#if !checksSomething(scoring, run)}
		<p class="mt-3 text-sm text-error" role="alert">
			Select at least one field outside of categories and tags.
		</p>
	{/if}
</fieldset>
