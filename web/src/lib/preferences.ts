/** Personal choices, stored in this browser only. */
const PREFERENCES = {
	autoRotate: { key: 'vb-photo-auto-rotate', fallback: true },
	deskew: { key: 'vb-photo-deskew', fallback: true },
	unwarp: { key: 'vb-photo-unwarp', fallback: false },
	autoAdjustPhotos: { key: 'vb-auto-adjust-photos', fallback: false },
	autoLineTotals: { key: 'vb-auto-line-totals', fallback: true }
} as const;

export type Preference = keyof typeof PREFERENCES;

export function getPreference(name: Preference): boolean {
	const { key, fallback } = PREFERENCES[name];
	const stored = localStorage.getItem(key);
	// Respect an explicit opt-out from automatic photo edits on older installs.
	if (
		stored === null &&
		(name === 'deskew' || name === 'autoRotate') &&
		localStorage.getItem(PREFERENCES.autoAdjustPhotos.key) === 'false'
	)
		return false;
	return stored === null ? fallback : stored === 'true';
}

export function setPreference(name: Preference, value: boolean) {
	localStorage.setItem(PREFERENCES[name].key, String(value));
}
