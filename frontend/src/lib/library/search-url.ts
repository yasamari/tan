import {
	buildLibrarySearchUrl,
	getCachedTagCategory,
	getTagDisplay,
	normalizeTagInput,
	type SearchTagToken,
} from '#lib/tags/tag-meta.ts';

export type LibraryGroupBy = 'none' | 'post';

export type LibrarySortKey =
	| 'newest'
	| 'oldest'
	| 'posted_newest'
	| 'posted_oldest'
	| 'favorited_newest'
	| 'largest'
	| 'filename'
	| 'shuffle';

export type LibraryTaggedKey = 'all' | 'tagged' | 'untagged';

export const LIBRARY_SORT_LABELS: Record<LibrarySortKey, string> = {
	newest: '追加日時の新しい順',
	oldest: '追加日時の古い順',
	posted_newest: '投稿日時の新しい順',
	posted_oldest: '投稿日時の古い順',
	favorited_newest: 'お気に入り登録順',
	largest: 'サイズ順',
	filename: 'ファイル名順',
	shuffle: 'シャッフル',
};

export const VALID_LIBRARY_SORTS = new Set<LibrarySortKey>([
	'newest',
	'oldest',
	'posted_newest',
	'posted_oldest',
	'favorited_newest',
	'largest',
	'filename',
	'shuffle',
]);

export const VALID_LIBRARY_TAGGED = new Set<LibraryTaggedKey>([
	'all',
	'tagged',
	'untagged',
]);

export interface ParsedLibraryUrlState {
	tokens: SearchTagToken[];
	query: string;
	favoritesOnly: boolean;
	sort: LibrarySortKey;
	seed: string;
	tagged: LibraryTaggedKey;
	groupBy: LibraryGroupBy;
}

export interface SavedSearchLike {
	name?: string;
	tags: readonly string[];
	exclude_tags: readonly string[];
	query: string;
	tagged: string;
	favorites_only: boolean;
	group_by: string;
	sort: string;
}

export function generateShuffleSeed(): string {
	if (typeof crypto !== 'undefined' && 'getRandomValues' in crypto) {
		const bytes = new Uint8Array(4);
		crypto.getRandomValues(bytes);
		return Array.from(bytes, (b) => b.toString(16).padStart(2, '0')).join('');
	}
	return Math.random().toString(36).slice(2, 10);
}

export function parseLibraryUrlState(
	searchParams: Pick<URLSearchParams, 'get' | 'getAll'>,
): ParsedLibraryUrlState {
	const seen = new Set<string>();
	const tokens: SearchTagToken[] = [];
	for (const raw of searchParams.getAll('tags')) {
		const norm = normalizeTagInput(raw);
		if (norm && !seen.has(norm)) {
			seen.add(norm);
			tokens.push({
				name: norm,
				mode: 'include',
				category: getCachedTagCategory(norm),
			});
		}
	}
	for (const raw of searchParams.getAll('exclude')) {
		const norm = normalizeTagInput(raw);
		if (norm && !seen.has(norm)) {
			seen.add(norm);
			tokens.push({
				name: norm,
				mode: 'exclude',
				category: getCachedTagCategory(norm),
			});
		}
	}

	const query = (searchParams.get('q') ?? '').trim();
	const rawFav = (searchParams.get('favorites') ?? '').trim().toLowerCase();
	const favoritesOnly = rawFav === '1' || rawFav === 'true';

	const rawSort = searchParams.get('sort') as LibrarySortKey | null;
	const sort: LibrarySortKey =
		rawSort && VALID_LIBRARY_SORTS.has(rawSort) ? rawSort : 'newest';

	const rawSeed = (searchParams.get('seed') ?? '').trim().slice(0, 64);
	const seed = sort === 'shuffle' ? rawSeed : '';

	const rawTagged = searchParams.get('tagged') as LibraryTaggedKey | null;
	const tagged: LibraryTaggedKey =
		rawTagged && VALID_LIBRARY_TAGGED.has(rawTagged) ? rawTagged : 'all';

	const rawGroupBy = searchParams.get('group_by');
	const groupBy: LibraryGroupBy = rawGroupBy === 'post' ? 'post' : 'none';

	return { tokens, query, favoritesOnly, sort, seed, tagged, groupBy };
}

export function buildSavedSearchHref(search: SavedSearchLike): string {
	return buildLibrarySearchUrl({
		tags: [...search.tags],
		exclude: [...search.exclude_tags],
		q: search.query,
		favoritesOnly: search.favorites_only,
		tagged: search.tagged,
		groupBy: search.group_by,
		sort: search.sort,
		seed: search.sort === 'shuffle' ? generateShuffleSeed() : undefined,
	});
}

export function suggestSavedSearchName(criteria: {
	tokens: readonly SearchTagToken[];
	query: string;
	favoritesOnly: boolean;
	groupBy?: LibraryGroupBy;
}): string {
	const parts: string[] = [];
	const includes = criteria.tokens.filter((t) => t.mode === 'include');
	const excludes = criteria.tokens.filter((t) => t.mode === 'exclude');

	for (const token of includes.slice(0, 2)) {
		parts.push(getTagDisplay(token.name).label);
	}
	if (includes.length > 2) {
		parts.push(`+${includes.length - 2}`);
	}
	if (criteria.query.trim()) {
		parts.push(`「${criteria.query.trim()}」`);
	}
	if (criteria.favoritesOnly) {
		parts.push('お気に入り');
	}
	for (const token of excludes.slice(0, 1)) {
		parts.push(`-${getTagDisplay(token.name).label}`);
	}
	if (parts.length === 0 && criteria.groupBy === 'post') {
		parts.push('投稿まとめ一覧');
	}
	const joined = parts.join(' ・ ').trim();
	return (joined || '保存した検索').slice(0, 120);
}

export function summarizeSavedSearch(search: SavedSearchLike): string {
	const segments: string[] = [];
	if (search.favorites_only) {
		segments.push('お気に入りのみ');
	}
	if (search.tags.length > 0) {
		const labels = search.tags
			.slice(0, 3)
			.map((name) => getTagDisplay(name).label);
		segments.push(
			search.tags.length > 3
				? `${labels.join(', ')} 他${search.tags.length - 3}件`
				: labels.join(', '),
		);
	}
	if (search.exclude_tags.length > 0) {
		const labels = search.exclude_tags
			.slice(0, 2)
			.map((name) => `-${getTagDisplay(name).label}`);
		segments.push(labels.join(', '));
	}
	if (search.query.trim()) {
		segments.push(`キーワード: ${search.query.trim()}`);
	}
	if (search.tagged === 'tagged') {
		segments.push('タグ済み');
	} else if (search.tagged === 'untagged') {
		segments.push('未タグ');
	}
	if (search.group_by === 'post') {
		segments.push('投稿まとめ');
	}
	const sortKey = VALID_LIBRARY_SORTS.has(search.sort as LibrarySortKey)
		? (search.sort as LibrarySortKey)
		: 'newest';
	if (sortKey !== 'newest' || segments.length === 0) {
		segments.push(LIBRARY_SORT_LABELS[sortKey]);
	}
	return segments.join(' ・ ');
}
