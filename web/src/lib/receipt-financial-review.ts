import { formatScaled, isSignedDecimal, toScaled } from './ui/money';

type Amount = string | null | undefined;

interface ReviewLine {
	description?: string;
	quantity: Amount;
	unit_price: Amount;
	total_price: Amount;
}

interface ReviewReceipt {
	currency: string;
	subtotal: Amount;
	total: Amount;
	discount_total: Amount;
	tax_total: Amount;
	tip: Amount;
	lines: ReviewLine[];
}

interface Adjustment {
	kind: 'discount' | 'tax' | 'tip';
	amount: string;
}

type TotalFinding =
	| { kind: 'missingItems' | 'missingTotal' }
	| {
			kind: 'matches' | 'mismatch' | 'reconciled' | 'taxBasis' | 'ambiguous';
			items: string;
			printed: string;
			difference: string;
			adjustments: Adjustment[];
	  };

type LineFinding =
	| { kind: 'missing' | 'matches' }
	| { kind: 'mismatch'; expected: string; extracted: string; difference: string };

const abs = (value: bigint) => (value < 0n ? -value : value);

function decimal(value: Amount) {
	return value != null && isSignedDecimal(value) ? toScaled(value) : null;
}

function round(value: ReturnType<typeof toScaled>, digits: number): bigint {
	const places = digits - value.digits;
	if (places >= 0) return value.int * 10n ** BigInt(places);

	const divisor = 10n ** BigInt(-places);
	const rounded = (abs(value.int) + divisor / 2n) / divisor;
	return value.int < 0n ? -rounded : rounded;
}

/**
 * Compare in currency minor units, rounding half away from zero without
 * changing source values. Allow one minor unit on a line. EUR receipt totals
 * must match to the cent. Other currencies retain the five-unit tolerance.
 */
export function reviewReceiptAmounts(receipt: ReviewReceipt) {
	const { maximumFractionDigits: digits = 2 } = new Intl.NumberFormat('en', {
		style: 'currency',
		currency: /^[A-Za-z]{3}$/.test(receipt.currency) ? receipt.currency : 'USD'
	}).resolvedOptions();

	const show = (value: bigint) => formatScaled(value, digits);
	const money = (value: Amount) => {
		const parsed = decimal(value);
		return parsed === null ? null : round(parsed, digits);
	};

	const itemAmounts = receipt.lines.map((line) => decimal(line.total_price));
	const lines = receipt.lines.map((line, index): LineFinding => {
		const quantity = decimal(line.quantity);
		const unit = decimal(line.unit_price);
		const amount = itemAmounts[index];
		if (quantity === null || quantity.int <= 0n || unit === null || amount === null) {
			return { kind: 'missing' };
		}

		const expected = round(
			{ int: quantity.int * unit.int, digits: quantity.digits + unit.digits },
			digits
		);
		const extracted = round(amount, digits);
		const difference = abs(expected - extracted);
		return difference <= 1n
			? { kind: 'matches' }
			: {
					kind: 'mismatch',
					expected: show(expected),
					extracted: show(extracted),
					difference: show(difference)
				};
	});

	function reviewTotal(): TotalFinding {
		if (itemAmounts.length === 0 || !itemAmounts.every((value) => value !== null)) {
			return { kind: 'missingItems' };
		}
		const printed = money(receipt.total);
		if (printed === null) return { kind: 'missingTotal' };

		const sumDigits = itemAmounts.reduce((scale, amount) => Math.max(scale, amount.digits), digits);
		const sum = itemAmounts.reduce((total, amount) => total + round(amount, sumDigits), 0n);
		const items = round({ int: sum, digits: sumDigits }, digits);
		const difference = abs(items - printed);
		const summary = { items: show(items), printed: show(printed), difference: show(difference) };
		const tolerance = receipt.currency.toUpperCase() === 'EUR' ? 0n : 5n;
		const withinTolerance = (left: bigint, right: bigint) => abs(left - right) <= tolerance;
		if (withinTolerance(items, printed)) return { ...summary, kind: 'matches', adjustments: [] };

		const tax = money(receipt.tax_total);
		const subtotal = money(receipt.subtotal);
		// With the legacy fields, a full net subtotal plus tax matching the
		// items is evidence of gross pricing. A separate tax can only explain
		// a difference when the printed subtotal supports the net item sum.
		const gross =
			tax !== null && tax > 0n && subtotal !== null && withinTolerance(subtotal + tax, items);
		const supportsNet = subtotal !== null && withinTolerance(subtotal, items);
		if (tax === null || tax < 0n || (tax > 0n && !gross && !supportsNet)) {
			return { ...summary, kind: 'taxBasis', adjustments: [] };
		}

		const discount = money(receipt.discount_total);
		const tip = money(receipt.tip);
		const alreadyInLines = (label: RegExp, sign: bigint) =>
			itemAmounts.some(
				(amount, index) =>
					label.test(receipt.lines[index].description ?? '') && amount.int * sign > 0n
			);

		const candidates: { kind: Adjustment['kind']; value: bigint }[] = [];
		if (
			discount !== null &&
			discount > 0n &&
			subtotal !== items + discount &&
			!alreadyInLines(/\b(discount|coupon|rabatt|gutschein|nachlass)\b/i, -1n)
		) {
			candidates.push({ kind: 'discount', value: -discount });
		}
		if (tax > 0n && !gross && !alreadyInLines(/^(tax|sales tax|vat|gst|mwst|ust)\b/i, 1n)) {
			candidates.push({ kind: 'tax', value: tax });
		}
		if (tip !== null && tip > 0n && !alreadyInLines(/\b(tip|gratuity|trinkgeld)\b/i, 1n)) {
			candidates.push({ kind: 'tip', value: tip });
		}

		// Try each subset once. Prefer exact evidence over a rounded match and
		// leave equally plausible explanations unresolved.
		const combinations = candidates.reduce<(typeof candidates)[]>(
			(current, adjustment) => [...current, ...current.map((set) => [...set, adjustment])],
			[[]]
		);
		const matches = combinations
			.map((adjustments) => ({
				adjustments,
				remainder: abs(
					items + adjustments.reduce((sum, adjustment) => sum + adjustment.value, 0n) - printed
				)
			}))
			.filter(({ remainder }) => remainder <= tolerance);
		const exact = matches.filter(({ remainder }) => remainder === 0n);
		const explanations = exact.length ? exact : matches;
		if (explanations.length === 1) {
			const adjustments = explanations[0].adjustments.map(({ kind, value }) => ({
				kind,
				amount: show(value)
			}));
			return { ...summary, kind: 'reconciled', adjustments };
		}
		return { ...summary, kind: explanations.length ? 'ambiguous' : 'mismatch', adjustments: [] };
	}

	return { total: reviewTotal(), lines };
}
