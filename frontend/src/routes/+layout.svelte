<script lang="ts">
	import 'noph-ui/defaultTheme';
	import '@fontsource-variable/material-symbols-outlined/full.css';
	import '@fontsource/roboto/400.css';
	import '@fontsource/roboto/500.css';
	import '@fontsource/roboto/700.css';
	import '@fontsource-variable/noto-sans-jp';
	import '../app.css';

	import { LoadingIndicator, Snackbar } from 'noph-ui';
	import type { Snippet } from 'svelte';
	import { onMount } from 'svelte';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import AppShell from '#lib/components/AppShell.svelte';
	import { eventStream } from '#lib/events/stream.svelte.ts';
	import { uploadProgress } from '#lib/events/upload-progress.svelte.ts';
	import { theme } from '#lib/theme/theme.svelte.ts';
	import { toast } from '#lib/ui/toast.svelte.ts';
	import { goto } from '$app/navigation';
	import { page } from '$app/state';

	let { children }: { children: Snippet } = $props();

	if (typeof window !== 'undefined') {
		theme.init();
	}

	onMount(() => {
		theme.init();
		theme.syncThemeColor();
		if (theme.accentSource === 'device') {
			theme.refreshDeviceAccent();
		}
		void auth.init();

		const hadController =
			'serviceWorker' in navigator &&
			navigator.serviceWorker.controller !== null;
		let refreshing = false;
		let lastUpdateCheck = 0;

		const checkServiceWorkerUpdate = () => {
			if (!('serviceWorker' in navigator)) return;
			const now = Date.now();
			if (now - lastUpdateCheck < 60_000) return;
			lastUpdateCheck = now;
			void navigator.serviceWorker
				.getRegistration()
				.then((registration) => {
					if (registration?.waiting) {
						registration.waiting.postMessage({ type: 'SKIP_WAITING' });
					}
					return registration?.update();
				})
				.catch(() => {
					// Ignore transient network errors when checking for updates.
				});
		};

		checkServiceWorkerUpdate();

		const handleControllerChange = () => {
			if (!hadController || refreshing) return;
			if (uploadProgress.activeCount > 0) {
				toast.show('新しいバージョンが利用可能です。再読み込みしてください');
				return;
			}
			refreshing = true;
			window.location.reload();
		};

		const handleVisibilityChange = () => {
			if (document.visibilityState === 'visible') {
				checkServiceWorkerUpdate();
			}
		};

		const handleWindowFocus = () => {
			if (theme.accentSource === 'device') {
				theme.refreshDeviceAccent();
			}
			checkServiceWorkerUpdate();
		};

		// Prevent stray clicks from passing through to underlying elements when a
		// modal <dialog> closes on pointerup via native `closedby="any"` light-dismiss.
		let dismissingDialog: HTMLDialogElement | null = null;
		let dismissingAt = 0;

		const handlePointerDown = (event: PointerEvent) => {
			if (event.target instanceof HTMLDialogElement && event.target.open) {
				dismissingDialog = event.target;
				dismissingAt = performance.now();
			} else {
				dismissingDialog = null;
			}
		};

		const handleClickCapture = (event: MouseEvent) => {
			const dialog = dismissingDialog;
			if (!dialog) return;
			dismissingDialog = null;

			if (performance.now() - dismissingAt > 800) return;
			const target = event.target;
			if (target instanceof Node && dialog.contains(target)) return;

			event.preventDefault();
			event.stopPropagation();
			event.stopImmediatePropagation();
		};

		window.addEventListener('focus', handleWindowFocus);
		document.addEventListener('visibilitychange', handleVisibilityChange);
		document.addEventListener('pointerdown', handlePointerDown, true);
		document.addEventListener('click', handleClickCapture, true);
		if ('serviceWorker' in navigator) {
			navigator.serviceWorker.addEventListener(
				'controllerchange',
				handleControllerChange,
			);
		}
		return () => {
			window.removeEventListener('focus', handleWindowFocus);
			document.removeEventListener('visibilitychange', handleVisibilityChange);
			document.removeEventListener('pointerdown', handlePointerDown, true);
			document.removeEventListener('click', handleClickCapture, true);
			if ('serviceWorker' in navigator) {
				navigator.serviceWorker.removeEventListener(
					'controllerchange',
					handleControllerChange,
				);
			}
		};
	});

	const publicPaths = new Set(['/login']);
	let currentPath = $derived(page.url.pathname);
	let isPublicRoute = $derived(publicPaths.has(currentPath));

	$effect(() => {
		if (!auth.initialized) return;

		if (auth.isAuthenticated) {
			eventStream.connect();
		} else {
			eventStream.disconnect();
			uploadProgress.reset();
		}

		return () => {
			if (!auth.isAuthenticated) {
				eventStream.disconnect();
			}
		};
	});

	$effect(() => {
		if (!auth.initialized) return;

		if (!auth.isAuthenticated && !isPublicRoute) {
			void goto('/login', { replaceState: true });
			return;
		}

		if (auth.isAuthenticated && isPublicRoute) {
			void goto('/', { replaceState: true });
		}
	});
</script>

{#if !auth.initialized}
	<div class="boot-screen">
		<LoadingIndicator contained aria-label="読み込み中" />
	</div>
{:else if isPublicRoute}
	{#if !auth.isAuthenticated}
		{@render children()}
	{/if}
{:else if auth.isAuthenticated}
	<AppShell> {@render children()} </AppShell>
{/if}

<Snackbar bind:open={toast.open} label={toast.message} />

<style>
	.boot-screen {
		min-height: 100dvh;
		display: flex;
		align-items: center;
		justify-content: center;
		background-color: var(--np-color-background);
	}
</style>
