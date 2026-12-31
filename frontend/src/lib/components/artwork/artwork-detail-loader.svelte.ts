import { ApiError } from '#lib/api/custom-fetch.ts';
import { getArtwork } from '#lib/api/generated/endpoints.ts';
import type {
	ArtworkDetailResponse,
	ImageTagResponse,
} from '#lib/api/generated/model/index.ts';
import { auth } from '#lib/auth/auth.svelte.ts';
import {
	updateArtworkPageFavorite,
	updateArtworkPageTags,
} from '#lib/components/artwork/artwork-detail.ts';
import { libraryEvents } from '#lib/library/events.svelte.ts';
import { goto } from '$app/navigation';

export interface LoadArtworkOptions {
	keepPrevious?: boolean;
	onResetUi?: () => void;
}

export class ArtworkDetailLoader {
	detail = $state<ArtworkDetailResponse | null>(null);
	loading = $state(true);
	notFound = $state(false);
	errorMessage = $state('');

	private loadSeq = 0;

	async load(id: string, options: LoadArtworkOptions = {}) {
		if (!id) return;
		const seq = ++this.loadSeq;
		const cached = libraryEvents.getDetailCache(id);

		if (cached) {
			this.detail = cached.detail;
			this.loading = false;
			this.notFound = false;
			this.errorMessage = '';
			if (cached.revision === libraryEvents.revision) {
				return;
			}
		} else {
			if (
				!options.keepPrevious &&
				!this.detail?.pages.some((p) => p.id === id)
			) {
				this.detail = null;
			}
			this.loading = true;
			this.notFound = false;
			this.errorMessage = '';
		}

		try {
			const res = await getArtwork(id);
			if (seq !== this.loadSeq) return;
			this.detail = res;
			libraryEvents.saveDetailCache(id, res);
		} catch (err: unknown) {
			if (seq !== this.loadSeq) return;
			if (cached) return;
			if (err instanceof ApiError) {
				if (err.status === 401) {
					auth.clearSession();
					await goto('/login', { replaceState: true });
					return;
				}
				if (err.status === 404 || err.status === 422) {
					this.notFound = true;
					this.detail = null;
					options.onResetUi?.();
					return;
				}
				this.errorMessage = err.detail;
				this.detail = null;
				options.onResetUi?.();
			} else {
				this.errorMessage = '作品情報の読み込みに失敗しました';
				this.detail = null;
				options.onResetUi?.();
			}
		} finally {
			if (seq === this.loadSeq) {
				this.loading = false;
			}
		}
	}

	applyTagsUpdate(targetImageId: string, nextTags: ImageTagResponse[]) {
		if (!this.detail) return;
		const updated = updateArtworkPageTags(this.detail, targetImageId, nextTags);
		this.detail = updated;
		libraryEvents.notifyChanged();
		libraryEvents.saveDetailCache(targetImageId, updated);
	}

	applyFavoriteUpdate(
		targetImageId: string,
		isFavorite: boolean,
		favoritedAt?: string,
	) {
		if (!this.detail) return;
		const updated = updateArtworkPageFavorite(
			this.detail,
			targetImageId,
			isFavorite,
			favoritedAt,
		);
		this.detail = updated;
		libraryEvents.updateImageFavorite(targetImageId, isFavorite, favoritedAt);
		libraryEvents.saveDetailCache(targetImageId, updated);
	}
}
