import {
	createSavedSearch,
	deleteSavedSearch,
	listSavedSearches,
	reorderSavedSearches,
	updateSavedSearch,
} from '#lib/api/generated/endpoints.ts';
import type {
	SavedSearchBody,
	SavedSearchResponse,
} from '#lib/api/generated/model/index.ts';

class SavedSearchesStore {
	items = $state<SavedSearchResponse[]>([]);
	favoritesCount = $state(0);
	loaded = $state(false);
	loading = $state(false);

	private fetchSeq = 0;

	async ensureLoaded(): Promise<void> {
		if (this.loaded || this.loading) return;
		await this.refresh({ includePreview: false, safeMode: false });
	}

	async refresh(
		opts: { includePreview?: boolean; safeMode?: boolean } = {},
	): Promise<SavedSearchResponse[]> {
		const seq = ++this.fetchSeq;
		this.loading = true;
		try {
			const res = await listSavedSearches({
				include_preview: opts.includePreview || undefined,
				safe_mode: opts.safeMode || undefined,
			});
			if (seq === this.fetchSeq) {
				this.items = res.items;
				this.favoritesCount = res.favorites_count;
				this.loaded = true;
			}
			return res.items;
		} finally {
			if (seq === this.fetchSeq) {
				this.loading = false;
			}
		}
	}

	async create(body: SavedSearchBody): Promise<SavedSearchResponse> {
		const created = await createSavedSearch(body);
		this.items = [...this.items, created];
		this.loaded = true;
		return created;
	}

	async update(
		id: string,
		body: SavedSearchBody,
	): Promise<SavedSearchResponse> {
		const updated = await updateSavedSearch(id, body);
		this.items = this.items.map((item) =>
			item.id === id
				? {
						...updated,
						match_count: updated.match_count ?? item.match_count,
						sample_images: updated.sample_images ?? item.sample_images,
					}
				: item,
		);
		return updated;
	}

	async remove(id: string): Promise<void> {
		await deleteSavedSearch(id);
		this.items = this.items.filter((item) => item.id !== id);
	}

	async reorder(ids: string[]): Promise<SavedSearchResponse[]> {
		const prevById = new Map(this.items.map((item) => [item.id, item]));
		const res = await reorderSavedSearches({ ids });
		this.items = res.items.map((item) => {
			const prev = prevById.get(item.id);
			if (!prev) return item;
			return {
				...item,
				match_count: item.match_count ?? prev.match_count,
				sample_images: item.sample_images ?? prev.sample_images,
			};
		});
		return this.items;
	}
}

export const savedSearchesStore = new SavedSearchesStore();
