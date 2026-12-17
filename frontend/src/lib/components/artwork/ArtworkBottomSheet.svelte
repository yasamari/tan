<script lang="ts">
	import type { Snippet } from 'svelte';

	export type BottomSheetSnap = 'peek' | 'half' | 'full';

	const PEEK_BASE_PX = 92;
	const APP_BAR_PX = 64;

	let {
		snap = $bindable<BottomSheetSnap>('peek'),
		hidden = false,
		ariaLabel = '作品の詳細と類似する作品',
		bodyElement = $bindable<HTMLDivElement | undefined>(undefined),
		children,
	}: {
		snap?: BottomSheetSnap;
		hidden?: boolean;
		ariaLabel?: string;
		bodyElement?: HTMLDivElement | undefined;
		children?: Snippet;
	} = $props();

	let sheetElement = $state<HTMLElement | undefined>(undefined);
	let peekMeasureEl = $state<HTMLDivElement | undefined>(undefined);
	let dragging = $state(false);
	let dragHeight = $state(0);

	let dragSession:
		| {
				source: 'handle' | 'body';
				pointerId: number;
				startY: number;
				startHeight: number;
				lastY: number;
				lastTime: number;
				velocityY: number;
				moved: boolean;
		  }
		| undefined;
	let suppressHandleClick = false;

	$effect(() => {
		if (hidden) {
			dragSession = undefined;
			dragging = false;
			suppressHandleClick = false;
		}
	});

	function getStops(): { peek: number; half: number; full: number } {
		const peek = peekMeasureEl?.offsetHeight || PEEK_BASE_PX;
		const viewportH = typeof window !== 'undefined' ? window.innerHeight : 800;
		const half = Math.max(peek + 120, Math.round(viewportH * 0.55));
		const full = Math.max(half, viewportH - APP_BAR_PX);
		return { peek, half, full };
	}

	function stepSnap() {
		if (snap === 'peek') snap = 'half';
		else if (snap === 'half') snap = 'full';
		else snap = 'peek';
	}

	function handleHandleClick() {
		if (suppressHandleClick) {
			suppressHandleClick = false;
			return;
		}
		stepSnap();
	}

	function handleDragStart(event: PointerEvent, source: 'handle' | 'body') {
		if (hidden) return;
		if (source === 'handle') {
			suppressHandleClick = false;
		}
		if (event.pointerType === 'mouse' && event.button !== 0) return;
		if (!sheetElement) return;
		if (source === 'body') {
			if (snap !== 'peek') return;
			const target = event.target as Element | null;
			if (target?.closest('a')) return;
		}

		dragSession = {
			source,
			pointerId: event.pointerId,
			startY: event.clientY,
			startHeight: sheetElement.getBoundingClientRect().height,
			lastY: event.clientY,
			lastTime: event.timeStamp,
			velocityY: 0,
			moved: false,
		};
	}

	function handleDragMove(event: PointerEvent) {
		if (!dragSession || event.pointerId !== dragSession.pointerId) return;

		const dy = event.clientY - dragSession.startY;
		if (!dragSession.moved) {
			if (Math.abs(dy) < 4) return;
			dragSession.moved = true;
			dragging = true;
			try {
				(event.currentTarget as HTMLElement).setPointerCapture(event.pointerId);
			} catch {
				// Ignore capture errors if pointer is already released.
			}
		}

		const dt = event.timeStamp - dragSession.lastTime;
		if (dt > 0) {
			const instVelocity = (event.clientY - dragSession.lastY) / dt;
			dragSession.velocityY = dragSession.velocityY * 0.4 + instVelocity * 0.6;
		}
		dragSession.lastY = event.clientY;
		dragSession.lastTime = event.timeStamp;

		const { peek, full } = getStops();
		const raw = dragSession.startHeight - dy;
		if (raw < peek) {
			dragHeight = Math.max(peek * 0.72, peek - (peek - raw) * 0.25);
		} else if (raw > full) {
			dragHeight = full + (raw - full) * 0.18;
		} else {
			dragHeight = raw;
		}
	}

	function handleDragEnd(event: PointerEvent) {
		const session = dragSession;
		if (!session || event.pointerId !== session.pointerId) return;
		dragSession = undefined;

		try {
			(event.currentTarget as HTMLElement).releasePointerCapture(
				event.pointerId,
			);
		} catch {
			// Ignore when pointer capture was not acquired.
		}

		if (!session.moved) {
			if (
				session.source === 'body' &&
				event.type !== 'pointercancel' &&
				snap === 'peek'
			) {
				snap = 'half';
			}
			return;
		}

		if (session.source === 'handle' && event.type !== 'pointercancel') {
			suppressHandleClick = true;
		}

		dragging = false;
		if (event.type === 'pointercancel') {
			return;
		}

		const { peek, half, full } = getStops();
		const projected = dragHeight - session.velocityY * 180;
		const candidates: Array<{ id: BottomSheetSnap; height: number }> = [
			{ id: 'peek', height: peek },
			{ id: 'half', height: half },
			{ id: 'full', height: full },
		];
		let best = candidates[0];
		for (const candidate of candidates) {
			if (
				Math.abs(candidate.height - projected) <
				Math.abs(best.height - projected)
			) {
				best = candidate;
			}
		}
		snap = best.id;
	}
</script>

