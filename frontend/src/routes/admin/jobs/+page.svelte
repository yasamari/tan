<script lang="ts">
	import {
		Button,
		Card,
		CircularProgress,
		Dialog,
		Divider,
		IconButton,
		LinearProgress,
		List,
		ListItem,
	} from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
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
	import { toast } from '#lib/ui/toast.svelte.ts';
	import { goto } from '$app/navigation';

	interface TaskMeta {
		title: string;
		description: string;
		icon: string;
	}

	const taskMetadata: Record<string, TaskMeta> = {
		image_variants: {
			title: 'サムネイル・プレビュー生成',
			description:
				'アップロード済み画像から一覧用サムネイルと詳細プレビュー画像を生成します。',
			icon: 'auto_fix_high',
		},
	};

	function getTaskMeta(taskId: string): TaskMeta {
		return (
			taskMetadata[taskId] ?? {
				title: taskId,
				description: '',
				icon: 'work_history',
			}
		);
	}

	interface TaskStatusBadge {
		label: string;
		icon: string;
		tone: 'paused' | 'active' | 'waiting' | 'error' | 'idle';
	}

	function getTaskStatusBadge(task: AdminJobTaskResponse): TaskStatusBadge {
		if (task.paused) {
			return { label: '一時停止中', icon: 'pause_circle', tone: 'paused' };
		}
		if (task.active_count > 0) {
			return { label: '処理中', icon: 'sync', tone: 'active' };
		}
		if (task.waiting_count > 0) {
			return { label: '待機中', icon: 'schedule', tone: 'waiting' };
		}
		if (task.failed_count > 0) {
			return { label: 'エラーあり', icon: 'error', tone: 'error' };
		}
		return { label: 'アイドル', icon: 'check_circle', tone: 'idle' };
	}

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

	function formatDate(iso: string): string {
		try {
			return new Intl.DateTimeFormat('ja-JP', {
				dateStyle: 'short',
				timeStyle: 'short',
			}).format(new Date(iso));
		} catch {
			return iso;
		}
	}

	async function handleRunMissing(task: AdminJobTaskResponse) {
		if (busyTaskAction !== null) return;
		busyTaskAction = `${task.id}:missing`;
		try {
			const res = await runAdminJobTask(task.id, { scope: 'missing' });
			if (res.enqueued_count === 0) {
				toast.show('未生成の対象はありません');
			} else {
				toast.show(`${res.enqueued_count} 件の処理を登録しました`);
			}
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
		busyTaskAction = `${task.id}:all`;
		try {
			const res = await runAdminJobTask(task.id, { scope: 'all' });
			regenerateDialogOpen = false;
			regenerateTaskTarget = null;
			if (res.enqueued_count === 0) {
				toast.show('再生成の対象画像はありません');
			} else {
				toast.show(`${res.enqueued_count} 件の再生成を登録しました`);
			}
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
			toast.show(`${job.target || 'ジョブ'} を再試行キューに戻しました`);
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
		画像変換などのバックグラウンドタスクの実行状況を確認・操作します。
	</p>

	{#if initialLoading}
		<div class="jobs-loading">
			<CircularProgress indeterminate aria-label="ジョブ状況を読み込み中" />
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
					{@const meta = getTaskMeta(task.id)}
					{@const badge = getTaskStatusBadge(task)}
					<Card variant="filled" type="text" class="task-card">
						<div class="task-header">
							<span class="task-icon">
								<Icon>{meta.icon}</Icon>
							</span>

							<div class="task-header-text">
								<h3 class="task-title">{meta.title}</h3>
								{#if meta.description}
									<p class="task-description">{meta.description}</p>
								{/if}
							</div>

							<span class={['status-pill', `status-pill-${badge.tone}`]}>
								<span
									class={badge.tone === 'active'
										? 'status-icon-spin'
										: 'status-icon'}
								>
									<Icon>{badge.icon}</Icon>
								</span>
								<span>{badge.label}</span>
							</span>
						</div>

						{#if task.active_count > 0}
							<div class="task-progress">
								<LinearProgress
									indeterminate
									wavy
									aria-label="{meta.title} 処理中"
								/>
							</div>
						{/if}

						<div class="task-metrics-grid">
							<div
								class={[
									'metric-tile',
									task.active_count > 0 && 'metric-tile-active',
								]}
							>
								<div class="metric-label-row">
									<Icon>sync</Icon>
									<span>処理中</span>
								</div>
								<span class="metric-value">{task.active_count}</span>
							</div>

							<div
								class={[
									'metric-tile',
									task.waiting_count > 0 && 'metric-tile-waiting',
								]}
							>
								<div class="metric-label-row">
									<Icon>schedule</Icon>
									<span>待機中</span>
								</div>
								<span class="metric-value">{task.waiting_count}</span>
							</div>

							<div
								class={[
									'metric-tile',
									task.failed_count > 0 && 'metric-tile-error',
								]}
							>
								<div class="metric-label-row">
									<Icon>error_outline</Icon>
									<span>失敗</span>
								</div>
								<span class="metric-value">{task.failed_count}</span>
							</div>
						</div>

						<Divider />

						<div class="task-actions">
							<div class="task-actions-primary">
								<Button
									variant="tonal"
									size="s"
									type="button"
									loading={busyTaskAction === `${task.id}:missing`}
									disabled={busyTaskAction !== null}
									onclick={() => handleRunMissing(task)}
								>
									{#snippet start()}
										<Icon>play_arrow</Icon>
									{/snippet}
									未生成を実行
								</Button>

								<Button
									variant="outlined"
									size="s"
									type="button"
									disabled={busyTaskAction !== null}
									onclick={() => {
										regenerateTaskTarget = task;
										regenerateDialogOpen = true;
									}}
								>
									{#snippet start()}
										<Icon>restart_alt</Icon>
									{/snippet}
									すべて再生成
								</Button>
							</div>

							<div class="task-actions-secondary">
								<Button
									variant="text"
									size="s"
									type="button"
									loading={busyTaskAction === `${task.id}:pause`}
									disabled={busyTaskAction !== null}
									onclick={() => handleTogglePause(task)}
								>
									{#snippet start()}
										<Icon>{task.paused ? 'play_arrow' : 'pause'}</Icon>
									{/snippet}
									{task.paused ? '再開' : '一時停止'}
								</Button>

								{#if task.waiting_count > 0}
									<Button
										variant="text"
										size="s"
										type="button"
										disabled={busyTaskAction !== null}
										onclick={() => {
											cancelTaskTarget = task;
											cancelDialogOpen = true;
										}}
									>
										{#snippet start()}
											<Icon>cancel</Icon>
										{/snippet}
										待機中をキャンセル
									</Button>
								{/if}
							</div>
						</div>
					</Card>
				{/each}
			</div>
		</section>

		<section aria-labelledby="failed-jobs-heading" class="jobs-section">
			<div class="failed-header">
				<h2 id="failed-jobs-heading" class="section-subheader">
					失敗したジョブ
					{#if failedJobs.length > 0}
						({failedJobs.length})
					{/if}
				</h2>

				{#if failedJobs.length > 0}
					<div class="failed-bulk-actions">
						<Button
							variant="tonal"
							size="xs"
							type="button"
							loading={busyFailedAction}
							disabled={actingJobId !== null}
							onclick={handleRetryAllFailed}
						>
							すべて再試行
						</Button>
						<Button
							variant="text"
							size="xs"
							type="button"
							disabled={busyFailedAction || actingJobId !== null}
							onclick={() => {
								clearFailedDialogOpen = true;
							}}
						>
							すべて削除
						</Button>
					</div>
				{/if}
			</div>

			{#if failedJobs.length === 0}
				<div class="failed-empty-bar">
					<span class="empty-icon">
						<Icon>check_circle</Icon>
					</span>
					<span>失敗したジョブはありません</span>
				</div>
			{:else}
				<div class="failed-list-surface">
					<List>
						{#each failedJobs as job, idx (job.id)}
							{@const meta = getTaskMeta(job.task_id)}
							{#if idx > 0}
								<Divider />
							{/if}
							<ListItem type="text">
								{#snippet start()}
									<span class="tone-error">
										<Icon>error</Icon>
									</span>
								{/snippet}

								<div class="failed-title-row">
									<span class="failed-target">{job.target || meta.title}</span>
									{#if job.target}
										<span class="failed-task-name">{meta.title}</span>
									{/if}
								</div>

								{#snippet supportingText()}
									<p class="failed-error-msg">{job.error || '不明なエラー'}</p>
									<span class="failed-meta">
										{formatDate(job.failed_at)}（試行 {job.attempts} /
										{job.max_attempts}）
									</span>
								{/snippet}

								{#snippet end()}
									<div class="failed-row-actions">
										<IconButton
											type="button"
											size="s"
											aria-label="エラー詳細を表示"
											onclick={() => {
												errorDetailJob = job;
												errorDetailDialogOpen = true;
											}}
										>
											<Icon>info</Icon>
										</IconButton>

										<IconButton
											type="button"
											size="s"
											aria-label="再試行"
											disabled={actingJobId === job.id || busyFailedAction}
											onclick={() => handleRetrySingle(job)}
										>
											<Icon>replay</Icon>
										</IconButton>

										<IconButton
											type="button"
											size="s"
											aria-label="削除"
											disabled={actingJobId === job.id || busyFailedAction}
											onclick={() => handleDeleteSingle(job)}
										>
											<Icon>delete</Icon>
										</IconButton>
									</div>
								{/snippet}
							</ListItem>
						{/each}
					</List>
				</div>
			{/if}
		</section>
	{/if}
</div>

<Dialog
	bind:open={regenerateDialogOpen}
	headline="すべての画像を再生成しますか？"
	supportingText="ライブラリ内のすべてのアップロード済み画像に対して、サムネイルとプレビューを再生成するジョブを登録します。"
>
	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={busyTaskAction !== null}
			onclick={() => {
				regenerateDialogOpen = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={regenerateTaskTarget !== null &&
				busyTaskAction === `${regenerateTaskTarget.id}:all`}
			onclick={confirmRegenerateAll}
		>
			すべて再生成
		</Button>
	{/snippet}
</Dialog>

<Dialog
	bind:open={cancelDialogOpen}
	headline="待機中のジョブをキャンセルしますか？"
	supportingText={cancelTaskTarget
		? `${getTaskMeta(cancelTaskTarget.id).title}の待機中ジョブ（${cancelTaskTarget.waiting_count} 件）をすべてキャンセルします。`
		: undefined}
>
	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={busyTaskAction !== null}
			onclick={() => {
				cancelDialogOpen = false;
			}}
		>
			戻る
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={cancelTaskTarget !== null &&
				busyTaskAction === `${cancelTaskTarget.id}:cancel`}
			onclick={confirmCancelWaiting}
		>
			キャンセルする
		</Button>
	{/snippet}
</Dialog>

<Dialog
	bind:open={clearFailedDialogOpen}
	headline="失敗したジョブをすべて削除しますか？"
	supportingText={`失敗一覧に表示されている ${failedJobs.length} 件のジョブ記録を削除します。この操作は取り消せません。`}
>
	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={busyFailedAction}
			onclick={() => {
				clearFailedDialogOpen = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={busyFailedAction}
			onclick={confirmClearAllFailed}
		>
			削除する
		</Button>
	{/snippet}
</Dialog>

<Dialog
	bind:open={errorDetailDialogOpen}
	headline={errorDetailJob
		? errorDetailJob.target || getTaskMeta(errorDetailJob.task_id).title
		: 'エラー詳細'}
	supportingText={errorDetailJob
		? `${getTaskMeta(errorDetailJob.task_id).title}・${formatDate(errorDetailJob.failed_at)}`
		: undefined}
>
	{#if errorDetailJob}
		<div class="detail-body">
			<p class="detail-attempts">
				試行回数: {errorDetailJob.attempts} / {errorDetailJob.max_attempts}
			</p>
			<div class="detail-error-box">
				<p class="detail-error-text">
					{errorDetailJob.error || '不明なエラー'}
				</p>
			</div>
			{#if errorDetailJob.trace}
				<pre class="detail-trace">{errorDetailJob.trace}</pre>
			{/if}
		</div>
	{/if}

	{#snippet actions()}
		{#if errorDetailJob}
			<Button
				variant="text"
				type="button"
				disabled={actingJobId === errorDetailJob.id}
				onclick={() => errorDetailJob && handleRetrySingle(errorDetailJob)}
			>
				再試行
			</Button>
			<Button
				variant="text"
				type="button"
				disabled={actingJobId === errorDetailJob.id}
				onclick={() => errorDetailJob && handleDeleteSingle(errorDetailJob)}
			>
				削除
			</Button>
		{/if}
		<Button
			variant="filled"
			type="button"
			onclick={() => {
				errorDetailDialogOpen = false;
			}}
		>
			閉じる
		</Button>
	{/snippet}
</Dialog>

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

	:global(.task-card) {
		display: flex;
		width: 100%;
		min-width: 0;
		--np-filled-card-container-color: var(--np-color-surface-container-low);
		--np-filled-card-container-shape: var(--np-shape-corner-large);
	}

	.task-header {
		display: flex;
		align-items: flex-start;
		gap: 0.75rem;
	}

	.task-icon {
		flex: none;
		display: inline-flex;
		padding-top: 0.125rem;
		color: var(--np-color-on-surface-variant);
	}

	.task-header-text {
		flex: 1;
		min-width: 0;
		display: flex;
		flex-direction: column;
		gap: 0.125rem;
	}

	.task-title {
		margin: 0;
		font-size: 1rem;
		line-height: 1.5rem;
		font-weight: 500;
		color: var(--np-color-on-surface);
	}

	.task-description {
		margin: 0;
		font-size: 0.8125rem;
		line-height: 1.38;
		color: var(--np-color-on-surface-variant);
	}

	.status-pill {
		flex: none;
		display: inline-flex;
		align-items: center;
		gap: 0.375rem;
		padding: 0.25rem 0.625rem;
		border-radius: var(--np-shape-corner-full);
		font-size: 0.75rem;
		line-height: 1rem;
		font-weight: 500;
		--np-icon-size: 1rem;
	}

	.status-icon,
	.status-icon-spin {
		display: inline-flex;
	}

	@media (prefers-reduced-motion: no-preference) {
		.status-icon-spin {
			animation: status-spin 2.4s linear infinite;
		}
	}

	@keyframes status-spin {
		from {
			transform: rotate(360deg);
		}
		to {
			transform: rotate(0deg);
		}
	}

	.status-pill-idle {
		background-color: var(--np-color-surface-container-high);
		color: var(--np-color-on-surface-variant);
	}

	.status-pill-active {
		background-color: var(--np-color-primary-container);
		color: var(--np-color-on-primary-container);
	}

	.status-pill-waiting {
		background-color: var(--np-color-secondary-container);
		color: var(--np-color-on-secondary-container);
	}

	.status-pill-paused {
		background-color: var(--np-color-surface-container-highest);
		color: var(--np-color-on-surface-variant);
	}

	.status-pill-error {
		background-color: var(--np-color-error-container);
		color: var(--np-color-on-error-container);
	}

	.task-progress {
		margin-top: 0.25rem;
	}

	.task-metrics-grid {
		display: grid;
		grid-template-columns: repeat(3, minmax(0, 1fr));
		gap: 0.5rem;
		margin-top: 0.25rem;
		margin-bottom: 0.25rem;
	}

	.metric-tile {
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
		padding: 0.625rem 0.75rem;
		border-radius: var(--np-shape-corner-medium);
		background-color: var(--np-color-surface-container);
		color: var(--np-color-on-surface-variant);
	}

	.metric-tile-active {
		background-color: var(--np-color-primary-container);
		color: var(--np-color-on-primary-container);
	}

	.metric-tile-waiting {
		background-color: var(--np-color-secondary-container);
		color: var(--np-color-on-secondary-container);
	}

	.metric-tile-error {
		background-color: var(--np-color-error-container);
		color: var(--np-color-on-error-container);
	}

	.metric-label-row {
		display: inline-flex;
		align-items: center;
		gap: 0.375rem;
		font-size: 0.75rem;
		line-height: 1rem;
		font-weight: 500;
		--np-icon-size: 1rem;
	}

	.metric-value {
		font-size: 1.375rem;
		line-height: 1.75rem;
		font-weight: 600;
		font-variant-numeric: tabular-nums;
		color: inherit;
	}

	.task-actions {
		margin-top: 0.25rem;
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
	}

	.task-actions-primary,
	.task-actions-secondary {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.5rem;
	}

	.failed-header {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
	}

	.failed-bulk-actions {
		display: flex;
		align-items: center;
		gap: 0.25rem;
	}

	.failed-empty-bar {
		display: flex;
		align-items: center;
		gap: 0.625rem;
		padding: 0.875rem 1rem;
		border-radius: var(--np-shape-corner-large);
		background-color: var(--np-color-surface-container-low);
		color: var(--np-color-on-surface-variant);
		font-size: 0.875rem;
	}

	.empty-icon {
		display: inline-flex;
		color: var(--np-color-primary);
		--np-icon-size: 1.25rem;
	}

	.failed-list-surface {
		border-radius: var(--np-shape-corner-large);
		background-color: var(--np-color-surface-container-low);
		overflow: hidden;
	}

	.tone-error {
		display: inline-flex;
		color: var(--np-color-error);
	}

	.failed-title-row {
		display: flex;
		align-items: baseline;
		flex-wrap: wrap;
		gap: 0.5rem;
	}

	.failed-target {
		font-weight: 500;
		word-break: break-word;
	}

	.failed-task-name {
		font-size: 0.75rem;
		color: var(--np-color-on-surface-variant);
	}

	.failed-error-msg {
		margin: 0;
		font-size: 0.8125rem;
		color: var(--np-color-error);
		word-break: break-word;
	}

	.failed-meta {
		font-size: 0.75rem;
		color: var(--np-color-on-surface-variant);
	}

	.failed-row-actions {
		display: flex;
		align-items: center;
		gap: 0.125rem;
	}

	.detail-body {
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
		min-width: min(460px, 78vw);
		max-height: 55dvh;
		overflow-y: auto;
	}

	.detail-attempts {
		margin: 0;
		font-size: 0.8125rem;
		color: var(--np-color-on-surface-variant);
	}

	.detail-error-box {
		padding: 0.75rem 1rem;
		border-radius: var(--np-shape-corner-small);
		background-color: var(--np-color-error-container);
		color: var(--np-color-on-error-container);
	}

	.detail-error-text {
		margin: 0;
		font-size: 0.875rem;
		line-height: 1.43;
		word-break: break-word;
	}

	.detail-trace {
		margin: 0;
		padding: 0.75rem;
		border-radius: var(--np-shape-corner-small);
		background-color: var(--np-color-surface-container-highest);
		color: var(--np-color-on-surface);
		font-size: 0.75rem;
		line-height: 1.45;
		overflow-x: auto;
		white-space: pre-wrap;
		word-break: break-word;
	}

	@media (max-width: 520px) {
		.task-header {
			flex-wrap: wrap;
		}
	}
</style>
