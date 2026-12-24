import { Variant } from '@materialx/material-color-utilities';
import {
	applyMaterial3Theme,
	DEFAULT_CUSTOM_HEX,
	DEFAULT_SEED_HEX,
	detectDeviceAccentColor,
	findThemePreset,
	normalizeHexColor,
	type PresetId,
	parseResolvedCssColorToHex,
} from './material-theme.ts';

export type ThemeMode = 'system' | 'light' | 'dark';
export type AccentSource = 'default' | 'device' | 'preset' | 'custom';

const MODE_STORAGE_KEY = 'tan:theme-mode';
const ACCENT_SOURCE_STORAGE_KEY = 'tan:accent-source';
const ACCENT_PRESET_STORAGE_KEY = 'tan:accent-preset';
const ACCENT_CUSTOM_STORAGE_KEY = 'tan:accent-custom';
const ACCENT_DEVICE_CACHE_KEY = 'tan:accent-device-cache';

function isThemeMode(value: unknown): value is ThemeMode {
	return value === 'system' || value === 'light' || value === 'dark';
}

function isAccentSource(value: unknown): value is AccentSource {
	return (
		value === 'default' ||
		value === 'device' ||
		value === 'preset' ||
		value === 'custom'
	);
}

class ThemeStore {
	mode = $state<ThemeMode>('system');
	accentSource = $state<AccentSource>('default');
	presetId = $state<PresetId>('violet');
	customColor = $state<string>(DEFAULT_CUSTOM_HEX);
	deviceColor = $state<string | null>(null);
	deviceAccentSupported = $state<boolean>(false);

	activeColorHex = $derived.by(() => {
		switch (this.accentSource) {
			case 'device':
				return this.deviceColor ?? DEFAULT_SEED_HEX;
			case 'preset':
				return findThemePreset(this.presetId)?.seedHex ?? DEFAULT_SEED_HEX;
			case 'custom':
				return this.customColor;
			default:
				return DEFAULT_SEED_HEX;
		}
	});

	activeAccentLabel = $derived.by(() => {
		switch (this.accentSource) {
			case 'device':
				return 'デバイス';
			case 'preset':
				return findThemePreset(this.presetId)?.label ?? 'プリセット';
			case 'custom':
				return 'カスタム';
			default:
				return '標準';
		}
	});

	#initialized = false;

