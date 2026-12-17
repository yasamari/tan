<script lang="ts">
	import { Button, Divider, List, ListItem, Ripple } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import {
		DEFAULT_SEED_HEX,
		getSwatchIconColor,
		THEME_PRESETS,
	} from '#lib/theme/material-theme.ts';
	import { type ThemeMode, theme } from '#lib/theme/theme.svelte.ts';

	interface ThemeOption {
		value: ThemeMode;
		label: string;
		description: string;
		icon: string;
	}

	interface EyeDropperInstance {
		open(): Promise<{ sRGBHex: string }>;
	}

	type EyeDropperConstructor = new () => EyeDropperInstance;

	const options: ThemeOption[] = [
		{
			value: 'system',
			label: 'システム設定に従う',
			description: 'OSやブラウザの外観モードに自動で合わせます',
			icon: 'contrast',
		},
		{
			value: 'light',
			label: 'ライト',
			description: '明るい配色で表示します',
			icon: 'light_mode',
		},
		{
			value: 'dark',
			label: 'ダーク',
			description: '暗い配色で表示します',
			icon: 'dark_mode',
		},
	];

	let colorInputEl: HTMLInputElement | undefined = $state();
	let eyeDropperSupported = $derived(
		typeof window !== 'undefined' &&
			'EyeDropper' in window &&
			typeof (window as unknown as { EyeDropper?: unknown }).EyeDropper ===
				'function',
	);

	let deviceNote = $derived.by(() => {
		if (!theme.deviceAccentSupported) {
			return '「デバイス」は現在のブラウザでは利用できません。';
		}
		if (theme.accentSource === 'device') {
			return theme.deviceColor
				? '端末やブラウザによっては、設定と異なる色が使われることがあります。'
				: '端末から色を取得できなかったため、標準のカラーを使用しています。';
		}
		return null;
	});

	function openColorPicker() {
		colorInputEl?.click();
	}

	function handleColorInput(event: Event) {
		const target = event.currentTarget;
		if (target instanceof HTMLInputElement) {
			theme.setCustomAccent(target.value);
		}
	}

	async function handleEyeDropper() {
		if (!eyeDropperSupported) return;
		const EyeDropperCtor = (
			window as unknown as { EyeDropper?: EyeDropperConstructor }
		).EyeDropper;
		if (!EyeDropperCtor) return;
		try {
			const result = await new EyeDropperCtor().open();
			theme.setCustomAccent(result.sRGBHex);
		} catch {
			// User cancelled eye dropper
		}
	}
</script>

