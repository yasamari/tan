export type ThemeMode = 'system' | 'light' | 'dark';

const STORAGE_KEY = 'tan:theme-mode';

function isThemeMode(value: unknown): value is ThemeMode {
	return value === 'system' || value === 'light' || value === 'dark';
}

class ThemeStore {
	mode = $state<ThemeMode>('system');
	#initialized = false;

	init(): void {
		if (this.#initialized || typeof window === 'undefined') return;
		this.#initialized = true;

		const stored = window.localStorage.getItem(STORAGE_KEY);
		if (isThemeMode(stored)) {
			this.mode = stored;
		}
		this.apply();
	}

	setMode(next: ThemeMode): void {
		this.mode = next;
		if (typeof window !== 'undefined') {
			window.localStorage.setItem(STORAGE_KEY, next);
		}
		this.apply();
	}

	cycle(): void {
		const order: ThemeMode[] = ['system', 'light', 'dark'];
		const next = order[(order.indexOf(this.mode) + 1) % order.length];
		this.setMode(next);
	}

	private apply(): void {
		if (typeof document === 'undefined') return;
		const root = document.documentElement;
		if (this.mode === 'system') {
			delete root.dataset.theme;
		} else {
			root.dataset.theme = this.mode;
		}
	}
}

export const theme = new ThemeStore();
