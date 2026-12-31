import { listArtworks, listImages } from '#lib/api/generated/endpoints.ts';
import type {
	ArtworkDetailResponse,
	ArtworkPageSummaryResponse,
	ArtworkSummaryResponse,
	ImageSummaryResponse,
	ListArtworksParams,
	ListImagesParams,
	SimilarImageResponse,
} from '#lib/api/generated/model/index.ts';
import {
	artworkSummaryToImageSummary,
	updateArtworkPageFavorite,
} from '#lib/components/artwork/artwork-detail.ts';

export type LibraryDensity = 'compact' | 'comfortable' | 'large';

export interface LibraryNavContext {
	imageIds: string[];
	returnUrl: string;
	fromSimilar?: boolean;
}

export interface LibraryViewCache {
	search: string;
	items: ImageSummaryResponse[];
	nextCursor: string | undefined;
	density: LibraryDensity;
	scrollY: number;
	containerWidth?: number;
	scrollMargin?: number;
	revision: number;
}

export interface ArtworkDetailCacheEntry {
	detail: ArtworkDetailResponse;
	revision: number;
}

export interface SimilarArtworksCacheEntry {
	items: SimilarImageResponse[];
	hasEmbedding: boolean;
	revision: number;
}

export interface ArtworkScrollSnapshot {
	scrollY: number;
}

function setBoundedMapEntry<K, V>(
	map: Map<K, V>,
	key: K,
	value: V,
	maxSize: number,
) {
	map.delete(key);
	map.set(key, value);
	if (map.size > maxSize) {
		const oldest = map.keys().next().value;
		if (oldest !== undefined) {
			map.delete(oldest);
		}
	}
}

/** Returns a serializable copy of a detail navigation context for history state. */
export function cloneNavContext(context: LibraryNavContext): LibraryNavContext {
	return {
		imageIds: [...context.imageIds],
		returnUrl: context.returnUrl || '/',
		...(context.fromSimilar ? { fromSimilar: true } : {}),
	};
}

/** Returns true for unmodified primary-button mouse clicks on links. */
export function isPlainLeftClick(event: MouseEvent): boolean {
	return (
		event.button === 0 &&
		!event.metaKey &&
		!event.ctrlKey &&
		!event.shiftKey &&
		!event.altKey
	);
}

class LibraryEventsStore {
	revision = $state(0);
	backgroundRevision = $state(0);
	lastRemovedImage = $state<{ id: string; seq: number } | null>(null);
	navContext = $state<LibraryNavContext>({
		imageIds: [],
		returnUrl: '/',
	});
	private removedSeq = 0;
	private libraryViewCache = new Map<string, LibraryViewCache>();
	private pendingLibraryScrollRestore = false;
	private pendingLibraryFocusImageId: string | null = null;
	private navPagination: {
		mode: 'artworks' | 'images';
		search: string;
		params: Omit<ListImagesParams, 'cursor'> &
			Omit<ListArtworksParams, 'cursor'>;
		nextCursor?: string;
	} | null = null;
	private navLoadMorePromise: Promise<boolean> | null = null;
	private artworkScrollCache = new Map<string, ArtworkScrollSnapshot>();
	private detailCache = new Map<string, ArtworkDetailCacheEntry>();
	private artworkPagesCache = new Map<
		string,
		{ pages: ArtworkPageSummaryResponse[]; revision: number }
	>();
	private similarCache = new Map<string, SimilarArtworksCacheEntry>();
	private loadedImageUrls = new Set<string>();

	/** Increments the explicit user-mutation revision (uploads, deletes, restores). */
	notifyChanged() {
		this.revision += 1;
	}

	/** Increments the background SSE revision (imports, variant generation, tagging). */
	notifyBackgroundChanged() {
		this.backgroundRevision += 1;
	}

	/** Saves the currently visible artwork sequence and return URL for detail navigation. */
	setNavContext(imageIds: string[], returnUrl: string) {
		this.navContext = {
			imageIds: [...imageIds],
			returnUrl: returnUrl || '/',
		};
	}

