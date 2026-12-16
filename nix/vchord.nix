{
  lib,
  postgresql,
  buildPgrxExtension,
  rustPackages_1_100,
  cargo-pgrx_0_20_1,
  fetchFromGitHub,
  pkg-config,
  sqlite,
  postgresqlTestHook,
  stdenvNoCC,
}:
let
  buildPgrxExtension' = buildPgrxExtension.override {
    rustPlatform = rustPackages_1_100.rustPlatform;
  };
in
buildPgrxExtension' (finalAttrs: {
  inherit postgresql;
  cargo-pgrx = cargo-pgrx_0_20_1;

  pname = "vchord";
  version = "1.5.0";

  src = fetchFromGitHub {
    owner = "pgsty";
    repo = "vchord";
    tag = finalAttrs.version;
    hash = "sha256-S5TXFaSz8vTkdidC5cYsIxC9qdQA72OzPGD/4dKp9qs=";
  };

  cargoHash = "sha256-nzcsODo5pcvXOdy2+KE7nhBMAFeLiPE1D6A298ZcRd4=";

  nativeBuildInputs = [
    pkg-config
  ];

  buildInputs = [
    sqlite
  ];

  # Copy upgrade scripts alongside the generated install SQL.
  postInstall = ''
    cp sql/upgrade/* "$out/share/postgresql/extension/"
  '';

  # The root vchord crate has autotests = false and relies on PostgreSQL server symbols.
  # Extension behavior is verified via passthru.tests.extension instead.
  usePgTestCheckFeature = false;
  doCheck = false;

  env = {
    CLANG_NO_DEFAULT_CONFIG = "1";
  };

  passthru = {
    tests.extension = stdenvNoCC.mkDerivation {
      name = "${finalAttrs.finalPackage.name}-test-extension";
      dontUnpack = true;
      doCheck = true;
      __structuredAttrs = true;
      nativeCheckInputs = [
        postgresqlTestHook
        (postgresql.withPackages (ps: [
          finalAttrs.finalPackage
          ps.pgvector
        ]))
      ];
      postgresqlTestUserOptions = "LOGIN SUPERUSER";
      postgresqlExtraSettings = ''
        shared_preload_libraries = 'vchord'
      '';
      sql = ''
        CREATE EXTENSION vchord CASCADE;

        CREATE TABLE items (id bigint PRIMARY KEY, embedding vector(3));
        INSERT INTO items (id, embedding) VALUES
        (1, '[1,0,0]'),
        (2, '[0.8,0.6,0]'),
        (3, '[0,1,0]'),
        (4, '[0,0,1]');

        CREATE INDEX items_vchord_idx ON items USING vchordrq (embedding vector_cosine_ops) WITH (options = $$
        residual_quantization = true
        $$);

        DO $$ BEGIN
          ASSERT (SELECT extversion FROM pg_extension WHERE extname = 'vchord') = ('${finalAttrs.version}'),
            'Expected installed version to match the derivation version';
          ASSERT (SELECT id FROM items ORDER BY embedding <=> '[1,0,0]' LIMIT 1) = (1),
            'Expected closest cosine neighbor to [1,0,0] to be row 1';
        END $$;
      '';
      checkPhase = ''
        runHook preCheck
        sqlPath=$TMPDIR/test.sql
        printf "%s" "$sql" > "$sqlPath"
        psql -a -v ON_ERROR_STOP=1 -f "$sqlPath"
        runHook postCheck
      '';
      installPhase = ''
        touch "$out"
      '';
    };
  };

  meta = {
    changelog = "https://github.com/pgsty/vchord/releases/tag/${finalAttrs.version}";
    description = "Scalable, fast, and disk-friendly vector search extension for PostgreSQL (pgsty/vchord)";
    homepage = "https://github.com/pgsty/vchord";
    license = lib.licenses.agpl3Only;
    platforms = postgresql.meta.platforms;
  };
})
