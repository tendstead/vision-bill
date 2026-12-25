import { expect, it } from 'vitest';
import { suggestedContext } from './model-context';

it('suggests a context size for the number of photos', () => {
	expect([1, 2, 3, 5, 6, 10].map(suggestedContext)).toEqual([
		8192, 8192, 16384, 16384, 32768, 32768
	]);
});
