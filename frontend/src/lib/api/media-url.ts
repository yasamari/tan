import { ApiError } from '#lib/api/custom-fetch.ts';
import {
	getBatchDownloadImagesUrl,
	getGetImageFileUrl,
} from '#lib/api/generated/endpoints.ts';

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

function parseDispositionFilename(header: string | null): string | null {
	if (!header) return null;
	const utf8Match = header.match(/filename\*=UTF-8''([^;\s]+)/i);
	if (utf8Match?.[1]) {
		try {
			return decodeURIComponent(utf8Match[1]);
		} catch {
			// Fall back to standard filename parameter.
		}
	}
	const quotedMatch = header.match(/filename="([^"]+)"/i);
	if (quotedMatch?.[1]) return quotedMatch[1];
	const bareMatch = header.match(/filename=([^;\s]+)/i);
	return bareMatch?.[1] ?? null;
}

/** Requests a batch ZIP archive of original images and triggers a browser file download. */
export async function downloadBatchArchive(imageIds: string[]): Promise<void> {
	const response = await fetch(getBatchDownloadImagesUrl(), {
		method: 'POST',
		credentials: 'include',
		headers: {
			'Content-Type': 'application/json',
		},
		body: JSON.stringify({ image_ids: imageIds }),
	});

	if (!response.ok) {
		const raw = await response.text().catch(() => '');
		let parsed: { title?: string; status?: number; detail?: string } = {};
		if (raw) {
			try {
				parsed = JSON.parse(raw);
			} catch {
				parsed = { detail: raw };
			}
		}
		throw new ApiError(response.status, parsed);
	}

	const blob = await response.blob();
	const filename =
		parseDispositionFilename(response.headers.get('content-disposition')) ??
		'tan-artworks.zip';
	const blobUrl = URL.createObjectURL(blob);
	try {
		const link = document.createElement('a');
		link.href = blobUrl;
		link.download = filename;
		link.style.display = 'none';
		document.body.append(link);
		link.click();
		link.remove();
	} finally {
		window.setTimeout(() => URL.revokeObjectURL(blobUrl), 30_000);
	}
}
