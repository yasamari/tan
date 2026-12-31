<script lang="ts">
	import {
		AppBar,
		ExtendedFab,
		Fab,
		IconButton,
		NavigationBar,
		NavigationBarItem,
		NavigationRail,
		NavigationRailItem,
	} from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { type Snippet, untrack } from 'svelte';
	import UploadDialog from '#lib/components/UploadDialog.svelte';
	import UploadProgressPanel from '#lib/components/UploadProgressPanel.svelte';
	import { selectionMode } from '#lib/ui/selection-mode.svelte.ts';
	import { page } from '$app/state';

	interface NavItem {
		href: string;
		label: string;
		icon: string;
	}

	interface RouteMeta {
		title: string;
		backHref?: string;
		wide?: boolean;
	}

	const baseNavItems: NavItem[] = [
		{
			href: '/',
			label: 'ライブラリ',
			icon: 'photo_library',
		},
		{
			href: '/saved',
			label: '保存済み',
			icon: 'bookmarks',
		},
		{
			href: '/tags',
			label: 'タグ',
			icon: 'sell',
		},
	];

	const navItems: NavItem[] = [
		...baseNavItems,
		{
			href: '/admin',
			label: '管理',
			icon: 'admin_panel_settings',
		},
		{
			href: '/settings',
			label: '設定',
			icon: 'settings',
		},
	];

	const subRouteMeta: Record<string, RouteMeta> = {
		'/admin/jobs': { title: 'ジョブ管理', backHref: '/admin' },
		'/admin/imports': { title: 'URL 取り込み', backHref: '/admin' },
		'/admin/settings': { title: 'システム設定', backHref: '/admin' },
		'/settings/appearance': { title: '外観', backHref: '/settings' },
		'/trash': { title: 'ゴミ箱', backHref: '/settings', wide: true },
	};

	type Breakpoint = 'compact' | 'medium' | 'expanded';

	function detectBreakpoint(): Breakpoint {
		if (typeof window === 'undefined') return 'expanded';
		if (window.matchMedia('(min-width: 1200px)').matches) return 'expanded';
		if (window.matchMedia('(min-width: 600px)').matches) return 'medium';
		return 'compact';
	}

	let { children }: { children: Snippet } = $props();

	const ARTWORK_SHEET_MEDIA_QUERY = '(max-width: 1023px)';

	const initialBreakpoint = detectBreakpoint();
	const initialIsArtworkRoute = untrack(() =>
		page.url.pathname.startsWith('/artworks/'),
	);

	let breakpoint = $state<Breakpoint>(initialBreakpoint);
	let isArtworkSheetWidth = $state(
		typeof window !== 'undefined'
			? window.matchMedia(ARTWORK_SHEET_MEDIA_QUERY).matches
			: false,
	);
	let railExpanded = $state(
		initialBreakpoint === 'expanded' && !initialIsArtworkRoute,
	);
	let uploadDialogOpen = $state(false);

	let currentPath = $derived(page.url.pathname);
	let isArtworkRoute = $derived(currentPath.startsWith('/artworks/'));
	let showNavRail = $derived(
		breakpoint !== 'compact' && !(isArtworkRoute && isArtworkSheetWidth),
	);

	let wasArtworkRoute = initialIsArtworkRoute;
	let railExpandedBeforeArtwork: boolean | undefined;

	$effect(() => {
		const onArtwork = isArtworkRoute;
		untrack(() => {
			if (onArtwork === wasArtworkRoute) return;
			wasArtworkRoute = onArtwork;

			if (onArtwork) {
				railExpandedBeforeArtwork = railExpanded;
				railExpanded = false;
			} else {
				railExpanded =
					breakpoint === 'expanded'
						? (railExpandedBeforeArtwork ?? true)
						: false;
				railExpandedBeforeArtwork = undefined;
			}
		});
	});

	$effect(() => {
		if (typeof window === 'undefined') return;
		const mediumQuery = window.matchMedia(
			'(min-width: 600px) and (max-width: 1199px)',
		);
		const expandedQuery = window.matchMedia('(min-width: 1200px)');
		const artworkSheetQuery = window.matchMedia(ARTWORK_SHEET_MEDIA_QUERY);
		isArtworkSheetWidth = artworkSheetQuery.matches;

		const handleChange = () => {
			const next = detectBreakpoint();
			if (next !== breakpoint) {
				breakpoint = next;
				if (next !== 'compact') {
					railExpanded = !isArtworkRoute && next === 'expanded';
				}
			}
		};

		const handleArtworkSheetChange = (event: MediaQueryListEvent) => {
			isArtworkSheetWidth = event.matches;
		};

		mediumQuery.addEventListener('change', handleChange);
		expandedQuery.addEventListener('change', handleChange);
		artworkSheetQuery.addEventListener('change', handleArtworkSheetChange);
		return () => {
			mediumQuery.removeEventListener('change', handleChange);
			expandedQuery.removeEventListener('change', handleChange);
			artworkSheetQuery.removeEventListener('change', handleArtworkSheetChange);
		};
	});

	let hasCustomShellBar = $derived(
		currentPath === '/' ||
			currentPath === '/saved' ||
			currentPath === '/tags' ||
			isArtworkRoute,
	);

	let routeMeta = $derived.by<RouteMeta>(() => {
		if (currentPath in subRouteMeta) {
			return subRouteMeta[currentPath];
		}
		const matched = navItems.find((item) =>
			item.href === '/'
				? currentPath === '/'
				: currentPath.startsWith(item.href),
		);
		return { title: matched?.label ?? 'ライブラリ' };
	});

	let showBottomBar = $derived(
		breakpoint === 'compact' && !routeMeta.backHref && !isArtworkRoute,
	);

	function isSelected(href: string): boolean {
		if (href === '/') {
			return currentPath === '/' || isArtworkRoute;
		}
		return currentPath.startsWith(href);
	}
