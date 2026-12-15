<script lang="ts">
	import {
		Button,
		CircularProgress,
		Dialog,
		Divider,
		List,
		ListItem,
	} from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { ApiError } from '#lib/api/custom-fetch.ts';
	import {
		listSessions,
		revokeOtherSessions,
		revokeSession,
	} from '#lib/api/generated/endpoints.ts';
	import type { SessionResponse } from '#lib/api/generated/model/index.ts';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import { toast } from '#lib/ui/toast.svelte.ts';
	import { goto } from '$app/navigation';

	let sessions = $state<SessionResponse[]>([]);
	let loading = $state(true);
	let errorMessage = $state('');
	let revokingId = $state<string | null>(null);
	let revokingOthers = $state(false);
	let confirmRevokeOthersOpen = $state(false);

	export async function reload(): Promise<void> {
		loading = true;
		errorMessage = '';
		try {
			const res = await listSessions();
			sessions = res.sessions ?? [];
		} catch (err: unknown) {
			if (err instanceof ApiError && err.status === 401) {
				auth.clearSession();
				await goto('/login', { replaceState: true });
				return;
			}
			errorMessage =
				err instanceof ApiError
					? err.detail
					: 'セッション一覧の取得に失敗しました';
		} finally {
			loading = false;
		}
	}

	$effect(() => {
		void reload();
	});

	function summarizeUserAgent(ua: string): string {
		if (!ua) return '不明なクライアント';
		if (ua.includes('curl/')) return 'curl CLI';

		let browser = 'ブラウザ';
		if (ua.includes('Firefox/')) browser = 'Firefox';
		else if (ua.includes('Edg/')) browser = 'Microsoft Edge';
		else if (ua.includes('Chrome/') && !ua.includes('Edg/'))
			browser = 'Chrome / Chromium';
		else if (ua.includes('Safari/') && !ua.includes('Chrome/'))
			browser = 'Safari';

		let os = '';
		if (ua.includes('Windows')) os = 'Windows';
		else if (ua.includes('Macintosh') || ua.includes('Mac OS X')) os = 'macOS';
		else if (ua.includes('Android')) os = 'Android';
		else if (ua.includes('iPhone') || ua.includes('iPad')) os = 'iOS';
		else if (ua.includes('Linux')) os = 'Linux';

		return os ? `${browser} (${os})` : browser;
	}

	function formatDate(iso: string): string {
		try {
			return new Intl.DateTimeFormat('ja-JP', {
				dateStyle: 'medium',
				timeStyle: 'short',
			}).format(new Date(iso));
		} catch {
			return iso;
		}
	}

	async function handleRevoke(sess: SessionResponse) {
		if (revokingId) return;
		revokingId = sess.id;
		try {
			await revokeSession(sess.id);
			if (sess.current) {
				auth.clearSession();
				toast.show('現在のセッションを失効させました');
				await goto('/login', { replaceState: true });
				return;
			}
			toast.show('セッションを失効させました');
			await reload();
		} catch (err: unknown) {
			if (err instanceof ApiError && err.status === 401) {
				auth.clearSession();
				await goto('/login', { replaceState: true });
				return;
			}
			toast.show(
				err instanceof ApiError ? err.detail : 'セッションの失効に失敗しました',
			);
		} finally {
			revokingId = null;
		}
	}

	async function handleRevokeOthers() {
		if (revokingOthers) return;
		revokingOthers = true;
		try {
			const res = await revokeOtherSessions();
			confirmRevokeOthersOpen = false;
			toast.show(`${res.revoked_count} 件の他セッションをログアウトしました`);
			await reload();
		} catch (err: unknown) {
			if (err instanceof ApiError && err.status === 401) {
				auth.clearSession();
				await goto('/login', { replaceState: true });
				return;
			}
			toast.show(
				err instanceof ApiError
					? err.detail
					: '他セッションのログアウトに失敗しました',
			);
		} finally {
			revokingOthers = false;
		}
	}

	let otherCount = $derived(sessions.filter((s) => !s.current).length);
</script>

