import { describe, expect, it } from 'vitest';
import { defaultExperiment, experimentRequest } from './benchmark-experiments';

describe('benchmark experiment options', () => {
	it('uses the provider default when temperature and thinking are unspecified', () => {
		const request = experimentRequest(defaultExperiment());
		expect(request.temperature).toBeNull();
		expect(request.think).toBeNull();
		expect(request).not.toHaveProperty('allow_ocr_fallback');
	});
	it('preserves an explicit zero temperature and disabled thinking', () => {
		const request = experimentRequest({ ...defaultExperiment(), temperature: 0, thinking: 'off' });
		expect(request.temperature).toBe(0);
		expect(request.think).toBe(false);
	});
	it('disables classification for a numbers-only request', () => {
		const request = experimentRequest({ ...defaultExperiment(), numbersOnly: true });
		expect(request.numbers_only).toBe(true);
		expect(request.include_classification).toBe(false);
	});
	it('keeps classification independently selectable in direct vision', () => {
		const request = experimentRequest({
			...defaultExperiment(),
			pipeline: 'direct_vision',
			includeClassification: false
		});
		expect(request.pipeline).toBe('direct_vision');
		expect(request.include_classification).toBe(false);
	});
});
