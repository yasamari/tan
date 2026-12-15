<script lang="ts">
	import SessionList from '#lib/components/SessionList.svelte';
</script>

<div class="sessions-page">
	<p class="page-description">
		現在このアカウントでログインしているデバイス・ブラウザの一覧です。心当たりのないセッションは個別に失効できます。
	</p>
	<SessionList />
</div>

<style>
	.sessions-page {
		max-width: 720px;
		display: flex;
		flex-direction: column;
		gap: 1rem;
		padding-top: 0.5rem;
	}

	.page-description {
		margin: 0;
		font-size: 0.875rem;
		line-height: 1.43;
		color: var(--np-color-on-surface-variant);
	}
</style>
