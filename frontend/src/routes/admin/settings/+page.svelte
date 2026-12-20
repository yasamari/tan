<script lang="ts">
	import {
		Button,
		Card,
		Dialog,
		Divider,
		LoadingIndicator,
		TextField,
	} from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { onMount } from 'svelte';
	import { ApiError } from '#lib/api/custom-fetch.ts';
	import {
		getAdminSettings,
		resetAdminTaggerSettings,
		resetAdminUploadSettings,
		updateAdminTaggerSettings,
		updateAdminUploadSettings,
	} from '#lib/api/generated/endpoints.ts';
	import type {
		AdminSettingsResponse,
		AdminTaggerThresholdsDTO,
	} from '#lib/api/generated/model/index.ts';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import { toast } from '#lib/ui/toast.svelte.ts';
	import { goto } from '$app/navigation';

	type ThresholdKey = keyof AdminTaggerThresholdsDTO;

	const thresholdCategories: { key: ThresholdKey; label: string }[] = [
		{ key: 'general', label: '一般 (General)' },
		{ key: 'character', label: 'キャラクター (Character)' },
		{ key: 'copyright', label: '作品 (Copyright)' },
		{ key: 'style', label: 'スタイル (Style)' },
		{ key: 'meta', label: 'メタ (Meta)' },
		{ key: 'rating', label: 'レーティング (Rating)' },
	];

	let data = $state<AdminSettingsResponse | null>(null);
	let loading = $state(true);
	let loadError = $state('');

	let modelId = $state('');
	let modelRevision = $state('');
	let modelFile = $state('');
	let thresholdInputs = $state<Record<ThresholdKey, string>>({
		general: '',
		character: '',
		copyright: '',
		style: '',
		meta: '',
		rating: '',
	});

	let maxUploadMB = $state('50');

	let savingTagger = $state(false);
	let resettingTagger = $state(false);
	let savingUpload = $state(false);
	let resettingUpload = $state(false);

	let resetTaggerDialogOpen = $state(false);
	let resetUploadDialogOpen = $state(false);

	let taggerError = $state('');
	let uploadError = $state('');

	function formatThreshold(val: number | null): string {
		return val === null || val === undefined ? '' : String(val);
	}

	function applyResponse(resp: AdminSettingsResponse) {
		data = resp;
		modelId = resp.tagger.model_id;
		modelRevision = resp.tagger.model_revision;
		modelFile = resp.tagger.model_file;
		thresholdInputs = {
			general: formatThreshold(resp.tagger.thresholds.general),
			character: formatThreshold(resp.tagger.thresholds.character),
			copyright: formatThreshold(resp.tagger.thresholds.copyright),
			style: formatThreshold(resp.tagger.thresholds.style),
			meta: formatThreshold(resp.tagger.thresholds.meta),
			rating: formatThreshold(resp.tagger.thresholds.rating),
		};
		maxUploadMB = String(
			Math.round((resp.upload.max_upload_bytes / (1024 * 1024)) * 100) / 100,
		);
	}

	function handleApiError(err: unknown, fallback: string): string {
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

	async function loadSettings() {
		loading = true;
		loadError = '';
		try {
			const resp = await getAdminSettings();
			applyResponse(resp);
		} catch (err: unknown) {
			loadError = handleApiError(err, '設定の読み込みに失敗しました');
		} finally {
			loading = false;
		}
	}

	onMount(() => {
		void loadSettings();
	});

	function parseThresholds(): {
		value?: AdminTaggerThresholdsDTO;
		error?: string;
	} {
		const out: AdminTaggerThresholdsDTO = {
			general: null,
			character: null,
			copyright: null,
			style: null,
			meta: null,
			rating: null,
		};
		for (const cat of thresholdCategories) {
			const raw = thresholdInputs[cat.key].trim();
			if (raw === '') {
				out[cat.key] = null;
				continue;
			}
			const parsed = Number(raw);
			if (!Number.isFinite(parsed) || parsed <= 0 || parsed >= 1) {
				return {
					error: `${cat.label} のしきい値は 0 より大きく 1 未満の数値で入力してください`,
				};
			}
			out[cat.key] = parsed;
		}
		return { value: out };
	}

	async function saveTagger() {
		if (savingTagger) return;
		taggerError = '';
		const trimmedModelId = modelId.trim();
		if (!trimmedModelId) {
			taggerError = 'モデル ID は必須です';
			return;
		}
		const parsed = parseThresholds();
		if (parsed.error || !parsed.value) {
			taggerError = parsed.error ?? 'しきい値の入力が不正です';
			return;
		}

		savingTagger = true;
		try {
			const resp = await updateAdminTaggerSettings({
				model_id: trimmedModelId,
				model_revision: modelRevision.trim(),
				model_file: modelFile.trim(),
				thresholds: parsed.value,
			});
			applyResponse(resp);
			toast.show('タガー設定を保存しました');
		} catch (err: unknown) {
			taggerError = handleApiError(err, 'タガー設定の保存に失敗しました');
		} finally {
			savingTagger = false;
		}
	}

	async function confirmResetTagger() {
		if (resettingTagger) return;
		resettingTagger = true;
		taggerError = '';
		try {
			const resp = await resetAdminTaggerSettings();
			applyResponse(resp);
			resetTaggerDialogOpen = false;
			toast.show('タガー設定をデフォルトに戻しました');
		} catch (err: unknown) {
			taggerError = handleApiError(err, 'タガー設定のリセットに失敗しました');
		} finally {
			resettingTagger = false;
		}
	}

	async function saveUpload() {
		if (savingUpload) return;
		uploadError = '';
		const mb = Number(maxUploadMB.trim());
		if (!Number.isFinite(mb) || mb <= 0) {
			uploadError = 'アップロード上限は 0 より大きい数値 (MB) で入力してください';
			return;
		}
		const bytes = Math.round(mb * 1024 * 1024);
		if (bytes <= 0) {
			uploadError = 'アップロード上限が小さすぎます';
			return;
		}

		savingUpload = true;
		try {
			const resp = await updateAdminUploadSettings({
				max_upload_bytes: bytes,
			});
			applyResponse(resp);
			toast.show('アップロード設定を保存しました');
		} catch (err: unknown) {
			uploadError = handleApiError(err, 'アップロード設定の保存に失敗しました');
		} finally {
			savingUpload = false;
		}
	}

	async function confirmResetUpload() {
		if (resettingUpload) return;
		resettingUpload = true;
		uploadError = '';
		try {
			const resp = await resetAdminUploadSettings();
			applyResponse(resp);
			resetUploadDialogOpen = false;
			toast.show('アップロード設定をデフォルトに戻しました');
		} catch (err: unknown) {
			uploadError = handleApiError(
				err,
				'アップロード設定のリセットに失敗しました',
			);
		} finally {
			resettingUpload = false;
		}
	}
</script>

<div class="settings-page">
	{#if loading && !data}
		<div class="state-loading">
			<LoadingIndicator contained aria-label="システム設定を読み込み中" />
		</div>
	{:else if loadError && !data}
		<div class="state-error" role="alert">
			<p class="error-text">{loadError}</p>
			<Button variant="text" size="s" type="button" onclick={loadSettings}>
				再試行
			</Button>
		</div>
	{:else if data}
		{#if data.embedding_status.needs_retag}
			<Card variant="filled">
				<div class="warning-card" role="status">
					<Icon>warning</Icon>
					<div class="warning-body">
						<p class="warning-title">埋め込みモデルの不一致が検出されました</p>
						<p class="warning-desc">
							保存済みの埋め込み {data.embedding_status.total_count} 件のうち
							<strong>{data.embedding_status.mismatch_count} 件</strong>が現在のモデル（<code>{data.embedding_status.current_model_id}</code>）以外で生成されています。類似検索の精度を保つため、再タグ付けを実行してください。
						</p>
						<div class="warning-meta">
							既存モデル: {data.embedding_status.model_ids.join(', ')}
						</div>
						<div class="warning-actions">
							<Button variant="tonal" size="s" href="/admin/jobs">
								ジョブ管理で再タグ付け
							</Button>
						</div>
					</div>
				</div>
			</Card>
		{/if}

		<section class="settings-section" aria-labelledby="tagger-heading">
			<div class="section-header">
				<div>
					<h2 id="tagger-heading" class="section-title">タガー設定</h2>
					<p class="section-subtitle">
						全インスタンス共通の ONNX モデル選択とカテゴリ別しきい値
					</p>
				</div>
				<span class="source-badge" class:is-custom={!data.tagger.is_default}>
					{data.tagger.is_default ? 'デフォルト' : 'カスタム'}
				</span>
			</div>

			<div class="field-grid">
				<TextField
					label="モデル ID (Hugging Face)"
					variant="outlined"
					bind:value={modelId}
					supportingText="例: yasamari/pixai-tagger-v1.0-onnx（埋め込み次元 1024 のモデル）"
				/>
				<div class="two-col">
					<TextField
						label="リビジョン"
						variant="outlined"
						bind:value={modelRevision}
						supportingText="ブランチ / タグ / コミット"
					/>
					<TextField
						label="モデルファイル"
						variant="outlined"
						bind:value={modelFile}
						supportingText="例: model.onnx"
					/>
				</div>
			</div>

			<Divider />

			<div class="threshold-block">
				<h3 class="subsection-title">カテゴリ別しきい値</h3>
				<p class="subsection-desc">
					空欄にするとモデル既定値を使用します（0 &lt; 値 &lt; 1）。
				</p>
				<div class="threshold-grid">
					{#each thresholdCategories as cat (cat.key)}
						<TextField
							label={cat.label}
							variant="outlined"
							type="number"
							step="0.01"
							min="0.001"
							max="0.999"
							placeholder="モデル既定値"
							bind:value={thresholdInputs[cat.key]}
						/>
					{/each}
				</div>
			</div>

			{#if taggerError}
				<p class="error-text" role="alert">{taggerError}</p>
			{/if}

			<div class="action-row">
				<Button
					variant="text"
					type="button"
					disabled={savingTagger || resettingTagger || data.tagger.is_default}
					onclick={() => {
						resetTaggerDialogOpen = true;
					}}
				>
					デフォルトに戻す
				</Button>
				<Button
					variant="filled"
					type="button"
					loading={savingTagger}
					disabled={resettingTagger}
					onclick={saveTagger}
				>
					保存
				</Button>
			</div>
		</section>

		<Divider />

		<section class="settings-section" aria-labelledby="upload-heading">
			<div class="section-header">
				<div>
					<h2 id="upload-heading" class="section-title">アップロード設定</h2>
					<p class="section-subtitle">全インスタンス共通のファイルサイズ上限</p>
				</div>
				<span class="source-badge" class:is-custom={!data.upload.is_default}>
					{data.upload.is_default ? 'デフォルト' : 'カスタム'}
				</span>
			</div>

			<div class="field-grid">
				<TextField
					label="最大アップロードサイズ (MB)"
					variant="outlined"
					type="number"
					step="1"
					min="1"
					bind:value={maxUploadMB}
					supportingText="現在: {data.upload.max_upload_bytes.toLocaleString()} bytes"
				/>
			</div>

			{#if uploadError}
				<p class="error-text" role="alert">{uploadError}</p>
			{/if}

			<div class="action-row">
				<Button
					variant="text"
					type="button"
					disabled={savingUpload || resettingUpload || data.upload.is_default}
					onclick={() => {
						resetUploadDialogOpen = true;
					}}
				>
					デフォルトに戻す
				</Button>
				<Button
					variant="filled"
					type="button"
					loading={savingUpload}
					disabled={resettingUpload}
					onclick={saveUpload}
				>
					保存
				</Button>
			</div>
		</section>
	{/if}
</div>

<Dialog
	bind:open={resetTaggerDialogOpen}
	headline="タガー設定をリセットしますか？"
	supportingText="モデル選択としきい値のオーバーライドを削除し、全インスタンスをデフォルト設定へ戻します。"
>
	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={resettingTagger}
			onclick={() => {
				resetTaggerDialogOpen = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={resettingTagger}
			onclick={confirmResetTagger}
		>
			リセット
		</Button>
	{/snippet}
</Dialog>

<Dialog
	bind:open={resetUploadDialogOpen}
	headline="アップロード設定をリセットしますか？"
	supportingText="最大アップロードサイズのオーバーライドを削除し、デフォルト値 (50 MB) に戻します。"
>
	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={resettingUpload}
			onclick={() => {
				resetUploadDialogOpen = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={resettingUpload}
			onclick={confirmResetUpload}
		>
			リセット
		</Button>
	{/snippet}
</Dialog>

<style>
	.settings-page {
		max-width: 720px;
		display: flex;
		flex-direction: column;
		gap: 1.5rem;
		padding: 0.5rem 0 2rem;
	}

	.state-loading {
		display: flex;
		justify-content: center;
		padding: 2.5rem;
	}

	.state-error {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 1rem;
		padding: 1rem;
	}

	.error-text {
		margin: 0;
		color: var(--np-color-error);
		font-size: 0.875rem;
	}

	.warning-card {
		display: flex;
		gap: 0.75rem;
		padding: 1rem;
		color: var(--np-color-on-surface);
	}

	.warning-body {
		display: flex;
		flex-direction: column;
		gap: 0.375rem;
	}

	.warning-title {
		margin: 0;
		font-weight: 600;
		font-size: 0.9375rem;
	}

	.warning-desc {
		margin: 0;
		font-size: 0.875rem;
		line-height: 1.45;
		color: var(--np-color-on-surface-variant);
	}

	.warning-meta {
		font-size: 0.75rem;
		color: var(--np-color-on-surface-variant);
	}

	.warning-actions {
		margin-top: 0.25rem;
	}

	.settings-section {
		display: flex;
		flex-direction: column;
		gap: 1rem;
	}

	.section-header {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: 1rem;
	}

	.section-title {
		margin: 0;
		font-size: 1.125rem;
		font-weight: 500;
		color: var(--np-color-on-surface);
	}

	.section-subtitle {
		margin: 0.25rem 0 0;
		font-size: 0.875rem;
		color: var(--np-color-on-surface-variant);
	}

	.source-badge {
		flex-shrink: 0;
		padding: 0.25rem 0.625rem;
		border-radius: 9999px;
		font-size: 0.75rem;
		font-weight: 500;
		background: var(--np-color-surface-container-highest);
		color: var(--np-color-on-surface-variant);
	}

	.source-badge.is-custom {
		background: var(--np-color-primary-container);
		color: var(--np-color-on-primary-container);
	}

	.field-grid {
		display: flex;
		flex-direction: column;
		gap: 0.875rem;
	}

	.two-col {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
		gap: 0.875rem;
	}

	.threshold-block {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}

	.subsection-title {
		margin: 0;
		font-size: 0.9375rem;
		font-weight: 500;
		color: var(--np-color-on-surface);
	}

	.subsection-desc {
		margin: 0 0 0.25rem;
		font-size: 0.8125rem;
		color: var(--np-color-on-surface-variant);
	}

	.threshold-grid {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(200px, 1fr));
		gap: 0.75rem;
	}

	.action-row {
		display: flex;
		justify-content: flex-end;
		gap: 0.75rem;
	}
</style>
