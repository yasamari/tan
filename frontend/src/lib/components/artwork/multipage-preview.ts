import type { ArtworkPageSummaryResponse } from '#lib/api/generated/model/index.ts';

export type SwipePreviewPage = Pick<
	ArtworkPageSummaryResponse,
	'id' | 'width' | 'height' | 'thumbhash' | 'rating'
> & {
	is_favorite?: boolean;
};

export interface MultiPageSwipePreview<
	TPage extends SwipePreviewPage = SwipePreviewPage,
> {
	pages: TPage[];
	startIndex: number;
	totalPages: number;
	offsetY: number;
}

/**
 * Computes the exact slice of pages and vertical offset visible in the viewport
 * when horizontally swiping into a vertical multi-page post viewer.
 *
 * Unless a saved scroll offset (`savedScrollY`) is present for the target post,
 * previews always start from the top image (`scrollTop = 0`).
 *
 * When `clampToBottom` is true (mobile sheet mode where no content sits below
 * the post), this mirrors browser scroll clamping so restored scroll offsets
 * near the end of a post match the final layout with zero jump after swipe.
 */
export function computeMultiPageSwipePreview<
	TPage extends SwipePreviewPage = SwipePreviewPage,
>(
	neighborPages: readonly TPage[] | undefined,
	containerWidth: number,
	viewportHeight: number,
	clampToBottom: boolean,
	bottomPaddingPx: number,
	savedScrollY?: number,
	gapPx = 4,
	topPaddingPx = 0,
): MultiPageSwipePreview<TPage> {
	if (!neighborPages || neighborPages.length <= 1) {
		return { pages: [], startIndex: 0, totalPages: 0, offsetY: 0 };
	}

	const totalPages = neighborPages.length;

	if (containerWidth <= 0 || viewportHeight <= 0) {
		return {
			pages: neighborPages.slice(0, 3),
			startIndex: 0,
			totalPages,
			offsetY: topPaddingPx,
		};
	}

	const innerHeight = Math.max(
		0,
		viewportHeight - topPaddingPx - bottomPaddingPx,
	);
	const pageMaxHeight = innerHeight > 0 ? innerHeight : viewportHeight;

	const rawTops: number[] = [];
	const heights: number[] = [];
	let y = 0;

	for (let i = 0; i < neighborPages.length; i += 1) {
		const p = neighborPages[i];
		const h =
			p.width && p.height && p.width > 0 && p.height > 0
				? Math.min(pageMaxHeight, (containerWidth * p.height) / p.width)
				: pageMaxHeight;
		rawTops.push(y);
		heights.push(h);
		y += h;
		if (i < neighborPages.length - 1) {
			y += gapPx;
		}
	}

	const stackHeight = y;
	const startY =
		clampToBottom && stackHeight < innerHeight
			? topPaddingPx + (innerHeight - stackHeight) / 2
			: topPaddingPx;
	const totalHeight = Math.max(
		viewportHeight,
		topPaddingPx + stackHeight + bottomPaddingPx,
	);
	const targetTop = savedScrollY !== undefined ? savedScrollY : 0;
	const scrollTop = clampToBottom
		? Math.max(0, Math.min(targetTop, totalHeight - viewportHeight))
		: Math.max(0, targetTop);
	const viewBottom = scrollTop + viewportHeight;

	const visible: TPage[] = [];
	let firstTop = scrollTop;
	let startIndex = 0;

	for (let i = 0; i < neighborPages.length; i += 1) {
		const top = startY + rawTops[i];
		const bottom = top + heights[i];
		if (bottom > scrollTop - 2 && top < viewBottom + 2) {
			if (visible.length === 0) {
				firstTop = top;
				startIndex = i;
			}
			visible.push(neighborPages[i]);
		}
	}

	if (visible.length === 0) {
		return {
			pages: neighborPages.slice(0, 3),
			startIndex: 0,
			totalPages,
			offsetY: Math.round(startY),
		};
	}

	return {
		pages: visible,
		startIndex,
		totalPages,
		offsetY: Math.round(firstTop - scrollTop),
	};
}