<svelte:window
	onkeydown={(event) => {
		if (event.key === 'Escape' && !hidden && snap !== 'peek') {
			event.preventDefault();
			snap = 'peek';
		}
	}}
/>

<!-- svelte-ignore a11y_click_events_have_key_events a11y_no_static_element_interactions -->
<div
	class={['sheet-scrim', !hidden && snap !== 'peek' && 'sheet-scrim-visible']}
	aria-hidden="true"
	onclick={() => {
		if (!hidden) {
			snap = 'peek';
		}
	}}
></div>

<section
	bind:this={sheetElement}
	class={[
		'artwork-sheet',
		`artwork-sheet-${snap}`,
		dragging && 'artwork-sheet-dragging',
		hidden && 'artwork-sheet-hidden',
	]}
	style:height={dragging ? `${dragHeight}px` : undefined}
	inert={hidden}
	aria-hidden={hidden ? 'true' : undefined}
	aria-label={ariaLabel}
>
	<div
		bind:this={peekMeasureEl}
		class="sheet-peek-measure"
		aria-hidden="true"
	></div>

	<button
		type="button"
		class="sheet-handle-bar"
		aria-label={snap === 'peek'
			? '詳細シートを開く'
			: snap === 'half'
				? '詳細シートを最大化する'
				: '詳細シートを最小化する'}
		aria-expanded={snap !== 'peek'}
		onclick={handleHandleClick}
		onpointerdown={(event) => handleDragStart(event, 'handle')}
		onpointermove={handleDragMove}
		onpointerup={handleDragEnd}
		onpointercancel={handleDragEnd}
	>
		<span class="sheet-handle-pill" aria-hidden="true"></span>
	</button>

	<!-- svelte-ignore a11y_no_static_element_interactions -->
	<div
		bind:this={bodyElement}
		class={['sheet-body', snap === 'peek' && 'sheet-body-peek']}
		onpointerdown={(event) => handleDragStart(event, 'body')}
		onpointermove={handleDragMove}
		onpointerup={handleDragEnd}
		onpointercancel={handleDragEnd}
	>
		{@render children?.()}
	</div>
</section>

<style>
	.sheet-scrim {
		position: fixed;
		inset: 0;
		z-index: 19;
		background-color: color-mix(
			in srgb,
			var(--np-color-scrim) 32%,
			transparent
		);
		opacity: 0;
		pointer-events: none;
		transition: opacity var(--np-motion-expressive-default-effects);
	}

	.sheet-scrim-visible {
		opacity: 1;
		pointer-events: auto;
	}

	.artwork-sheet {
		position: fixed;
		inset-block-end: 0;
		inset-inline: 0;
		z-index: 20;
		display: flex;
		flex-direction: column;
		width: 100%;
		height: var(--_sheet-height);
		max-height: calc(100dvh - 4rem);
		overflow: hidden;
		border-start-start-radius: var(--np-shape-corner-extra-large);
		border-start-end-radius: var(--np-shape-corner-extra-large);
		background-color: var(--np-color-surface-container-low);
		color: var(--np-color-on-surface);
		box-shadow: var(--np-elevation-2);
		transform: translateY(0);
		opacity: 1;
	}

	.artwork-sheet-hidden {
		transform: translateY(100%);
		opacity: 0;
		pointer-events: none;
	}

	@media (width > 640px) {
		.artwork-sheet {
			max-width: min(40rem, calc(100% - 4rem));
			margin-inline: auto;
		}
	}

	.artwork-sheet-peek {
		--_sheet-height: calc(5.75rem + env(safe-area-inset-bottom));
	}

	.artwork-sheet-half {
		--_sheet-height: 55dvh;
	}

	.artwork-sheet-full {
		--_sheet-height: calc(100dvh - 4rem);
	}

	@media (prefers-reduced-motion: no-preference) {
		.artwork-sheet {
			transition:
				height var(--np-motion-expressive-slow-effects),
				transform var(--np-motion-expressive-default-effects),
				opacity var(--np-motion-expressive-default-effects);
		}

		.artwork-sheet.artwork-sheet-dragging {
			transition:
				transform var(--np-motion-expressive-default-effects),
				opacity var(--np-motion-expressive-default-effects);
		}
	}

	.sheet-peek-measure {
		position: absolute;
		visibility: hidden;
		pointer-events: none;
		width: 0;
		height: calc(5.75rem + env(safe-area-inset-bottom));
	}

	.sheet-handle-bar {
		flex: none;
		display: flex;
		align-items: center;
		justify-content: center;
		width: 100%;
		padding: 0.625rem 0 0.375rem;
		border: none;
		background: transparent;
		cursor: grab;
		touch-action: none;
		-webkit-tap-highlight-color: transparent;
	}

	.artwork-sheet-dragging .sheet-handle-bar {
		cursor: grabbing;
	}

	.sheet-handle-pill {
		width: 2rem;
		height: 0.25rem;
		border-radius: var(--np-shape-corner-full);
		background-color: var(--np-color-on-surface-variant);
		opacity: 0.65;
	}

	.sheet-body {
		flex: 1;
		min-height: 0;
		overflow-x: hidden;
		overflow-y: auto;
		overscroll-behavior: contain;
		padding: 0 0 max(1rem, env(safe-area-inset-bottom));
	}

	.sheet-body-peek {
		overflow: hidden;
		touch-action: none;
		cursor: pointer;
	}
</style>
