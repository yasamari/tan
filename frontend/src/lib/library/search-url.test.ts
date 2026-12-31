import { describe, expect, it } from 'vitest';
import {
	buildSavedSearchHref,
	parseLibraryUrlState,
	suggestSavedSearchName,
	summarizeSavedSearch,
} from '#lib/library/search-url.ts';
import {
	buildLibrarySearchUrl,
	rememberTagCategories,
} from '#lib/tags/tag-meta.ts';

describe('parseLibraryUrlState & buildLibrarySearchUrl', () => {
	it('round-trips tags, exclusions, keyword, favorites, grouping, and sort options', () => {
		const url = buildLibrarySearchUrl({
			tags: ['Hatsune Miku', '1girl', 'hatsune_miku'],
			exclude: ['comic'],
			q: '冬空',
			favoritesOnly: true,
			sort: 'favorited_newest',
			tagged: 'tagged',
			groupBy: 'post',
		});

		const parsed = parseLibraryUrlState(
			new URL(`http://localhost${url}`).searchParams,
		);
		expect(parsed.tokens.map((t) => ({ name: t.name, mode: t.mode }))).toEqual([
			{ name: 'hatsune_miku', mode: 'include' },
			{ name: '1girl', mode: 'include' },
			{ name: 'comic', mode: 'exclude' },
		]);
		expect(parsed.query).toBe('冬空');
		expect(parsed.favoritesOnly).toBe(true);
		expect(parsed.sort).toBe('favorited_newest');
		expect(parsed.tagged).toBe('tagged');
		expect(parsed.groupBy).toBe('post');
	});

	it('falls back safely on invalid sort/group values and drops seed when sort is not shuffle', () => {
		const parsed = parseLibraryUrlState(
			new URLSearchParams(
				'sort=invalid_sort&seed=abcd&favorites=false&group_by=unknown',
			),
		);
		expect(parsed.sort).toBe('newest');
		expect(parsed.seed).toBe('');
		expect(parsed.favoritesOnly).toBe(false);
		expect(parsed.groupBy).toBe('none');
	});

	it('preserves shuffle seed when sort=shuffle', () => {
		const url = buildLibrarySearchUrl({
			sort: 'shuffle',
			seed: 'deadbeef',
		});
		expect(url).toBe('/?sort=shuffle&seed=deadbeef');
		const parsed = parseLibraryUrlState(
			new URL(`http://localhost${url}`).searchParams,
		);
		expect(parsed.sort).toBe('shuffle');
		expect(parsed.seed).toBe('deadbeef');
	});
});

describe('saved search URL & summaries', () => {
	it('builds saved search hrefs and readable Japanese summaries', () => {
		rememberTagCategories([
			{
				name: 'hatsune_miku',
				category: 'character',
				translations: { ja: '初音ミク' },
			},
		]);

		const preset = {
			name: 'ミクお気に入り',
			tags: ['hatsune_miku'],
			exclude_tags: ['monochrome'],
			query: 'sky',
			tagged: 'all',
			favorites_only: true,
			group_by: 'post',
			sort: 'favorited_newest',
		};

		const href = buildSavedSearchHref(preset);
		const params = new URL(`http://localhost${href}`).searchParams;
		expect(params.getAll('tags')).toEqual(['hatsune_miku']);
		expect(params.getAll('exclude')).toEqual(['monochrome']);
		expect(params.get('q')).toBe('sky');
		expect(params.get('favorites')).toBe('1');
		expect(params.get('group_by')).toBe('post');
		expect(params.get('sort')).toBe('favorited_newest');

		const summary = summarizeSavedSearch(preset);
		expect(summary).toContain('お気に入りのみ');
		expect(summary).toContain('初音ミク');
		expect(summary).toContain('-monochrome');
		expect(summary).toContain('キーワード: sky');
		expect(summary).toContain('投稿まとめ');
		expect(summary).toContain('お気に入り登録順');
	});

	it('suggests concise names from active library criteria', () => {
		rememberTagCategories([
			{
				name: 'hatsune_miku',
				category: 'character',
				translations: { ja: '初音ミク' },
			},
		]);

		expect(
			suggestSavedSearchName({
				tokens: [{ name: 'hatsune_miku', mode: 'include' }],
				query: 'ライブ',
				favoritesOnly: true,
			}),
		).toBe('初音ミク ・ 「ライブ」 ・ お気に入り');

		expect(
			suggestSavedSearchName({
				tokens: [],
				query: '',
				favoritesOnly: false,
				groupBy: 'post',
			}),
		).toBe('投稿まとめ一覧');
	});
});
