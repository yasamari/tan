import {
	argbFromHex,
	DynamicScheme,
	Hct,
	hexFromArgb,
	MaterialDynamicColors,
	SpecVersion,
	Variant,
} from '@materialx/material-color-utilities';

export type PresetId =
	| 'ocean'
	| 'indigo'
	| 'violet'
	| 'rose'
	| 'amber'
	| 'emerald'
	| 'monochrome';

export interface ThemePreset {
	id: PresetId;
	label: string;
	seedHex: string;
	variant?: Variant;
}

export const DEFAULT_SEED_HEX = '#a8d5be';
export const DEFAULT_CUSTOM_HEX = '#6750a4';

export const THEME_PRESETS: readonly ThemePreset[] = [
	{
		id: 'ocean',
		label: 'オーシャン',
		seedHex: '#0980ad',
	},
	{
		id: 'indigo',
		label: 'インディゴ',
		seedHex: '#3f51b5',
	},
	{
		id: 'violet',
		label: 'バイオレット',
		seedHex: '#6750a4',
	},
	{
		id: 'rose',
		label: 'ローズ',
		seedHex: '#d81b60',
	},
	{
		id: 'amber',
		label: 'アンバー',
		seedHex: '#d97706',
	},
	{
		id: 'emerald',
		label: 'エメラルド',
		seedHex: '#00897b',
	},
	{
		id: 'monochrome',
		label: 'モノクローム',
		seedHex: '#606469',
		variant: Variant.MONOCHROME,
	},
];

export function findThemePreset(id: unknown): ThemePreset | undefined {
	if (typeof id !== 'string') return undefined;
	return THEME_PRESETS.find((preset) => preset.id === id);
}

const dynamicColors = new MaterialDynamicColors();

type ColorGetter = () => ReturnType<MaterialDynamicColors['primary']>;

const COLOR_TOKEN_ENTRIES: ReadonlyArray<readonly [string, ColorGetter]> = [
	['--np-color-background', () => dynamicColors.background()],
	['--np-color-error', () => dynamicColors.error()],
	['--np-color-error-container', () => dynamicColors.errorContainer()],
	['--np-color-inverse-on-surface', () => dynamicColors.inverseOnSurface()],
	['--np-color-inverse-primary', () => dynamicColors.inversePrimary()],
	['--np-color-inverse-surface', () => dynamicColors.inverseSurface()],
	[
		'--np-color-neutral-palette-key-color',
		() => dynamicColors.neutralPaletteKeyColor(),
	],
	[
		'--np-color-neutral-variant-palette-key-color',
		() => dynamicColors.neutralVariantPaletteKeyColor(),
	],
	['--np-color-on-background', () => dynamicColors.onBackground()],
	['--np-color-on-error', () => dynamicColors.onError()],
	['--np-color-on-error-container', () => dynamicColors.onErrorContainer()],
	['--np-color-on-primary', () => dynamicColors.onPrimary()],
	['--np-color-on-primary-container', () => dynamicColors.onPrimaryContainer()],
	['--np-color-on-primary-fixed', () => dynamicColors.onPrimaryFixed()],
	[
		'--np-color-on-primary-fixed-variant',
		() => dynamicColors.onPrimaryFixedVariant(),
	],
	['--np-color-on-secondary', () => dynamicColors.onSecondary()],
	[
		'--np-color-on-secondary-container',
		() => dynamicColors.onSecondaryContainer(),
	],
	['--np-color-on-secondary-fixed', () => dynamicColors.onSecondaryFixed()],
	[
		'--np-color-on-secondary-fixed-variant',
		() => dynamicColors.onSecondaryFixedVariant(),
	],
	['--np-color-on-surface', () => dynamicColors.onSurface()],
	['--np-color-on-surface-variant', () => dynamicColors.onSurfaceVariant()],
	['--np-color-on-tertiary', () => dynamicColors.onTertiary()],
	[
		'--np-color-on-tertiary-container',
		() => dynamicColors.onTertiaryContainer(),
	],
	['--np-color-on-tertiary-fixed', () => dynamicColors.onTertiaryFixed()],
	[
		'--np-color-on-tertiary-fixed-variant',
		() => dynamicColors.onTertiaryFixedVariant(),
	],
	['--np-color-outline', () => dynamicColors.outline()],
	['--np-color-outline-variant', () => dynamicColors.outlineVariant()],
	['--np-color-primary', () => dynamicColors.primary()],
	['--np-color-primary-container', () => dynamicColors.primaryContainer()],
	['--np-color-primary-fixed', () => dynamicColors.primaryFixed()],
	['--np-color-primary-fixed-dim', () => dynamicColors.primaryFixedDim()],
	[
		'--np-color-primary-palette-key-color',
		() => dynamicColors.primaryPaletteKeyColor(),
	],
	['--np-color-scrim', () => dynamicColors.scrim()],
	['--np-color-secondary', () => dynamicColors.secondary()],
	['--np-color-secondary-container', () => dynamicColors.secondaryContainer()],
	['--np-color-secondary-fixed', () => dynamicColors.secondaryFixed()],
	['--np-color-secondary-fixed-dim', () => dynamicColors.secondaryFixedDim()],
	[
		'--np-color-secondary-palette-key-color',
		() => dynamicColors.secondaryPaletteKeyColor(),
	],
	['--np-color-shadow', () => dynamicColors.shadow()],
	['--np-color-surface', () => dynamicColors.surface()],
	['--np-color-surface-bright', () => dynamicColors.surfaceBright()],
	['--np-color-surface-container', () => dynamicColors.surfaceContainer()],
	[
		'--np-color-surface-container-high',
		() => dynamicColors.surfaceContainerHigh(),
	],
	[
		'--np-color-surface-container-highest',
		() => dynamicColors.surfaceContainerHighest(),
	],
	[
		'--np-color-surface-container-low',
		() => dynamicColors.surfaceContainerLow(),
	],
	[
		'--np-color-surface-container-lowest',
		() => dynamicColors.surfaceContainerLowest(),
	],
	['--np-color-surface-dim', () => dynamicColors.surfaceDim()],
	['--np-color-surface-tint', () => dynamicColors.surfaceTint()],
	['--np-color-surface-variant', () => dynamicColors.surfaceVariant()],
	['--np-color-tertiary', () => dynamicColors.tertiary()],
	['--np-color-tertiary-container', () => dynamicColors.tertiaryContainer()],
	['--np-color-tertiary-fixed', () => dynamicColors.tertiaryFixed()],
	['--np-color-tertiary-fixed-dim', () => dynamicColors.tertiaryFixedDim()],
	[
		'--np-color-tertiary-palette-key-color',
		() => dynamicColors.tertiaryPaletteKeyColor(),
	],
];

