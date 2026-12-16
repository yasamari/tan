<script lang="ts">
	import { Divider, IconButton } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import type { ImageDetailResponse } from '#lib/api/generated/model/index.ts';
	import {
		formatBytes,
		formatDateTime,
		formatDimensions,
	} from '#lib/api/media-url.ts';
	import { toast } from '#lib/ui/toast.svelte.ts';

	let { detail }: { detail: ImageDetailResponse } = $props();

	let shortSha = $derived(
		detail.sha256.length > 16
			? `${detail.sha256.slice(0, 12)}…${detail.sha256.slice(-6)}`
			: detail.sha256,
	);

	async function copySha() {
		if (typeof navigator === 'undefined' || !navigator.clipboard) return;
		try {
			await navigator.clipboard.writeText(detail.sha256);
			toast.show('SHA-256 をコピーしました');
		} catch {
			toast.show('クリップボードへのコピーに失敗しました');
		}
	}

	function variantLabel(kind: string): string {
		if (kind === 'thumbnail') return 'サムネイル';
		if (kind === 'preview') return 'プレビュー';
		return kind;
	}
</script>

<section class="meta-panel" aria-label="ファイル情報">
	<div class="meta-panel-inner">
		<div class="meta-header">
			<Icon>info</Icon>
			<h2>ファイル情報</h2>
		</div>

		<dl class="meta-grid">
			<div class="meta-row">
				<dt>サイズ</dt>
				<dd>
					{formatDimensions(detail.width, detail.height)} ({formatBytes(
						detail.size_bytes,
					)})
				</dd>
			</div>

			<div class="meta-row">
				<dt>形式</dt>
				<dd>{detail.mime_type}</dd>
			</div>

			<div class="meta-row">
				<dt>登録日時</dt>
				<dd>{formatDateTime(detail.created_at)}</dd>
			</div>

			{#if detail.uploaded_by}
				<div class="meta-row">
					<dt>投稿者</dt>
					<dd>{detail.uploaded_by}</dd>
				</div>
			{/if}

			<div class="meta-row">
				<dt>SHA-256</dt>
				<dd class="sha-cell">
					<code title={detail.sha256}>{shortSha}</code>
					<IconButton
						type="button"
						size="xs"
						aria-label="SHA-256 をコピー"
						title="SHA-256 をコピー"
						onclick={() => void copySha()}
					>
						<Icon>content_copy</Icon>
					</IconButton>
				</dd>
			</div>
		</dl>

		{#if detail.variants.length > 0}
			<Divider />
			<div class="variants-section">
				<span class="variants-label">生成済みバリアント</span>
				<ul class="variants-list">
					{#each detail.variants as v (v.id)}
						<li>
							<span>{variantLabel(v.kind)}</span>
							<span class="variant-detail">
								{v.width}×{v.height} ・ {formatBytes(v.size_bytes)}
							</span>
						</li>
					{/each}
				</ul>
			</div>
		{/if}
	</div>
</section>

<style>
	.meta-panel-inner {
		display: flex;
		flex-direction: column;
		gap: 0.875rem;
		padding: 1rem 1.125rem;
	}

	.meta-header {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		color: var(--np-color-on-surface);
		--np-icon-size: 1.25rem;
	}

	.meta-header h2 {
		margin: 0;
		font-size: 1rem;
		font-weight: 500;
	}

	.meta-grid {
		margin: 0;
		display: flex;
		flex-direction: column;
		gap: 0.625rem;
	}

	.meta-row {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.75rem;
		font-size: 0.875rem;
	}

	.meta-row dt {
		color: var(--np-color-on-surface-variant);
		flex: none;
	}

	.meta-row dd {
		margin: 0;
		color: var(--np-color-on-surface);
		text-align: end;
		min-width: 0;
		overflow-wrap: anywhere;
	}

	.sha-cell {
		display: inline-flex;
		align-items: center;
		gap: 0.25rem;
	}

	.sha-cell code {
		font-size: 0.75rem;
		padding: 0.125rem 0.375rem;
		border-radius: var(--np-shape-corner-extra-small);
		background-color: var(--np-color-surface-container-high);
	}

	.variants-section {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}

	.variants-label {
		font-size: 0.75rem;
		font-weight: 500;
		color: var(--np-color-on-surface-variant);
	}

	.variants-list {
		list-style: none;
		margin: 0;
		padding: 0;
		display: flex;
		flex-direction: column;
		gap: 0.375rem;
	}

	.variants-list li {
		display: flex;
		align-items: center;
		justify-content: space-between;
		gap: 0.5rem;
		font-size: 0.8125rem;
	}

	.variant-detail {
		color: var(--np-color-on-surface-variant);
		font-variant-numeric: tabular-nums;
	}
</style>
