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
	let confirmPassword = $state('');
	let showPassword = $state(false);
	let submitting = $state(false);
	let formError = $state('');
	let usernameIssues = $state<TextFieldIssue[] | undefined>(undefined);
	let passwordIssues = $state<TextFieldIssue[] | undefined>(undefined);
	let confirmIssues = $state<TextFieldIssue[] | undefined>(undefined);

	let isInitialSetup = $derived(auth.config !== null && !auth.config.has_users);
	let registrationOpen = $derived(auth.config?.registration_enabled ?? true);

	const usernameRegex = /^[a-zA-Z0-9][a-zA-Z0-9._-]{2,31}$/;

	async function handleSubmit(event: SubmitEvent) {
		event.preventDefault();
		if (submitting || !registrationOpen) return;

		formError = '';
		usernameIssues = undefined;
		passwordIssues = undefined;
		confirmIssues = undefined;

		const trimmedUsername = username.trim();
		if (!usernameRegex.test(trimmedUsername)) {
			usernameIssues = [
				{
					message:
						'3〜32文字の英数字で始まり、英数字・ドット・アンダースコア・ハイフンのみ使用できます',
				},
			];
		}
		if (Array.from(password).length < 8) {
			passwordIssues = [{ message: 'パスワードは8文字以上で入力してください' }];
		}
		if (password !== confirmPassword) {
			confirmIssues = [{ message: '確認用パスワードが一致しません' }];
		}
		if (usernameIssues || passwordIssues || confirmIssues) return;

		submitting = true;
		try {
			await auth.register(trimmedUsername, password);
			toast.show(
				isInitialSetup
					? '初期管理者アカウントを作成しました'
					: 'アカウントを作成しました',
			);
			await goto('/', { replaceState: true });
		} catch (err: unknown) {
			if (err instanceof ApiError) {
				usernameIssues = err.issuesFor('username');
				passwordIssues = err.issuesFor('password');
				if (err.status === 409) {
					usernameIssues = usernameIssues ?? [
						{ message: 'このユーザー名は既に使用されています' },
					];
				} else if (err.status === 403) {
					formError = '現在、新規ユーザー登録は無効化されています。';
					await auth.refreshConfig();
				} else if (err.status === 429) {
					formError =
						'試行回数が上限に達しました。しばらく待ってから再試行してください。';
				} else if (!usernameIssues && !passwordIssues) {
					formError = err.detail;
				}
			} else {
				formError = '登録処理中にエラーが発生しました。';
			}
		} finally {
			submitting = false;
		}
	}
</script>

<AuthLayout
	title={isInitialSetup ? '初期セットアップ' : 'アカウント作成'}
	subtitle={isInitialSetup
		? '最初のユーザーは管理者（admin）として作成されます。'
		: '新しいアカウントを作成します。'}
>
	{#if !registrationOpen}
		<div class="disabled-box">
			<p class="disabled-text">
				このサーバーでは新規ユーザー登録が無効化されています。管理者にお問い合わせください。
			</p>
			<Button variant="filled" size="m" href="/login"
				>ログイン画面へ戻る</Button
			>
		</div>
	{:else}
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
				supportingText="3〜32文字（英数字・._-）"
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
				autocomplete="new-password"
				supportingText="8文字以上"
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

			<TextField
				label="パスワード（確認）"
				name="confirm_password"
				type={showPassword ? 'text' : 'password'}
				variant="outlined"
				autocomplete="new-password"
				bind:value={confirmPassword}
				issues={confirmIssues}
				required
				disabled={submitting}
			/>

			<div class="form-actions">
				<Button
					type="submit"
					variant="filled"
					size="m"
					loading={submitting}
					loadingAriaLabel="アカウント作成中"
					class="submit-btn"
				>
					{isInitialSetup ? '管理者アカウントを作成' : 'アカウントを作成'}
				</Button>
			</div>

			{#if !isInitialSetup}
				<div class="auth-footer">
					<Button variant="text" href="/login">ログインへ戻る</Button>
				</div>
			{/if}
		</form>
	{/if}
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

	.disabled-box {
		display: flex;
		flex-direction: column;
		gap: 1rem;
	}

	.disabled-text {
		margin: 0;
		font-size: 0.875rem;
		line-height: 1.5;
		color: var(--np-color-on-surface-variant);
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