export function normalizeHexColor(value: unknown): string | null {
	if (typeof value !== 'string') return null;
	const trimmed = value.trim();
	const shortMatch = /^#([0-9a-fA-F]{3})$/.exec(trimmed);
	if (shortMatch) {
		const [r, g, b] = shortMatch[1];
		return `#${r}${r}${g}${g}${b}${b}`.toLowerCase();
	}
	if (/^#[0-9a-fA-F]{6}$/.test(trimmed)) {
		return trimmed.toLowerCase();
	}
	return null;
}

/**
 * Returns a high-contrast foreground color (`#1b1b1f` or `#ffffff`) for icons placed on a swatch.
 */
export function getSwatchIconColor(hex: string): string {
	const normalized = normalizeHexColor(hex);
	if (!normalized) return '#ffffff';
	const tone = Hct.fromInt(argbFromHex(normalized)).tone;
	return tone >= 65 ? '#1b1b1f' : '#ffffff';
}

/**
 * Generates Material 3 SPEC_2025 CSS color variables formatted with `light-dark()`.
 */
export function generateMaterial3Tokens(
	seedHex: string,
	variant: Variant = Variant.CONTENT,
): Record<string, string> {
	const normalized = normalizeHexColor(seedHex) ?? DEFAULT_SEED_HEX;
	const sourceColorHct = Hct.fromInt(argbFromHex(normalized));

	const lightScheme = DynamicScheme.from({
		sourceColorHct,
		variant,
		isDark: false,
		contrastLevel: 0,
		specVersion: SpecVersion.SPEC_2025,
	});

	const darkScheme = DynamicScheme.from({
		sourceColorHct,
		variant,
		isDark: true,
		contrastLevel: 0,
		specVersion: SpecVersion.SPEC_2025,
	});

	const tokens: Record<string, string> = {};
	for (const [cssVar, getColor] of COLOR_TOKEN_ENTRIES) {
		const token = getColor();
		const lightHex = hexFromArgb(token.getArgb(lightScheme));
		const darkHex = hexFromArgb(token.getArgb(darkScheme));
		tokens[cssVar] = `light-dark(${lightHex}, ${darkHex})`;
	}
	return tokens;
}

export function applyMaterial3Theme(
	root: HTMLElement,
	seedHex: string | null,
	variant: Variant = Variant.CONTENT,
): void {
	if (!seedHex) {
		for (const [cssVar] of COLOR_TOKEN_ENTRIES) {
			root.style.removeProperty(cssVar);
		}
		return;
	}

	const tokens = generateMaterial3Tokens(seedHex, variant);
	for (const [cssVar, value] of Object.entries(tokens)) {
		root.style.setProperty(cssVar, value);
	}
}

