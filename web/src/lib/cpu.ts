import { getPreference } from './preferences.ts';

export function stages() {
	return (
		(getPreference('autoRotate') ? 'r' : '') +
		(getPreference('deskew') ? 'd' : '') +
		(getPreference('unwarp') ? 'u' : '')
	);
}

export async function correct(original: File, flags = stages()) {
	if (!flags) return { file: original, summary: '' };
	const response = await fetch(
		(import.meta.env.VITE_API_BASE ?? '/api/v1').replace(/\/$/, '') +
			'/images/correct?stages=' +
			flags,
		{
			method: 'POST',
			redirect: 'error',
			headers: { 'X-Photo-Preview': '1' },
			body: original
		}
	);
	if (!response.ok) throw Error('Correction failed');
	if (response.status === 204) return { file: original, summary: '0°' };
	const angle = Number(response.headers.get('X-Rotation'));
	const fine = Number(response.headers.get('X-Deskew'));
	const summary = [
		angle ? angle + '° ↺' : '',
		fine ? Math.abs(fine) + '° ' + (fine > 0 ? '↺' : '↻') : '',
		flags.includes('u') ? 'UVDoc' : ''
	]
		.filter(Boolean)
		.join(' · ');
	const file = new File([await response.blob()], original.name.replace(/\.[^.]*$/, '') + '.png', {
		type: 'image/png'
	});
	return { file, summary };
}
