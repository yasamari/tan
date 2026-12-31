import { describe, expect, it } from 'vitest';
import {
	computeNextSelection,
	expandSelectedImageIds,
	GridSelectionController,
	runChunkedBatch,
} from '#lib/library/selection.svelte.ts';

describe('computeNextSelection', () => {
	const visible = ['a', 'b', 'c', 'd', 'e', 'f'];

	it('toggles single items and updates anchorId', () => {
		const step1 = computeNextSelection([], null, 'b', visible);
		expect(step1).toEqual({ selectedIds: ['b'], anchorId: 'b' });

		const step2 = computeNextSelection(
			step1.selectedIds,
			step1.anchorId,
			'd',
			visible,
		);
		expect(step2).toEqual({ selectedIds: ['b', 'd'], anchorId: 'd' });

		const step3 = computeNextSelection(
			step2.selectedIds,
			step2.anchorId,
			'b',
			visible,
		);
		expect(step3).toEqual({ selectedIds: ['d'], anchorId: 'b' });
	});

	it('selects forward and backward inclusive ranges on Shift+click without duplicates', () => {
		const forward = computeNextSelection(['b'], 'b', 'e', visible, {
			shiftKey: true,
		});
		expect(forward.selectedIds).toEqual(['b', 'c', 'd', 'e']);
		expect(forward.anchorId).toBe('b');

		const backward = computeNextSelection(['e'], 'e', 'b', visible, {
			shiftKey: true,
		});
		expect(backward.selectedIds).toEqual(['e', 'b', 'c', 'd']);
		expect(backward.anchorId).toBe('e');
	});

	it('deselects inclusive range on Shift+click when target is already selected', () => {
		const res = computeNextSelection(
			['a', 'b', 'c', 'd', 'e'],
			'b',
			'd',
			visible,
			{ shiftKey: true },
		);
		expect(res.selectedIds).toEqual(['a', 'e']);
		expect(res.anchorId).toBe('b');
	});

	it('falls back to single toggle when anchor is missing from visible list', () => {
		const res = computeNextSelection(['x'], 'x', 'c', visible, {
			shiftKey: true,
		});
		expect(res).toEqual({ selectedIds: ['x', 'c'], anchorId: 'c' });
	});
});

describe('expandSelectedImageIds', () => {
	it('returns deduplicated IDs unchanged when post grouping is disabled', () => {
		expect(
			expandSelectedImageIds(['p1', 'p2', 'p1'], false, () => [
				{ id: 'p1' },
				{ id: 'p1_b' },
			]),
		).toEqual(['p1', 'p2']);
	});

	it('expands multi-page artwork covers into all ordered page IDs when groupByPost is enabled', () => {
		const pagesMap: Record<string, { id: string }[]> = {
			cover1: [{ id: 'cover1' }, { id: 'page2' }, { id: 'page3' }],
			solo: [{ id: 'solo' }],
		};
		expect(
			expandSelectedImageIds(
				['cover1', 'solo', 'unknown'],
				true,
				(id) => pagesMap[id],
			),
		).toEqual(['cover1', 'page2', 'page3', 'solo', 'unknown']);
	});
});

describe('runChunkedBatch', () => {
	it('splits large ID arrays into sequential chunks', async () => {
		const ids = Array.from({ length: 7 }, (_, i) => `id-${i}`);
		const seenChunks: string[][] = [];
		const out = await runChunkedBatch(
			ids,
			async (chunk) => {
				seenChunks.push(chunk);
				return chunk.length;
			},
			3,
		);
		expect(seenChunks).toEqual([
			['id-0', 'id-1', 'id-2'],
			['id-3', 'id-4', 'id-5'],
			['id-6'],
		]);
		expect(out).toEqual([3, 3, 1]);
	});
});

describe('GridSelectionController', () => {
	it('manages selection mode lifecycle, selectAll, and removeIds auto-exit', () => {
		const ctrl = new GridSelectionController();
		expect(ctrl.active).toBe(false);
		expect(ctrl.count).toBe(0);

		ctrl.toggle('img-1', ['img-1', 'img-2', 'img-3']);
		expect(ctrl.active).toBe(true);
		expect(ctrl.isSelected('img-1')).toBe(true);

		ctrl.toggle('img-3', ['img-1', 'img-2', 'img-3'], { shiftKey: true });
		expect(ctrl.selectedIds).toEqual(['img-1', 'img-2', 'img-3']);
		expect(ctrl.count).toBe(3);

		ctrl.removeIds(['img-1', 'img-2']);
		expect(ctrl.selectedIds).toEqual(['img-3']);
		expect(ctrl.active).toBe(true);

		ctrl.removeIds(['img-3']);
		expect(ctrl.selectedIds).toEqual([]);
		expect(ctrl.active).toBe(false);

		ctrl.selectAll(['a', 'b', 'a']);
		expect(ctrl.selectedIds).toEqual(['a', 'b']);

		ctrl.pruneToVisible(['b', 'c']);
		expect(ctrl.selectedIds).toEqual(['b']);
		expect(ctrl.active).toBe(true);

		ctrl.deselectAll();
		expect(ctrl.selectedIds).toEqual([]);
		expect(ctrl.anchorId).toBeNull();
		expect(ctrl.active).toBe(true);

		ctrl.clear();
		expect(ctrl.active).toBe(false);
		expect(ctrl.count).toBe(0);
	});
});
