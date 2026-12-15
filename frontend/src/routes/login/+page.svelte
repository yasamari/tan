<script lang="ts">
	import { Button, IconButton, TextField } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { ApiError, type TextFieldIssue } from '#lib/api/custom-fetch.ts';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import AuthLayout from '#lib/components/AuthLayout.svelte';
	import { toast } from '#lib/ui/toast.svelte.ts';
	import { goto } from '$app/navigation';

	let username = $state('');
	let password = $state('');
	let showPassword = $state(false);
	let submitting = $state(false);
	let formError = $state('');
	let usernameIssues = $state<TextFieldIssue[] | undefined>(undefined);
	let passwordIssues = $state<TextFieldIssue[] | undefined>(undefined);

	async function handleSubmit(event: SubmitEvent) {
		event.preventDefault();
		if (submitting) return;

		formError = '';
		usernameIssues = undefined;
		passwordIssues = undefined;

		if (!username.trim()) {
			usernameIssues = [{ message: 'ユーザー名を入力してください' }];
		}
		if (!password) {
			passwordIssues = [{ message: 'パスワードを入力してください' }];
		}
		if (usernameIssues || passwordIssues) return;

		submitting = true;
		try {
			await auth.login(username.trim(), password);
			toast.show('ログインしました');
			await goto('/', { replaceState: true });
		} catch (err: unknown) {
			if (err instanceof ApiError) {
				usernameIssues = err.issuesFor('username');
				passwordIssues = err.issuesFor('password');
				if (err.status === 401) {
					formError = 'ユーザー名またはパスワードが正しくありません。';
				} else if (err.status === 429) {
					formError =
						'試行回数が上限に達しました。しばらく待ってから再試行してください。';
				} else {
					formError = err.detail;
				}
			} else {
				formError = 'ログイン処理中にエラーが発生しました。';
			}
		} finally {
			submitting = false;
		}
	}
</script>

<AuthLayout
	title="ログイン"
	subtitle="続行するにはアカウントにログインしてください。"
>
	<form class="auth-form" onsubmit={handleSubmit} novalidate>
		{#if formError}
			<div class="error-banner" role="alert">
				<Icon>error</Icon>
				<span>{formError}</span>
			</div>
		{/if}

		<TextField
			label="ユーザー名"
			name="username"
			variant="outlined"
			autocomplete="username"
			bind:value={username}
			issues={usernameIssues}
			required
			disabled={submitting}
		/>

		<TextField
			label="パスワード"
			name="password"
			type={showPassword ? 'text' : 'password'}
			variant="outlined"
			autocomplete="current-password"
			bind:value={password}
			issues={passwordIssues}
			required
			disabled={submitting}
		>
			{#snippet end()}
				<IconButton
					type="button"
					aria-label={showPassword ? 'パスワードを隠す' : 'パスワードを表示'}
					onclick={() => {
						showPassword = !showPassword;
					}}
				>
					<Icon>{showPassword ? 'visibility_off' : 'visibility'}</Icon>
				</IconButton>
			{/snippet}
		</TextField>

		<div class="form-actions">
			<Button
				type="submit"
				variant="filled"
				size="m"
				loading={submitting}
				loadingAriaLabel="ログイン中"
				class="submit-btn"
			>
				ログイン
			</Button>
		</div>

		{#if auth.config?.registration_enabled}
			<div class="auth-footer">
				<Button variant="text" href="/register">アカウントを作成</Button>
			</div>
		{/if}
	</form>
</AuthLayout>

<style>
	.auth-form {
		display: flex;
		flex-direction: column;
		gap: 1rem;
	}

	.error-banner {
		display: flex;
		align-items: center;
		gap: 0.5rem;
		padding: 0.75rem 1rem;
		border-radius: var(--np-shape-corner-medium);
		background-color: var(--np-color-error-container);
		color: var(--np-color-on-error-container);
		font-size: 0.875rem;
	}

	.form-actions {
		margin-top: 0.5rem;
		display: flex;
		flex-direction: column;
	}

	:global(.submit-btn) {
		width: 100%;
	}

	.auth-footer {
		display: flex;
		justify-content: center;
		margin-top: 0.25rem;
	}
</style>
