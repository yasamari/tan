import { describe, expect, it } from 'vitest';
import type {
	ArtworkDetailResponse,
	ArtworkPageDetailResponse,
	ArtworkSummaryResponse,
} from '#lib/api/generated/model/index.ts';
import {
	artworkHref,
	artworkSubPageHref,
	artworkSummaryToImageSummary,
	extractArtworkIdFromHref,
	findArtworkPage,
	resolveNavBounds,
	updateArtworkPageFavorite,
	updateArtworkPageTags,
} from '#lib/components/artwork/artwork-detail.ts';
import { computeMultiPageSwipePreview } from '#lib/components/artwork/multipage-preview.ts';

function makePageDetail(
	id: string,
	pageIndex: number,
	overrides: Partial<ArtworkPageDetailResponse> = {},
): ArtworkPageDetailResponse {
	return {
		id,
		page_index: pageIndex,
		original_filename: `${id}.png`,
		mime_type: 'image/png',
		size_bytes: 1000,
		has_thumbnail: true,
		has_preview: true,
		tag_count: 0,
		is_favorite: false,
		created_at: '2026-12-20T00:00:00Z',
		sha256: `sha-${id}`,
		has_embedding: false,
		variants: [],
		tags: [],
		...overrides,
	};
}

describe('artwork-detail helpers', () => {
	it('builds and extracts artwork route hrefs', () => {
		expect(artworkHref('abc-123')).toBe('/artworks/abc-123');
		expect(artworkSubPageHref('abc-123', 'similar')).toBe(
			'/artworks/abc-123/similar',
		);
		expect(extractArtworkIdFromHref('/artworks/abc-123?foo=1')).toBe('abc-123');
		expect(extractArtworkIdFromHref('/tags')).toBeUndefined();
	});

	it('skips same-post sibling pages when resolving prev/next swipe navigation bounds', () => {
		const navIds = ['postA-p0', 'postB-p0', 'postB-p1', 'postB-p2', 'postC-p0'];
		const postBPages = [
			{ id: 'postB-p0' },
			{ id: 'postB-p1' },
			{ id: 'postB-p2' },
		];

		const bounds = resolveNavBounds(navIds, 'postB-p1', postBPages);
		expect(bounds).toEqual({
			prevId: 'postA-p0',
			nextId: 'postC-p0',
			prevHref: '/artworks/postA-p0',
			nextHref: '/artworks/postC-p0',
		});
	});

	it('propagates favorite status across multi-page artwork summaries and detail updates', () => {
		const summary: ArtworkSummaryResponse = {
			id: 'p0',
			pages: [
				{
					id: 'p0',
					page_index: 0,
					original_filename: 'p0.png',
					mime_type: 'image/png',
					size_bytes: 500,
					has_thumbnail: true,
					has_preview: true,
					tag_count: 1,
					is_favorite: false,
					created_at: '2026-12-20T00:00:00Z',
				},
				{
					id: 'p1',
					page_index: 1,
					original_filename: 'p1.png',
					mime_type: 'image/png',
					size_bytes: 600,
					has_thumbnail: true,
					has_preview: true,
					tag_count: 2,
					is_favorite: true,
					favorited_at: '2026-12-25T10:00:00Z',
					created_at: '2026-12-20T00:00:00Z',
				},
			],
			posts: [],
		};

		const cardItem = artworkSummaryToImageSummary(summary);
		expect(cardItem.id).toBe('p0');
		expect(cardItem.post_image_count).toBe(2);
		expect(cardItem.is_favorite).toBe(true);
		expect(cardItem.favorited_at).toBe('2026-12-25T10:00:00Z');

		const detail: ArtworkDetailResponse = {
			id: 'p0',
			pages: [makePageDetail('p0', 0), makePageDetail('p1', 1)],
			posts: [],
		};
		expect(findArtworkPage(detail, 'p1')?.id).toBe('p1');

		const favUpdated = updateArtworkPageFavorite(
			detail,
			'p1',
			true,
			'2026-12-29T00:00:00Z',
		);
		expect(favUpdated.pages[0].is_favorite).toBe(false);
		expect(favUpdated.pages[1].is_favorite).toBe(true);
		expect(favUpdated.pages[1].favorited_at).toBe('2026-12-29T00:00:00Z');

		const tagUpdated = updateArtworkPageTags(favUpdated, 'p0', [
			{
				tag_id: 1,
				name: 'rating:g',
				category: 'rating',
				source: 'manual_added',
				created_at: '2026-12-29T00:00:00Z',
				updated_at: '2026-12-29T00:00:00Z',
			},
		]);
		expect(tagUpdated.pages[0].tag_count).toBe(1);
		expect(tagUpdated.pages[0].rating).toBe('rating:g');
	});

	it('previews multi-page neighbors from the top page unless a saved scroll offset exists', () => {
		const pages = [
			{ id: 'p0', width: 1000, height: 1000 },
			{ id: 'p1', width: 1000, height: 1000 },
			{ id: 'p2', width: 1000, height: 1000 },
		];

		const topPreview = computeMultiPageSwipePreview(
			pages,
			800,
			800,
			false,
			0,
			undefined,
		);
		expect(topPreview.pages.map((p) => p.id)).toEqual(['p0']);
		expect(topPreview.startIndex).toBe(0);
		expect(topPreview.totalPages).toBe(3);
		expect(topPreview.offsetY).toBe(0);

		const restoredPreview = computeMultiPageSwipePreview(
			pages,
			800,
			800,
			false,
			0,
			1608,
		);
		expect(restoredPreview.pages.map((p) => p.id)).toEqual(['p2']);
		expect(restoredPreview.startIndex).toBe(2);
		expect(restoredPreview.totalPages).toBe(3);
		expect(restoredPreview.offsetY).toBe(0);
	});

	it('extends mobile multi-page swipe previews behind header and bottom toolbar without clipping', () => {
		const tallPages = [
			{ id: 'p0', width: 390, height: 700 },
			{ id: 'p1', width: 390, height: 700 },
		];
		// Mobile viewport 390x844 with 64px top header & 88px bottom toolbar -> innerHeight 692.
		// p0 sits at [64..756], p1 starts at 760 and extends into [756..844] behind the toolbar.
		const topPreview = computeMultiPageSwipePreview(
			tallPages,
			390,
			844,
			true,
			88,
			undefined,
			4,
			64,
		);
		expect(topPreview.pages.map((p) => p.id)).toEqual(['p0', 'p1']);
		expect(topPreview.offsetY).toBe(64);

		// Short multi-page post stays vertically centered inside the [64..756] frame.
		const shortPages = [
			{ id: 's0', width: 390, height: 200 },
			{ id: 's1', width: 390, height: 200 },
		];
		const shortPreview = computeMultiPageSwipePreview(
			shortPages,
			390,
			844,
			true,
			88,
			undefined,
			4,
			64,
		);
		expect(shortPreview.pages.map((p) => p.id)).toEqual(['s0', 's1']);
		expect(shortPreview.offsetY).toBe(208);
	});
});