	/** Records the active library query and cursor so artwork detail can load more pages seamlessly. */
	setNavPagination(
		search: string,
		mode: 'artworks' | 'images',
		params: Omit<ListImagesParams, 'cursor'>,
		nextCursor?: string,
	) {
		this.navPagination = {
			mode,
			search,
			params: { ...params },
			nextCursor,
		};
	}

	/** Fetches the next page of library items for continuous swiping in artwork detail. */
	async loadMoreForNav(): Promise<boolean> {
		const state = this.navPagination;
		if (!state?.nextCursor) return false;
		if (this.navLoadMorePromise) return this.navLoadMorePromise;

		const cursor = state.nextCursor;
		const search = state.search;
		const mode = state.mode;
		const params = state.params;

		const promise = (async () => {
			try {
				let resItems: ImageSummaryResponse[];
				let nextCursor: string | undefined;
				if (mode === 'artworks') {
					const res = await listArtworks({ ...params, cursor });
					this.rememberArtworkPages(res.items);
					resItems = res.items.map(artworkSummaryToImageSummary);
					nextCursor = res.next_cursor;
				} else {
					const res = await listImages({ ...params, cursor });
					resItems = res.items;
					nextCursor = res.next_cursor;
				}
				if (
					this.navPagination?.search !== search ||
					this.navPagination?.mode !== mode
				) {
					return false;
				}

				const existingIds = new Set(this.navContext.imageIds);
				const appendedItems = resItems.filter(
					(item) => !existingIds.has(item.id),
				);
				if (appendedItems.length > 0) {
					this.navContext = {
						...this.navContext,
						imageIds: [
							...this.navContext.imageIds,
							...appendedItems.map((item) => item.id),
						],
					};
				}

				this.navPagination = {
					...this.navPagination,
					nextCursor,
				};

				const cached = this.libraryViewCache.get(search);
				if (cached) {
					const cachedIds = new Set(cached.items.map((item) => item.id));
					const newCachedItems = resItems.filter(
						(item) => !cachedIds.has(item.id),
					);
					this.libraryViewCache.set(search, {
						...cached,
						items:
							newCachedItems.length > 0
								? [...cached.items, ...newCachedItems]
								: cached.items,
						nextCursor,
					});
				}
				return appendedItems.length > 0;
			} catch {
				return false;
			} finally {
				this.navLoadMorePromise = null;
			}
		})();

		this.navLoadMorePromise = promise;
		return promise;
	}

	/** Removes a deleted or rejected image ID from caches and active navigation context. */
	removeImageId(id: string) {
		this.removedSeq += 1;
		this.lastRemovedImage = { id, seq: this.removedSeq };
		this.artworkScrollCache.delete(id);
		this.detailCache.delete(id);
		for (const [key, entry] of this.detailCache) {
			if (entry.detail.pages.some((p) => p.id === id)) {
				this.detailCache.delete(key);
			}
		}
		this.artworkPagesCache.delete(id);
		for (const [key, entry] of this.artworkPagesCache) {
			if (entry.pages.some((p) => p.id === id)) {
				this.artworkPagesCache.delete(key);
			}
		}
		this.similarCache.delete(id);
		for (const [key, cached] of this.libraryViewCache) {
			if (cached.items.some((item) => item.id === id)) {
				this.libraryViewCache.set(key, {
					...cached,
					items: cached.items.filter((item) => item.id !== id),
				});
			}
		}
		if (!this.navContext.imageIds.includes(id)) return;
		this.navContext = {
			...this.navContext,
			imageIds: this.navContext.imageIds.filter((item) => item !== id),
		};
	}

