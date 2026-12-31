import { beforeEach, describe, expect, it } from 'vitest';
import type {
	ArtworkDetailResponse,
	ImageSummaryResponse,
} from '#lib/api/generated/model/index.ts';
import {
	cloneNavContext,
	isPlainLeftClick,
	libraryEvents,
} from '#lib/library/events.svelte.ts';

function makeSummary(id: string, isFavorite = false): ImageSummaryResponse {
	return {
		id,
		original_filename: `${id}.png`,
		mime_type: 'image/png',
		size_bytes: 1000,
		is_favorite: isFavorite,
		created_at: '2026-12-20T00:00:00Z',
		has_thumbnail: true,
		has_preview: true,
		tag_count: 1,
		post_image_count: 1,
	};
}

describe('libraryEvents store & navigation helpers', () => {
	beforeEach(() => {
		libraryEvents.clearBrowseCaches();
	});

	it('clones navigation context defensively and detects plain left clicks', () => {
		const ctx = { imageIds: ['1', '2'], returnUrl: '', fromSimilar: true };
		const cloned = cloneNavContext(ctx);
		cloned.imageIds.push('3');
		expect(ctx.imageIds).toEqual(['1', '2']);
		expect(cloned.returnUrl).toBe('/');
		expect(cloned.fromSimilar).toBe(true);

		expect(
			isPlainLeftClick({
				button: 0,
				metaKey: false,
				ctrlKey: false,
				shiftKey: false,
				altKey: false,
			} as MouseEvent),
		).toBe(true);
		expect(
			isPlainLeftClick({
				button: 0,
				metaKey: false,
				ctrlKey: false,
				shiftKey: true,
				altKey: false,
			} as MouseEvent),
		).toBe(false);
	});

	it('propagates favorite updates across detail cache and library view cache, invalidating favorites=1 views on unfavorite', () => {
		const detail: ArtworkDetailResponse = {
			id: 'img-a',
			pages: [
				{
					id: 'img-a',
					page_index: 0,
					original_filename: 'a.png',
					mime_type: 'image/png',
					size_bytes: 1000,
					has_thumbnail: true,
					has_preview: true,
					tag_count: 0,
					is_favorite: false,
					created_at: '2026-12-20T00:00:00Z',
					sha256: 'sha-a',
					has_embedding: false,
					variants: [],
					tags: [],
				},
			],
			posts: [],
		};

		libraryEvents.saveDetailCache('img-a', detail);
		libraryEvents.saveLibraryView({
			search: '',
			items: [makeSummary('img-a', false), makeSummary('img-b', true)],
			nextCursor: undefined,
			density: 'comfortable',
			scrollY: 120,
			revision: libraryEvents.revision,
		});
		libraryEvents.saveLibraryView({
			search: '?favorites=1',
			items: [makeSummary('img-a', true), makeSummary('img-b', true)],
			nextCursor: undefined,
			density: 'comfortable',
			scrollY: 0,
			revision: libraryEvents.revision,
		});

		// Favoriting invalidates cached ?favorites=1 and ?sort=favorited_newest views.
		libraryEvents.saveLibraryView({
			search: '?sort=favorited_newest',
			items: [makeSummary('img-b', true)],
			nextCursor: undefined,
			density: 'comfortable',
			scrollY: 0,
			revision: libraryEvents.revision,
		});
		libraryEvents.updateImageFavorite('img-a', true, '2026-12-29T01:00:00Z');
		expect(
			libraryEvents.getDetailCache('img-a')?.detail.pages[0].is_favorite,
		).toBe(true);
		expect(
			libraryEvents.getLibraryView('')?.items.find((i) => i.id === 'img-a')
				?.is_favorite,
		).toBe(true);
		expect(libraryEvents.getLibraryView('?favorites=1')).toBeNull();
		expect(libraryEvents.getLibraryView('?sort=favorited_newest')).toBeNull();

		// Multi-page post stays favorited when cover (p0) is unfavorited while sibling page (p1) remains favorited.
		libraryEvents.rememberArtworkPages([
			{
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
						tag_count: 0,
						is_favorite: true,
						favorited_at: '2026-12-29T01:00:00Z',
						created_at: '2026-12-20T00:00:00Z',
					},
					{
						id: 'p1',
						page_index: 1,
						original_filename: 'p1.png',
						mime_type: 'image/png',
						size_bytes: 500,
						has_thumbnail: true,
						has_preview: true,
						tag_count: 0,
						is_favorite: true,
						favorited_at: '2026-12-29T02:00:00Z',
						created_at: '2026-12-20T00:00:00Z',
					},
				],
				posts: [],
			},
		]);
		libraryEvents.saveLibraryView({
			search: '?group_by=post',
			items: [makeSummary('p0', true)],
			nextCursor: undefined,
			density: 'comfortable',
			scrollY: 0,
			revision: libraryEvents.revision,
		});
		libraryEvents.updateImageFavorite('p0', false);
		expect(
			libraryEvents.getLibraryView('?group_by=post')?.items[0]?.is_favorite,
		).toBe(true);
		libraryEvents.updateImageFavorite('p1', false);
		expect(
			libraryEvents.getLibraryView('?group_by=post')?.items[0]?.is_favorite,
		).toBe(false);
	});

	it('evicts removed image IDs from cached views, details, and active navContext', () => {
		libraryEvents.setNavContext(['img-1', 'img-2', 'img-3'], '/');
		libraryEvents.saveLibraryView({
			search: '',
			items: [makeSummary('img-1'), makeSummary('img-2')],
			nextCursor: undefined,
			density: 'comfortable',
			scrollY: 50,
			revision: libraryEvents.revision,
		});

		libraryEvents.removeImageId('img-2');
		expect(libraryEvents.navContext.imageIds).toEqual(['img-1', 'img-3']);
		expect(libraryEvents.getLibraryView('')?.items.map((i) => i.id)).toEqual([
			'img-1',
		]);
	});
});
