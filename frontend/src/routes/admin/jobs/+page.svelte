<script lang="ts">
	import { Button, LoadingIndicator } from 'noph-ui';
	import { onMount } from 'svelte';
	import { ApiError } from '#lib/api/custom-fetch.ts';
	import {
		cancelWaitingAdminJobTask,
		clearFailedAdminJobTask,
		deleteAdminFailedJob,
		getAdminJobsOverview,
		pauseAdminJobTask,
		resumeAdminJobTask,
		retryAdminFailedJob,
		retryFailedAdminJobTask,
		runAdminJobTask,
	} from '#lib/api/generated/endpoints.ts';
	import type {
		AdminFailedJobResponse,
		AdminJobsOverviewOutputBody,
		AdminJobTaskResponse,
	} from '#lib/api/generated/model/index.ts';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import AdminFailedJobsList from '#lib/components/admin/AdminFailedJobsList.svelte';
	import AdminJobDialogs from '#lib/components/admin/AdminJobDialogs.svelte';
	import AdminJobTaskCard from '#lib/components/admin/AdminJobTaskCard.svelte';
	import {
		getFailedJobLabel,
		getTaskMeta,
	} from '#lib/components/admin/task-meta.ts';
	import { toast } from '#lib/ui/toast.svelte.ts';
	import { goto } from '$app/navigation';

	let overview = $state<AdminJobsOverviewOutputBody | null>(null);
	let initialLoading = $state(true);
	let inFlight = false;
	let errorMessage = $state('');

	let busyTaskAction = $state<string | null>(null);
	let busyFailedAction = $state(false);
	let actingJobId = $state<number | null>(null);

	let regenerateTaskTarget = $state<AdminJobTaskResponse | null>(null);
	let regenerateDialogOpen = $state(false);

	let cancelTaskTarget = $state<AdminJobTaskResponse | null>(null);
	let cancelDialogOpen = $state(false);

	let clearFailedDialogOpen = $state(false);

	let errorDetailJob = $state<AdminFailedJobResponse | null>(null);
	let errorDetailDialogOpen = $state(false);

	let tasks = $derived(overview?.tasks ?? []);
	let failedJobs = $derived(overview?.failed_jobs ?? []);
	let vectorIndex = $derived(overview?.vector_index);
	let hasActiveWork = $derived(
		tasks.some((t) => t.active_count > 0 || t.waiting_count > 0),
	);
	let anyDialogOpen = $derived(
		regenerateDialogOpen ||
			cancelDialogOpen ||
			clearFailedDialogOpen ||
			errorDetailDialogOpen,
	);

	function handleApiError(err: unknown, fallbackMessage: string): boolean {
		if (err instanceof ApiError) {
			if (err.status === 401) {
				auth.clearSession();
				void goto('/login', { replaceState: true });
				return true;
			}
			if (err.status === 403) {
				toast.show('管理者権限が必要です');
				void goto('/', { replaceState: true });
				return true;
			}
			toast.show(err.detail || fallbackMessage);
			return false;
		}
		toast.show(fallbackMessage);
		return false;
	}

	async function loadOverview(silent = false) {
		if (inFlight && silent) return;
		inFlight = true;
		if (!silent) {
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
				if (err.status === 403) {
					toast.show('管理者権限が必要です');
					await goto('/', { replaceState: true });
					return;
				}
				if (!silent) {
					errorMessage = err.detail;
				}
			} else if (!silent) {
				errorMessage = 'ジョブ状況の取得に失敗しました';
			}
		} finally {
			inFlight = false;
			initialLoading = false;
		}
	}

	onMount(() => {
		void loadOverview();
	});

	// Continuously poll while visible (2s during active/queued work, 5s when idle)
	// and refresh immediately when returning to the tab.
	$effect(() => {
		if (typeof document === 'undefined') return;
		const intervalMs = hasActiveWork ? 2000 : 5000;

		const timer = window.setInterval(() => {
			if (document.visibilityState === 'visible' && !anyDialogOpen) {
				void loadOverview(true);
			}
		}, intervalMs);

		const handleVisibility = () => {
			if (document.visibilityState === 'visible' && !anyDialogOpen) {
				void loadOverview(true);
			}
		};

		document.addEventListener('visibilitychange', handleVisibility);
		return () => {
			window.clearInterval(timer);
			document.removeEventListener('visibilitychange', handleVisibility);
		};
	});

	async function handleRunMissing(task: AdminJobTaskResponse) {
		if (busyTaskAction !== null) return;
		busyTaskAction = `${task.id}:missing`;
		const meta = getTaskMeta(task.id);
		try {
			const res = await runAdminJobTask(task.id, { scope: 'missing' });
			toast.show(
				res.queued ? meta.queuedMissingToast : meta.alreadyQueuedMissingToast,
			);
			await loadOverview(true);
		} catch (err: unknown) {
			handleApiError(err, 'タスクの実行開始に失敗しました');
		} finally {
			busyTaskAction = null;
		}
	}

	async function confirmRegenerateAll() {
		if (!regenerateTaskTarget || busyTaskAction !== null) return;
		const task = regenerateTaskTarget;
		const meta = getTaskMeta(task.id);
		busyTaskAction = `${task.id}:all`;
		try {
			const res = await runAdminJobTask(task.id, { scope: 'all' });
			regenerateDialogOpen = false;
			regenerateTaskTarget = null;
			toast.show(res.queued ? meta.queuedAllToast : meta.alreadyQueuedAllToast);
			await loadOverview(true);
		} catch (err: unknown) {
			handleApiError(err, '再生成の登録に失敗しました');
		} finally {
			busyTaskAction = null;
		}
	}

	async function handleTogglePause(task: AdminJobTaskResponse) {
		if (busyTaskAction !== null) return;
		busyTaskAction = `${task.id}:pause`;
		try {
			if (task.paused) {
				await resumeAdminJobTask(task.id);
				toast.show(`${getTaskMeta(task.id).title}を再開しました`);
			} else {
				await pauseAdminJobTask(task.id);
				toast.show(`${getTaskMeta(task.id).title}を一時停止しました`);
			}
			await loadOverview(true);
		} catch (err: unknown) {
			handleApiError(err, 'タスク状態の切り替えに失敗しました');
		} finally {
			busyTaskAction = null;
		}
	}

	async function confirmCancelWaiting() {
		if (!cancelTaskTarget || busyTaskAction !== null) return;
		const task = cancelTaskTarget;
		busyTaskAction = `${task.id}:cancel`;
		try {
			const res = await cancelWaitingAdminJobTask(task.id);
			cancelDialogOpen = false;
			cancelTaskTarget = null;
			toast.show(`${res.cancelled_count} 件の待機中ジョブをキャンセルしました`);
			await loadOverview(true);
		} catch (err: unknown) {
			handleApiError(err, '待機中ジョブのキャンセルに失敗しました');
		} finally {
			busyTaskAction = null;
		}
	}

	async function handleRetryAllFailed() {
		if (busyFailedAction || failedJobs.length === 0) return;
		busyFailedAction = true;
		try {
			const taskIds = Array.from(new Set(failedJobs.map((j) => j.task_id)));
			let total = 0;
			for (const taskId of taskIds) {
				const res = await retryFailedAdminJobTask(taskId);
				total += res.retried_count;
			}
			toast.show(`${total} 件の失敗ジョブを再試行キューに戻しました`);
			await loadOverview(true);
		} catch (err: unknown) {
			handleApiError(err, '失敗ジョブの一括再試行に失敗しました');
		} finally {
			busyFailedAction = false;
		}
	}

	async function confirmClearAllFailed() {
		if (busyFailedAction || failedJobs.length === 0) return;
		busyFailedAction = true;
		try {
			const taskIds = Array.from(new Set(failedJobs.map((j) => j.task_id)));
			let total = 0;
			for (const taskId of taskIds) {
				const res = await clearFailedAdminJobTask(taskId);
				total += res.deleted_count;
			}
			clearFailedDialogOpen = false;
			toast.show(`${total} 件の失敗ジョブを削除しました`);
			await loadOverview(true);
		} catch (err: unknown) {
			handleApiError(err, '失敗ジョブの一括削除に失敗しました');
		} finally {
			busyFailedAction = false;
		}
	}

	async function handleRetrySingle(job: AdminFailedJobResponse) {
		if (actingJobId !== null) return;
		actingJobId = job.id;
		try {
			await retryAdminFailedJob(job.id);
			if (errorDetailJob?.id === job.id) {
				errorDetailDialogOpen = false;
				errorDetailJob = null;
			}
			toast.show(
				`${getFailedJobLabel(job).primary} を再試行キューに戻しました`,
			);
			await loadOverview(true);
		} catch (err: unknown) {
			handleApiError(err, 'ジョブの再試行に失敗しました');
		} finally {
			actingJobId = null;
		}
	}

	async function handleDeleteSingle(job: AdminFailedJobResponse) {
		if (actingJobId !== null) return;
		actingJobId = job.id;
		try {
			await deleteAdminFailedJob(job.id);
			if (errorDetailJob?.id === job.id) {
				errorDetailDialogOpen = false;
				errorDetailJob = null;
			}
			toast.show('失敗ジョブを削除しました');
			await loadOverview(true);
		} catch (err: unknown) {
			handleApiError(err, '失敗ジョブの削除に失敗しました');
		} finally {
			actingJobId = null;
		}
	}
