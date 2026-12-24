export type TagCategory =
	| 'copyright'
	| 'character'
	| 'artist'
	| 'style'
	| 'rating'
	| 'general'
	| 'meta';

export const TAG_CATEGORY_ORDER: TagCategory[] = [
	'copyright',
	'character',
	'artist',
	'style',
	'rating',
	'general',
	'meta',
];

export interface TagCategoryMeta {
	id: TagCategory;
	label: string;
	icon: string;
	toneClass: string;
}

export const TAG_CATEGORY_META: Record<TagCategory, TagCategoryMeta> = {
	copyright: {
		id: 'copyright',
		label: '作品',
		icon: 'auto_stories',
		toneClass: 'tag-tone-copyright',
	},
	character: {
		id: 'character',
		label: 'キャラクター',
		icon: 'face',
		toneClass: 'tag-tone-character',
	},
	artist: {
		id: 'artist',
		label: '作者',
		icon: 'brush',
		toneClass: 'tag-tone-artist',
	},
	style: {
		id: 'style',
		label: 'スタイル',
		icon: 'palette',
		toneClass: 'tag-tone-style',
	},
	rating: {
		id: 'rating',
		label: 'レーティング',
		icon: 'shield',
		toneClass: 'tag-tone-rating',
	},
	general: {
		id: 'general',
		label: '一般',
		icon: 'tag',
		toneClass: 'tag-tone-general',
	},
	meta: {
		id: 'meta',
		label: 'メタ',
		icon: 'info',
		toneClass: 'tag-tone-meta',
	},
};

export function isTagCategory(value: string): value is TagCategory {
	return value in TAG_CATEGORY_META;
}

export function getTagCategoryMeta(category?: string | null): TagCategoryMeta {
	if (category && isTagCategory(category)) {
		return TAG_CATEGORY_META[category];
	}
	return TAG_CATEGORY_META.general;
}

const RATING_LABELS: Record<string, string> = {
	'rating:g': 'General',
	'rating:s': 'Sensitive',
	'rating:q': 'Questionable',
	'rating:e': 'Explicit',
};

/** Formats a canonical Danbooru tag name for display. */
export function formatTagDisplay(name: string): string {
	const mapped = RATING_LABELS[name.toLowerCase()];
	if (mapped) return mapped;
	return name.replaceAll('_', ' ');
}

export interface TagDisplayInfo {
	label: string;
	original: string;
	hasTranslation: boolean;
}

/**
 * Resolves the display label for a tag, preferring the translation for `lang` (default `'ja'`)
 * and falling back to the formatted canonical tag name.
 */
export function getTagDisplay(
	name: string,
	translations?: Record<string, string> | null,
	lang = 'ja',
): TagDisplayInfo {
	const original = formatTagDisplay(name);
	const translated =
		translations?.[lang]?.trim() ?? getCachedTagTranslation(name, lang);
	if (translated && translated.toLowerCase() !== original.toLowerCase()) {
		return {
			label: translated,
			original,
			hasTranslation: true,
		};
	}
	return {
		label: original,
		original,
		hasTranslation: false,
	};
}

/** Canonicalizes user input into a normalized Danbooru tag identifier. */
export function normalizeTagInput(raw: string): string {
	return raw.trim().replace(/\s+/g, '_').toLowerCase();
}

const tagCategoryCache = new Map<string, string>();
const tagTranslationCache = new Map<string, Record<string, string>>();

/** Caches a tag's category in memory so URL-hydrated search chips keep their colors. */
export function rememberTagCategory(name: string, category?: string | null) {
	const norm = normalizeTagInput(name);
	if (!norm || !category || !isTagCategory(category)) return;
	tagCategoryCache.set(norm, category);
}

/** Caches a tag's translations in memory so URL-hydrated search chips keep their display labels. */
export function rememberTagTranslation(
	name: string,
	translations?: Record<string, string> | null,
) {
	const norm = normalizeTagInput(name);
	if (!norm || !translations) return;
	const existing = tagTranslationCache.get(norm);
	const merged: Record<string, string> = existing ? { ...existing } : {};
	let changed = false;
	for (const [lang, label] of Object.entries(translations)) {
		const trimmed = label?.trim();
		if (trimmed && merged[lang] !== trimmed) {
			merged[lang] = trimmed;
			changed = true;
		}
	}
	if (changed || !existing) {
		if (Object.keys(merged).length > 0) {
			tagTranslationCache.set(norm, merged);
		}
	}
}

/** Caches categories and translations for a batch of tag records. */
export function rememberTagCategories(
	items: ReadonlyArray<{
		name: string;
		category?: string | null;
		translations?: Record<string, string> | null;
	}>,
) {
	for (const item of items) {
		rememberTagCategory(item.name, item.category);
		rememberTagTranslation(item.name, item.translations);
	}
}

/** Returns a previously cached category for a tag name, if known. */
export function getCachedTagCategory(name: string): TagCategory | undefined {
	const cat = tagCategoryCache.get(normalizeTagInput(name));
	return cat && isTagCategory(cat) ? cat : undefined;
}

/** Returns a previously cached translation for a tag name and language, if known. */
export function getCachedTagTranslation(
	name: string,
	lang = 'ja',
): string | undefined {
	return tagTranslationCache.get(normalizeTagInput(name))?.[lang];
}

export interface SearchTagToken {
	name: string;
	mode: 'include' | 'exclude';
	category?: string;
}

export interface LibrarySearchLinkOptions {
	tags?: string[];
	exclude?: string[];
	q?: string;
	sort?: string;
	seed?: string;
	tagged?: string;
	groupBy?: string;
	postId?: string;
}

/** Builds a `/` Library URL preserving tag filters and query options. */
export function buildLibrarySearchUrl(opts: LibrarySearchLinkOptions): string {
	const params = new URLSearchParams();
	for (const t of opts.tags ?? []) {
		const norm = normalizeTagInput(t);
		if (norm) params.append('tags', norm);
	}
	for (const t of opts.exclude ?? []) {
		const norm = normalizeTagInput(t);
		if (norm) params.append('exclude', norm);
	}
	const q = opts.q?.trim();
	if (q) params.set('q', q);
	if (opts.sort && opts.sort !== 'newest') params.set('sort', opts.sort);
	if (opts.sort === 'shuffle' && opts.seed) params.set('seed', opts.seed);
	if (opts.tagged && opts.tagged !== 'all') params.set('tagged', opts.tagged);
	if (opts.groupBy && opts.groupBy !== 'none')
		params.set('group_by', opts.groupBy);
	const postId = opts.postId?.trim();
	if (postId) params.set('post_id', postId);

	const qs = params.toString();
	return qs ? `/?${qs}` : '/';
}
