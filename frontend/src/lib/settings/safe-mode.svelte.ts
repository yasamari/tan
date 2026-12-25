import type {
	ArtworkPageDetailResponse,
	ImageTagResponse,
} from '#lib/api/generated/model/index.ts';
import { libraryEvents } from '#lib/library/events.svelte.ts';

export const SAFE_MODE_RATING = 'rating:g';

export function isSafeRating(rating?: string | null): boolean {
	return rating === SAFE_MODE_RATING;
}

export function getPrimaryRatingFromTags(
	tags?: ReadonlyArray<ImageTagResponse> | null,
): string | undefined {
	if (!tags || tags.length === 0) return undefined;
	let best: ImageTagResponse | undefined;
	for (const tg of tags) {
		if (tg.category !== 'rating') continue;
		if (!best) {
			best = tg;
			continue;
		}
		const tgManual = tg.source === 'manual_added';
		const bestManual = best.source === 'manual_added';
		if (tgManual !== bestManual) {
			if (tgManual) best = tg;
			continue;
		}
		const tgConf = tg.confidence ?? -1;
		const bestConf = best.confidence ?? -1;
		if (tgConf !== bestConf) {
			if (tgConf > bestConf) best = tg;
			continue;
		}
		if (tg.name < best.name) {
			best = tg;
		}
	}
	return best?.name;
}

export function isDetailSafe(
	detail?: Pick<ArtworkPageDetailResponse, 'tags'> | null,
): boolean {
	return isSafeRating(getPrimaryRatingFromTags(detail?.tags));
}

const STORAGE_KEY = 'tan.safeMode';

function readStoredSafeMode(): boolean {
	if (typeof window === 'undefined') return false;
	try {
		return window.localStorage.getItem(STORAGE_KEY) === '1';
	} catch {
		return false;
	}
}

class SafeModeStore {
	enabled = $state(readStoredSafeMode());

	constructor() {
		if (typeof window !== 'undefined') {
			window.addEventListener('storage', (event) => {
				if (event.key !== STORAGE_KEY) return;
				const next = event.newValue === '1';
				if (next !== this.enabled) {
					libraryEvents.clearBrowseCaches();
					this.enabled = next;
				}
			});
		}
	}

	set(next: boolean) {
		if (this.enabled === next) return;
		this.enabled = next;
		libraryEvents.clearBrowseCaches();
		if (typeof window !== 'undefined') {
			try {
				if (next) {
					window.localStorage.setItem(STORAGE_KEY, '1');
				} else {
					window.localStorage.removeItem(STORAGE_KEY);
				}
			} catch {
				// Ignore storage errors (e.g. private browsing restrictions).
			}
		}
	}

	toggle() {
		this.set(!this.enabled);
	}
}

export const safeMode = new SafeModeStore();
