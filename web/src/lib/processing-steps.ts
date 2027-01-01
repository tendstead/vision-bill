import type { ProcessingStep } from '#lib/types.ts';

export interface StepChanges {
	base: ProcessingStep;
	before: string[];
	after: string[];
}

type Row = Record<string, unknown>;

/** Steps that hold a receipt list its rows; requests, replies and errors do not. */
function isReceipt(step: ProcessingStep): boolean {
	return Array.isArray(step.data.line_items);
}

/** Equal amounts must compare equal: the model writes 2.5, the database 2.50. */
function amount(value: unknown): string {
	return value === null || value === undefined ? '–' : String(Number(value));
}

const AMOUNTS = ['subtotal', 'discount_total', 'tax_total', 'tip', 'total'];

function lines(data: Row): string[] {
	const out: string[] = [];
	for (const [key, value] of Object.entries(data)) {
		if (Array.isArray(value)) continue;
		out.push(`${key}: ${AMOUNTS.includes(key) ? amount(value) : (value ?? '–')}`);
	}
	for (const item of data.line_items as Row[]) {
		const parts = [
			`${amount(item.quantity)} × ${item.description}`,
			`${amount(item.unit_price)} → ${amount(item.total_price)}`
		];
		if (Number(item.deposit)) parts.push(`deposit ${amount(item.deposit)}`);
		parts.push(String(item.spending_category));
		if (Array.isArray(item.tags) && item.tags.length) parts.push(item.tags.join(', '));
		out.push(parts.join(' | '));
	}
	for (const tax of (data.taxes ?? []) as Row[]) {
		out.push(`tax: ${tax.name} | ${amount(tax.rate)} | ${amount(tax.amount)}`);
	}
	return out;
}

/** Lines of `a` that `b` lacks; repeated lines count one by one. */
function missing(a: string[], b: string[]): string[] {
	const rest = [...b];
	return a.filter((line) => {
		const index = rest.indexOf(line);
		if (index >= 0) rest.splice(index, 1);
		return index < 0;
	});
}

/**
 * What a step changed in the receipt. An edit by the user is compared with the
 * receipt as first stored, so that the last one shows all corrections.
 */
export function stepChanges(steps: ProcessingStep[], index: number): StepChanges | null {
	const step = steps[index];
	if (!isReceipt(step) || step.name === 'parsed') return null;
	const base = steps
		.slice(0, index)
		.findLast((other) => (step.name === 'saved' ? other.name === 'stored' : isReceipt(other)));
	if (!base) return null;
	const [old, now] = [lines(base.data), lines(step.data)];
	return { base, before: missing(old, now), after: missing(now, old) };
}

/** The main text of a step (prompt, reply or error) and its remaining data. */
export function stepContent(step: ProcessingStep): { text: string; data: string } {
	const { prompt, text, error, ...rest } = step.data;
	return {
		text: String(prompt ?? text ?? error ?? ''),
		data: Object.keys(rest).length ? JSON.stringify(rest, null, 2) : ''
	};
}
