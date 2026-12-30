import { round } from './receipt-financial-review';
import { isPlainDecimal, isSignedDecimal, toScaled } from './ui/money';

function fixed(int: bigint, digits: number): string {
	const text = (int < 0n ? -int : int).toString().padStart(digits + 1, '0');
	const split = text.length - digits;
	return (int < 0n ? '-' : '') + text.slice(0, split) + (digits ? `.${text.slice(split)}` : '');
}

/** Quantity times price, rounded to cents; null while an input is incomplete. */
export function lineTotal(quantity: string, price: string): string | null {
	if (!isPlainDecimal(quantity) || !isSignedDecimal(price)) return null;
	const q = toScaled(quantity);
	const p = toScaled(price);
	return fixed(round({ int: q.int * p.int, digits: q.digits + p.digits }, 2), 2);
}

/** The share of one unit in the deposit of a row, with two to four decimals. */
export function depositPerUnit(deposit: string, quantity: string): string | null {
	if (!isPlainDecimal(deposit) || !isPlainDecimal(quantity)) return null;
	const d = toScaled(deposit);
	const q = toScaled(quantity);
	if (q.int === 0n) return null;
	const numerator = d.int * 10n ** BigInt(q.digits + 4);
	const denominator = q.int * 10n ** BigInt(d.digits);
	return fixed((numerator + denominator / 2n) / denominator, 4).replace(/0{1,2}$/, '');
}

/** The quantity one step up or down; never below the smallest useful value. */
export function stepQuantity(quantity: string, step: 1 | -1): string {
	if (!isPlainDecimal(quantity)) return '1';
	const { int, digits } = toScaled(quantity);
	const next = int + BigInt(step) * 10n ** BigInt(digits);
	return next > 0n ? fixed(next, digits).replace(/\.0*$/, '') : quantity;
}
