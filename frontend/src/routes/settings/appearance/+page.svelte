<script lang="ts">
	import { Button, Divider, IconButton, List, ListItem } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import {
		DEFAULT_SEED_HEX,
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

	let deviceDescription = $derived.by(() => {
		if (!theme.deviceAccentSupported) {
			return 'このブラウザはデバイスのアクセントカラー取得に対応していません';
		}
		if (theme.deviceColor) {
			return `取得済み: ${theme.deviceColor.toUpperCase()}（ブラウザの仕様上、固定色が返る場合があります）`;
		}
		return 'ブラウザから取得できなかったため標準色を使用します';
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
		<h2 id="accent-theme-heading" class="section-subheader">
			テーマカラー（Material 3）
		</h2>

		<section class="preview-card" aria-label="テーマプレビュー">
			<div class="preview-header">
				<div class="preview-title-group">
					<span class="preview-eyebrow">現在のテーマ</span>
					<strong class="preview-title">{theme.activeAccentLabel}</strong>
					<span class="preview-hex">{theme.activeColorHex.toUpperCase()}</span>
				</div>
				<div class="preview-swatches" aria-hidden="true">
					<span class="role-pill role-primary" title="Primary">Primary</span>
					<span class="role-pill role-secondary" title="Secondary"
						>Secondary</span
					>
					<span class="role-pill role-tertiary" title="Tertiary">Tertiary</span>
				</div>
			</div>
			<div class="preview-actions" aria-hidden="true">
				<Button variant="filled" size="s" tabindex={-1}>メイン</Button>
				<Button variant="tonal" size="s" tabindex={-1}>トーン</Button>
				<Button variant="outlined" size="s" tabindex={-1}>枠線</Button>
			</div>
		</section>

		<List
			selection="single"
			aria-label="テーマカラーソース"
			class="appearance-list"
		>
			<ListItem
				type="button"
				selected={theme.accentSource === 'default'}
				supportingText="標準のミントグリーン（#A8D5BE）を使用します"
				onclick={() => theme.setDefaultAccent()}
			>
				{#snippet start()}
					<span
						class="source-swatch"
						style:background-color={DEFAULT_SEED_HEX}
						aria-hidden="true"
					></span>
				{/snippet}
				標準
				{#snippet end()}
					{#if theme.accentSource === 'default'}
						<Icon>check</Icon>
					{/if}
				{/snippet}
			</ListItem>

			<ListItem
				type="button"
				selected={theme.accentSource === 'device'}
				disabled={!theme.deviceAccentSupported}
				supportingText={deviceDescription}
				onclick={() => theme.setDeviceAccent()}
			>
				{#snippet start()}
					<span
						class="source-swatch"
						class:swatch-unavailable={!theme.deviceColor}
						style:background-color={theme.deviceColor ?? 'transparent'}
						aria-hidden="true"
					>
						{#if !theme.deviceColor}
							<Icon>devices</Icon>
						{/if}
					</span>
				{/snippet}
				デバイスのアクセントカラー
				{#snippet end()}
					{#if theme.accentSource === 'device'}
						<Icon>check</Icon>
					{/if}
				{/snippet}
			</ListItem>
		</List>

		<div class="preset-block">
			<h3 id="preset-colors-heading" class="subsection-label">プリセット</h3>
			<fieldset class="preset-grid" aria-labelledby="preset-colors-heading">
				{#each THEME_PRESETS as preset (preset.id)}
					{@const isSelected =
						theme.accentSource === 'preset' && theme.presetId === preset.id}
					<button
						type="button"
						aria-pressed={isSelected}
						class="preset-chip"
						class:selected={isSelected}
						onclick={() => theme.setPresetAccent(preset.id)}
					>
						<span
							class="preset-swatch"
							style:background-color={preset.seedHex}
							aria-hidden="true"
						>
							{#if isSelected}
								<Icon>check</Icon>
							{/if}
						</span>
						<span class="preset-label">{preset.label}</span>
					</button>
				{/each}
			</fieldset>
		</div>

		<div class="custom-row">
			<button
				type="button"
				class="custom-trigger"
				class:selected={theme.accentSource === 'custom'}
				onclick={openColorPicker}
			>
				<span
					class="source-swatch"
					style:background-color={theme.customColor}
					aria-hidden="true"
				></span>
				<span class="custom-text">
					<span class="custom-title">カスタムカラー</span>
					<span class="custom-supporting">
						任意の色を選択（{theme.customColor.toUpperCase()}）
					</span>
				</span>
				{#if theme.accentSource === 'custom'}
					<span class="custom-check">
						<Icon>check</Icon>
					</span>
				{/if}
			</button>

			{#if eyeDropperSupported}
				<IconButton
					variant="tonal"
					type="button"
					aria-label="画面から色をスポイトで取得"
					title="画面から色を取得"
					onclick={handleEyeDropper}
				>
					<Icon>colorize</Icon>
				</IconButton>
			{/if}

			<input
				bind:this={colorInputEl}
				type="color"
				class="sr-color-input"
				aria-label="カスタムアクセントカラー"
				value={theme.customColor}
				oninput={handleColorInput}
			>
		</div>
	</section>
</div>

<style>
	.appearance-page {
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
		gap: 0.75rem;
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
		gap: 0.875rem;
		padding: 1rem 1.125rem;
		border-radius: var(--np-shape-corner-large);
		background-color: var(--np-color-surface-container);
		border: 1px solid var(--np-color-outline-variant);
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
		padding: 0.25rem 0.5rem;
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

	.source-swatch {
		width: 1.5rem;
		height: 1.5rem;
		border-radius: var(--np-shape-corner-full);
		border: 1px solid
			color-mix(in srgb, var(--np-color-outline) 45%, transparent);
		display: inline-flex;
		align-items: center;
		justify-content: center;
		flex-shrink: 0;
	}

	.swatch-unavailable {
		border-style: dashed;
		color: var(--np-color-on-surface-variant);
	}

	.swatch-unavailable :global(.np-icon) {
		font-size: 0.875rem;
	}

	.preset-block {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
		padding: 0.25rem 0.5rem 0;
	}

	.subsection-label {
		margin: 0;
		padding: 0 0.5rem;
		font-size: 0.8125rem;
		font-weight: 500;
		color: var(--np-color-on-surface-variant);
	}

	.preset-grid {
		border: 0;
		padding: 0;
		margin: 0;
		display: grid;
		grid-template-columns: repeat(auto-fill, minmax(112px, 1fr));
		gap: 0.5rem;
	}

	.preset-chip {
		display: flex;
		align-items: center;
		gap: 0.625rem;
		padding: 0.625rem 0.75rem;
		border-radius: var(--np-shape-corner-medium);
		border: 1px solid var(--np-color-outline-variant);
		background-color: var(--np-color-surface-container-low);
		color: var(--np-color-on-surface);
		font: inherit;
		font-size: 0.875rem;
		cursor: pointer;
		text-align: left;
		transition:
			background-color var(--np-motion-standard-fast-effects),
			border-color var(--np-motion-standard-fast-effects);
	}

	.preset-chip:hover {
		background-color: var(--np-color-surface-container);
	}

	.preset-chip.selected {
		background-color: var(--np-color-secondary-container);
		color: var(--np-color-on-secondary-container);
		border-color: var(--np-color-primary);
		font-weight: 500;
	}

	.preset-swatch {
		width: 1.5rem;
		height: 1.5rem;
		border-radius: var(--np-shape-corner-full);
		flex-shrink: 0;
		display: inline-flex;
		align-items: center;
		justify-content: center;
		color: #ffffff;
		border: 1px solid rgba(0, 0, 0, 0.14);
	}

	.preset-swatch :global(.np-icon) {
		font-size: 1rem;
		text-shadow: 0 1px 2px rgba(0, 0, 0, 0.45);
	}

	.preset-label {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.custom-row {
		position: relative;
		display: flex;
		align-items: center;
		gap: 0.5rem;
	}

	.custom-trigger {
		flex: 1;
		min-width: 0;
		display: flex;
		align-items: center;
		gap: 1rem;
		padding: 0.75rem 1rem;
		border: none;
		border-radius: var(--np-shape-corner-medium);
		background-color: transparent;
		color: var(--np-color-on-surface);
		font: inherit;
		text-align: left;
		cursor: pointer;
		transition: background-color var(--np-motion-standard-fast-effects);
	}

	.custom-trigger:hover {
		background-color: var(--np-color-surface-container);
	}

	.custom-trigger.selected {
		background-color: var(--np-color-secondary-container);
		color: var(--np-color-on-secondary-container);
	}

	.custom-text {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 0.125rem;
	}

	.custom-title {
		font-size: 1rem;
		line-height: 1.5rem;
	}

	.custom-supporting {
		font-size: 0.875rem;
		line-height: 1.25rem;
		color: var(--np-color-on-surface-variant);
	}

	.custom-trigger.selected .custom-supporting {
		color: inherit;
		opacity: 0.85;
	}

	.custom-check {
		display: inline-flex;
		align-items: center;
		flex-shrink: 0;
	}

	.sr-color-input {
		position: absolute;
		width: 1px;
		height: 1px;
		opacity: 0;
		pointer-events: none;
	}
</style>
