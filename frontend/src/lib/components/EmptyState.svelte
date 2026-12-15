<script lang="ts">
	import { Icon } from 'noph-ui/icons';
	import type { Snippet } from 'svelte';

	let {
		icon,
		headline,
		description,
		action,
	}: {
		icon: string;
		headline: string;
		description: string;
		action?: Snippet;
	} = $props();
</script>

<div class="empty-state">
	<div class="empty-icon" aria-hidden="true">
		<Icon>{icon}</Icon>
	</div>
	<h2 class="empty-headline">{headline}</h2>
	<p class="empty-description">{description}</p>
	{#if action}
		<div class="empty-action">
			{@render action()}
		</div>
	{/if}
</div>

<style>
	.empty-state {
		display: flex;
		flex-direction: column;
		align-items: center;
		text-align: center;
		max-width: 420px;
		margin-inline: auto;
		padding: 4.5rem 1.5rem;
		gap: 0.75rem;
	}

	.empty-icon {
		width: 4rem;
		height: 4rem;
		border-radius: var(--np-shape-corner-full);
		background-color: var(--np-color-surface-container-high);
		color: var(--np-color-on-surface-variant);
		display: flex;
		align-items: center;
		justify-content: center;
		margin-bottom: 0.5rem;
		--np-icon-size: 1.75rem;
	}

	.empty-headline {
		margin: 0;
		font-size: 1.375rem;
		line-height: 1.75rem;
		font-weight: 400;
		color: var(--np-color-on-surface);
	}

	.empty-description {
		margin: 0;
		font-size: 0.875rem;
		line-height: 1.43;
		color: var(--np-color-on-surface-variant);
	}

	.empty-action {
		margin-top: 0.75rem;
	}
</style>