	/** Caches lightweight ordered pages from artwork listings for instant swipe previews. */
	rememberArtworkPages(artworks: readonly ArtworkSummaryResponse[]) {
		for (const artwork of artworks) {
			const pages = artwork.pages;
			const entry = { pages, revision: this.revision };
			setBoundedMapEntry(this.artworkPagesCache, artwork.id, entry, 240);
			for (const p of pages) {
				if (p.id !== artwork.id) {
					setBoundedMapEntry(this.artworkPagesCache, p.id, entry, 240);
				}
			}
		}
	}

	/** Returns cached page summaries for an artwork ID when still fresh for the current revision. */
	getArtworkPages(id: string): ArtworkPageSummaryResponse[] | undefined {
		const cachedDetail = this.detailCache.get(id);
		if (cachedDetail && cachedDetail.revision === this.revision) {
			return cachedDetail.detail.pages;
		}
		const cachedPages = this.artworkPagesCache.get(id);
		if (cachedPages && cachedPages.revision === this.revision) {
			return cachedPages.pages;
		}
		return undefined;
	}

	/** Records an image URL as loaded so remounted views avoid fade-in flicker. */
	markUrlLoaded(url: string | undefined) {
		if (!url) return;
		this.loadedImageUrls.add(url);
		if (this.loadedImageUrls.size > 500) {
			const oldest = this.loadedImageUrls.values().next().value;
			if (oldest !== undefined) {
				this.loadedImageUrls.delete(oldest);
			}
		}
	}

	/** Returns true if an image URL has already finished loading in this session. */
	hasLoadedUrl(url: string | undefined): boolean {
		return Boolean(url && this.loadedImageUrls.has(url));
	}

	/** Caches an artwork detail response under every page ID in the artwork for instant navigation. */
	/** Updates favorite status across cached detail, page summaries, and library view entries. */
	updateImageFavorite(id: string, isFavorite: boolean, favoritedAt?: string) {
		const effectiveAt = isFavorite
			? (favoritedAt ?? new Date().toISOString())
			: undefined;
		for (const [key, entry] of this.detailCache) {
			if (entry.detail.pages.some((p) => p.id === id)) {
				this.detailCache.set(key, {
					detail: updateArtworkPageFavorite(
						entry.detail,
						id,
						isFavorite,
						effectiveAt,
					),
					revision: entry.revision,
				});
			}
		}
		for (const [key, entry] of this.artworkPagesCache) {
			if (entry.pages.some((p) => p.id === id)) {
				this.artworkPagesCache.set(key, {
					pages: entry.pages.map((p) =>
						p.id === id
							? {
									...p,
									is_favorite: isFavorite,
									favorited_at: effectiveAt,
								}
							: p,
					),
					revision: entry.revision,
				});
			}
		}
		for (const [search, cached] of this.libraryViewCache) {
			const touchesFavQuery =
				search.includes('favorites=1') ||
				search.includes('favorites=true') ||
				search.includes('sort=favorited_newest');
			if (touchesFavQuery) {
				this.libraryViewCache.delete(search);
				continue;
			}
			let touched = false;
			const nextItems = cached.items.map((item) => {
				const pages = this.artworkPagesCache.get(item.id)?.pages;
				if (pages && pages.length > 1 && pages.some((p) => p.id === id)) {
					touched = true;
					const anyFav = pages.some((p) => p.is_favorite);
					let latestAt: string | undefined;
					for (const p of pages) {
						if (
							p.is_favorite &&
							p.favorited_at &&
							(!latestAt || p.favorited_at > latestAt)
						) {
							latestAt = p.favorited_at;
						}
					}
					return {
						...item,
						is_favorite: anyFav,
						favorited_at: anyFav ? (latestAt ?? effectiveAt) : undefined,
					};
				}
				if (item.id === id) {
					touched = true;
					return {
						...item,
						is_favorite: isFavorite,
						favorited_at: effectiveAt,
					};
				}
				return item;
			});
			if (touched) {
				this.libraryViewCache.set(search, {
					...cached,
					items: nextItems,
				});
			}
		}
	}

