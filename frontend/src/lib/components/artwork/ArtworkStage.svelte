<script lang="ts">
	import { IconButton } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import type { ImageDetailResponse } from '#lib/api/generated/model/index.ts';
	import { imageFileUrl } from '#lib/api/media-url.ts';
	import { goto } from '$app/navigation';

	let {
		detail,
		prevHref,
		nextHref,
		showOriginal = $bindable(false),
		zoomActual = $bindable(false),
		lightboxOpen = $bindable(false),
	}: {
		detail: ImageDetailResponse;
		prevHref?: string;
		nextHref?: string;
		showOriginal?: boolean;
		zoomActual?: boolean;
		lightboxOpen?: boolean;
	} = $props();

	let imgLoaded = $state(false);
	let lightboxElement = $state<HTMLDialogElement | undefined>(undefined);
	let lightboxBodyElement = $state<HTMLDivElement | undefined>(undefined);

	let activeVariant = $derived<'preview' | 'original'>(
		showOriginal ? 'original' : 'preview',
	);
	let imageSrc = $derived(imageFileUrl(detail.id, activeVariant));

	$effect(() => {
		void detail.id;
		void activeVariant;
		imgLoaded = false;
	});

	$effect(() => {
		if (!lightboxElement) return;
		if (lightboxOpen && !lightboxElement.open) {
			lightboxElement.showModal();
		} else if (!lightboxOpen && lightboxElement.open) {
			lightboxElement.close();
		}
	});

	function isTypingTarget(target: EventTarget | null): boolean {
		if (!(target instanceof HTMLElement)) return false;
		const tag = target.tagName;
		return (
			tag === 'INPUT' ||
			tag === 'TEXTAREA' ||
			tag === 'SELECT' ||
			target.isContentEditable
		);
	}

	function handleWindowKeydown(event: KeyboardEvent) {
		if (event.defaultPrevented) return;
		if (isTypingTarget(event.target)) return;
		if (event.metaKey || event.ctrlKey || event.altKey) return;

		if (event.key === 'f' || event.key === 'F') {
			event.preventDefault();
			lightboxOpen = !lightboxOpen;
			return;
		}
		if (event.key === 'ArrowLeft' && prevHref) {
			event.preventDefault();
			void goto(prevHref);
			return;
		}
		if (event.key === 'ArrowRight' && nextHref) {
			event.preventDefault();
			void goto(nextHref);
		}
	}
</script>

<svelte:window onkeydown={handleWindowKeydown} />

