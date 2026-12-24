<img src="assets/icon.svg" width="64" height="64" alt="tan icon">

# tan

セルフホスト型のアニメ・イラスト画像ライブラリ。

ONNX Runtime による自動タグ付け・類似画像検索・イラスト判定と、`gallery-dl` を使った URL / 定期ブックマークインポートを備えた、個人向けの画像管理サーバーです。

---

## 主な機能

- **自動タグ付け & 類似画像検索**
  - ONNX Runtime 上で動作する PixAI Tagger v1.0 により、Danbooru 形式のタグ（一般・キャラクター・作品・スタイル・メタ・レーティング）と画像埋め込み（Embedding）を自動生成します。
  - PostgreSQL + [VectorChord (`vchord`)](https://github.com/tensorchord/VectorChord) / `pgvector` による高速な類似画像検索に対応しています。
- **インポート時の自動バリデーション**
  - DeepGHS の分類モデル（`anime_real_cls` / `anime_classification`）を用いて、取り込み時にアニメイラストかどうかを事前判定できます。
- **URL・定期インポート (`gallery-dl`)**
  - Pixiv や X (Twitter) などの URL からの単発取り込み、および定期的なブックマーク同期に対応しています。
  - カーソルベースの一時停止・再開、リアルタイムの実行ログビューア、WebUI 上でのサイト認証情報（Cookie 等）の暗号化保存（AES-256-GCM）を備えています。
- **快適な閲覧体験と管理機能**
  - `libvips` による WebP サムネイル / プレビューの自動生成と ThumbHash プレースホルダー表示。
  - PGroonga を活用した高速なタグ検索、ゴミ箱（ソフトデリート・復元・完全削除）、SSE によるリアルタイム状態反映。
  - Svelte 5 + Material Design 3 ベースのレスポンシブ WebUI（PWA 対応）。
- **柔軟なワーカー構成とハードウェアアクセラレーション**
  - PostgreSQL バックエンドのジョブキュー（[River](https://riverqueue.com/)）を採用し、API・フロントエンド・各種ワーカー（画像変換 / バリデーション / タガー / インポート）をプロセス単位で柔軟に有効化・並列度調整できます。
  - 推論バックエンドは `auto` / `cuda` / `openvino` / `cpu` から選択可能で、アイドル時の VRAM 自動解放（`TAN_ONNX_IDLE_TIMEOUT`）にも対応しています。

---

## 技術スタック

| レイヤー | 採用技術 |
| --- | --- |
| バックエンド | Go, Huma v2 (OpenAPI), Bun, River, libvips (`vipsgen`), ONNX Runtime |
| フロントエンド | SvelteKit, Svelte 5, TypeScript, Orval, Biome, PWA |
| データベース | PostgreSQL, `pgvector`, VectorChord (`vchord`), PGroonga |
| インポート | `gallery-dl` (+ `psycopg` による PostgreSQL ダウンロード履歴管理) |
| パッケージング / デプロイ | Nix Flakes, NixOS モジュール, `process-compose` |

---

## クイックスタート（開発環境）

Nix Flakes を利用して、PostgreSQL（`pgvector` / `pgroonga` / `vchord` 付き）・バックエンド・フロントエンドを一括で起動できます。

```bash
nix run .#dev
```

起動後のアクセス先と開発用デフォルト認証情報：

- **WebUI**: `http://127.0.0.1:5173`
- **API**: `http://127.0.0.1:8080`
- **パスワード**: `tan`

### 開発シェルとよく使うコマンド

```bash
# 開発用シェルに入る
nix develop

# バックエンドのテスト
(cd backend && go test ./...)

# OpenAPI スキーマの再生成とフロントエンド API クライアントの更新
(cd backend && go run ./cmd/tan openapi -o ../openapi/openapi.yaml)
(cd frontend && pnpm generate:api)

# フロントエンドの型チェック・Lint
(cd frontend && pnpm check && pnpm lint)
```

---

## 認証とパスワード設定

`TAN_ENABLE_API=true`（デフォルト）の場合、シングルパスワード認証のために `TAN_PASSWORD_HASH` へ bcrypt ハッシュを設定する必要があります。

```bash
nix run .#hash-password
# または:
mkpasswd -m bcrypt -R 12 -s
```

> [!NOTE]
> インポート用のサイト認証情報（Cookie 等）を暗号化するための鍵は、`TAN_SECRET_KEY` が設定されていればそちらを、未設定の場合は `TAN_PASSWORD_HASH` から導出されます。パスワードを変更しても保存済み認証情報を維持したい場合は `TAN_SECRET_KEY` を個別に設定してください。

---

## NixOS でのデプロイ

このリポジトリは NixOS モジュール（`nixosModules.default` / `nixosModules.tan`）を提供しています。ローカルの PostgreSQL セットアップ（拡張機能の有効化を含む）や systemd のハードニングが自動で行われます。

```nix
# flake.nix
{
  inputs = {
    nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";
    tan.url = "github:yasamari/tan";
  };

  outputs = { nixpkgs, tan, ... }: {
    nixosConfigurations.myhost = nixpkgs.lib.nixosSystem {
      system = "x86_64-linux";
      modules = [
        tan.nixosModules.default
        {
          services.tan = {
            enable = true;
            listenAddress = "127.0.0.1:8080";
            trustProxy = true;
            trustedOrigins = [ "https://tan.example.com" ];

            # TAN_PASSWORD_HASH や TAN_SECRET_KEY を記述したファイル
            # （Nix ストアに秘密情報を含めないため environmentFile を使用してください）
            environmentFile = "/run/secrets/tan.env";

            # GPU / NPU を使う場合の例:
            # onnxruntimePackage = pkgs.onnxruntime.override { cudaSupport = true; };
            # onnx.executionProvider = "cuda"; # auto | cuda | openvino | cpu
          };
        }
      ];
    };
  };
}
```

`/run/secrets/tan.env` の例：

```env
TAN_PASSWORD_HASH=$2b$12$...
TAN_SECRET_KEY=任意のランダム文字列
```

---

## 主な環境変数

CLI は `tan serve`（デフォルト）、`tan migrate`、`tan openapi` のサブコマンドを持ちます。主な環境変数は以下の通りです。

### サーバー・認証・ストレージ

| 環境変数 | デフォルト | 説明 |
| --- | --- | --- |
| `TAN_LISTEN_ADDR` | `127.0.0.1:8080` | HTTP サーバーのリッスンアドレス |
| `TAN_STATIC_DIR` | *(空)* | ビルド済み SPA フロントエンドのディレクトリ |
| `TAN_ENABLE_FRONTEND` | `TAN_STATIC_DIR` 設定時 `true` | フロントエンド静的ファイル配信の有効化 |
| `TAN_ENABLE_API` | `true` | HTTP API の有効化 |
| `TAN_PASSWORD_HASH` | *(必須 / API有効時)* | ログイン用パスワードの bcrypt ハッシュ |
| `TAN_SECRET_KEY` | *(任意)* | インポート認証情報の暗号化キー |
| `TAN_COOKIE_SECURE` | `true` | セッション Cookie に `Secure` 属性を付与 |
| `TAN_SESSION_TTL` | `720h` | セッションの有効期限 |
| `TAN_TRUST_PROXY` | `false` | リバースプロキシからの `X-Forwarded-For` 等を信頼 |
| `TAN_TRUSTED_ORIGINS` | *(空)* | 追加で許可するオリジン（カンマ区切り） |
| `TAN_STORAGE_DIR` | `./.data/storage` | 画像ファイルの保存先ディレクトリ |

### データベース

| 環境変数 | デフォルト | 説明 |
| --- | --- | --- |
| `TAN_DATABASE_URL` | *(空)* | PostgreSQL 接続 URL（`postgres://...`） |
| `TAN_DATABASE_SOCKET` | *(空)* | Unix ドメインソケットのパス（URL 未指定時に使用） |
| `TAN_DATABASE_NAME` / `USER` / `PORT` | `tan` / `tan` / `5432` | ソケット接続時の DB 名・ユーザー・ポート |
| `TAN_AUTO_MIGRATE` | `true` | 起動時の自動マイグレーション |

### ワーカー・ML 推論・インポート

| 環境変数 | デフォルト | 説明 |
| --- | --- | --- |
| `TAN_ENABLE_IMAGE_VARIANT_WORKER` | `true` | サムネイル / プレビュー生成ワーカー（並列数: `TAN_IMAGE_VARIANT_WORKER_CONCURRENCY`, 既定 `4`） |
| `TAN_ENABLE_VALIDATION_WORKER` | `true` | アニメ画像判定ワーカー（並列数: `TAN_VALIDATION_WORKER_CONCURRENCY`, 既定 `1`） |
| `TAN_ENABLE_TAGGER_WORKER` | `true` | 自動タグ付け・Embedding ワーカー（並列数: `TAN_TAGGER_WORKER_CONCURRENCY`, 既定 `1`） |
| `TAN_ENABLE_IMPORT_WORKER` | `true` | `gallery-dl` インポートワーカー（並列数: `TAN_IMPORT_WORKER_CONCURRENCY`, 既定 `1`） |
| `TAN_MODEL_CACHE_DIR` | `./.data/models` | Hugging Face モデルおよび OpenVINO キャッシュ先 |
| `TAN_ONNXRUNTIME_LIB_PATH` | *(空)* | `libonnxruntime` 共有ライブラリのパス |
| `TAN_ONNX_EXECUTION_PROVIDER` | `auto` | 推論バックエンド（`auto`, `cuda`, `openvino`, `cpu`） |
| `TAN_ONNX_IDLE_TIMEOUT` | `5m` | アイドル時に ONNX セッションをアンロードするまでの時間（`0` で無効） |
| `TAN_GALLERY_DL_BIN` | `gallery-dl` | 使用する `gallery-dl` バイナリのパス |

---

## ライセンス

MIT License

---
