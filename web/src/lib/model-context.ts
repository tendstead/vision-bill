/** Holds a long receipt in several photos and its answer. */
export const RECOMMENDED_CONTEXT = 16384;

/**
 * Estimated tokens for a receipt: instructions, plus the image and about 25
 * printed rows per photo. Measured with Gemma 4; other models differ.
 */
export const contextNeed = (photos: number) => 2300 + (1200 + 25 * 55) * photos;

/** The next usual context size that holds the estimate. */
export function suggestedContext(photos: number): number {
	let size = 8192;
	while (size < contextNeed(photos)) size *= 2;
	return size;
}
