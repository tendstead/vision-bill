/** What a benchmark run counts; the server stores it with the run and reruns keep it. */
export type ScoringOptions = {
	ignore?: string[];
	merge_card_payments?: boolean;
	merge_identical_rows?: boolean;
};

/** What the form for a new benchmark starts with. */
export const NEW_BENCHMARK_SCORING: ScoringOptions = { merge_identical_rows: true };

export type ScoredField = { name: string; label: string; numbersOnly?: boolean };
export type ScoredGroup = { title: string; classification?: boolean; fields: ScoredField[] };

/** `numbersOnly` marks the fields that a numbers-only extraction contains. */
export const SCORED_GROUPS: ScoredGroup[] = [
	{
		title: 'Receipt details',
		fields: [
			{ name: 'merchant_name', label: 'Merchant', numbersOnly: true },
			{ name: 'merchant_address', label: 'Address' },
			{ name: 'receipt_number', label: 'Receipt number' },
			{ name: 'date', label: 'Date' },
			{ name: 'time', label: 'Time' },
			{ name: 'currency', label: 'Currency' },
			{ name: 'payment_method', label: 'Payment method' }
		]
	},
	{
		title: 'Totals',
		fields: [
			{ name: 'subtotal', label: 'Subtotal', numbersOnly: true },
			{ name: 'discount_total', label: 'Discount', numbersOnly: true },
			{ name: 'tax_total', label: 'Tax total', numbersOnly: true },
			{ name: 'tip', label: 'Tip', numbersOnly: true },
			{ name: 'total', label: 'Total', numbersOnly: true }
		]
	},
	{
		title: 'Line items',
		fields: [
			{ name: 'line_items.description', label: 'Description' },
			{ name: 'line_items.quantity', label: 'Quantity', numbersOnly: true },
			{ name: 'line_items.unit_price', label: 'Unit price', numbersOnly: true },
			{ name: 'line_items.total_price', label: 'Line total', numbersOnly: true },
			{ name: 'line_items.deposit', label: 'Deposit' }
		]
	},
	{
		title: 'Taxes',
		fields: [
			{ name: 'taxes.name', label: 'Tax name' },
			{ name: 'taxes.rate', label: 'Tax rate', numbersOnly: true },
			{ name: 'taxes.amount', label: 'Tax amount', numbersOnly: true }
		]
	},
	{
		title: 'Categories and tags',
		classification: true,
		fields: [
			{ name: 'category', label: 'Receipt category' },
			{ name: 'line_items.spending_category', label: 'Item categories' },
			{ name: 'line_items.tags', label: 'Item tags' }
		]
	}
];

/** Whether the run extracts the field at all. */
export const fieldApplies = (
	group: ScoredGroup,
	field: ScoredField,
	run: { numbersOnly: boolean; includeClassification: boolean }
) =>
	run.numbersOnly ? field.numbersOnly === true : !group.classification || run.includeClassification;

/** The server rejects a run that checks no extracted field; categories alone are not enough. */
export const checksSomething = (
	scoring: ScoringOptions,
	run: { numbersOnly: boolean; includeClassification: boolean }
) =>
	SCORED_GROUPS.some(
		(group) =>
			!group.classification &&
			group.fields.some((f) => fieldApplies(group, f, run) && !scoring.ignore?.includes(f.name))
	);

/** One sentence that tells which fields a run leaves out. */
export function scoringSummary(scoring: ScoringOptions | undefined): string {
	const parts = SCORED_GROUPS.flatMap((group) => {
		const ignored = group.fields.filter((f) => scoring?.ignore?.includes(f.name));
		return ignored.length === group.fields.length
			? [`all ${group.title.toLowerCase()}`]
			: ignored.map((f) => f.label.toLowerCase());
	});
	const checked = parts.length ? `Not checked: ${parts.join(', ')}.` : 'All fields checked.';
	return [
		checked,
		...(scoring?.merge_card_payments ? ['Credit and debit card count as the same.'] : []),
		...(scoring?.merge_identical_rows
			? ['Combined and separate identical rows count as the same.']
			: [])
	].join(' ');
}

/** Equal selections, whatever the order of their fields. */
export const sameScoring = (a: ScoringOptions = {}, b: ScoringOptions = {}) =>
	[...(a.ignore ?? [])].sort().join() === [...(b.ignore ?? [])].sort().join() &&
	(a.merge_card_payments ?? false) === (b.merge_card_payments ?? false) &&
	(a.merge_identical_rows ?? false) === (b.merge_identical_rows ?? false);

export type FieldStatus = 'correct' | 'equivalent' | 'wrong' | 'missing' | 'extra';
export type FieldResult = {
	path: string;
	field: string;
	expected: unknown;
	actual: unknown;
	status: FieldStatus;
	counted: boolean;
};
export type FieldRow = {
	key: string;
	status: FieldStatus | null;
	cells: Record<string, FieldResult>;
};
export type FieldSection = {
	title: string;
	correct: number;
	counted: number;
	/** Fields that occur once, or the columns of the rows. */
	fields: ScoredField[];
	single: Record<string, FieldResult>;
	rows: FieldRow[];
};

export const isCorrect = (f: FieldResult) => f.status === 'correct' || f.status === 'equivalent';
export const isMistake = (f: FieldResult) => f.counted && !isCorrect(f);

const RESULT_SECTIONS = ['Receipt details', 'Totals', 'Line items', 'Taxes'].map((title) => ({
	title,
	fields: SCORED_GROUPS.flatMap((g) => g.fields).filter(({ name }) =>
		title === 'Line items'
			? name.startsWith('line_items.')
			: title === 'Taxes'
				? name.startsWith('taxes.')
				: SCORED_GROUPS.find((g) => g.title === title)!.fields.some((f) => f.name === name) ||
					(title === 'Receipt details' && name === 'category')
	)
}));

/** Sorts the compared values of one receipt into sections, with one entry per printed row. */
export function fieldSections(results: FieldResult[]): FieldSection[] {
	return RESULT_SECTIONS.map(({ title, fields }) => {
		const own = results.filter((r) => fields.some((f) => f.name === r.field));
		const rows = new Map<string, FieldRow>();
		const single: Record<string, FieldResult> = {};
		for (const result of own) {
			const end = result.path.indexOf(']');
			if (end < 0) {
				single[result.field] = result;
				continue;
			}
			const key = result.path.slice(0, end + 1);
			const row = rows.get(key) ?? { key, status: null, cells: {} };
			row.cells[result.field] = result;
			if (result.status === 'missing' || result.status === 'extra') row.status = result.status;
			rows.set(key, row);
		}
		const counted = own.filter((r) => r.counted);
		return {
			title,
			correct: counted.filter(isCorrect).length,
			counted: counted.length,
			fields: fields.filter((f) => own.some((r) => r.field === f.name)),
			single,
			rows: [...rows.values()]
		};
	}).filter((section) => section.fields.length > 0);
}

const CODED_FIELDS = [
	'payment_method',
	'category',
	'line_items.spending_category',
	'line_items.tags'
];

export function fieldValue(field: string, value: unknown): string {
	if (value == null || value === '' || (Array.isArray(value) && value.length === 0)) return '—';
	const text = Array.isArray(value) ? value.join(', ') : String(value);
	return CODED_FIELDS.includes(field) ? text.replaceAll('_', ' ') : text;
}
