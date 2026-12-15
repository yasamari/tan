<script lang="ts">
	import { List, ListItem } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { type ThemeMode, theme } from '#lib/theme/theme.svelte.ts';

	interface ThemeOption {
		value: ThemeMode;
		label: string;
		description: string;
		icon: string;
	}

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
</script>

<div class="appearance-page">
	<h2 class="section-subheader">カラーテーマ</h2>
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
</div>

<style>
	.appearance-page {
		max-width: 720px;
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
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

	.appearance-page :global(.appearance-list) {
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
	}

	.appearance-page :global(.np-item) {
		border-radius: var(--np-shape-corner-medium);
	}
</style>
