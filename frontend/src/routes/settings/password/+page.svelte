<script lang="ts">
	import { Button, IconButton, Switch, TextField } from 'noph-ui';
	import { Icon } from 'noph-ui/icons';
	import { ApiError, type TextFieldIssue } from '#lib/api/custom-fetch.ts';
	import { changePassword } from '#lib/api/generated/endpoints.ts';
	import { auth } from '#lib/auth/auth.svelte.ts';
	import { toast } from '#lib/ui/toast.svelte.ts';
	import { goto } from '$app/navigation';

	let currentPassword = $state('');
	let newPassword = $state('');
	let confirmNewPassword = $state('');
	let revokeOthers = $state(true);
	let showPasswords = $state(false);
	let updatingPassword = $state(false);
	let passwordFormError = $state('');
	let currentPasswordIssues = $state<TextFieldIssue[] | undefined>(undefined);
	let newPasswordIssues = $state<TextFieldIssue[] | undefined>(undefined);
	let confirmIssues = $state<TextFieldIssue[] | undefined>(undefined);

	async function handlePasswordSubmit(event: SubmitEvent) {
		event.preventDefault();
		if (updatingPassword) return;

		passwordFormError = '';
		currentPasswordIssues = undefined;
		newPasswordIssues = undefined;
		confirmIssues = undefined;

		if (!currentPassword) {
			currentPasswordIssues = [
				{ message: '現在のパスワードを入力してください' },
			];
		}
		if (Array.from(newPassword).length < 8) {
			newPasswordIssues = [
				{ message: '新しいパスワードは8文字以上で入力してください' },
			];
		} else if (newPassword === currentPassword) {
			newPasswordIssues = [
				{ message: '現在のパスワードとは異なるパスワードを指定してください' },
			];
		}
		if (newPassword !== confirmNewPassword) {
			confirmIssues = [{ message: '確認用パスワードが一致しません' }];
		}
		if (currentPasswordIssues || newPasswordIssues || confirmIssues) return;

		updatingPassword = true;
		try {
			const res = await changePassword({
				current_password: currentPassword,
				new_password: newPassword,
				revoke_other_sessions: revokeOthers,
			});
			auth.session = res.session;
			toast.show(
				res.revoked_sessions > 0
					? `パスワードを変更し、他 ${res.revoked_sessions} 件のセッションを終了しました`
					: 'パスワードを変更しました',
			);
			await goto('/settings');
		} catch (err: unknown) {
			if (err instanceof ApiError) {
				if (err.status === 401) {
					auth.clearSession();
					await goto('/login', { replaceState: true });
					return;
				}
				currentPasswordIssues = err.issuesFor('current_password');
				newPasswordIssues = err.issuesFor('new_password');
				if (!currentPasswordIssues && !newPasswordIssues) {
					passwordFormError = err.detail;
				}
			} else {
				passwordFormError = 'パスワードの更新に失敗しました。';
			}
		} finally {
			updatingPassword = false;
		}
	}
</script>

<div class="password-page">
	<p class="page-description">
		パスワードを更新すると、セキュリティ保護のため現在のセッショントークンも自動的にローテーションされます。
	</p>

	<form class="password-form" onsubmit={handlePasswordSubmit} novalidate>
		{#if passwordFormError}
			<div class="error-banner" role="alert">
				<Icon>error</Icon>
				<span>{passwordFormError}</span>
			</div>
		{/if}

		<TextField
			label="現在のパスワード"
			name="current_password"
			type={showPasswords ? 'text' : 'password'}
			variant="outlined"
			autocomplete="current-password"
			bind:value={currentPassword}
			issues={currentPasswordIssues}
			required
			disabled={updatingPassword}
		>
			{#snippet end()}
				<IconButton
					type="button"
					aria-label={showPasswords ? 'パスワードを隠す' : 'パスワードを表示'}
					onclick={() => {
						showPasswords = !showPasswords;
					}}
				>
					<Icon>{showPasswords ? 'visibility_off' : 'visibility'}</Icon>
				</IconButton>
			{/snippet}
		</TextField>

		<TextField
			label="新しいパスワード"
			name="new_password"
			type={showPasswords ? 'text' : 'password'}
			variant="outlined"
			autocomplete="new-password"
			supportingText="8文字以上"
			bind:value={newPassword}
			issues={newPasswordIssues}
			required
			disabled={updatingPassword}
		/>

		<TextField
			label="新しいパスワード（確認）"
			name="confirm_new_password"
			type={showPasswords ? 'text' : 'password'}
			variant="outlined"
			autocomplete="new-password"
			bind:value={confirmNewPassword}
			issues={confirmIssues}
			required
			disabled={updatingPassword}
		/>

		<div class="switch-row">
			<Switch
				id="revoke-other-sessions"
				bind:selected={revokeOthers}
				icons="selected"
				disabled={updatingPassword}
			/>
			<label for="revoke-other-sessions" class="switch-label">
				変更時に他のデバイス・ブラウザのセッションをすべてログアウトする
			</label>
		</div>

		<div class="form-actions">
			<Button variant="text" href="/settings" disabled={updatingPassword}>
				キャンセル
			</Button>
			<Button
				type="submit"
				variant="filled"
				loading={updatingPassword}
				loadingAriaLabel="パスワード変更中"
			>
				パスワードを更新
			</Button>
		</div>
	</form>
</div>

<style>
	.password-page {
		max-width: 480px;
		display: flex;
		flex-direction: column;
		gap: 1.5rem;
		padding-top: 0.5rem;
	}

	.page-description {
		margin: 0;
		font-size: 0.875rem;
		line-height: 1.43;
		color: var(--np-color-on-surface-variant);
	}

	.password-form {
		display: flex;
		flex-direction: column;
		gap: 1.125rem;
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

	.switch-row {
		display: flex;
		align-items: center;
		gap: 0.875rem;
	}

	.switch-label {
		font-size: 0.875rem;
		line-height: 1.43;
		color: var(--np-color-on-surface);
		cursor: pointer;
	}

	.form-actions {
		display: flex;
		justify-content: flex-end;
		gap: 0.5rem;
		margin-top: 0.5rem;
	}
</style>
