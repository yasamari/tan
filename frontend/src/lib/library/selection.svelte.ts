export const MAX_BATCH_CHUNK_SIZE = 500;

export interface ToggleSelectionOptions {
	shiftKey?: boolean;
}

/**
 * Pure helper computing the next ordered selected IDs and anchor ID when toggling or Shift-selecting an item.
 */
export function computeNextSelection(
	currentSelectedIds: readonly string[],
	anchorId: string | null,
	targetId: string,
	orderedVisibleIds: readonly string[],
	options: ToggleSelectionOptions = {},
): { selectedIds: string[]; anchorId: string } {
	const currentSet = new Set(currentSelectedIds);
	const shouldSelect = !currentSet.has(targetId);

	if (options.shiftKey && anchorId && anchorId !== targetId) {
		const startIdx = orderedVisibleIds.indexOf(anchorId);
		const endIdx = orderedVisibleIds.indexOf(targetId);
		if (startIdx >= 0 && endIdx >= 0) {
			const lo = Math.min(startIdx, endIdx);
			const hi = Math.max(startIdx, endIdx);
			const rangeIds = orderedVisibleIds.slice(lo, hi + 1);
			if (shouldSelect) {
				const next = [...currentSelectedIds];
				for (const id of rangeIds) {
					if (!currentSet.has(id)) {
						currentSet.add(id);
						next.push(id);
					}
				}
				return { selectedIds: next, anchorId };
			}
			const rangeSet = new Set(rangeIds);
			return {
				selectedIds: currentSelectedIds.filter((id) => !rangeSet.has(id)),
				anchorId,
			};
		}
	}

	if (shouldSelect) {
		return {
			selectedIds: [...currentSelectedIds, targetId],
			anchorId: targetId,
		};
	}
	return {
		selectedIds: currentSelectedIds.filter((id) => id !== targetId),
		anchorId: targetId,
	};
}

/**
 * Expands selected item IDs to include all sibling pages when post grouping is active.
 */
export function expandSelectedImageIds(
	selectedIds: readonly string[],
	groupByPost: boolean,
	getArtworkPages?: (id: string) => ReadonlyArray<{ id: string }> | undefined,
): string[] {
	const seen = new Set<string>();
	const out: string[] = [];
	const push = (id: string) => {
		if (!id || seen.has(id)) return;
		seen.add(id);
		out.push(id);
	};

	for (const id of selectedIds) {
		if (groupByPost && getArtworkPages) {
			const pages = getArtworkPages(id);
			if (pages && pages.length > 0) {
				for (const p of pages) {
					push(p.id);
				}
				continue;
			}
		}
		push(id);
	}
	return out;
}

/**
 * Splits a list of IDs into bounded chunks (default 500) and runs an async batch callback sequentially.
 */
export async function runChunkedBatch<T>(
	ids: readonly string[],
	fn: (chunk: string[]) => Promise<T>,
	chunkSize = MAX_BATCH_CHUNK_SIZE,
): Promise<T[]> {
	const size = Math.max(1, chunkSize);
	const results: T[] = [];
	for (let start = 0; start < ids.length; start += size) {
		const chunk = ids.slice(start, start + size);
		results.push(await fn(chunk));
	}
	return results;
}

/**
 * Reactive Svelte 5 multi-selection controller for virtualized grids.
 */
export class GridSelectionController {
	modeActive = $state(false);
	selectedIds = $state<string[]>([]);
	anchorId = $state<string | null>(null);

	selectedSet = $derived(new Set(this.selectedIds));
	count = $derived(this.selectedIds.length);
	active = $derived(this.modeActive || this.selectedIds.length > 0);

	enter() {
		this.modeActive = true;
	}

	clear() {
		this.modeActive = false;
		this.selectedIds = [];
		this.anchorId = null;
	}

	deselectAll() {
		this.selectedIds = [];
		this.anchorId = null;
	}

	pruneToVisible(visibleIds: readonly string[]) {
		if (this.selectedIds.length === 0) return;
		const visibleSet = new Set(visibleIds);
		const hadSelection = this.selectedIds.length > 0;
		this.selectedIds = this.selectedIds.filter((id) => visibleSet.has(id));
		if (this.anchorId && !visibleSet.has(this.anchorId)) {
			this.anchorId = null;
		}
		if (hadSelection && this.selectedIds.length === 0) {
			this.modeActive = false;
		}
	}

	toggleMode() {
		if (this.active) {
			this.clear();
		} else {
			this.enter();
		}
	}

	isSelected(id: string): boolean {
		return this.selectedSet.has(id);
	}

	toggle(
		id: string,
		orderedVisibleIds: readonly string[],
		options: ToggleSelectionOptions = {},
	) {
		const next = computeNextSelection(
			this.selectedIds,
			this.anchorId,
			id,
			orderedVisibleIds,
			options,
		);
		this.selectedIds = next.selectedIds;
		this.anchorId = next.anchorId;
		if (next.selectedIds.length > 0) {
			this.modeActive = true;
		}
	}

	selectAll(orderedVisibleIds: readonly string[]) {
		const seen = new Set<string>();
		const next: string[] = [];
		for (const id of orderedVisibleIds) {
			if (id && !seen.has(id)) {
				seen.add(id);
				next.push(id);
			}
		}
		this.selectedIds = next;
		if (next.length > 0) {
			this.modeActive = true;
			this.anchorId = next[next.length - 1] ?? null;
		}
	}

	removeIds(removedIds: readonly string[]) {
		if (removedIds.length === 0 || this.selectedIds.length === 0) return;
		const removeSet = new Set(removedIds);
		this.selectedIds = this.selectedIds.filter((id) => !removeSet.has(id));
		if (this.anchorId && removeSet.has(this.anchorId)) {
			this.anchorId = null;
		}
		if (this.selectedIds.length === 0) {
			this.modeActive = false;
		}
	}
}
