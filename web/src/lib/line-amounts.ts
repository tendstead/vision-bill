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

/** The amount for a new quantity when `amount` was paid for `from`. */
export function scaleAmount(amount: string, from: string, to: string): string | null {
	if (![amount, from, to].every(isPlainDecimal)) return null;
	const a = toScaled(amount);
	const f = toScaled(from);
	const t = toScaled(to);
	if (f.int === 0n) return null;
	const numerator = a.int * t.int * 10n ** BigInt(f.digits + 2);
	const denominator = f.int * 10n ** BigInt(a.digits + t.digits);
	return fixed((numerator + denominator / 2n) / denominator, 2);
}

/** The quantity one step up or down; never below the smallest useful value. */
export function stepQuantity(quantity: string, step: 1 | -1): string {
	if (!isPlainDecimal(quantity)) return '1';
	const { int, digits } = toScaled(quantity);
	const next = int + BigInt(step) * 10n ** BigInt(digits);
	return next > 0n ? fixed(next, digits).replace(/\.0*$/, '') : quantity;
}
