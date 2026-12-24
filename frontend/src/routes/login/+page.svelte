<script lang="ts">
	import { Button, IconButton, TextField } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { ApiError, type TextFieldIssue } from '#lib/api/custom-fetch.ts';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import AuthLayout from '#lib/components/AuthLayout.svelte';
	import { toast } from '#lib/ui/toast.svelte.ts';
	import { goto } from '$app/navigation';

	let password = $state('');
	let showPassword = $state(false);
	let submitting = $state(false);
	let formError = $state('');
	let passwordIssues = $state<TextFieldIssue[] | undefined>(undefined);

	async function handleSubmit(event: SubmitEvent) {
		event.preventDefault();
		if (submitting) return;

		formError = '';
		passwordIssues = undefined;

		if (!password) {
			passwordIssues = [{ message: 'パスワードを入力してください' }];
		}
		if (passwordIssues) return;

		submitting = true;
		try {
			await auth.login(password);
			toast.show('ログインしました');
			await goto('/', { replaceState: true });
		} catch (err: unknown) {
			if (err instanceof ApiError) {
				passwordIssues = err.issuesFor('password');
				if (err.status === 401) {
					formError = 'パスワードが正しくありません。';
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

<svelte:head>
	<title>ログイン - tan</title>
</svelte:head>

<AuthLayout
	title="ログイン"
	subtitle="続行するにはパスワードを入力してください。"
>
	<form class="auth-form" onsubmit={handleSubmit} novalidate>
		{#if formError}
			<div class="error-banner" role="alert">
				<Icon>error</Icon>
				<span>{formError}</span>
			</div>
		{/if}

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
</style>