<div class="sessions-container">
	<div class="sessions-header-actions">
		<Button
			variant="text"
			size="s"
			type="button"
			onclick={() => reload()}
			disabled={loading}
		>
			{#snippet start()}
				<Icon>refresh</Icon>
			{/snippet}
			更新
		</Button>
		<Button
			variant="tonal"
			size="s"
			type="button"
			disabled={loading || otherCount === 0}
			onclick={() => {
				confirmRevokeOthersOpen = true;
			}}
		>
			{#snippet start()}
				<Icon>devices_off</Icon>
			{/snippet}
			他のセッションをすべてログアウト
		</Button>
	</div>

	{#if loading}
		<div class="sessions-loading">
			<CircularProgress indeterminate aria-label="セッションを読み込み中" />
		</div>
	{:else if errorMessage}
		<p class="sessions-error" role="alert">{errorMessage}</p>
	{:else if sessions.length === 0}
		<p class="sessions-empty">有効なセッションはありません。</p>
	{:else}
		<List>
			{#each sessions as sess, idx (sess.id)}
				{#if idx > 0}
					<Divider />
				{/if}
				<ListItem type="text">
					{#snippet start()}
						<span class={sess.current ? 'current-icon' : undefined}>
							<Icon>{sess.current ? 'verified_user' : 'devices'}</Icon>
						</span>
					{/snippet}

					<div class="session-title-row">
						<span title={sess.user_agent || '不明なクライアント'}>
							{summarizeUserAgent(sess.user_agent)}
						</span>
						{#if sess.current}
							<span class="current-label">現在のセッション</span>
						{/if}
					</div>

					{#snippet supportingText()}
						<div class="session-meta">
							<span>IP: {sess.ip_address || '不明'}</span>
							<span>最終利用: {formatDate(sess.last_used_at)}</span>
							<span>有効期限: {formatDate(sess.expires_at)}</span>
						</div>
					{/snippet}

					{#snippet end()}
						<Button
							variant={sess.current ? 'text' : 'outlined'}
							size="xs"
							type="button"
							loading={revokingId === sess.id}
							disabled={revokingId !== null}
							onclick={() => handleRevoke(sess)}
						>
							{sess.current ? 'ログアウト' : '失効'}
						</Button>
					{/snippet}
				</ListItem>
			{/each}
		</List>
	{/if}
</div>

<Dialog
	bind:open={confirmRevokeOthersOpen}
	headline="他のすべてのセッションをログアウトしますか？"
	supportingText="現在使用中のこのブラウザ以外のすべてのデバイス・セッション（{otherCount} 件）が無効化されます。"
>
	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			onclick={() => {
				confirmRevokeOthersOpen = false;
			}}
			disabled={revokingOthers}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={revokingOthers}
			onclick={handleRevokeOthers}
		>
			ログアウトする
		</Button>
	{/snippet}
</Dialog>

<style>
	.sessions-container {
		display: flex;
		flex-direction: column;
		gap: 0.75rem;
	}

	.sessions-header-actions {
		display: flex;
		flex-wrap: wrap;
		gap: 0.5rem;
		justify-content: flex-end;
	}

	.sessions-loading {
		display: flex;
		justify-content: center;
		padding: 2rem;
	}

	.sessions-error {
		margin: 0;
		color: var(--np-color-error);
		font-size: 0.875rem;
	}

	.sessions-empty {
		margin: 0;
		color: var(--np-color-on-surface-variant);
		font-size: 0.875rem;
	}

	.current-icon {
		display: inline-flex;
		color: var(--np-color-primary);
	}

	.session-title-row {
		display: flex;
		align-items: center;
		flex-wrap: wrap;
		gap: 0.5rem;
		font-weight: 500;
	}

	.current-label {
		font-size: 0.75rem;
		font-weight: 500;
		color: var(--np-color-primary);
	}

	.session-meta {
		display: flex;
		flex-wrap: wrap;
		gap: 0.375rem 1rem;
		font-size: 0.8125rem;
		color: var(--np-color-on-surface-variant);
	}
</style>
