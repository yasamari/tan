<script lang="ts">
	import { IconButton } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { navigateNeighborLink } from '#lib/components/artwork/artwork-detail.ts';

	let {
		prevHref,
		nextHref,
		variant,
		onNavigate,
	}: {
		prevHref?: string;
		nextHref?: string;
		variant: 'stage' | 'post-stage' | 'lightbox';
		onNavigate?: (href: string) => void;
	} = $props();
</script>

{#if prevHref || nextHref}
	{#if variant === 'post-stage'}
		<div class="post-nav-overlay">
			<div class="post-nav-slot post-nav-prev">
				<IconButton
					variant="tonal"
					size="m"
					class="stage-nav-btn"
					href={prevHref}
					disabled={!prevHref}
					title="前の作品 (←)"
					aria-label="前の作品"
					onclick={(event) => navigateNeighborLink(event, prevHref, onNavigate)}
				>
					<Icon>chevron_left</Icon>
				</IconButton>
			</div>

			<div class="post-nav-slot post-nav-next">
				<IconButton
					variant="tonal"
					size="m"
					class="stage-nav-btn"
					href={nextHref}
					disabled={!nextHref}
					title="次の作品 (→)"
					aria-label="次の作品"
					onclick={(event) => navigateNeighborLink(event, nextHref, onNavigate)}
				>
					<Icon>chevron_right</Icon>
				</IconButton>
			</div>
		</div>
	{:else}
		<div
			class={[
				'nav-slot',
				variant === 'lightbox' ? 'lightbox-nav-slot' : 'stage-nav-slot',
				'nav-prev',
			]}
		>
			<IconButton
				variant="tonal"
				size="m"
				class={variant === 'lightbox' ? 'lightbox-nav-btn' : 'stage-nav-btn'}
				href={prevHref}
				disabled={!prevHref}
				title="前の作品 (←)"
				aria-label="前の作品"
				onclick={(event) => navigateNeighborLink(event, prevHref, onNavigate)}
			>
				<Icon>chevron_left</Icon>
			</IconButton>
		</div>

		<div
			class={[
				'nav-slot',
				variant === 'lightbox' ? 'lightbox-nav-slot' : 'stage-nav-slot',
				'nav-next',
			]}
		>
			<IconButton
				variant="tonal"
				size="m"
				class={variant === 'lightbox' ? 'lightbox-nav-btn' : 'stage-nav-btn'}
				href={nextHref}
				disabled={!nextHref}
				title="次の作品 (→)"
				aria-label="次の作品"
				onclick={(event) => navigateNeighborLink(event, nextHref, onNavigate)}
			>
				<Icon>chevron_right</Icon>
			</IconButton>
		</div>
	{/if}
{/if}

<style>
	.nav-slot {
		display: none;
	}

	@media (width >= 600px) {
		.nav-slot {
			position: absolute;
			inset-block-start: 50%;
			transform: translateY(-50%);
			display: flex;
			align-items: center;
			justify-content: center;
		}

		.stage-nav-slot {
			z-index: 4;
		}

		.lightbox-nav-slot {
			z-index: 3;
			pointer-events: auto;
		}

		.nav-prev {
			inset-inline-start: 1rem;
		}

		.nav-next {
			inset-inline-end: 1rem;
		}

		.stage-nav-slot :global(.stage-nav-btn) {
			--np-tonal-icon-button-container-color: color-mix(
				in srgb,
				var(--np-color-surface-container-high) 82%,
				transparent
			);
			--np-tonal-icon-button-icon-color: var(--np-color-on-surface);
			backdrop-filter: blur(10px);
			box-shadow: var(--np-elevation-2);
		}

		.stage-nav-slot :global(.stage-nav-btn.disabled) {
			opacity: 0.32;
			box-shadow: none;
			backdrop-filter: none;
		}

		.lightbox-nav-slot :global(.lightbox-nav-btn) {
			--np-tonal-icon-button-container-color: rgba(28, 32, 35, 0.72);
			--np-tonal-icon-button-icon-color: #f7fafe;
			backdrop-filter: blur(10px);
			box-shadow: var(--np-elevation-2);
		}

		.lightbox-nav-slot :global(.lightbox-nav-btn.disabled) {
			opacity: 0.28;
			box-shadow: none;
			backdrop-filter: none;
		}
	}

	.post-nav-overlay {
		position: sticky;
		inset-block-end: 50dvh;
		height: 0;
		pointer-events: none;
		z-index: 5;
	}

	.post-nav-slot {
		position: absolute;
		top: 0;
		transform: translateY(-50%);
		pointer-events: auto;
		opacity: 0.75;
		transition: opacity var(--np-motion-expressive-fast-effects);
	}

	.post-nav-slot:hover,
	.post-nav-slot:focus-within {
		opacity: 1;
	}

	.post-nav-prev {
		inset-inline-start: 0.75rem;
	}

	.post-nav-next {
		inset-inline-end: 0.75rem;
	}
</style>
