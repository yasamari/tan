{ inputs, ... }:
{
  perSystem =
    { config, pkgs, lib, self', ... }:
    let
      backendDevScript = pkgs.writeShellApplication {
        name = "tan-dev-backend";
        runtimeInputs = [
          pkgs.go
          pkgs.watchexec
          pkgs.stdenv.cc
          pkgs.pkg-config-unwrapped
        ];
        text = ''
          set -euo pipefail
          export PKG_CONFIG_PATH="${
            lib.makeSearchPathOutput "dev" "lib/pkgconfig" [
              pkgs.vips
              pkgs.glib
            ]
          }''${PKG_CONFIG_PATH:+:$PKG_CONFIG_PATH}"
          export TAN_STORAGE_DIR="''${TAN_STORAGE_DIR:-$PWD/.data/storage}"
          cd backend
          exec watchexec -r -e go,sql -- go run ./cmd/tan serve
        '';
      };

      frontendDevScript = pkgs.writeShellApplication {
        name = "tan-dev-frontend";
        runtimeInputs = [
          pkgs.nodejs
          pkgs.pnpm
        ];
        text = ''
          set -euo pipefail
          cd frontend
          if [ ! -d node_modules ]; then
            pnpm install --frozen-lockfile
          fi
          exec pnpm dev --host 127.0.0.1 --port 5173
        '';
      };
    in
    {
      process-compose."dev" = {
        imports = [ inputs.services-flake.processComposeModules.default ];

        services.postgres."postgres" = {
          enable = true;
          package = pkgs.postgresql;
          extensions = ps: [
            ps.pgvector
            ps.pgroonga
            self'.packages.vchord
          ];
          settings = {
            shared_preload_libraries = "vchord";
          };
          dataDir = "./.data/postgres";
          listen_addresses = "127.0.0.1";
          port = 5432;
          superuser = "tan";
          initialDatabases = [
            { name = "tan"; }
          ];
        };

        settings.processes = {
          backend = {
            command = lib.getExe backendDevScript;
            environment = {
              CGO_ENABLED = "1";
              TAN_LISTEN_ADDR = "127.0.0.1:8080";
              TAN_DATABASE_URL = "postgres://tan@127.0.0.1:5432/tan?sslmode=disable";
              TAN_COOKIE_SECURE = "false";
              # Dev password: "tan"
              TAN_PASSWORD_HASH = "$2b$12$xWMtlDtoidlYAWmSP54CpOQAjrGOqqbnJjPGDOQktrsPItzidlt3C";
              TAN_AUTO_MIGRATE = "true";
              TAN_ENABLE_FRONTEND = "false";
              TAN_ENABLE_API = "true";
              TAN_ENABLE_IMAGE_VARIANT_WORKER = "true";
              TAN_IMAGE_VARIANT_WORKER_CONCURRENCY = "4";
              TAN_ENABLE_VALIDATION_WORKER = "true";
              TAN_VALIDATION_WORKER_CONCURRENCY = "1";
              TAN_ENABLE_TAGGER_WORKER = "true";
              TAN_TAGGER_WORKER_CONCURRENCY = "1";
              TAN_ENABLE_IMPORT_WORKER = "true";
              TAN_IMPORT_WORKER_CONCURRENCY = "1";
              TAN_GALLERY_DL_BIN = "${lib.getExe self'.packages.tan-gallery-dl}";
              TAN_MODEL_CACHE_DIR = "./.data/models";
              TAN_ONNXRUNTIME_LIB_PATH = "${pkgs.onnxruntime}/lib/libonnxruntime${pkgs.stdenv.hostPlatform.extensions.sharedLibrary}";
            };
            depends_on."postgres".condition = "process_healthy";
            readiness_probe = {
              http_get = {
                host = "127.0.0.1";
                port = 8080;
                path = "/api/v1/health";
              };
              initial_delay_seconds = 2;
              period_seconds = 3;
              timeout_seconds = 2;
              failure_threshold = 20;
            };
          };

          frontend = {
            command = lib.getExe frontendDevScript;
            environment = {
              VITE_API_PROXY_TARGET = "http://127.0.0.1:8080";
            };
            depends_on."backend".condition = "process_healthy";
            readiness_probe = {
              http_get = {
                host = "127.0.0.1";
                port = 5173;
                path = "/";
              };
              initial_delay_seconds = 2;
              period_seconds = 3;
              timeout_seconds = 2;
              failure_threshold = 20;
            };
          };
        };
      };

      devShells.default = pkgs.mkShell {
        inputsFrom = [
          config.process-compose."dev".services.outputs.devShell
        ];

        nativeBuildInputs = [
          pkgs.pkg-config
        ];

        buildInputs = [
          pkgs.vips
        ];

        packages = with pkgs; [
          go
          gopls
          nodejs
          pnpm
          biome
          watchexec
          mkpasswd
          onnxruntime
          self'.packages.tan-gallery-dl
          (postgresql.withPackages (ps: [
            ps.pgvector
            ps.pgroonga
            self'.packages.vchord
          ]))
        ];

        shellHook = ''
          export BIOME_BINARY="${lib.getExe pkgs.biome}"
          export TAN_STORAGE_DIR="$PWD/.data/storage"
          export TAN_MODEL_CACHE_DIR="$PWD/.data/models"
          export TAN_ONNXRUNTIME_LIB_PATH="${pkgs.onnxruntime}/lib/libonnxruntime${pkgs.stdenv.hostPlatform.extensions.sharedLibrary}"
          export TAN_GALLERY_DL_BIN="${lib.getExe self'.packages.tan-gallery-dl}"
          export TAN_DATABASE_URL="postgres://tan@127.0.0.1:5432/tan?sslmode=disable"
          export PGHOST="127.0.0.1"
          export PGPORT="5432"
          export PGUSER="tan"
          export PGDATABASE="tan"
        '';
      };
    };
}