<div class="appearance-page">
	<section aria-labelledby="color-scheme-heading">
		<h2 id="color-scheme-heading" class="section-subheader">カラーテーマ</h2>
		<List selection="single" aria-label="カラーテーマ" class="appearance-list">
			{#each options as option (option.value)}
				<ListItem
					type="button"
					selected={theme.mode === option.value}
					supportingText={option.description}
					onclick={() => theme.setMode(option.value)}
				>
					{#snippet start()}
						<Icon>{option.icon}</Icon>
					{/snippet}
					{option.label}
					{#snippet end()}
						{#if theme.mode === option.value}
							<Icon>check</Icon>
						{/if}
					{/snippet}
				</ListItem>
			{/each}
		</List>
	</section>

	<Divider />

	<section aria-labelledby="accent-theme-heading" class="accent-section">
		<h2 id="accent-theme-heading" class="section-subheader">テーマカラー</h2>

		<section class="preview-card" aria-label="テーマプレビュー">
			<div class="preview-header">
				<div class="preview-title-group">
					<span class="preview-eyebrow">現在のテーマ</span>
					<strong class="preview-title">{theme.activeAccentLabel}</strong>
					<span class="preview-hex">{theme.activeColorHex.toUpperCase()}</span>
				</div>
				<div class="preview-swatches" aria-hidden="true">
					<span class="role-pill role-primary">Primary</span>
					<span class="role-pill role-secondary">Secondary</span>
					<span class="role-pill role-tertiary">Tertiary</span>
				</div>
			</div>
			<div class="preview-actions" aria-hidden="true">
				<Button variant="filled" size="s" tabindex={-1}>メイン</Button>
				<Button variant="tonal" size="s" tabindex={-1}>トーン</Button>
				<Button variant="text" size="s" tabindex={-1}>テキスト</Button>
			</div>
		</section>

		<fieldset class="color-grid" aria-labelledby="accent-theme-heading">
			<button
				type="button"
				aria-pressed={theme.accentSource === 'default'}
				class="color-tile"
				class:selected={theme.accentSource === 'default'}
				onclick={() => theme.setDefaultAccent()}
			>
				<Ripple />
				<span
					class="color-swatch"
					style:background-color={DEFAULT_SEED_HEX}
					style:color={getSwatchIconColor(DEFAULT_SEED_HEX)}
					aria-hidden="true"
				>
					{#if theme.accentSource === 'default'}
						<Icon>check</Icon>
					{/if}
				</span>
				<span class="color-label">標準</span>
			</button>

			<button
				type="button"
				aria-pressed={theme.accentSource === 'device'}
				disabled={!theme.deviceAccentSupported}
				class="color-tile"
				class:selected={theme.accentSource === 'device'}
				onclick={() => theme.setDeviceAccent()}
			>
				{#if theme.deviceAccentSupported}
					<Ripple />
				{/if}
				<span
					class="color-swatch"
					class:swatch-device-empty={!theme.deviceColor}
					style:background-color={theme.deviceColor ?? undefined}
					style:color={theme.deviceColor
						? getSwatchIconColor(theme.deviceColor)
						: undefined}
					aria-hidden="true"
				>
					{#if theme.accentSource === 'device'}
						<Icon>check</Icon>
					{:else if !theme.deviceColor}
						<Icon>devices</Icon>
					{/if}
				</span>
				<span class="color-label">デバイス</span>
			</button>

			{#each THEME_PRESETS as preset (preset.id)}
				{@const isSelected =
					theme.accentSource === 'preset' && theme.presetId === preset.id}
				<button
					type="button"
					aria-pressed={isSelected}
					class="color-tile"
					class:selected={isSelected}
					onclick={() => theme.setPresetAccent(preset.id)}
				>
					<Ripple />
					<span
						class="color-swatch"
						style:background-color={preset.seedHex}
						style:color={getSwatchIconColor(preset.seedHex)}
						aria-hidden="true"
					>
						{#if isSelected}
							<Icon>check</Icon>
						{/if}
					</span>
					<span class="color-label">{preset.label}</span>
				</button>
			{/each}

			<button
				type="button"
				aria-pressed={theme.accentSource === 'custom'}
				class="color-tile"
				class:selected={theme.accentSource === 'custom'}
				onclick={openColorPicker}
			>
				<Ripple />
				<span
					class="color-swatch"
					style:background-color={theme.customColor}
					style:color={getSwatchIconColor(theme.customColor)}
					aria-hidden="true"
				>
					<Icon>{theme.accentSource === 'custom' ? 'check' : 'tune'}</Icon>
				</span>
				<span class="color-label">カスタム</span>
			</button>
		</fieldset>

		{#if deviceNote}
			<p class="accent-note">{deviceNote}</p>
		{/if}

		{#if eyeDropperSupported}
			<div class="eyedropper-row">
				<Button
					variant="tonal"
					size="s"
					type="button"
					onclick={handleEyeDropper}
				>
					{#snippet start()}
						<Icon>colorize</Icon>
					{/snippet}
					画面から色をスポイトで取得
				</Button>
			</div>
		{/if}

		<input
			bind:this={colorInputEl}
			type="color"
			class="sr-color-input"
			aria-label="カスタムアクセントカラー"
			value={theme.customColor}
			oninput={handleColorInput}
		>
	</section>
</div>

<style>
	.appearance-page {
		position: relative;
		max-width: 720px;
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
		padding-bottom: 1.5rem;
	}

	.section-subheader {
		margin: 0;
		padding: 0.75rem 1rem 0.5rem;
		font-size: 0.875rem;
		line-height: 1.25rem;
		font-weight: 500;
		letter-spacing: 0.006rem;
		color: var(--np-color-primary);
	}

	.accent-section {
		display: flex;
		flex-direction: column;
		gap: 0.875rem;
	}

	.appearance-page :global(.appearance-list) {
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
	}

	.appearance-page :global(.np-item) {
		border-radius: var(--np-shape-corner-medium);
	}

	.preview-card {
		display: flex;
		flex-direction: column;
		gap: 1rem;
		padding: 1.125rem 1.25rem;
		border-radius: var(--np-shape-corner-extra-large);
		background-color: var(--np-color-surface-container);
	}

	.preview-header {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.75rem;
		flex-wrap: wrap;
	}

	.preview-title-group {
		display: flex;
		align-items: baseline;
		gap: 0.5rem;
		flex-wrap: wrap;
	}

	.preview-eyebrow {
		font-size: 0.75rem;
		color: var(--np-color-on-surface-variant);
	}

	.preview-title {
		font-size: 1rem;
		font-weight: 600;
		color: var(--np-color-on-surface);
	}

	.preview-hex {
		font-size: 0.75rem;
		font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
		color: var(--np-color-on-surface-variant);
	}

	.preview-swatches {
		display: flex;
		align-items: center;
		gap: 0.375rem;
		flex-wrap: wrap;
	}

	.role-pill {
		font-size: 0.6875rem;
		font-weight: 500;
		padding: 0.25rem 0.625rem;
		border-radius: var(--np-shape-corner-full);
	}

	.role-primary {
		background-color: var(--np-color-primary-container);
		color: var(--np-color-on-primary-container);
	}

	.role-secondary {
		background-color: var(--np-color-secondary-container);
		color: var(--np-color-on-secondary-container);
	}

	.role-tertiary {
		background-color: var(--np-color-tertiary-container);
		color: var(--np-color-on-tertiary-container);
	}

	.preview-actions {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		flex-wrap: wrap;
		pointer-events: none;
	}

	.color-grid {
		border: 0;
		padding: 0;
		margin: 0;
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(84px, 1fr));
		gap: 0.375rem;
	}

	.color-tile {
		position: relative;
		overflow: hidden;
		display: flex;
		flex-direction: column;
		align-items: center;
		gap: 0.5rem;
		padding: 0.75rem 0.5rem;
		border: none;
		border-radius: var(--np-shape-corner-large);
		background-color: transparent;
		color: var(--np-color-on-surface);
		font: inherit;
		font-size: 0.75rem;
		font-weight: 500;
		cursor: pointer;
	}

	.color-tile:hover:not(:disabled) {
		background-color: var(--np-color-surface-container-low);
	}

	.color-tile:focus-visible {
		outline: 2px solid var(--np-color-secondary);
		outline-offset: -2px;
	}

	.color-tile.selected {
		background-color: var(--np-color-secondary-container);
		color: var(--np-color-on-secondary-container);
	}

	.color-tile:disabled {
		opacity: 0.48;
		cursor: not-allowed;
	}

	.color-swatch {
		width: 2.5rem;
		height: 2.5rem;
		border-radius: var(--np-shape-corner-full);
		flex-shrink: 0;
		display: inline-flex;
		align-items: center;
		justify-content: center;
		box-shadow: inset 0 0 0 1px rgba(0, 0, 0, 0.12);
	}

	.swatch-device-empty {
		box-shadow: none;
		background-color: var(--np-color-surface-container-highest);
		color: var(--np-color-on-surface-variant);
	}

	.color-swatch :global(.np-icon) {
		font-size: 1.25rem;
	}

	.color-label {
		max-width: 100%;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.accent-note {
		margin: 0;
		padding-inline: 1rem;
		font-size: 0.75rem;
		line-height: 1.4;
		color: var(--np-color-on-surface-variant);
	}

	.eyedropper-row {
		padding-inline: 1rem;
	}

	.sr-color-input {
		position: absolute;
		width: 1px;
		height: 1px;
		opacity: 0;
		pointer-events: none;
	}
</style>
