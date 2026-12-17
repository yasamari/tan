<script lang="ts">
	import { Button, Dialog, Divider, List, ListItem } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import { theme } from '#lib/theme/theme.svelte.ts';
	import { toast } from '#lib/ui/toast.svelte.ts';
	import { goto } from '$app/navigation';

	let logoutDialogOpen = $state(false);
	let signingOut = $state(false);

	let userInitial = $derived(
		auth.user?.username ? auth.user.username.slice(0, 1).toUpperCase() : '?',
	);

	let currentThemeLabel = $derived.by(() => {
		const modeLabel =
			theme.mode === 'light'
				? 'ライト'
				: theme.mode === 'dark'
					? 'ダーク'
					: 'システム設定に従う';
		return `${modeLabel} · ${theme.activeAccentLabel}`;
	});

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

<div class="settings-hub">
	<section aria-labelledby="settings-general-heading">
		<h2 id="settings-general-heading" class="section-subheader">一般</h2>
		<List>
			<ListItem
				href="/settings/account"
				avatar={userInitial}
				supportingText="プロフィールとアカウント権限"
			>
				{auth.user?.username ?? 'アカウント'}
				{#snippet end()}
					<Icon>chevron_right</Icon>
				{/snippet}
			</ListItem>

			<ListItem href="/settings/appearance" supportingText={currentThemeLabel}>
				{#snippet start()}
					<Icon>palette</Icon>
				{/snippet}
				外観
				{#snippet end()}
					<Icon>chevron_right</Icon>
				{/snippet}
			</ListItem>
		</List>
	</section>

	<Divider />

	<section aria-labelledby="settings-security-heading">
		<h2 id="settings-security-heading" class="section-subheader">
			セキュリティ
		</h2>
		<List>
			<ListItem
				href="/settings/password"
				supportingText="パスワードの更新とセッション保護"
			>
				{#snippet start()}
					<Icon>key</Icon>
				{/snippet}
				パスワード変更
				{#snippet end()}
					<Icon>chevron_right</Icon>
				{/snippet}
			</ListItem>

			<ListItem
				href="/settings/sessions"
				supportingText="ログイン中のデバイスとブラウザを管理"
			>
				{#snippet start()}
					<Icon>devices</Icon>
				{/snippet}
				セッション管理
				{#snippet end()}
					<Icon>chevron_right</Icon>
				{/snippet}
			</ListItem>
		</List>
	</section>

	<Divider />

	<List>
		<ListItem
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
		</ListItem>
	</List>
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
	.settings-hub {
		max-width: 720px;
		display: flex;
		flex-direction: column;
		gap: 0.25rem;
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
