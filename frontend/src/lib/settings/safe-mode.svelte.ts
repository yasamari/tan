import { libraryEvents } from '#lib/library/events.svelte.ts';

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