</script>

<svelte:head>
	{#if !isArtworkRoute}
		<title>{routeMeta.title} - tan</title>
	{/if}
</svelte:head>

<div class={['shell', `shell-${breakpoint}`]}>
	{#if showNavRail}
		<aside class="shell-rail-pane">
			<NavigationRail
				menu={true}
				menuLabel="ナビゲーションを切り替え"
				bind:expanded={railExpanded}
				aria-label="メインナビゲーション"
			>
				{#snippet fab({ expanded })}
					<ExtendedFab
						label="アップロード"
						collapsed={!expanded}
						onclick={() => {
							uploadDialogOpen = true;
						}}
					>
						{#snippet icon()}
							<Icon>upload</Icon>
						{/snippet}
					</ExtendedFab>
				{/snippet}

				{#each navItems as item (item.href)}
					<NavigationRailItem
						href={item.href}
						label={item.label}
						selected={isSelected(item.href)}
					>
						{#snippet icon()}
							<Icon>{item.icon}</Icon>
						{/snippet}
					</NavigationRailItem>
				{/each}
			</NavigationRail>
		</aside>
	{/if}

	<div class="shell-main-pane">
		{#if !hasCustomShellBar}
			{#if routeMeta.backHref}
				<AppBar variant="small" headline={routeMeta.title} headlineLevel={1}>
					{#snippet leading()}
						<IconButton href={routeMeta.backHref} aria-label="戻る">
							<Icon>arrow_back</Icon>
						</IconButton>
					{/snippet}
				</AppBar>
			{:else}
				<AppBar variant="small" headline={routeMeta.title} headlineLevel={1} />
			{/if}

			<main class={['shell-content', showBottomBar && 'with-bottom-bar']}>
				{#if routeMeta.wide}
					{@render children()}
				{:else}
					<div class="shell-content-inner">
						{@render children()}
					</div>
				{/if}
			</main>
		{:else}
			<main
				class={[
					'shell-content',
					'shell-content-wide',
					showBottomBar && 'with-bottom-bar',
				]}
			>
				{@render children()}
			</main>
		{/if}
	</div>
</div>

{#if showBottomBar}
	{#if !selectionMode.active}
		<div class="shell-bottom-fab">
			<Fab
				label="アップロード"
				onclick={() => {
					uploadDialogOpen = true;
				}}
			>
				{#snippet icon()}
					<Icon>upload</Icon>
				{/snippet}
			</Fab>
		</div>
	{/if}

	<div class="shell-bottom-bar">
		<NavigationBar aria-label="プライマリナビゲーション">
			{#each navItems as item (item.href)}
				<NavigationBarItem
					href={item.href}
					label={item.label}
					selected={isSelected(item.href)}
				>
					{#snippet icon()}
						<Icon>{item.icon}</Icon>
					{/snippet}
				</NavigationBarItem>
			{/each}
		</NavigationBar>
	</div>
{/if}

<UploadDialog bind:open={uploadDialogOpen} />
<UploadProgressPanel
	withBottomBar={showBottomBar}
	placement={isArtworkRoute && isArtworkSheetWidth ? 'top' : 'bottom'}
/>

<style>
	.shell {
		display: flex;
		min-height: 100dvh;
		background-color: var(--np-color-surface);
	}

	.shell-rail-pane {
		flex: none;
		position: sticky;
		top: 0;
		height: 100dvh;
		overflow-y: auto;
		z-index: 9;
		background-color: var(--np-color-surface-container-low);
		--np-navigation-rail-container-color: var(--np-color-surface-container-low);
	}

	.shell-rail-pane :global(.np-navigation-rail) {
		min-height: 100%;
	}

	.shell-main-pane {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
		background-color: var(--np-color-surface);
	}

	.shell-content {
		flex: 1;
		padding: 1rem 1.5rem 2rem;
	}

	.shell-compact .shell-content {
		padding: 0.75rem 1rem 1.5rem;
	}

	.shell-compact .shell-content.with-bottom-bar {
		padding-bottom: calc(6rem + env(safe-area-inset-bottom));
	}

	.shell-content.shell-content-wide {
		padding: 0;
	}

	.shell-compact .shell-content.shell-content-wide.with-bottom-bar {
		padding-bottom: calc(6rem + env(safe-area-inset-bottom));
	}

	.shell-content-inner {
		max-width: 960px;
		margin-inline: auto;
	}

	.shell-bottom-fab {
		position: fixed;
		inset-inline-end: 1rem;
		inset-block-end: calc(5rem + env(safe-area-inset-bottom));
		z-index: 12;
	}

	.shell-bottom-bar {
		position: fixed;
		inset-inline: 0;
		inset-block-end: 0;
		z-index: 12;
	}

	.shell-bottom-bar :global(.np-navigation-bar-item) {
		padding-inline: 0.125rem;
	}

	.shell-bottom-bar :global(.np-navigation-bar-item-label) {
		white-space: nowrap;
		font-size: 0.6875rem;
		line-height: 1rem;
		letter-spacing: -0.02em;
	}
</style>
