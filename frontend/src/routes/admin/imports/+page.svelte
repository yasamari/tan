<script lang="ts">
	import {
		Button,
		Card,
		Dialog,
		Divider,
		IconButton,
		List,
		ListItem,
		LoadingIndicator,
		SegmentedButton,
		Select,
		Switch,
		TextField,
	} from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import type { SelectOption } from 'noph-ui/types';
	import { onMount } from 'svelte';
	import { slide } from 'svelte/transition';
	import { ApiError } from '#lib/api/custom-fetch.ts';
	import {
		cancelImportRun,
		createImportSource,
		deleteImportCredential,
		deleteImportSource,
		getImportRunLog,
		listImportCredentials,
		listImportRuns,
		listImportSources,
		resumeImportRun,
		runImportSource,
		updateImportSource,
		upsertImportCredential,
	} from '#lib/api/generated/endpoints.ts';
	import type {
		ImportCredentialResponse,
		ImportRunResponse,
		ImportSourceResponse,
	} from '#lib/api/generated/model/index.ts';
	import { formatDateTime } from '#lib/api/media-url.ts';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import EmptyState from '#lib/components/EmptyState.svelte';
	import {
		findSiteGuide,
		SITE_CREDENTIAL_GUIDES,
		type SiteCredentialGuide,
	} from '#lib/imports/site-guides.ts';
	import { toast } from '#lib/ui/toast.svelte.ts';
	import { goto } from '$app/navigation';

	type RealClsChoice = 'default' | 'on' | 'off';

	const realClsOptions = [
		{ value: 'default', label: '既定' },
		{ value: 'on', label: 'オン' },
		{ value: 'off', label: 'オフ' },
	];

	const INTERVAL_PRESETS = [30, 60, 360, 1440] as const;
	const intervalPresetOptions = [
		{ value: '30', label: '30分' },
		{ value: '60', label: '1時間' },
		{ value: '360', label: '6時間' },
		{ value: '1440', label: '1日' },
		{ value: 'custom', label: 'カスタム' },
	];

	const MAX_ITEMS_PRESETS = [0, 50, 100, 500] as const;
	const maxItemsPresetOptions = [
		{ value: '0', label: '無制限' },
		{ value: '50', label: '50件' },
		{ value: '100', label: '100件' },
		{ value: '500', label: '500件' },
		{ value: 'custom', label: 'カスタム' },
	];

	const ABORT_SKIPS_PRESETS = [0, 3, 5, 10] as const;
	const abortSkipsPresetOptions = [
		{ value: '0', label: 'オフ' },
		{ value: '3', label: '3件' },
		{ value: '5', label: '5件' },
		{ value: '10', label: '10件' },
		{ value: 'custom', label: 'カスタム' },
	];

	function detectNumericPreset(
		value: number,
		presets: readonly number[],
	): string {
		return presets.includes(value) ? String(value) : 'custom';
	}

	function formatIntervalJa(minutes: number): string {
		if (minutes % 1440 === 0) return `${minutes / 1440}日ごと`;
		if (minutes % 60 === 0) return `${minutes / 60}時間ごと`;
		return `${minutes}分ごと`;
	}

	let sources = $state<ImportSourceResponse[]>([]);
	let runs = $state<ImportRunResponse[]>([]);
	let credentials = $state<ImportCredentialResponse[]>([]);
	let loading = $state(true);
	let loadError = $state('');

	// Periodic source editor state
	let editorOpen = $state(false);
	let editorAdvancedOpen = $state(false);
	let editingId = $state<string | null>(null);
	let formName = $state('');
	let formUrl = $state('');
	let formEnabled = $state(true);
	let formIntervalPreset = $state('60');
	let formIntervalCustom = $state('60');
	let formAbortSkipsPreset = $state('5');
	let formAbortSkipsCustom = $state('5');
	let formMaxItemsPreset = $state('0');
	let formMaxItemsCustom = $state('0');
	let formCookieProfile = $state('');
	let formRealCls = $state<RealClsChoice>('default');
	let formError = $state('');
	let saving = $state(false);

	// Run log viewer dialog state
	type LogFilterMode = 'all' | 'issues';
	const logFilterOptions = [
		{ value: 'all', label: 'すべて' },
		{ value: 'issues', label: '警告・エラー' },
	];
	const MAX_DISPLAY_LOG_CHARS = 512 * 1024;
	let logDialogOpen = $state(false);
	let logRun = $state<ImportRunResponse | null>(null);
	let logStatus = $state('');
	let logContent = $state('');
	let logNextOffset = $state(0);
	let logTotalBytes = $state(0);
	let logTruncated = $state(false);
	let logHasMore = $state(false);
	let logExists = $state(false);
	let logLoading = $state(false);
	let logError = $state('');
	let logAutoScroll = $state(true);
	let logWrap = $state(false);
	let logFilter = $state<LogFilterMode>('all');
	let logPreEl = $state<HTMLDivElement | null>(null);
	let logRequestSeq = 0;
	let resumingRunId = $state<string | null>(null);

	const currentLogRun = $derived(
		logRun ? (runs.find((r) => r.id === logRun?.id) ?? logRun) : null,
	);

	type ParsedLogLine = {
		raw: string;
		kind: 'stderr' | 'system' | 'skip' | 'stdout';
	};

	const parsedLogLines = $derived.by<ParsedLogLine[]>(() => {
		if (!logContent) return [];
		const rawLines = logContent.split('\n');
		if (rawLines.length > 0 && rawLines[rawLines.length - 1] === '') {
			rawLines.pop();
		}
		return rawLines.map((line) => {
			if (line.includes(' [stderr] ')) {
				return { raw: line, kind: 'stderr' };
			}
			if (line.includes(' [system] ')) {
				return { raw: line, kind: 'system' };
			}
			if (line.includes(' [stdout] # ')) {
				return { raw: line, kind: 'skip' };
			}
			return { raw: line, kind: 'stdout' };
		});
	});

	const visibleLogLines = $derived.by<ParsedLogLine[]>(() => {
		if (logFilter === 'all') return parsedLogLines;
		return parsedLogLines.filter(
			(l) => l.kind === 'stderr' || l.kind === 'system',
		);
	});

	// Site credential modal state
	let credDialogOpen = $state(false);
	let credGuide = $state<SiteCredentialGuide | null>(null);
	let credExisting = $state<ImportCredentialResponse | null>(null);
	let credIsCustom = $state(false);
	let credName = $state('');
	let credSite = $state('');
	let credCookieText = $state('');
	let credClearCookie = $state(false);
	let credOptionValues = $state<Record<string, string>>({});
	let credCustomRows = $state<Array<{ key: string; value: string }>>([]);
	let credError = $state('');
	let savingCred = $state(false);
	let cookieFileInput: HTMLInputElement | null = $state(null);

	let deleteCredTarget = $state<ImportCredentialResponse | null>(null);
	let deleteCredDialogOpen = $state(false);
	let deletingCred = $state(false);

	let deleteTarget = $state<ImportSourceResponse | null>(null);
	let deleteDialogOpen = $state(false);
	let deleting = $state(false);
	let runningId = $state<string | null>(null);
	let cancellingRunId = $state<string | null>(null);

	let cookieProfileOptions = $derived.by<SelectOption[]>(() => {
		const names = new Set<string>();
		for (const c of credentials) {
			names.add(c.name);
		}
		if (formCookieProfile) names.add(formCookieProfile);
		return [
			{ value: '', label: '自動（URL のサイト設定を使用）' },
			...Array.from(names)
				.sort()
				.map((name) => ({ value: name, label: name })),
		];
	});

	let credentialByName = $derived.by(() => {
		const map = new Map<string, ImportCredentialResponse>();
		for (const c of credentials) {
			map.set(c.name, c);
		}
		return map;
	});

	let customCredentials = $derived.by(() => {
		const guideSites = new Set(SITE_CREDENTIAL_GUIDES.map((g) => g.site));
		return credentials.filter((c) => !guideSites.has(c.name));
	});

	function handleError(err: unknown, fallback: string): string {
		if (err instanceof ApiError) {
			if (err.status === 401) {
				auth.clearSession();
				void goto('/login', { replaceState: true });
				return '';
			}
			return err.detail || fallback;
		}
		return fallback;
	}

	async function loadAll(silent = false) {
		if (!silent) {
			loading = true;
			loadError = '';
		}
		try {
			const [srcRes, runsRes, credRes] = await Promise.all([
				listImportSources(),
				listImportRuns({ limit: 30 }),
				listImportCredentials(),
			]);
			sources = srcRes.items;
			runs = runsRes.items;
			credentials = credRes.items;
		} catch (err: unknown) {
			const msg = handleError(err, 'インポート情報の読み込みに失敗しました');
			if (!silent && msg) loadError = msg;
		} finally {
			loading = false;
		}
	}

	onMount(() => {
		void loadAll();
	});

	// --- Credential dialog helpers ---
	function openGuideCredentialDialog(guide: SiteCredentialGuide) {
		const existing = credentialByName.get(guide.site) ?? null;
		credGuide = guide;
		credExisting = existing;
		credIsCustom = false;
		credName = guide.site;
		credSite = guide.site;
		credCookieText = '';
		credClearCookie = false;
		const nextOpts: Record<string, string> = {};
		for (const f of guide.options) {
			nextOpts[f.key] = '';
		}
		credOptionValues = nextOpts;
		credCustomRows = [];
		credError = '';
		credDialogOpen = true;
	}

	function openCustomCredentialDialog(existing?: ImportCredentialResponse) {
		const matchedGuide = existing ? findSiteGuide(existing.site) ?? null : null;
		credGuide = matchedGuide;
		credExisting = existing ?? null;
		credIsCustom = true;
		credName = existing?.name ?? '';
		credSite = existing?.site ?? '';
		credCookieText = '';
		credClearCookie = false;
		credOptionValues = {};
		if (existing && existing.option_keys.length > 0) {
			credCustomRows = existing.option_keys.map((k) => ({ key: k, value: '' }));
		} else {
			credCustomRows = [{ key: '', value: '' }];
		}
		credError = '';
		credDialogOpen = true;
	}

	async function handleCookieFileSelect(event: Event) {
		const input = event.currentTarget as HTMLInputElement;
		const file = input.files?.[0];
		if (!file) return;
		try {
			credCookieText = await file.text();
			credClearCookie = false;
		} catch {
			credError = 'Cookie ファイルの読み込みに失敗しました';
		} finally {
			input.value = '';
		}
	}

	async function saveCredential() {
		if (savingCred) return;
		credError = '';

		const site = credSite.trim().toLowerCase();
		const name = credName.trim() || site;
		if (!name || !site) {
			credError = 'サイトキーを入力してください';
			return;
		}

		const options: Record<string, string> = {};
		let hasOptionInput = false;
		if (!credIsCustom && credGuide) {
			for (const field of credGuide.options) {
				const v = (credOptionValues[field.key] ?? '').trim();
				if (v) {
					options[field.key] = v;
					hasOptionInput = true;
				}
			}
		} else {
			for (const row of credCustomRows) {
				const k = row.key.trim();
				const v = row.value.trim();
				if (k && v) {
					options[k] = v;
					hasOptionInput = true;
				}
			}
		}

		const cookieTrimmed = credCookieText.trim();
		if (!credExisting && !cookieTrimmed && !hasOptionInput) {
			credError = 'Cookie または認証キーを入力してください';
			return;
		}

		savingCred = true;
		try {
			await upsertImportCredential({
				name,
				site,
				cookie: cookieTrimmed ? cookieTrimmed : null,
				clear_cookie: credClearCookie,
				options: hasOptionInput ? options : undefined,
			});
			toast.show(`「${credGuide && !credIsCustom ? credGuide.label : name}」の認証情報を保存しました`);
			credDialogOpen = false;
			await loadAll(true);
		} catch (err: unknown) {
			credError = handleError(err, '認証情報の保存に失敗しました');
		} finally {
			savingCred = false;
		}
	}

	async function confirmDeleteCredential() {
		if (!deleteCredTarget || deletingCred) return;
		deletingCred = true;
		try {
			await deleteImportCredential(deleteCredTarget.id);
			toast.show(`「${deleteCredTarget.name}」の認証情報を削除しました`);
			deleteCredDialogOpen = false;
			deleteCredTarget = null;
			await loadAll(true);
		} catch (err: unknown) {
			const msg = handleError(err, '認証情報の削除に失敗しました');
			if (msg) toast.show(msg);
		} finally {
			deletingCred = false;
		}
	}

	// --- Source dialog helpers ---
	function openCreateDialog() {
		editingId = null;
		editorAdvancedOpen = false;
		formName = '';
		formUrl = '';
		formEnabled = true;
		formIntervalPreset = '60';
		formIntervalCustom = '60';
		formAbortSkipsPreset = '5';
		formAbortSkipsCustom = '5';
		formMaxItemsPreset = '0';
		formMaxItemsCustom = '0';
		formCookieProfile = '';
		formRealCls = 'default';
		formError = '';
		editorOpen = true;
	}

	function openEditDialog(src: ImportSourceResponse) {
		editingId = src.id;
		editorAdvancedOpen =
			src.max_items_per_run !== 0 ||
			src.abort_after_skips !== 5 ||
			(src.enable_real_cls !== null && src.enable_real_cls !== undefined);
		formName = src.name;
		formUrl = src.url;
		formEnabled = src.enabled;
		formIntervalPreset = detectNumericPreset(
			src.interval_minutes,
			INTERVAL_PRESETS,
		);
		formIntervalCustom = String(src.interval_minutes);
		formAbortSkipsPreset = detectNumericPreset(
			src.abort_after_skips,
			ABORT_SKIPS_PRESETS,
		);
		formAbortSkipsCustom = String(src.abort_after_skips);
		formMaxItemsPreset = detectNumericPreset(
			src.max_items_per_run,
			MAX_ITEMS_PRESETS,
		);
		formMaxItemsCustom = String(src.max_items_per_run);
		formCookieProfile = src.cookie_profile ?? '';
		formRealCls =
			src.enable_real_cls === null || src.enable_real_cls === undefined
				? 'default'
				: src.enable_real_cls
					? 'on'
					: 'off';
		formError = '';
		editorOpen = true;
	}

	async function saveSource() {
		if (saving) return;
		formError = '';
		const intervalMinutes =
			formIntervalPreset === 'custom'
				? Number(formIntervalCustom.trim())
				: Number(formIntervalPreset);
		const abortAfterSkips =
			formAbortSkipsPreset === 'custom'
				? Number(formAbortSkipsCustom.trim())
				: Number(formAbortSkipsPreset);
		const maxItemsPerRun =
			formMaxItemsPreset === 'custom'
				? Number(formMaxItemsCustom.trim())
				: Number(formMaxItemsPreset);
		if (!formName.trim() || !formUrl.trim()) {
			formError = '名前と URL は必須です';
			return;
		}
		if (!Number.isFinite(intervalMinutes) || intervalMinutes < 5) {
			formError = 'チェック間隔は 5 分以上で入力してください';
			return;
		}
		if (!Number.isFinite(abortAfterSkips) || abortAfterSkips < 0) {
			formError = '重複時の終了件数は 0 以上で入力してください';
			return;
		}
		if (!Number.isFinite(maxItemsPerRun) || maxItemsPerRun < 0) {
			formError = '1回の取得上限は 0 以上で入力してください';
			return;
		}

		saving = true;
		try {
			const payload = {
				name: formName.trim(),
				url: formUrl.trim(),
				enabled: formEnabled,
				interval_minutes: Math.round(intervalMinutes),
				abort_after_skips: Math.round(abortAfterSkips),
				max_items_per_run: Math.round(maxItemsPerRun),
				cookie_profile: formCookieProfile.trim() || null,
				enable_real_cls:
					formRealCls === 'default' ? null : formRealCls === 'on',
			};
			if (editingId) {
				await updateImportSource(editingId, payload);
				toast.show('自動取り込み設定を更新しました');
			} else {
				await createImportSource(payload);
				toast.show('自動取り込みを追加しました');
			}
			editorOpen = false;
			await loadAll(true);
		} catch (err: unknown) {
			formError = handleError(err, '保存に失敗しました');
		} finally {
			saving = false;
		}
	}

	async function handleRunNow(src: ImportSourceResponse, fullBackfill = false) {
		if (runningId) return;
		runningId = src.id;
		try {
			await runImportSource(
				src.id,
				fullBackfill ? { abort_after_skips: 0, max_items: 0 } : {},
			);
			toast.show(
				fullBackfill
					? `「${src.name}」の過去分も含めた全件取得を開始しました`
					: `「${src.name}」の新着確認を開始しました`,
			);
			await loadAll(true);
		} catch (err: unknown) {
			const msg = handleError(err, '取り込みの開始に失敗しました');
			if (msg) toast.show(msg);
		} finally {
			runningId = null;
		}
	}

	function formatLogBytes(bytes: number): string {
		if (bytes < 1024) return `${bytes} B`;
		if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KiB`;
		return `${(bytes / (1024 * 1024)).toFixed(2)} MiB`;
	}

	function scrollLogToBottom() {
		requestAnimationFrame(() => {
			if (logPreEl) {
				logPreEl.scrollTop = logPreEl.scrollHeight;
			}
		});
	}

	function handleLogScroll() {
		if (!logPreEl) return;
		const distFromBottom =
			logPreEl.scrollHeight - logPreEl.scrollTop - logPreEl.clientHeight;
		logAutoScroll = distFromBottom <= 24;
	}

	async function fetchRunLog(mode: 'tail' | 'start' | 'incremental') {
		if (!logRun) return;
		const runId = logRun.id;
		const seq = ++logRequestSeq;
		if (mode !== 'incremental') {
			logLoading = true;
		}
		logError = '';
		try {
			const params =
				mode === 'start'
					? { offset: 0, limit: 262144 }
					: mode === 'incremental'
						? { offset: logNextOffset, limit: 65536 }
						: { limit: 65536 };
			const res = await getImportRunLog(runId, params);
			if (seq !== logRequestSeq || logRun?.id !== runId) return;
			logStatus = res.status;
			logExists = res.exists;
			logTotalBytes = res.total_bytes;
			logNextOffset = res.next_offset;
			logHasMore = res.has_more;
			if (mode === 'incremental') {
				if (res.content) {
					const combined = logContent + res.content;
					if (combined.length > MAX_DISPLAY_LOG_CHARS) {
						logContent = combined.slice(combined.length - MAX_DISPLAY_LOG_CHARS);
						logTruncated = true;
					} else {
						logContent = combined;
					}
					if (logAutoScroll) {
						scrollLogToBottom();
					}
				}
			} else {
				logContent = res.content;
				logTruncated = res.truncated;
				if (mode === 'tail') {
					logAutoScroll = true;
					scrollLogToBottom();
				}
			}
		} catch (err: unknown) {
			if (seq !== logRequestSeq) return;
			const msg = handleError(err, 'ログの取得に失敗しました');
			if (msg) logError = msg;
		} finally {
			if (seq === logRequestSeq) {
				logLoading = false;
			}
		}
	}

	function openLogDialog(run: ImportRunResponse) {
		logRun = run;
		logStatus = run.status;
		logContent = '';
		logNextOffset = 0;
		logTotalBytes = 0;
		logTruncated = false;
		logHasMore = false;
		logExists = false;
		logError = '';
		logAutoScroll = true;
		logDialogOpen = true;
		void fetchRunLog('tail');
	}

	async function copyLogContent() {
		if (!logContent) return;
		try {
			await navigator.clipboard.writeText(logContent);
			toast.show('ログをコピーしました');
		} catch {
			toast.show('クリップボードへのコピーに失敗しました');
		}
	}

	$effect(() => {
		if (
			!logDialogOpen ||
			!logRun ||
			(logStatus !== 'queued' && logStatus !== 'running')
		) {
			return;
		}
		const timer = setInterval(() => {
			void fetchRunLog(logExists ? 'incremental' : 'tail');
		}, 2000);
		return () => clearInterval(timer);
	});

	async function handleCancelRun(run: ImportRunResponse) {
		if (cancellingRunId) return;
		cancellingRunId = run.id;
		try {
			await cancelImportRun(run.id);
			toast.show('取り込みを中断しました（再開カーソルを保存中…）');
			await loadAll(true);
			// Refresh again shortly after gallery-dl finishes handling SIGINT and persists resume_cursor.
			setTimeout(() => {
				void loadAll(true);
			}, 2500);
		} catch (err: unknown) {
			const msg = handleError(err, '取り込みの中断に失敗しました');
			if (msg) toast.show(msg);
		} finally {
			cancellingRunId = null;
		}
	}

	async function handleResumeRun(
		run: ImportRunResponse,
		followInLogDialog = false,
	) {
		if (resumingRunId) return;
		resumingRunId = run.id;
		try {
			const resumed = await resumeImportRun(run.id, {});
			toast.show('中断位置から取り込みを再開しました');
			await loadAll(true);
			if (followInLogDialog) {
				openLogDialog(resumed);
			}
		} catch (err: unknown) {
			const msg = handleError(err, '取り込みの再開に失敗しました');
			if (msg) toast.show(msg);
		} finally {
			resumingRunId = null;
		}
	}

	async function confirmDelete() {
		if (!deleteTarget || deleting) return;
		deleting = true;
		try {
			await deleteImportSource(deleteTarget.id);
			toast.show(`「${deleteTarget.name}」を削除しました`);
			deleteDialogOpen = false;
			deleteTarget = null;
			await loadAll(true);
		} catch (err: unknown) {
			const msg = handleError(err, '削除に失敗しました');
			if (msg) toast.show(msg);
		} finally {
			deleting = false;
		}
	}

	function runStatusLabel(status: string): string {
		switch (status) {
			case 'queued':
				return '待機中';
			case 'running':
				return '実行中';
			case 'completed':
				return '完了';
			case 'partial':
				return '一部完了';
			case 'failed':
				return '失敗';
			case 'cancelled':
				return 'キャンセル';
			default:
				return status;
		}
	}

	function credentialBadgeText(cred: ImportCredentialResponse): string {
		const parts: string[] = [];
		if (cred.has_cookie) parts.push('Cookie');
		if (cred.option_keys.length > 0) parts.push(cred.option_keys.join(', '));
		return parts.join(' + ') || '設定済み';
	}
</script>

<div class="imports-page">
	{#if loading}
		<div class="center-pad">
			<LoadingIndicator contained aria-label="読み込み中" />
		</div>
	{:else if loadError}
		<div class="error-row" role="alert">
			<p class="error-text">{loadError}</p>
			<Button variant="tonal" type="button" onclick={() => void loadAll()}>
				再試行
			</Button>
		</div>
	{:else}
		<section class="section-block">
			<div class="section-header">
				<div>
					<h2 class="section-title">サイト認証</h2>
					<p class="section-desc">
						ログインが必要なサイトやブックマーク取得のための Cookie・トークンを暗号化して保存します。
					</p>
				</div>
				<Button
					variant="tonal"
					size="s"
					type="button"
					onclick={() => openCustomCredentialDialog()}
				>
					{#snippet start()}
						<Icon>add</Icon>
					{/snippet}
					その他のサイト
				</Button>
			</div>

			<div class="surface-list">
				<List>
					{#each SITE_CREDENTIAL_GUIDES as guide, idx (guide.site)}
						{@const configured = credentialByName.get(guide.site)}
						{#if idx > 0}
							<Divider />
						{/if}
						<ListItem
							type="text"
							supportingText={configured
								? `${credentialBadgeText(configured)} ・ ${guide.summary}`
								: guide.summary}
						>
							{#snippet start()}
								<span class={['cred-icon', configured && 'is-configured']}>
									<Icon>{configured ? 'verified_user' : 'key'}</Icon>
								</span>
							{/snippet}

							<span class="cred-row-title">
								{guide.label}
								{#if configured}
									<span class="status-pill is-on">設定済み</span>
								{/if}
							</span>

							{#snippet end()}
								<div class="cred-row-actions">
									<Button
										variant={configured ? 'text' : 'tonal'}
										size="xs"
										type="button"
										onclick={() => openGuideCredentialDialog(guide)}
									>
										{configured ? '変更' : '設定'}
									</Button>
									{#if configured}
										<IconButton
											type="button"
											title="認証情報を削除"
											aria-label={`${guide.label}の認証情報を削除`}
											onclick={() => {
												deleteCredTarget = configured;
												deleteCredDialogOpen = true;
											}}
										>
											<Icon>delete</Icon>
										</IconButton>
									{/if}
								</div>
							{/snippet}
						</ListItem>
					{/each}

					{#each customCredentials as cred (cred.id)}
						<Divider />
						<ListItem
							type="text"
							supportingText={`${cred.site} ・ ${credentialBadgeText(cred)}`}
						>
							{#snippet start()}
								<span class="cred-icon is-configured">
									<Icon>verified_user</Icon>
								</span>
							{/snippet}

							<span class="cred-row-title">
								{cred.name}
								<span class="status-pill is-on">設定済み</span>
							</span>

							{#snippet end()}
								<div class="cred-row-actions">
									<Button
										variant="text"
										size="xs"
										type="button"
										onclick={() => openCustomCredentialDialog(cred)}
									>
										編集
									</Button>
									<IconButton
										type="button"
										title="認証情報を削除"
										aria-label={`${cred.name}の認証情報を削除`}
										onclick={() => {
											deleteCredTarget = cred;
											deleteCredDialogOpen = true;
										}}
									>
										<Icon>delete</Icon>
									</IconButton>
								</div>
							{/snippet}
						</ListItem>
					{/each}
				</List>
			</div>
		</section>

		<section class="section-block">
			<div class="section-header">
				<h2 class="section-title">自動取り込み</h2>
				<Button
					variant="filled"
					size="s"
					type="button"
					onclick={openCreateDialog}
				>
					{#snippet start()}
						<Icon>add</Icon>
					{/snippet}
					追加
				</Button>
			</div>

			{#if sources.length === 0}
				<EmptyState
					icon="cloud_download"
					headline="自動取り込みの登録はありません"
					description="ブックマークやギャラリーの URL を登録しておくと、定期的に新しい画像を自動で取り込みます。"
				/>
			{:else}
				<div class="source-list">
					{#each sources as src (src.id)}
						<Card variant="filled" class="source-card">
							<div class="source-card-body">
								<div class="source-head">
									<div class="source-title-wrap">
										<span class="source-name">{src.name}</span>
										<span
											class={['status-pill', src.enabled ? 'is-on' : 'is-off']}
										>
											{src.enabled ? '有効' : '停止中'}
										</span>
										<span class="site-pill">{src.site}</span>
									</div>
									<div class="source-actions">
										<Button
											variant="tonal"
											size="xs"
											type="button"
											disabled={runningId === src.id}
											onclick={() => void handleRunNow(src, false)}
										>
											{#snippet start()}
												<Icon>play_arrow</Icon>
											{/snippet}
											新着を確認
										</Button>
										<IconButton
											type="button"
											title="過去分も含めて全件取得（重複で止めない）"
											aria-label="過去分も含めて全件取得"
											disabled={runningId === src.id}
											onclick={() => void handleRunNow(src, true)}
										>
											<Icon>download</Icon>
										</IconButton>
										<IconButton
											type="button"
											title="編集"
											aria-label="編集"
											onclick={() => openEditDialog(src)}
										>
											<Icon>edit</Icon>
										</IconButton>
										<IconButton
											type="button"
											title="削除"
											aria-label="削除"
											onclick={() => {
												deleteTarget = src;
												deleteDialogOpen = true;
											}}
										>
											<Icon>delete</Icon>
										</IconButton>
									</div>
								</div>

								<p class="source-url">{src.url}</p>

								<div class="source-meta">
									<span>間隔: {formatIntervalJa(src.interval_minutes)}</span>
									<span
										>上限:
										{src.max_items_per_run > 0
											? `${src.max_items_per_run} 件`
											: '無制限'}</span
									>
									<span
										>重複終了:
										{src.abort_after_skips > 0
											? `${src.abort_after_skips} 件`
											: 'なし'}</span
									>
									{#if src.cookie_profile}
										<span>認証: {src.cookie_profile}</span>
									{/if}
									{#if src.enable_real_cls !== null && src.enable_real_cls !== undefined}
										<span>
											実写除外: {src.enable_real_cls ? 'オン' : 'オフ'}
										</span>
									{/if}
								</div>

								{#if src.last_run_at}
									<div class="source-last-run">
										前回: {formatDateTime(src.last_run_at)} ・
										{runStatusLabel(src.last_status ?? '')}
										{#if src.last_error}
											<span class="error-inline">（{src.last_error}）</span>
										{/if}
									</div>
								{/if}
							</div>
						</Card>
					{/each}
				</div>
			{/if}
		</section>

		<section class="section-block">
			<div class="section-header">
				<h2 class="section-title">最近の取り込み履歴</h2>
				<Button
					variant="text"
					size="xs"
					type="button"
					onclick={() => void loadAll(true)}
				>
					更新
				</Button>
			</div>

			{#if runs.length === 0}
				<p class="muted-text">まだ取り込み履歴はありません。</p>
			{:else}
				<div class="surface-list">
					<List>
						{#each runs as run, idx (run.id)}
							{#if idx > 0}
								<Divider />
							{/if}
							<ListItem
								type="text"
								supportingText={`${runStatusLabel(run.status)}${run.resumed_from_run_id ? '（続き）' : ''} ・ 取得 ${run.imported_count} / 重複 ${run.skipped_count} / 失敗 ${run.failed_count}${run.aborted_early ? ' ・ 重複で終了' : ''}${run.can_resume ? ' ・ 再開可能' : ''} ・ ${formatDateTime(run.created_at)}${run.error_message ? ` ・ ${run.error_message}` : ''}`}
							>
								{#snippet start()}
									<Icon>
										{run.status === 'failed'
											? 'error'
											: run.status === 'running' || run.status === 'queued'
												? 'sync'
												: run.status === 'cancelled'
													? 'cancel'
													: 'check_circle'}
									</Icon>
								{/snippet}
								<span class="run-url">{run.target_url}</span>
								{#snippet end()}
									<div class="run-actions">
										{#if run.can_resume}
											<IconButton
												type="button"
												title="中断位置から再開"
												aria-label="中断位置から再開"
												disabled={resumingRunId === run.id}
												onclick={() => void handleResumeRun(run)}
											>
												<Icon>play_circle</Icon>
											</IconButton>
										{/if}
										<IconButton
											type="button"
											title="gallery-dl ログを表示"
											aria-label="gallery-dl ログを表示"
											onclick={() => openLogDialog(run)}
										>
											<Icon>terminal</Icon>
										</IconButton>
										{#if run.status === 'queued' || run.status === 'running'}
											<IconButton
												type="button"
												title="取り込みを中断"
												aria-label="取り込みを中断"
												disabled={cancellingRunId === run.id}
												onclick={() => void handleCancelRun(run)}
											>
												<Icon>stop_circle</Icon>
											</IconButton>
										{/if}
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

<!-- Run Log Viewer Dialog -->
<Dialog
	bind:open={logDialogOpen}
	headline="gallery-dl 実行ログ"
	closedby="any"
	class="log-viewer-dialog"
>
	<div class="log-dialog-body">
		{#if logRun}
			<div class="log-meta-bar">
				<span class="log-meta-url" title={logRun.target_url}>
					{logRun.target_url}
				</span>
				<span class="log-meta-status">
					{runStatusLabel(logStatus || logRun.status)}
					{#if logStatus === 'running' || logStatus === 'queued'}
						<span class="live-dot" title="自動更新中">LIVE</span>
					{/if}
					{#if logExists}
						・ {formatLogBytes(logTotalBytes)}
					{/if}
				</span>
			</div>
		{/if}

		<div class="log-toolbar">
			<div class="log-toolbar-left">
				<SegmentedButton
					name="import-log-filter"
					options={logFilterOptions}
					bind:group={logFilter}
				/>
				{#if logTruncated}
					<Button
						variant="text"
						size="xs"
						type="button"
						disabled={logLoading}
						onclick={() => void fetchRunLog('start')}
					>
						先頭から読む
					</Button>
				{/if}
				{#if logHasMore}
					<Button
						variant="text"
						size="xs"
						type="button"
						disabled={logLoading}
						onclick={() => void fetchRunLog('incremental')}
					>
						続きを読み込む
					</Button>
				{/if}
			</div>
			<div class="log-toolbar-right">
				<Button
					variant={logWrap ? 'tonal' : 'text'}
					size="xs"
					type="button"
					onclick={() => {
						logWrap = !logWrap;
					}}
				>
					折り返し
				</Button>
				<Button
					variant="text"
					size="xs"
					type="button"
					disabled={logLoading}
					onclick={() => void fetchRunLog('tail')}
				>
					最新へ
				</Button>
				<Button
					variant="text"
					size="xs"
					type="button"
					disabled={!logContent}
					onclick={() => void copyLogContent()}
				>
					コピー
				</Button>
			</div>
		</div>

		{#if logError}
			<p class="error-text" role="alert">{logError}</p>
		{:else if logLoading && !logContent}
			<div class="log-empty">
				<LoadingIndicator contained aria-label="ログを読み込み中" />
			</div>
		{:else if !logExists}
			<p class="muted-text log-empty">
				{logStatus === 'queued'
					? 'ジョブの開始待ちです。開始されると自動でログが表示されます。'
					: 'この実行のログファイルはありません。'}
			</p>
		{:else if visibleLogLines.length === 0}
			<p class="muted-text log-empty">
				{logFilter === 'issues' && parsedLogLines.length > 0
					? '警告・エラー行はありません。'
					: 'ログ出力はまだありません。'}
			</p>
		{:else}
			<div
				bind:this={logPreEl}
				class={['log-console', logWrap && 'is-wrapped']}
				onscroll={handleLogScroll}
			>
				{#each visibleLogLines as line, i (i)}
					<div class={['log-line', `is-${line.kind}`]}>{line.raw}</div>
				{/each}
			</div>
		{/if}
	</div>

	{#snippet actions()}
		{#if currentLogRun && (logStatus === 'queued' || logStatus === 'running')}
			<Button
				variant="tonal"
				type="button"
				disabled={cancellingRunId === currentLogRun.id}
				onclick={() => void handleCancelRun(currentLogRun)}
			>
				中断
			</Button>
		{:else if currentLogRun?.can_resume}
			<Button
				variant="tonal"
				type="button"
				loading={resumingRunId === currentLogRun.id}
				onclick={() => void handleResumeRun(currentLogRun, true)}
			>
				中断位置から再開
			</Button>
		{/if}
		<Button
			variant="text"
			type="button"
			onclick={() => {
				logDialogOpen = false;
			}}
		>
			閉じる
		</Button>
	{/snippet}
</Dialog>

<!-- Guided Site Credential Setup Dialog -->
<Dialog
	bind:open={credDialogOpen}
	headline={credGuide && !credIsCustom
		? `${credGuide.label} の認証設定`
		: credExisting
			? `認証プロファイルを編集（${credExisting.name}）`
			: 'その他のサイト認証を追加'}
	closedby={savingCred ? 'none' : 'any'}
>
	<div class="editor-form">
		{#if credGuide && credGuide.steps.length > 0}
			<div class="guide-box">
				<div class="guide-title">設定手順</div>
				<ol class="guide-steps">
					{#each credGuide.steps as step (step)}
						<li>{step}</li>
					{/each}
				</ol>
			</div>
		{/if}

		{#if credIsCustom}
			<TextField
				label="サイトキー（gallery-dl の extractor 名）"
				variant="filled"
				bind:value={credSite}
				placeholder="例: twitter, pixiv, sankaku"
			/>
			<TextField
				label="プロファイル名（識別用・省略時はサイトキーと同じ）"
				variant="filled"
				bind:value={credName}
				disabled={Boolean(credExisting)}
				placeholder="例: twitter-sub"
			/>
		{/if}

		{#if credIsCustom || credGuide?.supportsCookie}
			<div class="field-group">
				<div class="cookie-header-row">
					<span class="field-label">
						Cookie（Netscape cookies.txt 形式）
						{#if credExisting?.has_cookie && !credClearCookie}
							<span class="saved-badge">登録済み</span>
						{/if}
					</span>
					<div class="cookie-btn-row">
						<input
							bind:this={cookieFileInput}
							type="file"
							accept=".txt,text/plain"
							class="sr-only"
							onchange={handleCookieFileSelect}
						/>
						<Button
							variant="tonal"
							size="xs"
							type="button"
							onclick={() => cookieFileInput?.click()}
						>
							ファイルを選択
						</Button>
						{#if credExisting?.has_cookie && !credClearCookie}
							<Button
								variant="text"
								size="xs"
								type="button"
								onclick={() => {
									credClearCookie = true;
									credCookieText = '';
								}}
							>
								クリア
							</Button>
						{/if}
					</div>
				</div>
				<textarea
					class="cookie-textarea"
					rows="4"
					bind:value={credCookieText}
					placeholder={credExisting?.has_cookie && !credClearCookie
						? '既に登録されています。差し替える場合のみ新しい Cookie を貼り付けるかファイルを選択してください。'
						: '# Netscape HTTP Cookie File\n.example.com\tTRUE\t/\tTRUE\t...'}
				></textarea>
			</div>
		{/if}

		{#if !credIsCustom && credGuide && credGuide.options.length > 0}
			{#each credGuide.options as field (field.key)}
				{@const alreadySet = credExisting?.option_keys.includes(field.key) ?? false}
				<TextField
					label={alreadySet ? `${field.label}（登録済み・変更時のみ入力）` : field.label}
					variant="filled"
					type={field.secret ? 'password' : 'text'}
					placeholder={field.placeholder ?? ''}
					supportingText={field.hint}
					value={credOptionValues[field.key] ?? ''}
					oninput={(e) => {
						credOptionValues = {
							...credOptionValues,
							[field.key]: (e.currentTarget as HTMLInputElement).value,
						};
					}}
				/>
			{/each}
		{/if}

		{#if credIsCustom}
			<div class="field-group">
				<div class="cookie-header-row">
					<span class="field-label">認証オプション（任意・refresh-token や api-key 等）</span>
					<Button
						variant="text"
						size="xs"
						type="button"
						onclick={() => {
							credCustomRows = [...credCustomRows, { key: '', value: '' }];
						}}
					>
						行を追加
					</Button>
				</div>
				{#each credCustomRows as row, idx (idx)}
					<div class="custom-opt-row">
						<TextField
							label="キー"
							variant="filled"
							placeholder="例: api-key"
							bind:value={row.key}
						/>
						<TextField
							label={credExisting?.option_keys.includes(row.key) ? '値（変更時のみ）' : '値'}
							variant="filled"
							type="password"
							bind:value={row.value}
						/>
						{#if credCustomRows.length > 1}
							<IconButton
								type="button"
								aria-label="行を削除"
								onclick={() => {
									credCustomRows = credCustomRows.filter((_, i) => i !== idx);
								}}
							>
								<Icon>close</Icon>
							</IconButton>
						{/if}
					</div>
				{/each}
			</div>
		{/if}

		{#if credError}
			<p class="error-text" role="alert">{credError}</p>
		{/if}
	</div>

	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={savingCred}
			onclick={() => {
				credDialogOpen = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={savingCred}
			onclick={saveCredential}
		>
			保存
		</Button>
	{/snippet}
</Dialog>

<!-- Periodic Source Add/Edit Dialog -->
<Dialog
	bind:open={editorOpen}
	headline={editingId ? '自動取り込みを編集' : '自動取り込みを追加'}
	closedby={saving ? 'none' : 'any'}
>
	<div class="editor-form">
		<TextField
			label="名前"
			variant="filled"
			bind:value={formName}
			placeholder="例: ブックマーク"
		/>
		<TextField
			label="対象 URL"
			variant="filled"
			bind:value={formUrl}
			placeholder="https://example.com/..."
		/>

		{#if credentials.length > 0 || formCookieProfile}
			<Select
				variant="filled"
				label="認証プロファイル"
				options={cookieProfileOptions}
				bind:value={formCookieProfile}
			/>
		{/if}

		<div class="field-group">
			<span class="field-label">チェック間隔</span>
			<SegmentedButton
				name="source-interval"
				options={intervalPresetOptions}
				bind:group={formIntervalPreset}
			/>
			{#if formIntervalPreset === 'custom'}
				<TextField
					label="間隔（分・5分以上）"
					variant="filled"
					type="number"
					min="5"
					bind:value={formIntervalCustom}
				/>
			{/if}
		</div>

		<div class="switch-row">
			<span class="field-label">自動取り込みを有効にする</span>
			<Switch
				bind:selected={formEnabled}
				aria-label="自動取り込みを有効にする"
			/>
		</div>

		<div class="advanced-card">
			<button
				type="button"
				class="advanced-toggle"
				aria-expanded={editorAdvancedOpen}
				onclick={() => {
					editorAdvancedOpen = !editorAdvancedOpen;
				}}
			>
				<span>詳細設定（取得上限・重複終了・実写除外）</span>
				<span
					class="chevron-icon"
					class:is-open={editorAdvancedOpen}
					aria-hidden="true"
				>
					<Icon>expand_more</Icon>
				</span>
			</button>

			{#if editorAdvancedOpen}
				<div class="advanced-section" transition:slide={{ duration: 180 }}>
					<div class="field-group">
						<span class="field-label">1回の取得上限</span>
						<SegmentedButton
							name="source-max-items"
							options={maxItemsPresetOptions}
							bind:group={formMaxItemsPreset}
						/>
						{#if formMaxItemsPreset === 'custom'}
							<TextField
								label="最大件数（0 で無制限）"
								variant="filled"
								type="number"
								min="0"
								bind:value={formMaxItemsCustom}
							/>
						{/if}
					</div>

					<div class="field-group">
						<span class="field-label">重複時の終了件数</span>
						<SegmentedButton
							name="source-abort-skips"
							options={abortSkipsPresetOptions}
							bind:group={formAbortSkipsPreset}
						/>
						{#if formAbortSkipsPreset === 'custom'}
							<TextField
								label="連続重複件数（0 でオフ）"
								variant="filled"
								type="number"
								min="0"
								bind:value={formAbortSkipsCustom}
							/>
						{/if}
					</div>

					<div class="field-group">
						<span class="field-label">実写の自動除外</span>
						<SegmentedButton
							name="source-real-cls"
							options={realClsOptions}
							bind:group={formRealCls}
						/>
					</div>
				</div>
			{/if}
		</div>

		{#if formError}
			<p class="error-text" role="alert">{formError}</p>
		{/if}
	</div>

	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={saving}
			onclick={() => {
				editorOpen = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={saving}
			onclick={saveSource}
		>
			保存
		</Button>
	{/snippet}
</Dialog>

<Dialog
	bind:open={deleteDialogOpen}
	headline="自動取り込みを削除しますか？"
	supportingText={deleteTarget
		? `「${deleteTarget.name}」の自動取り込み設定を削除します。すでに保存された画像は削除されません。`
		: ''}
	closedby={deleting ? 'none' : 'any'}
>
	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={deleting}
			onclick={() => {
				deleteDialogOpen = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={deleting}
			onclick={confirmDelete}
		>
			削除
		</Button>
	{/snippet}
</Dialog>

<Dialog
	bind:open={deleteCredDialogOpen}
	headline="認証情報を削除しますか？"
	supportingText={deleteCredTarget
		? `「${deleteCredTarget.name}」に保存されている Cookie・トークンを削除します。`
		: ''}
	closedby={deletingCred ? 'none' : 'any'}
>
	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={deletingCred}
			onclick={() => {
				deleteCredDialogOpen = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={deletingCred}
			onclick={confirmDeleteCredential}
		>
			削除
		</Button>
	{/snippet}
</Dialog>

<style>
	.imports-page {
		max-width: 820px;
		display: flex;
		flex-direction: column;
		gap: 1.5rem;
		padding-bottom: 2rem;
	}

	.center-pad {
		display: flex;
		justify-content: center;
		padding: 2.5rem;
	}

	.section-block {
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
	}

	.section-header {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 1rem;
	}

	.section-title {
		margin: 0;
		font-size: 0.9375rem;
		font-weight: 600;
		color: var(--np-color-primary);
	}

	.section-desc {
		margin: 0.25rem 0 0;
		font-size: 0.8125rem;
		color: var(--np-color-on-surface-variant);
	}

	.surface-list {
		border-radius: 1.25rem;
		background: var(--np-color-surface-container-low);
		overflow: hidden;
	}

	.cred-icon {
		display: inline-flex;
		align-items: center;
		justify-content: center;
		color: var(--np-color-on-surface-variant);
	}

	.cred-icon.is-configured {
		color: var(--np-color-primary);
	}

	.cred-row-title {
		display: inline-flex;
		align-items: center;
		gap: 0.5rem;
		font-weight: 500;
	}

	.cred-row-actions {
		display: flex;
		align-items: center;
		gap: 0.125rem;
	}

	.guide-box {
		padding: 0.875rem 1rem;
		border-radius: var(--np-shape-corner-medium);
		background: var(--np-color-surface-container);
	}

	.guide-title {
		font-size: 0.8125rem;
		font-weight: 600;
		margin-bottom: 0.375rem;
		color: var(--np-color-on-surface);
	}

	.guide-steps {
		margin: 0;
		padding-left: 1.25rem;
		font-size: 0.8125rem;
		line-height: 1.5;
		color: var(--np-color-on-surface-variant);
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
	}

	.cookie-header-row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
	}

	.cookie-btn-row {
		display: flex;
		align-items: center;
		gap: 0.25rem;
	}

	.saved-badge {
		display: inline-block;
		margin-left: 0.375rem;
		padding: 0.0625rem 0.375rem;
		border-radius: 9999px;
		font-size: 0.6875rem;
		background: var(--np-color-primary-container);
		color: var(--np-color-on-primary-container);
	}

	.cookie-textarea {
		width: 100%;
		box-sizing: border-box;
		padding: 0.75rem 0.875rem;
		border-radius: var(--np-shape-corner-small);
		border: 0;
		background: var(--np-color-surface-container-highest);
		color: var(--np-color-on-surface);
		font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
		font-size: 0.75rem;
		resize: vertical;
	}

	.custom-opt-row {
		display: grid;
		grid-template-columns: 1fr 1fr auto;
		align-items: center;
		gap: 0.5rem;
	}

	.sr-only {
		position: absolute;
		width: 1px;
		height: 1px;
		overflow: hidden;
		clip: rect(0 0 0 0);
		white-space: nowrap;
	}

	.source-list {
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
	}

	.source-card-body {
		padding: 1rem 1.125rem;
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}

	.source-head {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
		flex-wrap: wrap;
	}

	.source-title-wrap {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.5rem;
		min-width: 0;
	}

	.source-name {
		font-size: 1rem;
		font-weight: 600;
	}

	.status-pill,
	.site-pill {
		padding: 0.125rem 0.5rem;
		border-radius: 9999px;
		font-size: 0.75rem;
		font-weight: 500;
	}

	.status-pill.is-on {
		background: var(--np-color-primary-container);
		color: var(--np-color-on-primary-container);
	}

	.status-pill.is-off {
		background: var(--np-color-surface-container-highest);
		color: var(--np-color-on-surface-variant);
	}

	.site-pill {
		background: var(--np-color-secondary-container);
		color: var(--np-color-on-secondary-container);
		text-transform: uppercase;
	}

	.source-actions {
		display: flex;
		align-items: center;
		gap: 0.25rem;
		flex: none;
	}

	.source-url {
		margin: 0;
		font-size: 0.8125rem;
		color: var(--np-color-on-surface-variant);
		overflow-wrap: anywhere;
	}

	.source-meta {
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem 1rem;
		font-size: 0.75rem;
		color: var(--np-color-on-surface-variant);
	}

	.source-last-run {
		font-size: 0.75rem;
		color: var(--np-color-on-surface-variant);
	}

	.error-inline {
		color: var(--np-color-error);
	}

	.run-url {
		display: block;
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
	}

	.run-actions {
		display: inline-flex;
		align-items: center;
		gap: 0.125rem;
	}

	:global(.log-viewer-dialog) {
		--np-dialog-container-width: min(72rem, 96vw);
		--np-dialog-max-height: 92dvh;
		--np-dialog-inset: 1rem;
	}

	.log-dialog-body {
		display: flex;
		flex-direction: column;
		gap: 0.625rem;
		width: 100%;
		min-width: 0;
	}

	.log-meta-bar {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
		font-size: 0.8125rem;
		color: var(--np-color-on-surface-variant);
	}

	.log-meta-url {
		overflow: hidden;
		text-overflow: ellipsis;
		white-space: nowrap;
		max-width: min(44rem, 100%);
	}

	.log-meta-status {
		display: inline-flex;
		align-items: center;
		gap: 0.375rem;
		white-space: nowrap;
	}

	.live-dot {
		display: inline-flex;
		align-items: center;
		padding: 0.0625rem 0.375rem;
		border-radius: 999px;
		font-size: 0.6875rem;
		font-weight: 600;
		background: var(--np-color-primary-container);
		color: var(--np-color-on-primary-container);
	}

	.log-toolbar {
		display: flex;
		flex-wrap: wrap;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
	}

	.log-toolbar-left,
	.log-toolbar-right {
		display: inline-flex;
		flex-wrap: wrap;
		align-items: center;
		gap: 0.375rem;
	}

	.log-console {
		margin: 0;
		padding: 0.75rem 0.875rem;
		border-radius: var(--np-shape-corner-medium);
		background: var(--np-color-surface-container-highest);
		color: var(--np-color-on-surface);
		font-family: ui-monospace, SFMono-Regular, Menlo, Monaco, Consolas, monospace;
		font-size: 0.8125rem;
		line-height: 1.55;
		white-space: pre;
		height: min(64dvh, 42rem);
		overflow: auto;
	}

	.log-console.is-wrapped {
		white-space: pre-wrap;
		overflow-wrap: anywhere;
	}

	.log-line {
		min-height: 1.25em;
	}

	.log-line.is-stderr {
		color: var(--np-color-error);
	}

	.log-line.is-system {
		color: var(--np-color-primary);
		font-weight: 500;
	}

	.log-line.is-skip {
		color: var(--np-color-on-surface-variant);
	}

	.log-empty {
		display: flex;
		align-items: center;
		justify-content: center;
		min-height: 14rem;
		text-align: center;
	}

	.editor-form {
		display: flex;
		flex-direction: column;
		gap: 0.875rem;
		padding-top: 0.25rem;
		min-width: min(30rem, calc(100vw - 4rem));
	}

	.field-group {
		display: flex;
		flex-direction: column;
		gap: 0.375rem;
	}

	.field-label {
		font-size: 0.8125rem;
		font-weight: 500;
		color: var(--np-color-on-surface-variant);
	}

	.switch-row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.75rem;
	}

	.advanced-card {
		border-radius: var(--np-shape-corner-medium);
		background: var(--np-color-surface-container);
		overflow: hidden;
	}

	.advanced-toggle {
		width: 100%;
		appearance: none;
		border: 0;
		background: transparent;
		color: var(--np-color-on-surface-variant);
		font: inherit;
		font-size: 0.8125rem;
		font-weight: 500;
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
		padding: 0.75rem 1rem;
		cursor: pointer;
	}

	.advanced-toggle:hover {
		background: color-mix(in srgb, var(--np-color-on-surface) 4%, transparent);
	}

	.chevron-icon {
		display: inline-flex;
		transition: transform 0.2s ease;
	}

	.chevron-icon.is-open {
		transform: rotate(180deg);
	}

	.advanced-section {
		display: flex;
		flex-direction: column;
		gap: 0.875rem;
		padding: 0.25rem 1rem 1rem;
	}

	.error-row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 1rem;
	}

	.error-text {
		margin: 0;
		color: var(--np-color-error);
		font-size: 0.875rem;
	}

	.muted-text {
		margin: 0;
		font-size: 0.875rem;
		color: var(--np-color-on-surface-variant);
	}
</style>
