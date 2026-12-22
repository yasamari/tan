<script lang="ts">
	import { Button, List, ListItem, LoadingIndicator } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { onMount } from 'svelte';
	import { ApiError } from '#lib/api/custom-fetch.ts';
	import { getAdminJobsOverview } from '#lib/api/generated/endpoints.ts';
	import type { AdminJobsOverviewOutputBody } from '#lib/api/generated/model/index.ts';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import { toast } from '#lib/ui/toast.svelte.ts';
	import { goto } from '$app/navigation';

	let overview = $state<AdminJobsOverviewOutputBody | null>(null);
	let loading = $state(true);
	let inFlight = false;
	let errorMessage = $state('');

	async function loadOverview(silent = false) {
		if (inFlight && silent) return;
		inFlight = true;
		if (!silent) {
			loading = true;
			errorMessage = '';
		}
		try {
			overview = await getAdminJobsOverview();
		} catch (err: unknown) {
			if (err instanceof ApiError) {
				if (err.status === 401) {
					auth.clearSession();
					await goto('/login', { replaceState: true });
					return;
				}
				if (!silent) {
					errorMessage = err.detail;
				}
			} else if (!silent) {
				errorMessage = '管理情報の読み込みに失敗しました';
			}
		} finally {
			inFlight = false;
			loading = false;
		}
	}

	onMount(() => {
		void loadOverview();
	});

	$effect(() => {
		if (typeof document === 'undefined') return;
		const timer = window.setInterval(() => {
			if (document.visibilityState === 'visible') {
				void loadOverview(true);
			}
		}, 5000);

		const handleVisibility = () => {
			if (document.visibilityState === 'visible') {
				void loadOverview(true);
			}
		};

		document.addEventListener('visibilitychange', handleVisibility);
		return () => {
			window.clearInterval(timer);
			document.removeEventListener('visibilitychange', handleVisibility);
		};
	});

	let jobStatusText = $derived.by(() => {
		if (!overview) return 'バックグラウンド処理の実行と確認';
		const tasks = overview.tasks ?? [];
		const active = tasks.reduce((sum, t) => sum + t.active_count, 0);
		const waiting = tasks.reduce((sum, t) => sum + t.waiting_count, 0);
		const failed = tasks.reduce((sum, t) => sum + t.failed_count, 0);
		const hasPaused = tasks.some((t) => t.paused);

		if (failed > 0) {
			return `失敗 ${failed} 件のジョブがあります`;
		}
		if (active > 0 || waiting > 0) {
			return `処理中 ${active} 件・待機中 ${waiting} 件`;
		}
		if (hasPaused) {
			return '一時停止中のタスクがあります';
		}
		return 'すべてのタスクは正常に稼働しています';
	});
</script>

<div class="admin-hub">
	{#if loading && !overview}
		<div class="admin-loading">
			<LoadingIndicator contained aria-label="管理情報を読み込み中" />
		</div>
	{:else if errorMessage && !overview}
		<div class="admin-error-row" role="alert">
			<p class="admin-error">{errorMessage}</p>
			<Button
				variant="text"
				size="s"
				type="button"
				onclick={() => loadOverview()}
			>
				再試行
			</Button>
		</div>
	{:else}
		<section aria-labelledby="admin-system-heading">
			<h2 id="admin-system-heading" class="section-subheader">システム</h2>
			<List>
				<ListItem href="/admin/jobs" supportingText={jobStatusText}>
					{#snippet start()}
						<Icon>work_history</Icon>
					{/snippet}
					ジョブ管理
					{#snippet end()}
						<Icon>chevron_right</Icon>
					{/snippet}
				</ListItem>
				<ListItem
					href="/admin/imports"
					supportingText="URL の自動取り込み設定と履歴"
				>
					{#snippet start()}
						<Icon>cloud_download</Icon>
					{/snippet}
					URL 取り込み
					{#snippet end()}
						<Icon>chevron_right</Icon>
					{/snippet}
				</ListItem>
				<ListItem
					href="/admin/settings"
					supportingText="AIモデル・自動仕分け・URL 取り込み・各種しきい値"
				>
					{#snippet start()}
						<Icon>tune</Icon>
					{/snippet}
					システム設定
					{#snippet end()}
						<Icon>chevron_right</Icon>
					{/snippet}
				</ListItem>
			</List>
		</section>
	{/if}
</div>

<style>
	.admin-hub {
		max-width: 720px;
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
	}

	.admin-loading {
		display: flex;
		justify-content: center;
		padding: 2.5rem;
	}

	.admin-error-row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 1rem;
		padding: 1rem;
	}

	.admin-error {
		margin: 0;
		color: var(--np-color-error);
		font-size: 0.875rem;
	}

	.section-subheader {
		margin: 0;
		padding: 1rem 1rem 0.25rem;
		font-size: 0.875rem;
		line-height: 1.25rem;
		font-weight: 500;
		letter-spacing: 0.006rem;
		color: var(--np-color-primary);
	}
</style>
