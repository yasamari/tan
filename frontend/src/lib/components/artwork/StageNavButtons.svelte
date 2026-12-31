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
	{#snippet navSlots()}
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
	{/snippet}

	{#if variant === 'post-stage'}
		<div class="post-nav-overlay">
			{@render navSlots()}
		</div>
	{:else}
		{@render navSlots()}
	{/if}
{/if}

<style>
	.post-nav-overlay,
	.nav-slot {
		display: none;
	}

	@media (width >= 600px) {
		.post-nav-overlay {
			position: sticky;
			inset-block-start: var(--post-nav-top, 4rem);
			z-index: 5;
			display: block;
			width: 100%;
			height: var(--page-max-h, calc(100dvh - 4rem));
			margin-bottom: calc(-1 * var(--page-max-h, calc(100dvh - 4rem)));
			pointer-events: none;
		}

		.nav-slot {
			position: absolute;
			inset-block-start: 50%;
			transform: translateY(-50%);
			display: flex;
			align-items: center;
			justify-content: center;
			pointer-events: auto;
		}

		.stage-nav-slot {
			z-index: 4;
		}

		.lightbox-nav-slot {
			z-index: 3;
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
			--np-tonal-icon-button-container-color: color-mix(
				in srgb,
				var(--np-color-surface-container-high) 82%,
				transparent
			);
			--np-tonal-icon-button-icon-color: var(--np-color-on-surface);
			backdrop-filter: blur(10px);
			box-shadow: var(--np-elevation-2);
		}

		.lightbox-nav-slot :global(.lightbox-nav-btn.disabled) {
			opacity: 0.32;
			box-shadow: none;
			backdrop-filter: none;
		}
	}
</style>
