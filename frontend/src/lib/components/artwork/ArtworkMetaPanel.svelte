<script lang="ts">
	import { Divider, IconButton } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import type {
		ArtworkPageDetailResponse,
		ArtworkPostResponse,
	} from '#lib/api/generated/model/index.ts';
	import {
		formatBytes,
		formatDateTime,
		formatDimensions,
	} from '#lib/api/media-url.ts';
	import { toast } from '#lib/ui/toast.svelte.ts';

	let {
		page,
		posts = [],
	}: {
		page: ArtworkPageDetailResponse;
		posts?: ArtworkPostResponse[];
	} = $props();

	let shortSha = $derived(
		page.sha256.length > 16
			? `${page.sha256.slice(0, 12)}…${page.sha256.slice(-6)}`
			: page.sha256,
	);

	async function copySha() {
		if (typeof navigator === 'undefined' || !navigator.clipboard) return;
		try {
			await navigator.clipboard.writeText(page.sha256);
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
					{formatDimensions(page.width, page.height)} ({formatBytes(
						page.size_bytes,
					)})
				</dd>
			</div>

			<div class="meta-row">
				<dt>形式</dt>
				<dd>{page.mime_type}</dd>
			</div>

			<div class="meta-row">
				<dt>登録日時</dt>
				<dd>{formatDateTime(page.created_at)}</dd>
			</div>

			<div class="meta-row">
				<dt>SHA-256</dt>
				<dd class="sha-cell">
					<code title={page.sha256}>{shortSha}</code>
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

		{#if posts.length > 0}
			{#each posts as post, idx (post.id)}
				<Divider />
				<div class="source-section">
					<span class="variants-label">
						{posts.length > 1 ? `取り込み元 (${idx + 1})` : '取り込み元'}
					</span>
					<dl class="meta-grid">
						<div class="meta-row">
							<dt>サイト</dt>
							<dd class="source-site">{post.site}</dd>
						</div>
						{#if post.author && (post.author.name || post.author.handle)}
							<div class="meta-row">
								<dt>投稿者</dt>
								<dd>
									{#if post.author.url}
										<a
											href={post.author.url}
											target="_blank"
											rel="noopener noreferrer"
											class="source-link"
										>
											{post.author.name || post.author.handle}
										</a>
									{:else}
										{post.author.name || post.author.handle}
									{/if}
								</dd>
							</div>
						{/if}
						{#if post.title}
							<div class="meta-row">
								<dt>タイトル</dt>
								<dd>{post.title}</dd>
							</div>
						{/if}
						{#if post.posted_at}
							<div class="meta-row">
								<dt>投稿日時</dt>
								<dd>{formatDateTime(post.posted_at)}</dd>
							</div>
						{/if}
						<div class="meta-row">
							<dt>元URL</dt>
							<dd>
								<a
									href={post.source_url}
									target="_blank"
									rel="noopener noreferrer"
									class="source-link"
								>
									開く
								</a>
							</dd>
						</div>
					</dl>
					{#if post.caption}
						<p class="source-caption">{post.caption}</p>
					{/if}
				</div>
			{/each}
		{/if}

		{#if page.validation}
			<Divider />
			<div class="source-section">
				<span class="variants-label">自動判定</span>
				<dl class="meta-grid">
					{#if page.validation.cls_label}
						<div class="meta-row">
							<dt>種別</dt>
							<dd>
								{page.validation.cls_label}
								{#if page.validation.cls_score !== undefined}
									({Math.round(page.validation.cls_score * 100)}%)
								{/if}
							</dd>
						</div>
					{/if}
					{#if page.validation.real_cls_label}
						<div class="meta-row">
							<dt>実写判定</dt>
							<dd>
								{page.validation.real_cls_label}
								{#if page.validation.real_cls_score !== undefined}
									(実写 {Math.round(page.validation.real_cls_score * 100)}%)
								{/if}
							</dd>
						</div>
					{/if}
					{#if page.validation.overridden}
						<div class="meta-row">
							<dt>状態</dt>
							<dd>復元済み（自動除外の対象外）</dd>
						</div>
					{/if}
				</dl>
			</div>
		{/if}

		{#if page.variants.length > 0}
			<Divider />
			<div class="variants-section">
				<span class="variants-label">生成済みバリアント</span>
				<ul class="variants-list">
					{#each page.variants as v (v.id)}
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

	.source-section {
		display: flex;
		flex-direction: column;
		gap: 0.5rem;
	}

	.source-site {
		text-transform: uppercase;
		font-size: 0.75rem;
		font-weight: 600;
	}

	.source-link {
		color: var(--np-color-primary);
		text-decoration: none;
	}

	.source-link:hover {
		text-decoration: underline;
	}

	.source-caption {
		margin: 0.25rem 0 0;
		font-size: 0.8125rem;
		line-height: 1.45;
		color: var(--np-color-on-surface-variant);
		white-space: pre-wrap;
		overflow-wrap: anywhere;
		max-height: 8rem;
		overflow-y: auto;
	}
</style>
