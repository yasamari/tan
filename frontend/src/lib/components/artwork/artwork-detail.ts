import type {
	ArtworkDetailResponse,
	ArtworkPageDetailResponse,
	ArtworkPostResponse,
	ImageTagResponse,
} from '#lib/api/generated/model/index.ts';
import { isPlainLeftClick } from '#lib/library/events.svelte.ts';
import { getPrimaryRatingFromTags } from '#lib/settings/safe-mode.svelte.ts';
import { goto } from '$app/navigation';

export const ARTWORK_ROUTE_PREFIX = '/artworks';
export const SHEET_MEDIA_QUERY = '(max-width: 1023px)';
export const TOUCH_MEDIA_QUERY = '(hover: none) and (pointer: coarse)';

export type ArtworkSubPage = 'details' | 'tags' | 'similar';

export interface ArtworkNavBounds {
	prevId?: string;
	nextId?: string;
	prevHref?: string;
	nextHref?: string;
}

export function artworkHref(id: string): string {
	return `${ARTWORK_ROUTE_PREFIX}/${id}`;
}

export function artworkSubPageHref(id: string, sub: ArtworkSubPage): string {
	return `${ARTWORK_ROUTE_PREFIX}/${id}/${sub}`;
}

export function extractArtworkIdFromHref(href: string): string | undefined {
	const match = href.match(/^\/artworks\/([^/?#]+)/);
	return match?.[1];
}

export function findArtworkPage(
	detail: ArtworkDetailResponse | null | undefined,
	pageId: string | undefined,
): ArtworkPageDetailResponse | undefined {
	if (!detail || detail.pages.length === 0) return undefined;
	if (pageId) {
		const found = detail.pages.find((p) => p.id === pageId);
		if (found) return found;
	}
	return detail.pages.find((p) => p.id === detail.id) ?? detail.pages[0];
}

export function resolveNavBounds(
	imageIds: readonly string[],
	currentId: string,
	pages: readonly Pick<ArtworkPageDetailResponse, 'id'>[],
): ArtworkNavBounds {
	const idx = imageIds.indexOf(currentId);
	if (idx < 0) {
		return {
			prevId: undefined,
			nextId: undefined,
			prevHref: undefined,
			nextHref: undefined,
		};
	}

	const sameArtworkIds =
		pages.length > 1 ? new Set(pages.map((p) => p.id)) : null;

	let prevId: string | undefined;
	for (let i = idx - 1; i >= 0; i -= 1) {
		const candidate = imageIds[i];
		if (candidate !== currentId && !sameArtworkIds?.has(candidate)) {
			prevId = candidate;
			break;
		}
	}

	let nextId: string | undefined;
	for (let i = idx + 1; i < imageIds.length; i += 1) {
		const candidate = imageIds[i];
		if (candidate !== currentId && !sameArtworkIds?.has(candidate)) {
			nextId = candidate;
			break;
		}
	}

	return {
		prevId,
		nextId,
		prevHref: prevId ? artworkHref(prevId) : undefined,
		nextHref: nextId ? artworkHref(nextId) : undefined,
	};
}

export function extractSourceUrl(
	posts: readonly ArtworkPostResponse[] | undefined,
): string | undefined {
	return (
		posts?.find((p) => p.source_url?.trim())?.source_url?.trim() || undefined
	);
}

export function updateArtworkPageTags(
	detail: ArtworkDetailResponse,
	targetImageId: string,
	nextTags: ImageTagResponse[],
): ArtworkDetailResponse {
	const nextRating = getPrimaryRatingFromTags(nextTags);
	return {
		...detail,
		pages: detail.pages.map((p) =>
			p.id === targetImageId
				? {
						...p,
						tags: nextTags,
						tag_count: nextTags.length,
						rating: nextRating,
					}
				: p,
		),
	};
}

export function updateArtworkPageFavorite(
	detail: ArtworkDetailResponse,
	targetImageId: string,
	isFavorite: boolean,
	favoritedAt?: string,
): ArtworkDetailResponse {
	return {
		...detail,
		pages: detail.pages.map((p) =>
			p.id === targetImageId
				? {
						...p,
						is_favorite: isFavorite,
						favorited_at: isFavorite
							? (favoritedAt ?? p.favorited_at ?? new Date().toISOString())
							: undefined,
					}
				: p,
		),
	};
}

export function prefersReducedMotion(): boolean {
	return (
		typeof window !== 'undefined' &&
		window.matchMedia('(prefers-reduced-motion: reduce)').matches
	);
}

export function isTypingTarget(target: EventTarget | null): boolean {
	if (!(target instanceof HTMLElement)) return false;
	const tag = target.tagName;
	return (
		tag === 'INPUT' ||
		tag === 'TEXTAREA' ||
		tag === 'SELECT' ||
		target.isContentEditable
	);
}

export function navigateNeighborLink(
	event: MouseEvent,
	href: string | undefined,
	onNavigate?: (href: string) => void,
) {
	if (!href || !isPlainLeftClick(event)) return;
	event.preventDefault();
	if (onNavigate) {
		onNavigate(href);
		return;
	}
	void goto(href, { replace: true });
}
