import { formatScaled, isSignedDecimal, toScaled } from './ui/money';

type Amount = string | null | undefined;

interface ReviewLine {
	description?: string;
	quantity: Amount;
	unit_price: Amount;
	total_price: Amount;
	deposit?: Amount;
}

interface ReviewReceipt {
	currency: string;
	subtotal: Amount;
	total: Amount;
	discount_total: Amount;
	tax_total: Amount;
	tip: Amount;
	lines: ReviewLine[];
	taxLines?: { name?: string; amount: Amount; rate?: Amount | number }[];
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

export function round(value: ReturnType<typeof toScaled>, digits: number): bigint {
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

		const deposits = receipt.lines.flatMap((line) => decimal(line.deposit) ?? []);
		const paid = [...itemAmounts, ...deposits];
		const sumDigits = paid.reduce((scale, amount) => Math.max(scale, amount.digits), digits);
		const sum = paid.reduce((total, amount) => total + round(amount, sumDigits), 0n);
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

	// Keep every operand at its original precision until the complete sum is available.
	const subtotal = decimal(receipt.subtotal);
	const tax = decimal(receipt.tax_total);
	const gross = money(receipt.total);
	const discount = decimal(receipt.discount_total);
	const tip = decimal(receipt.tip);
	const rows = (receipt.taxLines ?? [])
		.filter(
			({ name }) =>
				!/^(?:(?:total|summe|gesamt)\s*(?:tax(?:es)?|vat|gst|mwst|ust|steuer[n]?)?|(?:tax(?:es)?|vat|gst|mwst|ust|steuer[n]?)\s*(?:total|summe|gesamt))$/i.test(
					(name ?? '').replace(/[.:]/g, '').trim()
				)
		)
		.map(({ amount }) => decimal(amount));
	const scale = [subtotal, tax, discount, tip, ...rows].reduce(
		(max, value) => Math.max(max, value?.digits ?? 0),
		digits
	);
	const units = (value: bigint) => round({ int: value, digits: scale }, digits);
	const missing = { kind: 'missing' } as const;

	function reviewTaxes() {
		if (!tax || !rows.length || !rows.every((row) => row !== null)) return missing;
		const expected = units(rows.reduce((sum, row) => sum + round(row, scale), 0n));
		const declared = round(tax, digits);
		return {
			kind: expected === declared ? 'matches' : 'mismatch',
			expected: show(expected),
			declared: show(declared),
			difference: show(abs(expected - declared))
		} as const;
	}

	function reviewSummary() {
		if (
			!subtotal ||
			!tax ||
			gross === null ||
			(receipt.discount_total?.trim() && !discount) ||
			(receipt.tip?.trim() && !tip)
		)
			return missing;
		const base = round(subtotal, scale);
		const taxes = round(tax, scale);
		// Legacy receipts don't record which adjustments are already in the subtotal.
		// Test inclusion once per field, without adding anything from the item list.
		const offsets = [0n];
		if (discount?.int) offsets.push(-round(discount, scale));
		if (tip?.int) offsets.push(...offsets.map((offset) => offset + round(tip, scale)));
		const matches = offsets.filter((offset) => units(base + taxes + offset) === gross);
		const couldBeGross = taxes !== 0n && offsets.some((offset) => units(base + offset) === gross);
		if (matches.length === 1 && !couldBeGross) return { kind: 'matches' } as const;
		if (matches.length) return { kind: 'ambiguous' } as const;

		const expected = units(base + taxes);
		return {
			kind: 'mismatch',
			subtotal: show(units(base)),
			tax: show(units(taxes)),
			gross: show(gross),
			expected: show(expected),
			difference: show(abs(expected - gross)),
			alternatives: offsets.slice(1).map((offset) => {
				const adjusted = units(base + taxes + offset);
				return {
					offset: show(units(offset)),
					expected: show(adjusted),
					difference: show(abs(adjusted - gross))
				};
			})
		} as const;
	}

	return { total: reviewTotal(), lines, summary: reviewSummary(), taxes: reviewTaxes() };
}
