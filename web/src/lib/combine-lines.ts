import { isSignedDecimal, toScaled } from './ui/money';

interface CombinableLine {
	description: string;
	quantity: string;
	unit_price: string;
	total_price: string;
	deposit: string;
	spending_category: string;
	tags: string[];
}

export function sum(values: string[]): string {
	const parsed = values.map(toScaled);
	const digits = Math.max(...parsed.map((value) => value.digits));
	const total = parsed.reduce(
		(acc, value) => acc + value.int * 10n ** BigInt(digits - value.digits),
		0n
	);
	const text = (total < 0n ? -total : total).toString().padStart(digits + 1, '0');
	const split = text.length - digits;
	return (
		(total < 0n ? '-' : '') + text.slice(0, split) + (digits > 0 ? `.${text.slice(split)}` : '')
	);
}

function key(line: CombinableLine): string | null {
	const name = line.description.trim().replace(/\s+/g, ' ').toLowerCase();
	const amounts = [line.quantity, line.unit_price, line.total_price, line.deposit.trim() || '0'];
	if (!name || !amounts.every(isSignedDecimal)) return null;
	const { int, digits } = toScaled(line.unit_price);
	return `${int * 10n ** BigInt(Math.max(0, 4 - digits))}|${Math.max(4, digits)}|${name}`;
}

/**
 * Rows that were printed separately for the same product: equal name and unit
 * price. Each group holds two or more indices in receipt order.
 */
export function identicalLines(lines: CombinableLine[]): number[][] {
	const groups: Record<string, number[]> = {};
	lines.forEach((line, index) => {
		const id = key(line);
		if (id !== null) (groups[id] ??= []).push(index);
	});
	return Object.values(groups).filter((group) => group.length > 1);
}

/**
 * Replaces each group by its first row with the exact sums of quantity and
 * line total. The sum of all line totals stays the same.
 */
export function combineLines<T extends CombinableLine>(lines: T[], groups: number[][]): T[] {
	const combined = [...lines];
	const removed = new Set<number>();
	for (const group of groups) {
		const rows = group.map((index) => lines[index]);
		combined[group[0]] = {
			...rows[0],
			quantity: sum(rows.map((row) => row.quantity)),
			total_price: sum(rows.map((row) => row.total_price)),
			deposit: sum(rows.map((row) => row.deposit.trim() || '0')),
			tags: [...new Set(rows.flatMap((row) => row.tags))]
		};
		group.slice(1).forEach((index) => removed.add(index));
	}
	return combined.filter((_, index) => !removed.has(index));
}
