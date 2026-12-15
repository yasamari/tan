<script lang="ts">
	import { Button, Dialog, Divider, List, ListItem } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import { toast } from '#lib/ui/toast.svelte.ts';
	import { goto } from '$app/navigation';

	let logoutDialogOpen = $state(false);
	let signingOut = $state(false);

	function formatDate(iso: string | undefined): string {
		if (!iso) return '—';
		try {
			return new Intl.DateTimeFormat('ja-JP', {
				dateStyle: 'medium',
				timeStyle: 'short',
			}).format(new Date(iso));
		} catch {
			return iso;
		}
	}

	async function handleLogout() {
		if (signingOut) return;
		signingOut = true;
		try {
			await auth.logout();
			logoutDialogOpen = false;
			toast.show('ログアウトしました');
			await goto('/login', { replaceState: true });
		} catch {
			toast.show('ログアウトに失敗しました');
		} finally {
			signingOut = false;
		}
	}
</script>

<div class="account-page">
	<List>
		<ListItem type="text" supportingText={auth.user?.username ?? '—'}>
			{#snippet start()}
				<Icon>person</Icon>
			{/snippet}
			ユーザー名
		</ListItem>

		<ListItem
			type="text"
			supportingText={auth.user?.role === 'admin'
				? '管理者 (admin)'
				: '標準ユーザー (user)'}
		>
			{#snippet start()}
				<Icon>shield</Icon>
			{/snippet}
			ロール
		</ListItem>

		<ListItem type="text" supportingText={auth.user?.id ?? '—'}>
			{#snippet start()}
				<Icon>badge</Icon>
			{/snippet}
			ユーザーID
		</ListItem>

		<ListItem type="text" supportingText={formatDate(auth.user?.created_at)}>
			{#snippet start()}
				<Icon>calendar_today</Icon>
			{/snippet}
			作成日時
		</ListItem>
	</List>

	<Divider />

	<div class="account-actions">
		<Button
			variant="outlined"
			type="button"
			disabled={signingOut}
			onclick={() => {
				logoutDialogOpen = true;
			}}
		>
			{#snippet start()}
				<Icon>logout</Icon>
			{/snippet}
			ログアウト
		</Button>
	</div>
</div>

<Dialog
	bind:open={logoutDialogOpen}
	headline="ログアウトしますか？"
	supportingText="現在のブラウザセッションを終了し、ログイン画面へ戻ります。"
>
	{#snippet actions()}
		<Button
			variant="text"
			type="button"
			disabled={signingOut}
			onclick={() => {
				logoutDialogOpen = false;
			}}
		>
			キャンセル
		</Button>
		<Button
			variant="filled"
			type="button"
			loading={signingOut}
			onclick={handleLogout}
		>
			ログアウト
		</Button>
	{/snippet}
</Dialog>

<style>
	.account-page {
		max-width: 720px;
		display: flex;
		flex-direction: column;
		gap: 1rem;
	}

	.account-actions {
		padding-inline: 1rem;
		padding-top: 0.25rem;
	}
</style>
