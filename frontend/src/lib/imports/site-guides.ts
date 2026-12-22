export interface SiteCredentialOptionField {
	key: string;
	label: string;
	placeholder?: string;
	secret?: boolean;
	hint?: string;
}

export interface SiteCredentialGuide {
	site: string;
	label: string;
	summary: string;
	supportsCookie: boolean;
	cookieRequired?: boolean;
	options: SiteCredentialOptionField[];
	steps: string[];
}

export const SITE_CREDENTIAL_GUIDES: SiteCredentialGuide[] = [
	{
		site: 'twitter',
		label: 'X (Twitter)',
		summary: 'ブックマークやログインが必要な投稿の取得',
		supportsCookie: true,
		cookieRequired: true,
		options: [],
		steps: [
			'ブラウザで X (x.com) にログインします。',
			'拡張機能（Get cookies.txt LOCALLY など）で x.com の Cookie を Netscape 形式（.txt）で書き出します。',
			'書き出したファイルを下から選択するか、内容をそのまま貼り付けて保存します。',
		],
	},
	{
		site: 'pixiv',
		label: 'Pixiv',
		summary: 'ブックマーク・フォロー中ユーザー・R-18 作品の取得',
		supportsCookie: false,
		options: [
			{
				key: 'refresh-token',
				label: 'Refresh Token',
				placeholder: '取得した refresh-token を貼り付け',
				secret: true,
				hint: 'gallery-dl の OAuth 認証で取得したトークン',
			},
		],
		steps: [
			'手元の端末で「gallery-dl oauth:pixiv」を実行し、表示された URL から Pixiv にログインします。',
			'認証完了後に端末へ表示される「refresh-token」の文字列をコピーします。',
			'下の入力欄に貼り付けて保存します。',
		],
	},
	{
		site: 'bluesky',
		label: 'Bluesky',
		summary: 'いいね・ログイン制限付き投稿の取得',
		supportsCookie: false,
		options: [
			{
				key: 'username',
				label: 'ハンドルまたはメール',
				placeholder: 'example.bsky.social',
			},
			{
				key: 'password',
				label: 'アプリパスワード',
				placeholder: 'xxxx-xxxx-xxxx-xxxx',
				secret: true,
			},
		],
		steps: [
			'Bluesky の「設定 → プライバシーとセキュリティ → アプリパスワード」から新しいアプリパスワードを作成します。',
			'ハンドルと作成したアプリパスワードを入力して保存します。',
		],
	},
	{
		site: 'misskey',
		label: 'Misskey',
		summary: 'Misskey.io などのお気に入り・フォロワー限定ノート取得',
		supportsCookie: false,
		options: [
			{
				key: 'access-token',
				label: 'アクセストークン',
				placeholder: '発行したアクセストークンを貼り付け',
				secret: true,
				hint: 'お気に入りや非公開ノート取得に使用',
			},
		],
		steps: [
			'Misskey（Misskey.io など）の「設定 → API → アクセストークンの発行」を開きます。',
			'必要な権限（アカウント情報・お気に入り閲覧など）を付けてトークンを発行します。',
			'表示されたトークンを下に貼り付けて保存します。',
		],
	},
	{
		site: 'seiga',
		label: 'ニコニコ静画',
		summary: 'オリジナル解像度やログイン必須イラスト・クリップの取得',
		supportsCookie: true,
		options: [
			{
				key: 'username',
				label: 'メールアドレス（Cookie を使わない場合）',
				placeholder: 'user@example.com',
			},
			{
				key: 'password',
				label: 'パスワード（Cookie を使わない場合）',
				placeholder: 'ニコニコアカウントのパスワード',
				secret: true,
			},
		],
		steps: [
			'ブラウザでニコニコ静画（seiga.nicovideo.jp）にログインします。',
			'二段階認証を使っている場合は、拡張機能で nicovideo.jp の Cookie（user_session を含む）を Netscape 形式で書き出して登録するのが確実です。',
			'Cookie を使わない場合は下のメールアドレスとパスワードを入力しても利用できます。',
		],
	},
	{
		site: 'nijie',
		label: 'ニジエ (Nijie)',
		summary: 'ログイン必須作品・ブックマークの取得',
		supportsCookie: true,
		options: [
			{
				key: 'username',
				label: 'メールアドレス（Cookie を使わない場合）',
				placeholder: 'user@example.com',
			},
			{
				key: 'password',
				label: 'パスワード（Cookie を使わない場合）',
				placeholder: 'ニジエのパスワード',
				secret: true,
			},
		],
		steps: [
			'ブラウザでニジエ（nijie.info）にログインします。',
			'拡張機能で nijie.info の Cookie を Netscape 形式で書き出して登録するか、下のメールアドレス・パスワードを入力して保存します。',
		],
	},
	{
		site: 'fanbox',
		label: 'PIXIV FANBOX',
		summary: '支援中クリエイターの限定投稿・添付画像の取得',
		supportsCookie: true,
		cookieRequired: true,
		options: [],
		steps: [
			'ブラウザで PIXIV FANBOX（fanbox.cc）にログインします。',
			'拡張機能（Get cookies.txt LOCALLY など）で fanbox.cc の Cookie（FANBOXSESSID を含む）を Netscape 形式で書き出します。',
			'書き出したファイルを下から選択するか貼り付けて保存します。',
		],
	},
	{
		site: 'fantia',
		label: 'Fantia',
		summary: '参加中ファンクラブの限定投稿・画像の取得',
		supportsCookie: true,
		cookieRequired: true,
		options: [],
		steps: [
			'ブラウザで Fantia（fantia.jp）にログインします。',
			'拡張機能で fantia.jp の Cookie（_session_id を含む）を Netscape 形式で書き出します。',
			'書き出したファイルを下から選択するか貼り付けて保存します。',
		],
	},
	{
		site: 'patreon',
		label: 'Patreon',
		summary: '支援中クリエイターの限定投稿・画像の取得',
		supportsCookie: true,
		cookieRequired: true,
		options: [],
		steps: [
			'ブラウザで Patreon（patreon.com）にログインします。',
			'拡張機能で patreon.com の Cookie（session_id を含む）を Netscape 形式で書き出します。',
			'書き出したファイルを下から選択するか貼り付けて保存します。',
		],
	},
];

export function findSiteGuide(site: string): SiteCredentialGuide | undefined {
	const norm = site.trim().toLowerCase();
	return SITE_CREDENTIAL_GUIDES.find((g) => g.site === norm);
}