	/** Caches an artwork detail response under every page ID in the artwork for instant navigation. */
	saveDetailCache(id: string, detail: ArtworkDetailResponse) {
		const entry: ArtworkDetailCacheEntry = {
			detail,
			revision: this.revision,
		};
		setBoundedMapEntry(this.detailCache, id, entry, 60);
		if (detail.id !== id) {
			setBoundedMapEntry(this.detailCache, detail.id, entry, 60);
		}
		const pagesEntry = { pages: detail.pages, revision: this.revision };
		setBoundedMapEntry(this.artworkPagesCache, detail.id, pagesEntry, 240);
		for (const p of detail.pages) {
			setBoundedMapEntry(this.detailCache, p.id, entry, 60);
			setBoundedMapEntry(this.artworkPagesCache, p.id, pagesEntry, 240);
		}
	}

	/** Returns a cached artwork detail response if available. */
	getDetailCache(id: string): ArtworkDetailCacheEntry | null {
		return this.detailCache.get(id) ?? null;
	}

	/** Caches similar artworks for an artwork ID to avoid loading flashes on back navigation. */
	saveSimilarCache(
		id: string,
		items: SimilarImageResponse[],
		hasEmbedding: boolean,
	) {
		setBoundedMapEntry(
			this.similarCache,
			id,
			{
				items: [...items],
				hasEmbedding,
				revision: this.revision,
			},
			30,
		);
	}

	/** Returns cached similar artworks for an artwork ID if available. */
	getSimilarCache(id: string): SimilarArtworksCacheEntry | null {
		return this.similarCache.get(id) ?? null;
	}

	/** Caches the current library listing and scroll offset before leaving the page. */
	saveLibraryView(view: LibraryViewCache) {
		setBoundedMapEntry(
			this.libraryViewCache,
			view.search,
			{
				...view,
				items: [...view.items],
			},
			5,
		);
	}

	/** Returns the cached library view when its URL search string matches. */
	getLibraryView(search: string): LibraryViewCache | null {
		return this.libraryViewCache.get(search) ?? null;
	}

	/** Clears cached library and similar-artwork views (e.g. when toggling safe mode). */
	clearBrowseCaches() {
		this.libraryViewCache.clear();
		this.similarCache.clear();
		this.navPagination = null;
	}

	/** Marks that the next return to the library route should restore scroll position. */
	requestLibraryScrollRestore() {
		this.pendingLibraryScrollRestore = true;
	}

	/** Consumes the explicit library scroll-restore request flag. */
	consumeLibraryScrollRestore(): boolean {
		const requested = this.pendingLibraryScrollRestore;
		this.pendingLibraryScrollRestore = false;
		return requested;
	}

	/** Records the last viewed artwork ID so returning to the library smoothly scrolls to it. */
	requestLibraryFocusImage(imageId: string) {
		if (!imageId) return;
		this.pendingLibraryFocusImageId = imageId;
		this.pendingLibraryScrollRestore = true;
	}

	/** Consumes and returns the pending focus artwork ID for library return scrolling. */
	consumeLibraryFocusImage(): string | null {
		const id = this.pendingLibraryFocusImageId;
		this.pendingLibraryFocusImageId = null;
		return id;
	}

	/** Saves scroll and bottom-sheet position for an artwork detail view before leaving it. */
	saveArtworkScroll(imageId: string, snapshot: ArtworkScrollSnapshot) {
		if (!imageId) return;
		this.artworkScrollCache.set(imageId, snapshot);
	}

	/** Returns the saved scroll snapshot for an artwork detail view without consuming it. */
	peekArtworkScroll(imageId: string): ArtworkScrollSnapshot | null {
		return this.artworkScrollCache.get(imageId) ?? null;
	}

	/** Consumes and returns the saved scroll snapshot for an artwork detail view. */
	consumeArtworkScroll(imageId: string): ArtworkScrollSnapshot | null {
		const saved = this.artworkScrollCache.get(imageId) ?? null;
		this.artworkScrollCache.delete(imageId);
		return saved;
	}
}

