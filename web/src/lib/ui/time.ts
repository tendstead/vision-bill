import { translate } from '#lib/i18n/index.ts';

/**
 * Format an ISO timestamp as a short relative label ("just now", "5 min ago",
 * …). Returns an empty string for missing/invalid values.
 */
export function formatRelativeTime(iso: string | null | undefined): string {
	if (!iso) {
		return '';
	}
	const then = new Date(iso).getTime();
	if (Number.isNaN(then)) {
		return '';
	}
	const diffSec = Math.max(0, (Date.now() - then) / 1000);
	if (diffSec < 90) {
		return translate('time.justNow');
	}
	const minutes = Math.round(diffSec / 60);
	if (minutes < 60) {
		return translate('time.minutesAgo', { values: { count: minutes } });
	}
	const hours = Math.round(minutes / 60);
	if (hours < 24) {
		return translate('time.hoursAgo', { values: { count: hours } });
	}
	const days = Math.round(hours / 24);
	return translate('time.daysAgo', { values: { count: days } });
}

/** Format an ISO timestamp as a locale date ("Aug 30, 2026"). */
export function formatDate(iso: string | null | undefined): string {
	if (!iso) {
		return '';
	}
	const then = new Date(iso);
	if (Number.isNaN(then.getTime())) {
		return '';
	}
	try {
		return new Intl.DateTimeFormat(undefined, { dateStyle: 'medium' }).format(then);
	} catch {
		return iso;
	}
}

// Receipt dates are calendar days. Format in UTC so a western time zone
// cannot move midnight to the previous day. Use the browser's regional locale.
const calendarDay = new Intl.DateTimeFormat(undefined, { dateStyle: 'medium', timeZone: 'UTC' });

/** Localize standalone ISO dates in plain text without guessing other formats. */
export function localizeDates(text: string): string {
	return text.replace(/\b\d{4}-\d{2}-\d{2}\b/g, (iso) => {
		const day = new Date(iso);
		if (Number.isNaN(day.getTime()) || day.toISOString().slice(0, 10) !== iso) return iso;
		return calendarDay.format(day);
	});
}
