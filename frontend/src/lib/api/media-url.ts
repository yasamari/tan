import { getGetImageFileUrl } from '#lib/api/generated/endpoints.ts';

export type ImageVariantOption = 'thumbnail' | 'preview' | 'original';

/** Builds the authenticated image streaming URL for a given artwork ID and variant. */
export function imageFileUrl(
	id: string,
	variant: ImageVariantOption = 'preview',
	download = false,
): string {
	return getGetImageFileUrl(id, {
		variant,
		...(download ? { download: true } : {}),
	});
}

/** Formats byte counts into compact human-readable units. */
export function formatBytes(bytes: number): string {
	if (!Number.isFinite(bytes) || bytes < 0) return '0 B';
	if (bytes < 1024) return `${bytes} B`;
	if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
	return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}

/** Formats an ISO timestamp in Japanese locale. */
export function formatDateTime(iso: string): string {
	const d = new Date(iso);
	if (Number.isNaN(d.getTime())) return iso;
	return new Intl.DateTimeFormat('ja-JP', {
		year: 'numeric',
		month: '2-digit',
		day: '2-digit',
		hour: '2-digit',
		minute: '2-digit',
	}).format(d);
}

/** Formats pixel dimensions if both width and height are available. */
export function formatDimensions(
	width?: number | null,
	height?: number | null,
): string {
	if (!width || !height) return '不明';
	return `${width} × ${height}`;
}