	init(): void {
		if (this.#initialized || typeof window === 'undefined') return;
		this.#initialized = true;

		const storedMode = window.localStorage.getItem(MODE_STORAGE_KEY);
		if (isThemeMode(storedMode)) {
			this.mode = storedMode;
		}

		const storedSource = window.localStorage.getItem(ACCENT_SOURCE_STORAGE_KEY);
		if (isAccentSource(storedSource)) {
			this.accentSource = storedSource;
		}

		const storedPreset = findThemePreset(
			window.localStorage.getItem(ACCENT_PRESET_STORAGE_KEY),
		);
		if (storedPreset) {
			this.presetId = storedPreset.id;
		}

		const storedCustom = normalizeHexColor(
			window.localStorage.getItem(ACCENT_CUSTOM_STORAGE_KEY),
		);
		if (storedCustom) {
			this.customColor = storedCustom;
		}

		const cachedDevice = normalizeHexColor(
			window.localStorage.getItem(ACCENT_DEVICE_CACHE_KEY),
		);
		if (cachedDevice) {
			this.deviceColor = cachedDevice;
		}

		this.refreshDeviceAccent(false);
		this.apply();

		window
			.matchMedia('(prefers-color-scheme: dark)')
			.addEventListener('change', () => {
				if (this.mode === 'system') {
					this.syncThemeColor();
				}
			});
	}

	setMode(next: ThemeMode): void {
		this.mode = next;
		if (typeof window !== 'undefined') {
			window.localStorage.setItem(MODE_STORAGE_KEY, next);
		}
		this.apply();
	}

	cycle(): void {
		const order: ThemeMode[] = ['system', 'light', 'dark'];
		const next = order[(order.indexOf(this.mode) + 1) % order.length];
		this.setMode(next);
	}

	setDefaultAccent(): void {
		this.accentSource = 'default';
		this.persistAccentSettings();
		this.apply();
	}

	setDeviceAccent(): void {
		this.accentSource = 'device';
		this.refreshDeviceAccent(false);
		this.persistAccentSettings();
		this.apply();
	}

	setPresetAccent(id: PresetId): void {
		this.presetId = id;
		this.accentSource = 'preset';
		this.persistAccentSettings();
		this.apply();
	}

	setCustomAccent(hex: string): void {
		const normalized = normalizeHexColor(hex);
		if (!normalized) return;
		this.customColor = normalized;
		this.accentSource = 'custom';
		this.persistAccentSettings();
		this.apply();
	}

	refreshDeviceAccent(reapplyIfActive = true): boolean {
		const detection = detectDeviceAccentColor();
		this.deviceAccentSupported = detection.supported;

		if (detection.hex) {
			const changed = this.deviceColor !== detection.hex;
			this.deviceColor = detection.hex;
			if (typeof window !== 'undefined') {
				window.localStorage.setItem(ACCENT_DEVICE_CACHE_KEY, detection.hex);
			}
			if (changed && reapplyIfActive && this.accentSource === 'device') {
				this.apply();
			}
			return changed;
		}

		if (
			typeof document !== 'undefined' &&
			document.body !== null &&
			!detection.supported
		) {
			this.deviceColor = null;
			if (typeof window !== 'undefined') {
				window.localStorage.removeItem(ACCENT_DEVICE_CACHE_KEY);
			}
			if (reapplyIfActive && this.accentSource === 'device') {
				this.apply();
			}
		}
		return false;
	}

	private persistAccentSettings(): void {
		if (typeof window === 'undefined') return;
		window.localStorage.setItem(ACCENT_SOURCE_STORAGE_KEY, this.accentSource);
		window.localStorage.setItem(ACCENT_PRESET_STORAGE_KEY, this.presetId);
		window.localStorage.setItem(ACCENT_CUSTOM_STORAGE_KEY, this.customColor);
	}

	private apply(): void {
		if (typeof document === 'undefined') return;
		const root = document.documentElement;
		if (this.mode === 'system') {
			delete root.dataset.theme;
		} else {
			root.dataset.theme = this.mode;
		}

		switch (this.accentSource) {
			case 'default':
				applyMaterial3Theme(root, null);
				break;
			case 'device':
				applyMaterial3Theme(root, this.deviceColor, Variant.CONTENT);
				break;
			case 'preset': {
				const preset = findThemePreset(this.presetId);
				applyMaterial3Theme(
					root,
					preset?.seedHex ?? null,
					preset?.variant ?? Variant.CONTENT,
				);
				break;
			}
			case 'custom':
				applyMaterial3Theme(root, this.customColor, Variant.CONTENT);
				break;
		}

		this.syncThemeColor();
	}

	syncThemeColor(): void {
		if (typeof document === 'undefined' || typeof window === 'undefined') {
			return;
		}
		const isDark =
			this.mode === 'dark' ||
			(this.mode === 'system' &&
				window.matchMedia('(prefers-color-scheme: dark)').matches);
		const fallback = isDark ? '#0c0f0d' : '#f9faf6';
		const resolved =
			parseResolvedCssColorToHex(
				window.getComputedStyle(document.documentElement).backgroundColor,
			) ?? fallback;

		const existing = document.head.querySelectorAll('meta[name="theme-color"]');
		let meta: HTMLMetaElement | null = null;
		for (const el of existing) {
			if (!meta && el instanceof HTMLMetaElement) {
				meta = el;
			} else {
				el.remove();
			}
		}
		if (!meta) {
			meta = document.createElement('meta');
			meta.name = 'theme-color';
			document.head.appendChild(meta);
		}
		meta.removeAttribute('media');
		meta.content = resolved;
	}
}

export const theme = new ThemeStore();