</script>

<div class="jobs-page">
	<p class="page-description">
		画像の変換や自動タグ付け、類似検索インデックスの最適化などのバックグラウンド処理を確認・操作します。
	</p>

	{#if initialLoading}
		<div class="jobs-loading">
			<LoadingIndicator contained aria-label="ジョブ状況を読み込み中" />
		</div>
	{:else if errorMessage}
		<div class="jobs-error-row" role="alert">
			<p class="jobs-error">{errorMessage}</p>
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
		<section aria-labelledby="tasks-heading" class="jobs-section">
			<h2 id="tasks-heading" class="section-subheader">タスク</h2>

			<div class="task-grid">
				{#each tasks as task (task.id)}
					<AdminJobTaskCard
						{task}
						vectorIndex={task.id === 'vector_index_maintenance'
							? vectorIndex
							: undefined}
						{busyTaskAction}
						onRunMissing={handleRunMissing}
						onRequestRegenerate={(target) => {
							regenerateTaskTarget = target;
							regenerateDialogOpen = true;
						}}
						onTogglePause={handleTogglePause}
						onRequestCancelWaiting={(target) => {
							cancelTaskTarget = target;
							cancelDialogOpen = true;
						}}
					/>
				{/each}
			</div>
		</section>

		<AdminFailedJobsList
			{failedJobs}
			{busyFailedAction}
			{actingJobId}
			onRetryAll={handleRetryAllFailed}
			onRequestClearAll={() => {
				clearFailedDialogOpen = true;
			}}
			onSelectErrorDetail={(job) => {
				errorDetailJob = job;
				errorDetailDialogOpen = true;
			}}
			onRetrySingle={handleRetrySingle}
			onDeleteSingle={handleDeleteSingle}
		/>
	{/if}
</div>

<AdminJobDialogs
	bind:regenerateDialogOpen
	{regenerateTaskTarget}
	bind:cancelDialogOpen
	{cancelTaskTarget}
	bind:clearFailedDialogOpen
	bind:errorDetailDialogOpen
	{errorDetailJob}
	failedJobsCount={failedJobs.length}
	{busyTaskAction}
	{busyFailedAction}
	{actingJobId}
	onConfirmRegenerateAll={confirmRegenerateAll}
	onConfirmCancelWaiting={confirmCancelWaiting}
	onConfirmClearAllFailed={confirmClearAllFailed}
	onRetrySingle={handleRetrySingle}
	onDeleteSingle={handleDeleteSingle}
/>

<style>
	.jobs-page {
		max-width: 780px;
		display: flex;
		flex-direction: column;
		gap: 1.25rem;
	}

	.page-description {
		margin: 0;
		padding-inline: 0.25rem;
		font-size: 0.875rem;
		line-height: 1.43;
		color: var(--np-color-on-surface-variant);
	}

	.jobs-loading {
		display: flex;
		justify-content: center;
		padding: 2.5rem;
	}

	.jobs-error-row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 1rem;
		padding: 1rem;
	}

	.jobs-error {
		margin: 0;
		color: var(--np-color-error);
		font-size: 0.875rem;
	}

	.jobs-section {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}

	.section-subheader {
		margin: 0;
		padding: 0.25rem 0.25rem 0;
		font-size: 0.875rem;
		line-height: 1.25rem;
		font-weight: 500;
		letter-spacing: 0.006rem;
		color: var(--np-color-primary);
	}

	.task-grid {
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
	}
</style>