/** Restores vertical window scroll position once document height can accommodate it. */
export function scheduleWindowScrollRestore(
	targetY: number,
	onDone: () => void,
	maxAttempts = 10,
): () => void {
	if (typeof window === 'undefined') {
		onDone();
		return () => {};
	}
	let cancelled = false;
	let attempts = 0;

	const tryRestore = () => {
		if (cancelled) return;
		const maxScroll = Math.max(
			0,
			document.documentElement.scrollHeight - window.innerHeight,
		);
		if (maxScroll >= targetY || attempts >= maxAttempts) {
			window.scrollTo({
				top: Math.min(targetY, maxScroll),
				behavior: 'instant',
			});
			onDone();
			return;
		}
		attempts += 1;
		requestAnimationFrame(tryRestore);
	};

	requestAnimationFrame(tryRestore);
	return () => {
		cancelled = true;
	};
}

const SCROLL_CANCEL_KEYS = new Set([
	'ArrowUp',
	'ArrowDown',
	'PageUp',
	'PageDown',
	'Home',
	'End',
	' ',
]);

/**
 * Smoothly animates vertical window scroll to `targetY` with distance-proportional
 * duration and instant cancellation on user touch, pointer, wheel, or scroll-key input.
 */
export function animateWindowScrollTo(
	targetY: number,
	onDone?: () => void,
): () => void {
	if (typeof window === 'undefined') {
		onDone?.();
		return () => {};
	}

	const maxScroll = Math.max(
		0,
		document.documentElement.scrollHeight - window.innerHeight,
	);
	const clampedTarget = Math.max(0, Math.min(targetY, maxScroll));
	const startY = window.scrollY;
	const delta = clampedTarget - startY;

	if (
		Math.abs(delta) < 2 ||
		window.matchMedia('(prefers-reduced-motion: reduce)').matches
	) {
		window.scrollTo({ top: clampedTarget, behavior: 'instant' });
		onDone?.();
		return () => {};
	}

	const distance = Math.abs(delta);
	const duration = Math.min(
		1500,
		Math.max(280, Math.round(220 + distance * 0.25)),
	);
	const startTime = performance.now();

	let rafId: number | null = null;
	let finished = false;

	const cleanup = () => {
		if (rafId !== null) {
			cancelAnimationFrame(rafId);
			rafId = null;
		}
		window.removeEventListener('pointerdown', handleCancel);
		window.removeEventListener('touchstart', handleCancel);
		window.removeEventListener('wheel', handleCancel);
		window.removeEventListener('keydown', handleKeydown);
	};

	const stop = () => {
		if (finished) return;
		finished = true;
		cleanup();
		onDone?.();
	};

	const handleCancel = () => {
		stop();
	};

	const handleKeydown = (event: KeyboardEvent) => {
		if (SCROLL_CANCEL_KEYS.has(event.key)) {
			stop();
		}
	};

	window.addEventListener('pointerdown', handleCancel, { passive: true });
	window.addEventListener('touchstart', handleCancel, { passive: true });
	window.addEventListener('wheel', handleCancel, { passive: true });
	window.addEventListener('keydown', handleKeydown);

	const step = (now: number) => {
		if (finished) return;
		const elapsed = now - startTime;
		const progress = Math.min(1, elapsed / duration);
		// easeOutCubic: brisk departure, gentle deceleration onto the target card.
		const eased = 1 - (1 - progress) ** 3;
		window.scrollTo({
			top: startY + delta * eased,
			behavior: 'instant',
		});
		if (progress >= 1) {
			stop();
			return;
		}
		rafId = requestAnimationFrame(step);
	};

	rafId = requestAnimationFrame(step);
	return () => {
		if (!finished) {
			finished = true;
			cleanup();
		}
	};
}

export const libraryEvents = new LibraryEventsStore();
