import type { ArtworkPageSummaryResponse } from '#lib/api/generated/model/index.ts';

export type SwipePreviewPage = Pick<
	ArtworkPageSummaryResponse,
	'id' | 'width' | 'height' | 'thumbhash' | 'rating'
>;

export interface MultiPageSwipePreview<
	TPage extends SwipePreviewPage = SwipePreviewPage,
> {
	pages: TPage[];
	offsetY: number;
}

/**
 * Computes the exact slice of pages and vertical offset visible in the viewport
 * after scrolling to `targetId` in a vertical multi-page post viewer.
 *
 * When `clampToBottom` is true (mobile sheet mode where no content sits below
 * the post), this mirrors browser scroll clamping so landing on the last page
 * (or near the end of a post) shows the preceding page(s) above it with zero
 * layout jump after the swipe completes.
 */
export function computeMultiPageSwipePreview<
	TPage extends SwipePreviewPage = SwipePreviewPage,
>(
	neighborPages: readonly TPage[] | undefined,
	targetId: string | undefined,
	containerWidth: number,
	viewportHeight: number,
	clampToBottom: boolean,
	bottomPaddingPx: number,
	savedScrollY?: number,
	gapPx = 4,
): MultiPageSwipePreview<TPage> {
	if (!neighborPages || neighborPages.length <= 1) {
		return { pages: [], offsetY: 0 };
	}

	const idx = targetId ? neighborPages.findIndex((p) => p.id === targetId) : 0;
	const targetIdx = Math.max(idx, 0);

	if (containerWidth <= 0 || viewportHeight <= 0) {
		return {
			pages: neighborPages.slice(targetIdx, targetIdx + 3),
			offsetY: 0,
		};
	}

	const tops: number[] = [];
	const heights: number[] = [];
	let y = 0;

	for (let i = 0; i < neighborPages.length; i += 1) {
		const p = neighborPages[i];
		const h =
			p.width && p.height && p.width > 0 && p.height > 0
				? Math.min(viewportHeight, (containerWidth * p.height) / p.width)
				: viewportHeight;
		tops.push(y);
		heights.push(h);
		y += h;
		if (i < neighborPages.length - 1) {
			y += gapPx;
		}
	}

	const totalHeight = Math.max(viewportHeight, y + bottomPaddingPx);
	const targetTop =
		savedScrollY !== undefined ? savedScrollY : (tops[targetIdx] ?? 0);
	const scrollTop = clampToBottom
		? Math.max(0, Math.min(targetTop, totalHeight - viewportHeight))
		: Math.max(0, targetTop);
	const viewBottom = scrollTop + viewportHeight;

	const visible: TPage[] = [];
	let firstTop = scrollTop;

	for (let i = 0; i < neighborPages.length; i += 1) {
		const top = tops[i];
		const bottom = top + heights[i];
		if (bottom > scrollTop - 2 && top < viewBottom + 2) {
			if (visible.length === 0) {
				firstTop = top;
			}
			visible.push(neighborPages[i]);
		}
	}

	if (visible.length === 0) {
		return {
			pages: neighborPages.slice(targetIdx, targetIdx + 3),
			offsetY: 0,
		};
	}

	return {
		pages: visible,
		offsetY: Math.round(firstTop - scrollTop),
	};
}
