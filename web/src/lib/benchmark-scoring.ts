/** What a benchmark run counts; the server stores it with the run and reruns keep it. */
export type ScoringOptions = { ignore?: string[]; merge_card_payments?: boolean };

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
	return scoring?.merge_card_payments
		? `${checked} Credit and debit card count as the same.`
		: checked;
}
