import { thumbHashToDataURL } from 'thumbhash';

const THUMBHASH_CACHE_LIMIT = 500;
const dataUrlCache = new Map<string, string>();

function acCount(nx: number, ny: number): number {
	let count = 0;
	for (let cy = 0; cy < ny; cy++) {
		for (let cx = cy ? 0 : 1; cx * ny < nx * (ny - cy); cx++) {
			count++;
		}
	}
	return count;
}

/**
 * Decodes a base64-encoded ThumbHash string into raw bytes, returning null for empty or malformed inputs.
 */
export function decodeBase64ThumbHash(
	encoded?: string | null,
): Uint8Array | null {
	if (!encoded) return null;
	const normalized = encoded.trim().replace(/-/g, '+').replace(/_/g, '/');
	if (!normalized) return null;

	const padLen = (4 - (normalized.length % 4)) % 4;
	const padded = padLen > 0 ? normalized + '='.repeat(padLen) : normalized;

	let binary: string;
	try {
		binary = atob(padded);
	} catch {
		return null;
	}

	if (binary.length < 5) return null;
	const bytes = new Uint8Array(binary.length);
	for (let i = 0; i < binary.length; i++) {
		bytes[i] = binary.charCodeAt(i);
	}

	const header24 = bytes[0] | (bytes[1] << 8) | (bytes[2] << 16);
	const header16 = bytes[3] | (bytes[4] << 8);
	const hasAlpha = header24 >> 23 !== 0;
	if (hasAlpha && bytes.length < 6) return null;

	const isLandscape = header16 >> 15 !== 0;
	const lLimit = hasAlpha ? 5 : 7;
	const lx = Math.max(3, isLandscape ? lLimit : header16 & 7);
	const ly = Math.max(3, isLandscape ? header16 & 7 : lLimit);
	const acStart = hasAlpha ? 6 : 5;
	let requiredNibbles = acCount(lx, ly) + acCount(3, 3) * 2;
	if (hasAlpha) {
		requiredNibbles += acCount(5, 5);
	}
	if (bytes.length < acStart + ((requiredNibbles + 1) >> 1)) {
		return null;
	}

	return bytes;
}

/**
 * Decodes a base64-encoded ThumbHash into a cached PNG data URL for instant placeholders.
 */
export function thumbHashToDataUrl(encoded?: string | null): string | null {
	if (!encoded) return null;
	const cached = dataUrlCache.get(encoded);
	if (cached) {
		dataUrlCache.delete(encoded);
		dataUrlCache.set(encoded, cached);
		return cached;
	}

	const bytes = decodeBase64ThumbHash(encoded);
	if (!bytes) return null;

	const dataUrl = thumbHashToDataURL(bytes);
	dataUrlCache.set(encoded, dataUrl);
	if (dataUrlCache.size > THUMBHASH_CACHE_LIMIT) {
		const oldest = dataUrlCache.keys().next().value;
		if (oldest !== undefined) {
			dataUrlCache.delete(oldest);
		}
	}
	return dataUrl;
}