<section class="artwork-stage-card" aria-label="作品ビューア">
	<div class={['stage-viewport', zoomActual && 'stage-viewport-zoom']}>
		<img
			src={imageSrc}
			alt={detail.original_filename}
			class={[
				'stage-image',
				zoomActual ? 'stage-image-actual' : 'stage-image-fit',
				imgLoaded && 'stage-image-loaded',
			]}
			onload={() => {
				imgLoaded = true;
			}}
		>

		{#if showOriginal}
			<span class="variant-pill">オリジナル</span>
		{/if}
	</div>
</section>

<dialog
	bind:this={lightboxElement}
	class="artwork-lightbox"
	aria-label={`${detail.original_filename} 全画面表示`}
	onclose={() => {
		lightboxOpen = false;
	}}
	onclick={(event) => {
		if (
			event.target === lightboxElement ||
			event.target === lightboxBodyElement
		) {
			lightboxOpen = false;
		}
	}}
	onkeydown={(event) => {
		if (event.key === 'Escape') {
			lightboxOpen = false;
		}
	}}
>
	<div class="lightbox-header">
		<span class="lightbox-title">{detail.original_filename}</span>
		<div class="lightbox-actions">
			<IconButton
				href={prevHref}
				disabled={!prevHref}
				aria-label="前の作品"
				title="前の作品 (←)"
			>
				<Icon>arrow_back</Icon>
			</IconButton>
			<IconButton
				href={nextHref}
				disabled={!nextHref}
				aria-label="次の作品"
				title="次の作品 (→)"
			>
				<Icon>arrow_forward</Icon>
			</IconButton>
			<IconButton
				type="button"
				toggle
				bind:selected={showOriginal}
				aria-label="オリジナル画像表示"
				title={showOriginal ? 'プレビュー表示へ' : 'オリジナル表示へ'}
			>
				<Icon>high_quality</Icon>
			</IconButton>
			<IconButton
				type="button"
				aria-label="全画面表示を閉じる"
				title="閉じる (Esc)"
				onclick={() => {
					lightboxOpen = false;
				}}
			>
				<Icon>close</Icon>
			</IconButton>
		</div>
	</div>

	<div bind:this={lightboxBodyElement} class="lightbox-body">
		<img src={imageSrc} alt={detail.original_filename} class="lightbox-image">
	</div>
</dialog>

<style>
	.artwork-stage-card {
		position: relative;
		display: flex;
		flex-direction: column;
		background-color: transparent;
	}

	.stage-viewport {
		position: relative;
		display: flex;
		align-items: center;
		justify-content: center;
		width: 100%;
		min-height: 0;
		max-height: 82dvh;
		padding: 0;
		margin: 0;
		overflow: hidden;
		background-color: var(--np-color-surface-container-lowest);
	}

	.stage-viewport-zoom {
		display: block;
		overflow: auto;
		text-align: center;
	}

	.stage-image {
		display: block;
		margin: 0;
		border-radius: 0;
		opacity: 0;
		transition: opacity var(--np-motion-expressive-default-effects);
		user-select: none;
	}

	.stage-image-loaded {
		opacity: 1;
	}

	.stage-image-fit {
		max-width: 100%;
		max-height: 82dvh;
		width: auto;
		height: auto;
		object-fit: contain;
	}

	.stage-image-actual {
		max-width: none;
		max-height: none;
		width: auto;
		height: auto;
	}

	.variant-pill {
		position: absolute;
		inset-block-start: 0.75rem;
		inset-inline-start: 0.75rem;
		padding: 0.25rem 0.625rem;
		border-radius: var(--np-shape-corner-full);
		background-color: var(--np-color-tertiary-container);
		color: var(--np-color-on-tertiary-container);
		font-size: 0.75rem;
		font-weight: 600;
		box-shadow: var(--np-elevation-1);
	}

	.artwork-lightbox {
		position: fixed;
		inset: 0;
		width: 100%;
		height: 100%;
		max-width: none;
		max-height: none;
		margin: 0;
		padding: 0;
		border: none;
		overflow: hidden;
		background-color: rgba(11, 15, 18, 0.96);
		color: #f7fafe;
		display: none;
	}

	.artwork-lightbox[open] {
		display: block;
	}

	.artwork-lightbox::backdrop {
		background-color: rgba(0, 0, 0, 0.9);
	}

	.lightbox-header {
		position: absolute;
		inset-block-start: 0;
		inset-inline: 0;
		z-index: 2;
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 1rem;
		padding: max(0.5rem, env(safe-area-inset-top)) 1rem 0.5rem;
		background-color: transparent;
		pointer-events: none;
		--np-icon-button-icon-color: #f7fafe;
	}

	.lightbox-title {
		font-size: 0.9375rem;
		font-weight: 500;
		color: #f7fafe;
		white-space: nowrap;
		overflow: hidden;
		text-overflow: ellipsis;
		text-shadow: 0 1px 3px rgba(0, 0, 0, 0.75);
	}

	.lightbox-actions {
		display: flex;
		align-items: center;
		gap: 0.25rem;
		flex: none;
		pointer-events: auto;
		filter: drop-shadow(0 1px 2px rgba(0, 0, 0, 0.7));
	}

	.lightbox-body {
		position: relative;
		width: 100%;
		height: 100%;
		padding: 0;
		margin: 0;
		display: flex;
		align-items: center;
		justify-content: center;
		overflow: hidden;
	}

	.lightbox-image {
		display: block;
		height: 100%;
		width: auto;
		max-width: 100%;
		max-height: 100%;
		object-fit: contain;
		user-select: none;
	}
</style>