function rgbBytesToHex(r: number, g: number, b: number): string {
	const toByte = (v: number) =>
		Math.max(0, Math.min(255, Math.round(v)))
			.toString(16)
			.padStart(2, '0');
	return `#${toByte(r)}${toByte(g)}${toByte(b)}`;
}

export function parseResolvedCssColorToHex(value: string): string | null {
	const trimmed = value.trim();
	const directHex = normalizeHexColor(trimmed);
	if (directHex) return directHex;

	// Standard rgb(r, g, b) / rgba(r, g, b, a) or space-separated CSS Color 4 syntax
	const rgbMatch =
		/^rgba?\(\s*([0-9.]+%?)\s*[,\s]\s*([0-9.]+%?)\s*[,\s]\s*([0-9.]+%?)(?:\s*[,/]\s*([0-9.]+%?))?\s*\)$/i.exec(
			trimmed,
		);
	if (rgbMatch) {
		const parseChannel = (raw: string): number =>
			raw.endsWith('%')
				? (Number.parseFloat(raw) / 100) * 255
				: Number.parseFloat(raw);
		if (rgbMatch[4] !== undefined) {
			const alpha = rgbMatch[4].endsWith('%')
				? Number.parseFloat(rgbMatch[4]) / 100
				: Number.parseFloat(rgbMatch[4]);
			if (alpha <= 0) return null;
		}
		return rgbBytesToHex(
			parseChannel(rgbMatch[1]),
			parseChannel(rgbMatch[2]),
			parseChannel(rgbMatch[3]),
		);
	}

	// color(srgb r g b [/ a])
	const srgbMatch =
		/^color\(\s*srgb\s+([0-9.-]+)\s+([0-9.-]+)\s+([0-9.-]+)(?:\s*\/\s*([0-9.-]+%?))?\s*\)$/i.exec(
			trimmed,
		);
	if (srgbMatch) {
		if (srgbMatch[4] !== undefined) {
			const alpha = srgbMatch[4].endsWith('%')
				? Number.parseFloat(srgbMatch[4]) / 100
				: Number.parseFloat(srgbMatch[4]);
			if (alpha <= 0) return null;
		}
		return rgbBytesToHex(
			Number.parseFloat(srgbMatch[1]) * 255,
			Number.parseFloat(srgbMatch[2]) * 255,
			Number.parseFloat(srgbMatch[3]) * 255,
		);
	}

	// Fallback for other CSS Color 4 spaces (e.g. oklch, display-p3) via 1x1 canvas rasterization
	if (typeof document !== 'undefined') {
		const canvas = document.createElement('canvas');
		canvas.width = 1;
		canvas.height = 1;
		const ctx = canvas.getContext('2d');
		if (ctx) {
			ctx.clearRect(0, 0, 1, 1);
			ctx.fillStyle = trimmed;
			ctx.fillRect(0, 0, 1, 1);
			const data = ctx.getImageData(0, 0, 1, 1).data;
			if (data[3] > 0) {
				return rgbBytesToHex(data[0], data[1], data[2]);
			}
		}
	}

	return null;
}

export interface DeviceAccentDetection {
	supported: boolean;
	hex: string | null;
}

/**
 * Probes the browser's CSS `AccentColor` system color keyword.
 * Note: browsers may return a fixed fallback color to mitigate fingerprinting.
 */
export function detectDeviceAccentColor(): DeviceAccentDetection {
	if (
		typeof window === 'undefined' ||
		typeof document === 'undefined' ||
		typeof CSS === 'undefined' ||
		!CSS.supports('color', 'AccentColor')
	) {
		return { supported: false, hex: null };
	}

	const host = document.body ?? document.documentElement;
	if (!host) {
		return { supported: true, hex: null };
	}

	const probe = document.createElement('span');
	probe.style.color = 'AccentColor';
	// Evaluate in light color-scheme so the seed color maintains balanced chroma/tone
	// before Material 3 generates both light and dark schemes.
	probe.style.colorScheme = 'light';
	probe.style.position = 'absolute';
	probe.style.visibility = 'hidden';
	probe.style.pointerEvents = 'none';
	host.appendChild(probe);

	const resolved = window.getComputedStyle(probe).color;
	probe.remove();

	if (!resolved || resolved.toLowerCase() === 'accentcolor') {
		return { supported: false, hex: null };
	}

	return {
		supported: true,
		hex: parseResolvedCssColorToHex(resolved),
	};
}
