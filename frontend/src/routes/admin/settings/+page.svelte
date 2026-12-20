<script lang="ts">
	import {
		Button,
		Card,
		Dialog,
		IconButton,
		LoadingIndicator,
		SegmentedButton,
		Slider,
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
	type UploadPreset = '10' | '25' | '50' | '100' | 'custom';

	const DEFAULT_DISPLAY_THRESHOLD = 0.2;
	const UPLOAD_PRESET_MB = [10, 25, 50, 100] as const;
	const BYTES_PER_MB = 1024 * 1024;

	const thresholdCategories: { key: ThresholdKey; label: string }[] = [
		{ key: 'general', label: '一般' },
		{ key: 'character', label: 'キャラクター' },
		{ key: 'copyright', label: '作品' },
		{ key: 'style', label: 'スタイル' },
		{ key: 'meta', label: 'メタ' },
		{ key: 'rating', label: 'レーティング' },
	];

	const uploadPresetOptions = [
		{ value: '10', label: '10 MB' },
		{ value: '25', label: '25 MB' },
		{ value: '50', label: '50 MB' },
		{ value: '100', label: '100 MB' },
		{ value: 'custom', label: 'カスタム' },
	];

	let data = $state<AdminSettingsResponse | null>(null);
	let loading = $state(true);
	let loadError = $state('');

	let modelId = $state('');
	let modelRevision = $state('');
	let modelFile = $state('');
	let thresholds = $state<AdminTaggerThresholdsDTO>({
		general: null,
		character: null,
		copyright: null,
		style: null,
		meta: null,
		rating: null,
	});

	let selectedUploadPreset = $state<UploadPreset>('50');
	let customUploadMB = $state('50');

	let savingTagger = $state(false);
	let resettingTagger = $state(false);
	let savingUpload = $state(false);
	let resettingUpload = $state(false);

	let resetTaggerDialogOpen = $state(false);
	let resetUploadDialogOpen = $state(false);

	let taggerError = $state('');
	let uploadError = $state('');

	let effectiveUploadBytes = $derived.by(() => {
		if (selectedUploadPreset === 'custom') {
			const mb = Number(customUploadMB.trim());
			if (!Number.isFinite(mb) || mb <= 0) return null;
			return Math.round(mb * BYTES_PER_MB);
		}
		return Number(selectedUploadPreset) * BYTES_PER_MB;
	});

	let taggerDirty = $derived.by(() => {
		if (!data) return false;
		if (
			modelId.trim() !== data.tagger.model_id ||
			(modelRevision.trim() || 'main') !== data.tagger.model_revision ||
			(modelFile.trim() || 'model.onnx') !== data.tagger.model_file
		) {
			return true;
		}
		return thresholdCategories.some(
			(cat) => thresholds[cat.key] !== data!.tagger.thresholds[cat.key],
		);
	});

	let uploadDirty = $derived.by(() => {
		if (!data) return false;
		if (effectiveUploadBytes === null) return true;
		return effectiveUploadBytes !== data.upload.max_upload_bytes;
	});

	function formatMB(bytes: number): string {
		const mb = Math.round((bytes / BYTES_PER_MB) * 100) / 100;
		return String(mb);
	}

	function detectPreset(bytes: number): UploadPreset {
		for (const mb of UPLOAD_PRESET_MB) {
			if (bytes === mb * BYTES_PER_MB) {
				return String(mb) as UploadPreset;
			}
		}
		return 'custom';
	}

	function applyResponse(resp: AdminSettingsResponse) {
		data = resp;
		modelId = resp.tagger.model_id;
		modelRevision = resp.tagger.model_revision;
		modelFile = resp.tagger.model_file;
		thresholds = {
			general: resp.tagger.thresholds.general,
			character: resp.tagger.thresholds.character,
			copyright: resp.tagger.thresholds.copyright,
			style: resp.tagger.thresholds.style,
			meta: resp.tagger.thresholds.meta,
			rating: resp.tagger.thresholds.rating,
		};
		selectedUploadPreset = detectPreset(resp.upload.max_upload_bytes);
		customUploadMB = formatMB(resp.upload.max_upload_bytes);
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

	function setThreshold(key: ThresholdKey, value: number) {
		const rounded = Math.round(value * 100) / 100;
		thresholds = {
			...thresholds,
			[key]: rounded,
		};
	}

	function resetThresholdToDefault(key: ThresholdKey) {
		thresholds = {
			...thresholds,
			[key]: null,
		};
	}

	async function saveTagger() {
		if (savingTagger) return;
		taggerError = '';
		const trimmedModelId = modelId.trim();
		if (!trimmedModelId) {
			taggerError = 'モデル ID は必須です';
			return;
		}

		savingTagger = true;
		try {
			const resp = await updateAdminTaggerSettings({
				model_id: trimmedModelId,
				model_revision: modelRevision.trim(),
				model_file: modelFile.trim(),
				thresholds,
			});
			applyResponse(resp);
			toast.show('自動タグ付け設定を保存しました');
		} catch (err: unknown) {
			taggerError = handleApiError(err, '自動タグ付け設定の保存に失敗しました');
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
			toast.show('自動タグ付け設定をデフォルトに戻しました');
		} catch (err: unknown) {
			taggerError = handleApiError(
				err,
				'自動タグ付け設定のリセットに失敗しました',
			);
		} finally {
			resettingTagger = false;
		}
	}

	async function saveUpload() {
		if (savingUpload) return;
		uploadError = '';
		const bytes = effectiveUploadBytes;
		if (bytes === null || bytes <= 0) {
			uploadError = 'アップロード上限は 0 より大きい数値 (MB) で入力してください';
			return;
		}

		savingUpload = true;
		try {
			const resp = await updateAdminUploadSettings({
				max_upload_bytes: bytes,
			});
			applyResponse(resp);
			toast.show('アップロード上限を保存しました');
		} catch (err: unknown) {
			uploadError = handleApiError(err, 'アップロード上限の保存に失敗しました');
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
			toast.show('アップロード上限をデフォルトに戻しました');
		} catch (err: unknown) {
			uploadError = handleApiError(
				err,
				'アップロード上限のリセットに失敗しました',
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

		<section class="settings-card" aria-labelledby="tagger-heading">
			<div class="card-header">
				<div>
					<h2 id="tagger-heading" class="card-title">自動タグ付け</h2>
					<p class="card-subtitle">画像のタグ付けに使うAIモデルと精度</p>
				</div>
				<span class="source-badge" class:is-custom={!data.tagger.is_default}>
					{data.tagger.is_default ? 'デフォルト' : 'カスタム'}
				</span>
			</div>

			<div class="model-fields">
				<TextField
					label="モデル ID"
					variant="filled"
					bind:value={modelId}
				/>
				<div class="two-col">
					<TextField
						label="リビジョン"
						variant="filled"
						bind:value={modelRevision}
					/>
					<TextField
						label="モデルファイル"
						variant="filled"
						bind:value={modelFile}
					/>
				</div>
			</div>

			<div class="threshold-section">
				<div class="threshold-header">
					<h3 class="subsection-title">検出のしきい値</h3>
					<p class="subsection-desc">上げるほど確実なタグのみ付与されます</p>
				</div>

				<div class="threshold-list">
					{#each thresholdCategories as cat (cat.key)}
						{@const rawVal = thresholds[cat.key]}
						{@const isDefaultVal = rawVal === null || rawVal === undefined}
						<div class="threshold-row">
							<span class="threshold-label">{cat.label}</span>
							<div class="threshold-slider">
								<Slider
									size="s"
									min={0.05}
									max={0.95}
									step={0.01}
									value={isDefaultVal ? DEFAULT_DISPLAY_THRESHOLD : rawVal}
									aria-label={cat.label}
									format={(v) => v.toFixed(2)}
									oninput={(e) => {
										const next = Number(
											(e.currentTarget as HTMLInputElement).value,
										);
										if (Number.isFinite(next)) {
											setThreshold(cat.key, next);
										}
									}}
								/>
							</div>
							<div class="threshold-actions">
								{#if isDefaultVal}
									<span class="threshold-value is-default">
										既定 ({DEFAULT_DISPLAY_THRESHOLD.toFixed(2)})
									</span>
								{:else}
									<IconButton
										size="xs"
										variant="text"
										type="button"
										aria-label="{cat.label}のしきい値を既定値に戻す"
										title="既定値に戻す"
										onclick={() => resetThresholdToDefault(cat.key)}
									>
										<Icon>restart_alt</Icon>
									</IconButton>
									<span class="threshold-value is-custom">
										{rawVal.toFixed(2)}
									</span>
								{/if}
							</div>
						</div>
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
					disabled={resettingTagger || !taggerDirty}
					onclick={saveTagger}
				>
					保存
				</Button>
			</div>
		</section>

		<section class="settings-card" aria-labelledby="upload-heading">
			<div class="card-header">
				<div>
					<h2 id="upload-heading" class="card-title">アップロード上限</h2>
					<p class="card-subtitle">1ファイルあたりの最大サイズ</p>
				</div>
				{#if !data.upload.is_default}
					<span class="source-badge is-custom">カスタム</span>
				{/if}
			</div>

			<div class="upload-selector">
				<SegmentedButton
					name="max-upload-preset"
					options={uploadPresetOptions}
					bind:group={selectedUploadPreset}
				/>
			</div>

			{#if selectedUploadPreset === 'custom'}
				<div class="custom-upload-field">
					<TextField
						label="最大サイズ (MB)"
						variant="filled"
						type="number"
						step="1"
						min="1"
						bind:value={customUploadMB}
						supportingText={effectiveUploadBytes
							? `${effectiveUploadBytes.toLocaleString()} bytes`
							: '1 以上の数値を入力してください'}
					/>
				</div>
			{/if}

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
					disabled={resettingUpload || !uploadDirty}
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
	headline="自動タグ付け設定をリセットしますか？"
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
	headline="アップロード上限をリセットしますか？"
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
		max-width: 820px;
		display: flex;
		flex-direction: column;
		gap: 1.25rem;
		padding: 0.5rem 0 2.5rem;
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
		padding: 1rem 1.25rem;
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

	.settings-card {
		display: flex;
		flex-direction: column;
		gap: 1.25rem;
		padding: 1.5rem;
		border-radius: 1.5rem;
		background: var(--np-color-surface-container-low);
	}

	.card-header {
		display: flex;
		align-items: flex-start;
		justify-content: space-between;
		gap: 1rem;
	}

	.card-title {
		margin: 0;
		font-size: 1.1875rem;
		font-weight: 600;
		line-height: 1.35;
		color: var(--np-color-on-surface);
	}

	.card-subtitle {
		margin: 0.2rem 0 0;
		font-size: 0.875rem;
		color: var(--np-color-on-surface-variant);
	}

	.source-badge {
		flex-shrink: 0;
		padding: 0.25rem 0.75rem;
		border-radius: 9999px;
		font-size: 0.75rem;
		font-weight: 500;
		background: var(--np-color-surface-container-highest);
		color: var(--np-color-on-surface-variant);
	}

	.source-badge.is-custom {
		background: var(--np-color-secondary-container);
		color: var(--np-color-on-secondary-container);
	}

	.model-fields {
		display: flex;
		flex-direction: column;
		gap: 0.875rem;
	}

	.two-col {
		display: grid;
		grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
		gap: 0.875rem;
	}

	.threshold-section {
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
		padding-top: 0.25rem;
	}

	.threshold-header {
		display: flex;
		flex-direction: column;
		gap: 0.125rem;
	}

	.subsection-title {
		margin: 0;
		font-size: 0.9375rem;
		font-weight: 600;
		color: var(--np-color-on-surface);
	}

	.subsection-desc {
		margin: 0;
		font-size: 0.8125rem;
		color: var(--np-color-on-surface-variant);
	}

	.threshold-list {
		display: flex;
		flex-direction: column;
		border-top: 1px solid var(--np-color-outline-variant);
		border-bottom: 1px solid var(--np-color-outline-variant);
	}

	.threshold-row {
		display: grid;
		grid-template-columns: 7.5rem minmax(0, 1fr) 6.5rem;
		align-items: center;
		gap: 0.75rem;
		padding: 0.4rem 0;
	}

	.threshold-row + .threshold-row {
		border-top: 1px solid color-mix(in srgb, var(--np-color-outline-variant) 55%, transparent);
	}

	.threshold-label {
		font-size: 0.875rem;
		color: var(--np-color-on-surface);
		white-space: nowrap;
	}

	.threshold-slider {
		min-width: 0;
	}

	.threshold-actions {
		display: flex;
		align-items: center;
		justify-content: flex-end;
		gap: 0.25rem;
	}

	.threshold-value {
		font-size: 0.8125rem;
		font-variant-numeric: tabular-nums;
		white-space: nowrap;
	}

	.threshold-value.is-default {
		color: var(--np-color-on-surface-variant);
	}

	.threshold-value.is-custom {
		color: var(--np-color-on-surface);
	}

	.upload-selector {
		display: flex;
		width: 100%;
	}

	.upload-selector :global(> *) {
		width: 100%;
	}

	.custom-upload-field {
		max-width: 260px;
	}

	.action-row {
		display: flex;
		justify-content: flex-end;
		align-items: center;
		gap: 0.75rem;
	}

	@media (max-width: 599px) {
		.settings-card {
			padding: 1.125rem;
		}

		.threshold-row {
			grid-template-columns: 1fr auto;
			gap: 0.25rem 0.75rem;
			padding: 0.625rem 0;
		}

		.threshold-slider {
			grid-column: 1 / -1;
			order: 3;
		}
	}
</style>
