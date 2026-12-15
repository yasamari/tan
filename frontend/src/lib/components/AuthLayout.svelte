<script lang="ts">
	import type { Snippet } from 'svelte';

	let {
		title,
		subtitle,
		children,
	}: {
		title: string;
		subtitle?: string;
		children: Snippet;
	} = $props();
</script>

<div class="auth-shell">
	<main class="auth-surface">
		<header class="auth-header">
			<div class="auth-brand">
				<img src="/favicon.svg" alt="tan" class="auth-logo">
				<span class="auth-app-name">tan</span>
			</div>
			<h1 class="auth-title">{title}</h1>
			{#if subtitle}
				<p class="auth-subtitle">{subtitle}</p>
			{/if}
		</header>

		{@render children()}
	</main>
</div>

<style>
	.auth-shell {
		min-height: 100dvh;
		display: flex;
		align-items: center;
		justify-content: center;
		padding: 1.5rem;
		background-color: var(--np-color-surface);
	}

	.auth-surface {
		width: 100%;
		max-width: 400px;
		display: flex;
		flex-direction: column;
		gap: 1.5rem;
	}

	@media (min-width: 600px) {
		.auth-shell {
			background-color: var(--np-color-surface-container-low);
		}

		.auth-surface {
			max-width: 440px;
			padding: 2.5rem 2rem;
			background-color: var(--np-color-surface);
			border-radius: var(--np-shape-corner-extra-large);
		}
	}

	.auth-header {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}

	.auth-brand {
		display: inline-flex;
		align-items: center;
		gap: 0.625rem;
		margin-bottom: 0.5rem;
	}

	.auth-logo {
		width: 32px;
		height: 32px;
		border-radius: var(--np-shape-corner-small);
	}

	.auth-app-name {
		font-size: 1.25rem;
		font-weight: 500;
		color: var(--np-color-on-surface);
	}

	.auth-title {
		margin: 0;
		font-size: 1.75rem;
		line-height: 2.25rem;
		font-weight: 400;
		color: var(--np-color-on-surface);
	}

	.auth-subtitle {
		margin: 0;
		font-size: 0.875rem;
		line-height: 1.25rem;
		color: var(--np-color-on-surface-variant);
	}
</style>
