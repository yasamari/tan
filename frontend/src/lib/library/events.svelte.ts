import type {
	ImageDetailResponse,
	ImageSummaryResponse,
	SimilarImageResponse,
} from '#lib/api/generated/model/index.ts';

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
	detail: ImageDetailResponse;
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
	private artworkScrollCache = new Map<string, ArtworkScrollSnapshot>();
	private detailCache = new Map<string, ArtworkDetailCacheEntry>();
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

	/** Removes a deleted or rejected image ID from caches and active navigation context. */
	removeImageId(id: string) {
		this.removedSeq += 1;
		this.lastRemovedImage = { id, seq: this.removedSeq };
		this.artworkScrollCache.delete(id);
		this.detailCache.delete(id);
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

	/** Caches an artwork detail response for instant back/forward navigation. */
	saveDetailCache(id: string, detail: ImageDetailResponse) {
		setBoundedMapEntry(
			this.detailCache,
			id,
			{ detail, revision: this.revision },
			30,
		);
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

export const libraryEvents = new LibraryEventsStore();
