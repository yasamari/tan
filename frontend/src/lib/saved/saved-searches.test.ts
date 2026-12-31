import { afterEach, describe, expect, it, vi } from 'vitest';
import type { ImageTagResponse } from '#lib/api/generated/model/index.ts';
import { savedSearchesStore } from '#lib/saved/saved-searches.svelte.ts';
import {
	getPrimaryRatingFromTags,
	isDetailSafe,
	isSafeRating,
} from '#lib/settings/safe-mode.svelte.ts';

function makeRatingTag(
	name: string,
	source: 'auto' | 'manual_added',
	confidence?: number,
): ImageTagResponse {
	return {
		tag_id: 1,
		name,
		category: 'rating',
		source,
		confidence,
		created_at: '2026-12-20T00:00:00Z',
		updated_at: '2026-12-20T00:00:00Z',
	};
}

describe('safe-mode rating resolution', () => {
	it('prefers manual_added rating tags over higher-confidence auto rating tags', () => {
		expect(isSafeRating('rating:g')).toBe(true);
		expect(isSafeRating('rating:s')).toBe(false);

		const tags = [
			makeRatingTag('rating:e', 'auto', 0.99),
			makeRatingTag('rating:g', 'manual_added'),
		];
		expect(getPrimaryRatingFromTags(tags)).toBe('rating:g');
		expect(isDetailSafe({ tags })).toBe(true);
	});
});

describe('savedSearchesStore', () => {
	afterEach(() => {
		vi.restoreAllMocks();
	});

	it('loads, creates, updates, reorders, and removes saved search items', async () => {
		const fetchSpy = vi.spyOn(globalThis, 'fetch');

		const item1 = {
			id: '00000000-0000-7000-8000-000000000001',
			name: 'ミク',
			tags: ['hatsune_miku'],
			exclude_tags: [],
			query: '',
			tagged: 'all',
			favorites_only: false,
			group_by: 'none',
			sort: 'newest',
			position: 0,
			created_at: '2026-12-29T00:00:00Z',
			updated_at: '2026-12-29T00:00:00Z',
		};
		const item2 = {
			...item1,
			id: '00000000-0000-7000-8000-000000000002',
			name: 'リン',
			tags: ['kagamine_rin'],
			position: 1,
		};

		fetchSpy.mockResolvedValueOnce(
			new Response(JSON.stringify({ items: [item1], favorites_count: 7 }), {
				status: 200,
				headers: { 'content-type': 'application/json' },
			}),
		);
		await savedSearchesStore.refresh({ includePreview: true });
		expect(savedSearchesStore.items).toHaveLength(1);
		expect(savedSearchesStore.favoritesCount).toBe(7);

		fetchSpy.mockResolvedValueOnce(
			new Response(JSON.stringify(item2), {
				status: 201,
				headers: { 'content-type': 'application/json' },
			}),
		);
		await savedSearchesStore.create({ name: 'リン', tags: ['kagamine_rin'] });
		expect(savedSearchesStore.items.map((i) => i.name)).toEqual([
			'ミク',
			'リン',
		]);

		fetchSpy.mockResolvedValueOnce(
			new Response(
				JSON.stringify({
					items: [
						{ ...item2, position: 0 },
						{ ...item1, position: 1 },
					],
				}),
				{ status: 200, headers: { 'content-type': 'application/json' } },
			),
		);
		await savedSearchesStore.reorder([item2.id, item1.id]);
		expect(savedSearchesStore.items.map((i) => i.name)).toEqual([
			'リン',
			'ミク',
		]);

		fetchSpy.mockResolvedValueOnce(new Response(null, { status: 204 }));
		await savedSearchesStore.remove(item2.id);
		expect(savedSearchesStore.items.map((i) => i.name)).toEqual(['ミク']);
	});
});
