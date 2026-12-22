// Only display formatting uses Number. Registry values remain decimal strings.
export function vatLabel(rate: string | number, locale: string | null | undefined, prefix: string) {
	const percent = new Intl.NumberFormat(locale ?? 'en', { maximumFractionDigits: 2 }).format(
		Number(rate) * 100
	);
	return `${prefix} ${percent}%`;
}
