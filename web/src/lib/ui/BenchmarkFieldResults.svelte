<script lang="ts">
	import {
		fieldSections,
		fieldValue,
		isCorrect,
		isMistake,
		type FieldResult
	} from '$lib/benchmark-scoring';
	let { fields }: { fields: FieldResult[] } = $props();

	let onlyMistakes = $state(false);
	const sections = $derived(fieldSections(fields));
	const counted = $derived(fields.filter((f) => f.counted));
	const correct = $derived(counted.filter(isCorrect).length);

	const good = 'text-green-700 dark:text-green-400';
	const tone = (f: FieldResult) =>
		!f.counted ? 'text-on-surface-variant' : isCorrect(f) ? good : 'text-error';
	const word = (f: FieldResult) =>
		!f.counted
			? 'Not counted'
			: f.status === 'equivalent'
				? 'Correct, written differently'
				: f.status === 'correct'
					? 'Correct'
					: 'Wrong';
	const sign = (f: FieldResult) => (!f.counted ? '–' : isCorrect(f) ? '✓' : '✗');
	/** A category only counts when the model also read the name of its item. */
	const sameValue = (f: FieldResult) =>
		f.status === 'wrong' && fieldValue(f.field, f.expected) === fieldValue(f.field, f.actual);
</script>

<div class="mt-3 flex flex-wrap items-center gap-x-4 gap-y-2 text-sm">
	<p>
		<strong>{correct} of {counted.length}</strong> counted values correct{#if fields.length > counted.length}
			· {fields.length - counted.length} not counted{/if}
	</p>
	<label class="flex items-center gap-2">
		<input type="checkbox" bind:checked={onlyMistakes} />
		Show only mistakes
	</label>
</div>

{#each sections as section (section.title)}
	{@const single = section.fields
		.flatMap((f) => (section.single[f.name] ? [{ ...f, result: section.single[f.name] }] : []))
		.filter((f) => !onlyMistakes || isMistake(f.result))}
	{@const rows = section.rows.filter(
		(r) => !onlyMistakes || Object.values(r.cells).some(isMistake)
	)}
	{#if single.length || rows.length}
		<div class="mt-3 overflow-x-auto rounded-lg border border-outline-variant">
			<table class="w-full text-left text-sm">
				<caption class="bg-surface-container p-2 text-left font-medium">
					{section.title}
					<span class="font-normal text-on-surface-variant">
						{section.counted ? `${section.correct} of ${section.counted} correct` : 'Not counted'}
					</span>
				</caption>
				{#if rows.length}
					<thead class="text-xs text-on-surface-variant">
						<tr>
							{#each section.fields as field (field.name)}
								<th class="p-2" scope="col">{field.label}</th>
							{/each}
						</tr>
					</thead>
					<tbody>
						{#each rows as row (row.key)}
							{#if row.status}
								<tr class="border-t border-outline-variant">
									<td class="px-2 pt-2 text-xs font-medium" colspan={section.fields.length}>
										{row.status === 'missing'
											? 'Row on your receipt that the model did not read'
											: 'Row the model read that is not on your receipt'}
									</td>
								</tr>
							{/if}
							<tr class="align-top {row.status ? '' : 'border-t border-outline-variant'}">
								{#each section.fields as field (field.name)}
									{@const f = row.cells[field.name]}
									<td class="p-2">
										{#if f && row.status}
											<span class={tone(f)}
												>{fieldValue(
													f.field,
													row.status === 'missing' ? f.expected : f.actual
												)}</span
											>
										{:else if f}
											<span class={tone(f)} title={word(f)}>
												<span aria-hidden="true">{sign(f)}</span>
												<span class="sr-only">{word(f)}:</span>
												{fieldValue(f.field, f.actual)}
											</span>
											{#if sameValue(f)}
												<span class="block text-xs text-on-surface-variant">item name differs</span>
											{:else if !isCorrect(f)}
												<span class="block text-xs text-on-surface-variant"
													>saved: {fieldValue(f.field, f.expected)}</span
												>
											{/if}
										{/if}
									</td>
								{/each}
							</tr>
						{/each}
					</tbody>
				{:else}
					<thead class="text-xs text-on-surface-variant">
						<tr>
							<th class="p-2" scope="col">Field</th>
							<th class="p-2" scope="col">Your saved value</th>
							<th class="p-2" scope="col">Value from the run</th>
							<th class="p-2" scope="col">Result</th>
						</tr>
					</thead>
					<tbody>
						{#each single as field (field.name)}
							<tr class="border-t border-outline-variant align-top">
								<th class="p-2 font-medium" scope="row">{field.label}</th>
								<td class="p-2 break-words">{fieldValue(field.name, field.result.expected)}</td>
								<td class="p-2 break-words">{fieldValue(field.name, field.result.actual)}</td>
								<td class="p-2 {tone(field.result)}">
									<span aria-hidden="true">{sign(field.result)}</span>
									{word(field.result)}
								</td>
							</tr>
						{/each}
					</tbody>
				{/if}
			</table>
		</div>
	{/if}
{/each}
{#if onlyMistakes && !fields.some(isMistake)}
	<p class="mt-3 text-sm text-on-surface-variant">No mistakes in the counted fields.</p>
{/if}
