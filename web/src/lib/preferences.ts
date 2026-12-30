/** Personal choices, stored in this browser only. */
const PREFERENCES = {
	autoAdjustPhotos: { key: 'vb-auto-adjust-photos', fallback: false },
	autoLineTotals: { key: 'vb-auto-line-totals', fallback: true }
} as const;

export type Preference = keyof typeof PREFERENCES;

export function getPreference(name: Preference): boolean {
	const { key, fallback } = PREFERENCES[name];
	const stored = localStorage.getItem(key);
	return stored === null ? fallback : stored === 'true';
}

export function setPreference(name: Preference, value: boolean) {
	localStorage.setItem(PREFERENCES[name].key, String(value));
}
