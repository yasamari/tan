import { describe, expect, it } from 'vitest';
import {
	formatTagDisplay,
	getCachedTagCategory,
	getTagCategoryMeta,
	getTagDisplay,
	isTagCategory,
	normalizeTagInput,
	rememberTagCategories,
} from '#lib/tags/tag-meta.ts';

describe('tag-meta helpers', () => {
	it('normalizes whitespace and casing into canonical Danbooru tag identifiers', () => {
		expect(normalizeTagInput('  Hatsune   Miku  ')).toBe('hatsune_miku');
		expect(normalizeTagInput('')).toBe('');
		expect(normalizeTagInput('rating:G')).toBe('rating:g');
	});

	it('formats rating tags and snake_case general tags cleanly', () => {
		expect(formatTagDisplay('rating:g')).toBe('General');
		expect(formatTagDisplay('rating:s')).toBe('Sensitive');
		expect(formatTagDisplay('rating:q')).toBe('Questionable');
		expect(formatTagDisplay('rating:e')).toBe('Explicit');
		expect(formatTagDisplay('long_hair')).toBe('long hair');
	});

	it('caches categories and translations and resolves preferred Japanese labels', () => {
		rememberTagCategories([
			{
				name: 'hakurei_reimu',
				category: 'character',
				translations: { ja: '博麗霊夢' },
			},
		]);

		expect(getCachedTagCategory('Hakurei Reimu')).toBe('character');
		expect(getTagDisplay('hakurei_reimu')).toEqual({
			label: '博麗霊夢',
			original: 'hakurei reimu',
			hasTranslation: true,
		});
		expect(getTagDisplay('solo', { ja: 'solo' })).toEqual({
			label: 'solo',
			original: 'solo',
			hasTranslation: false,
		});
	});

	it('validates tag categories and falls back to general metadata for unknown categories', () => {
		expect(isTagCategory('artist')).toBe(true);
		expect(isTagCategory('unknown')).toBe(false);
		expect(getTagCategoryMeta('copyright').id).toBe('copyright');
		expect(getTagCategoryMeta('invalid').id).toBe('general');
	});
});
