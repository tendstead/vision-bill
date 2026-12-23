/** Clockwise quarter turns, then crop edges as fractions of the turned photo. */
export interface PhotoEdit {
	turns: number;
	l: number;
	t: number;
	r: number;
	b: number;
}

export const FULL_PHOTO: PhotoEdit = { turns: 0, l: 0, t: 0, r: 1, b: 1 };

const MAX_PHOTO_BYTES = 20 * 1024 * 1024;
const PREVIEW_EDGE = 1280;

export class PhotoTooLargeError extends Error {}

export function turnedSize(image: HTMLImageElement, turns: number) {
	const { naturalWidth: w, naturalHeight: h } = image;
	return turns % 2 ? { width: h, height: w } : { width: w, height: h };
}

export function drawTurned(
	canvas: HTMLCanvasElement,
	image: HTMLImageElement,
	turns: number,
	scale: number,
	x = 0,
	y = 0
) {
	const { width, height } = turnedSize(image, turns);
	const ctx = canvas.getContext('2d')!;
	ctx.scale(scale, scale);
	ctx.translate(width / 2 - x, height / 2 - y);
	ctx.rotate((turns * Math.PI) / 2);
	ctx.drawImage(image, -image.naturalWidth / 2, -image.naturalHeight / 2);
}

/** Decodes a photo; rejects when the browser cannot show its format. */
export async function decodePhoto(file: File): Promise<HTMLImageElement> {
	const image = new Image();
	const url = URL.createObjectURL(file);
	try {
		image.src = url;
		await image.decode();
		return image;
	} finally {
		URL.revokeObjectURL(url);
	}
}

async function toBlob(canvas: HTMLCanvasElement, type: string, quality: number): Promise<Blob> {
	const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, type, quality));
	if (!blob) throw new Error('The photo could not be encoded');
	return blob;
}

/** A reduced JPEG copy, enough to find the orientation and the paper. */
export async function previewPhoto(image: HTMLImageElement): Promise<Blob> {
	const { width, height } = turnedSize(image, 0);
	const scale = Math.min(1, PREVIEW_EDGE / Math.max(width, height));
	const canvas = document.createElement('canvas');
	canvas.width = Math.max(1, Math.round(width * scale));
	canvas.height = Math.max(1, Math.round(height * scale));
	drawTurned(canvas, image, 0, scale);
	return toBlob(canvas, 'image/jpeg', 0.9);
}

/** The edited copy of a photo, or the original file when nothing changes. */
export async function renderEdit(
	original: File,
	image: HTMLImageElement,
	edit: PhotoEdit
): Promise<File> {
	const { width, height } = turnedSize(image, edit.turns);
	const x = Math.round(edit.l * width);
	const y = Math.round(edit.t * height);
	const w = Math.round(edit.r * width) - x;
	const h = Math.round(edit.b * height) - y;
	if (!edit.turns && w === width && h === height) return original;
	const canvas = document.createElement('canvas');
	canvas.width = w;
	canvas.height = h;
	drawTurned(canvas, image, edit.turns, 1, x, y);
	const blob = await toBlob(
		canvas,
		original.type === 'image/png' ? 'image/png' : 'image/jpeg',
		0.95
	);
	if (blob.size > MAX_PHOTO_BYTES) throw new PhotoTooLargeError();
	const name =
		original.name.replace(/\.[^.]*$/, '') + (blob.type === 'image/png' ? '.png' : '.jpg');
	return new File([blob], name, { type: blob.type });
}
