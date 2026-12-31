<script lang="ts">
	import { IconButton, Toolbar } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { artworkSubPageHref } from '#lib/components/artwork/artwork-detail.ts';
	import { isPlainLeftClick } from '#lib/library/events.svelte.ts';
	import { goto } from '$app/navigation';

	let {
		currentId,
		sourceUrl,
		isFavorite = false,
		favoriteBusy = false,
		hidden = false,
		onToggleFavorite,
	}: {
		currentId: string;
		sourceUrl?: string;
		isFavorite?: boolean;
		favoriteBusy?: boolean;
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
			type="button"
			class={isFavorite ? 'favorite-btn-active' : undefined}
			disabled={favoriteBusy}
			aria-pressed={isFavorite}
			aria-label={isFavorite ? 'お気に入りを解除' : 'お気に入りに追加'}
			title={isFavorite ? 'お気に入りを解除' : 'お気に入りに追加'}
			onclick={() => onToggleFavorite?.()}
		>
			<Icon>favorite</Icon>
		</IconButton>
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
</div>

<style>
	.artwork-mobile-toolbar-wrap {
		position: fixed;
		inset-block-end: calc(1rem + env(safe-area-inset-bottom));
		inset-inline: 0;
		z-index: 16;
		display: flex;
		justify-content: center;
		pointer-events: none;
		transform: translateY(0);
		opacity: 1;
	}

	.artwork-mobile-toolbar-wrap :global(.artwork-mobile-toolbar) {
		position: static;
		pointer-events: auto;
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
