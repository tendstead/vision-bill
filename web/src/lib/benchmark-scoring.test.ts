import { describe, expect, it } from 'vitest';
import { checksSomething, sameScoring, SCORED_GROUPS, scoringSummary } from './benchmark-scoring';

const standard = { numbersOnly: false, includeClassification: true };
const names = (title: string) =>
	SCORED_GROUPS.find((g) => g.title === title)!.fields.map((f) => f.name);

describe('benchmark scoring selection', () => {
	it('describes which fields a run leaves out', () => {
		expect(scoringSummary(undefined)).toBe('All fields checked.');
		expect(scoringSummary({ ignore: ['payment_method', ...names('Line items')] })).toBe(
			'Not checked: payment method, all line items.'
		);
		expect(scoringSummary({ merge_card_payments: true })).toBe(
			'All fields checked. Credit and debit card count as the same.'
		);
		expect(scoringSummary({ merge_identical_rows: true })).toBe(
			'All fields checked. Combined and separate identical rows count as the same.'
		);
	});
	it('compares selections without regard to their order', () => {
		expect(sameScoring({ ignore: ['tip', 'total'] }, { ignore: ['total', 'tip'] })).toBe(true);
		expect(sameScoring(undefined, { ignore: [], merge_card_payments: false })).toBe(true);
		expect(sameScoring({}, { merge_card_payments: true })).toBe(false);
		expect(sameScoring({}, { merge_identical_rows: true })).toBe(false);
	});
	it('needs at least one field that the run extracts', () => {
		const extracted = SCORED_GROUPS.filter((g) => !g.classification).flatMap((g) => g.fields);
		expect(checksSomething({}, standard)).toBe(true);
		expect(checksSomething({ ignore: extracted.map((f) => f.name) }, standard)).toBe(false);
		const numbers = extracted.filter((f) => f.numbersOnly).map((f) => f.name);
		expect(checksSomething({ ignore: numbers }, standard)).toBe(true);
		expect(checksSomething({ ignore: numbers }, { ...standard, numbersOnly: true })).toBe(false);
	});
});
