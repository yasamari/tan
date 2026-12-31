<script lang="ts">
	import { Fab, IconButton, Toolbar } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { artworkSubPageHref } from '#lib/components/artwork/artwork-detail.ts';
	import { isPlainLeftClick } from '#lib/library/events.svelte.ts';
	import { goto } from '$app/navigation';

	let {
		currentId,
		sourceUrl,
		isFavorite = false,
		favoriteBusy = false,
		showFavoriteFab = true,
		hidden = false,
		onToggleFavorite,
	}: {
		currentId: string;
		sourceUrl?: string;
		isFavorite?: boolean;
		favoriteBusy?: boolean;
		showFavoriteFab?: boolean;
		hidden?: boolean;
		onToggleFavorite?: () => void;
	} = $props();

	function handleSubPageClick(event: MouseEvent, href: string) {
		if (!isPlainLeftClick(event)) return;
		event.preventDefault();
		void goto(href, {
			state: { fromArtwork: true },
		});
	}

	let detailsHref = $derived(artworkSubPageHref(currentId, 'details'));
	let tagsHref = $derived(artworkSubPageHref(currentId, 'tags'));
	let similarHref = $derived(artworkSubPageHref(currentId, 'similar'));
	let favoriteLabel = $derived(
		isFavorite ? 'お気に入りを解除' : 'お気に入りに追加',
	);
</script>

<div
	class={[
		'artwork-mobile-toolbar-wrap',
		hidden && 'artwork-mobile-toolbar-hidden',
	]}
	inert={hidden}
	aria-hidden={hidden ? 'true' : undefined}
>
	<Toolbar
		variant="floating"
		placement="bottom"
		class="artwork-mobile-toolbar"
		aria-label="作品メニュー"
	>
		<IconButton
			href={detailsHref}
			aria-label="詳細"
			title="詳細"
			onclick={(event) => handleSubPageClick(event, detailsHref)}
		>
			<Icon>info</Icon>
		</IconButton>
		<IconButton
			href={sourceUrl}
			target={sourceUrl ? '_blank' : undefined}
			rel={sourceUrl ? 'noopener noreferrer' : undefined}
			disabled={!sourceUrl}
			aria-label={sourceUrl ? 'ソースを開く' : 'ソースなし'}
			title={sourceUrl ? 'ソースを開く' : 'ソースなし'}
		>
			<Icon>open_in_new</Icon>
		</IconButton>
		<IconButton
			href={tagsHref}
			aria-label="タグ"
			title="タグ"
			onclick={(event) => handleSubPageClick(event, tagsHref)}
		>
			<Icon>sell</Icon>
		</IconButton>
		<IconButton
			href={similarHref}
			aria-label="関連画像"
			title="関連画像"
			onclick={(event) => handleSubPageClick(event, similarHref)}
		>
			<Icon>auto_awesome</Icon>
		</IconButton>
	</Toolbar>

	{#if showFavoriteFab}
		<Fab
			type="button"
			size="s"
			variant="secondary-container"
			class={[
				'artwork-fav-fab',
				isFavorite && 'artwork-fav-fab-active',
				favoriteBusy && 'artwork-fav-fab-busy',
			]}
			label={favoriteLabel}
			aria-pressed={isFavorite}
			aria-disabled={favoriteBusy ? 'true' : undefined}
			onclick={() => {
				if (!favoriteBusy) onToggleFavorite?.();
			}}
		>
			{#snippet icon()}
				<Icon>favorite</Icon>
			{/snippet}
		</Fab>
	{/if}
</div>

<style>
	.artwork-mobile-toolbar-wrap {
		position: fixed;
		inset-block-end: calc(1rem + env(safe-area-inset-bottom));
		inset-inline: 0;
		z-index: 16;
		display: flex;
		align-items: center;
		justify-content: center;
		gap: 0.5rem;
		padding-inline: 1rem;
		pointer-events: none;
		transform: translateY(0);
		opacity: 1;
	}

	.artwork-mobile-toolbar-wrap :global(.artwork-mobile-toolbar) {
		position: static;
		margin-inline: 0;
		pointer-events: auto;
	}

	.artwork-mobile-toolbar-wrap :global(.artwork-fav-fab) {
		flex: none;
		pointer-events: auto;
	}

	.artwork-mobile-toolbar-wrap :global(.artwork-fav-fab-active) {
		--np-fab-container-color: light-dark(#ffd9e2, #6f1d35);
		--np-fab-icon-color: light-dark(#b31b46, #ffb2c3);
	}

	.artwork-mobile-toolbar-wrap :global(.artwork-fav-fab-active .np-icon) {
		font-variation-settings: "FILL" 1;
	}

	.artwork-mobile-toolbar-wrap :global(.artwork-fav-fab-busy) {
		opacity: 0.6;
		pointer-events: none;
	}

	.artwork-mobile-toolbar-hidden {
		transform: translateY(calc(100% + 2rem));
		opacity: 0;
	}

	@media (prefers-reduced-motion: no-preference) {
		.artwork-mobile-toolbar-wrap {
			transition:
				transform var(--np-motion-expressive-default-effects),
				opacity var(--np-motion-expressive-default-effects);
		}
	}
</style>
