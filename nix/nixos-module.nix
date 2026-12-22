{ self }:
{ config, lib, pkgs, ... }:
let
  cfg = config.services.tan;
  system = pkgs.stdenv.hostPlatform.system;
  defaultPackages = self.packages.${system};
  usesONNX = cfg.features.taggerWorker || cfg.features.validationWorker;
  usesDatabase =
    cfg.features.api
    || cfg.features.imageVariantWorker
    || cfg.features.validationWorker
    || cfg.features.taggerWorker
    || cfg.features.importWorker;
  usesStorage =
    cfg.features.api
    || cfg.features.imageVariantWorker
    || cfg.features.validationWorker
    || cfg.features.taggerWorker
    || cfg.features.importWorker;
  isUnixSocket = lib.hasPrefix "/" cfg.database.host;
  usesCustomStorageDir =
    usesStorage
    && cfg.storageDir != "/var/lib/tan"
    && !lib.hasPrefix "/var/lib/tan/" cfg.storageDir;
  usesCustomModelCacheDir =
    usesONNX
    && cfg.modelCacheDir != "/var/lib/tan"
    && !lib.hasPrefix "/var/lib/tan/" cfg.modelCacheDir;
  onnxruntimeLibPath = "${cfg.onnxruntimePackage}/lib/libonnxruntime${pkgs.stdenv.hostPlatform.extensions.sharedLibrary}";
  readWritePaths =
    lib.optional usesCustomStorageDir cfg.storageDir
    ++ lib.optional usesCustomModelCacheDir cfg.modelCacheDir;
in
{
  options.services.tan = {
    enable = lib.mkEnableOption "tan self-hosted anime image library";

    package = lib.mkOption {
      type = lib.types.package;
      default = defaultPackages.tan-backend;
      defaultText = lib.literalExpression "self.packages.\${pkgs.stdenv.hostPlatform.system}.tan-backend";
      description = "The tan backend package to run.";
    };

    frontendPackage = lib.mkOption {
      type = lib.types.package;
      default = defaultPackages.tan-frontend;
      defaultText = lib.literalExpression "self.packages.\${pkgs.stdenv.hostPlatform.system}.tan-frontend";
      description = "The built SPA static assets package served by tan.";
    };

    onnxruntimePackage = lib.mkOption {
      type = lib.types.package;
      default = pkgs.onnxruntime;
      defaultText = lib.literalExpression "pkgs.onnxruntime";
      description = "ONNX Runtime package used for tagger and validation inference (override with cudaSupport = true for CUDA acceleration).";
    };

    galleryDlPackage = lib.mkOption {
      type = lib.types.package;
      default = defaultPackages.tan-gallery-dl;
      defaultText = lib.literalExpression "self.packages.\${pkgs.stdenv.hostPlatform.system}.tan-gallery-dl";
      description = "gallery-dl package with psycopg bundled for PostgreSQL download archive tracking.";
    };

    user = lib.mkOption {
      type = lib.types.str;
      default = "tan";
      description = "User account under which tan runs.";
    };

    group = lib.mkOption {
      type = lib.types.str;
      default = "tan";
      description = "Group under which tan runs.";
    };

    listenAddress = lib.mkOption {
      type = lib.types.str;
      default = "127.0.0.1:8080";
      description = "TCP address and port for the tan HTTP server.";
    };

    cookieName = lib.mkOption {
      type = lib.types.str;
      default = "tan_session";
      description = "Name of the HttpOnly session cookie.";
    };

    cookieSecure = lib.mkOption {
      type = lib.types.bool;
      default = true;
      description = "Whether to set the Secure attribute on session cookies (recommended behind HTTPS).";
    };

    sessionTTL = lib.mkOption {
      type = lib.types.str;
      default = "720h";
      description = "Session lifetime duration (Go time.ParseDuration format).";
    };

    autoMigrate = lib.mkOption {
      type = lib.types.bool;
      default = true;
      description = "Whether to automatically run database migrations on startup.";
    };

    trustProxy = lib.mkOption {
      type = lib.types.bool;
      default = false;
      description = "Whether to trust X-Forwarded-For / X-Real-IP headers from a reverse proxy.";
    };

    trustedOrigins = lib.mkOption {
      type = lib.types.listOf lib.types.str;
      default = [ ];
      description = "Additional trusted origins for cross-origin protection (e.g. https://tan.example.com).";
    };

    storageDir = lib.mkOption {
      type = lib.types.str;
      default = "/var/lib/tan/storage";
      description = "Base directory for storing uploaded original image files.";
    };

    modelCacheDir = lib.mkOption {
      type = lib.types.str;
      default = "/var/lib/tan/models";
      description = "Cache directory used by go-huggingface and OpenVINO compilation cache.";
    };

    features = {
      frontend = lib.mkOption {
        type = lib.types.bool;
        default = true;
        description = "Whether to serve the built SPA frontend static assets.";
      };

      api = lib.mkOption {
        type = lib.types.bool;
        default = true;
        description = "Whether to expose HTTP API endpoints.";
      };

      imageVariantWorker = lib.mkOption {
        type = lib.types.bool;
        default = true;
        description = "Whether to run the RiverQueue worker generating thumbnail and preview WebP variants.";
      };

      imageVariantWorkerConcurrency = lib.mkOption {
        type = lib.types.int;
        default = 4;
        description = "Maximum concurrent jobs for the image variant River worker.";
      };

      validationWorker = lib.mkOption {
        type = lib.types.bool;
        default = true;
        description = "Whether to run the RiverQueue worker performing pre-stage anime_real_cls and anime_classification validation.";
      };

      validationWorkerConcurrency = lib.mkOption {
        type = lib.types.int;
        default = 1;
        description = "Maximum concurrent jobs for the image validation River worker.";
      };

      taggerWorker = lib.mkOption {
        type = lib.types.bool;
        default = true;
        description = "Whether to run the RiverQueue worker generating Danbooru tags and image embeddings.";
      };

      taggerWorkerConcurrency = lib.mkOption {
        type = lib.types.int;
        default = 1;
        description = "Maximum concurrent jobs for the image tagger River worker.";
      };

      importWorker = lib.mkOption {
        type = lib.types.bool;
        default = true;
        description = "Whether to run the RiverQueue worker executing gallery-dl URL and periodic bookmark imports.";
      };

      importWorkerConcurrency = lib.mkOption {
        type = lib.types.int;
        default = 1;
        description = "Maximum concurrent jobs for the gallery-dl import River worker.";
      };
    };

    onnx = {
      executionProvider = lib.mkOption {
        type = lib.types.enum [
          "auto"
          "cuda"
          "openvino"
          "cpu"
        ];
        default = "auto";
        description = "ONNX Runtime execution provider selection.";
      };

      cudaDeviceId = lib.mkOption {
        type = lib.types.int;
        default = 0;
        description = "CUDA device index when CUDA execution provider is active.";
      };

      openvinoDeviceType = lib.mkOption {
        type = lib.types.str;
        default = "AUTO";
        description = "OpenVINO device_type option (e.g. AUTO, CPU, GPU, NPU).";
      };

      intraOpThreads = lib.mkOption {
        type = lib.types.int;
        default = 0;
        description = "ONNX Runtime intra-op thread count (0 uses ONNX Runtime default).";
      };

      interOpThreads = lib.mkOption {
        type = lib.types.int;
        default = 0;
        description = "ONNX Runtime inter-op thread count (0 uses ONNX Runtime default).";
      };

      idleTimeout = lib.mkOption {
        type = lib.types.str;
        default = "5m";
        description = "Duration of inactivity after which the ONNX Runtime session is unloaded to free VRAM (Go time.ParseDuration format; 0 disables unloading).";
      };
    };

    environmentFile = lib.mkOption {
      type = lib.types.nullOr lib.types.path;
      default = null;
      description = "Optional environment file containing secrets (e.g. TAN_DATABASE_URL, TAN_PASSWORD_HASH). Do not place TAN_PASSWORD_HASH in the Nix store.";
    };

    database = {
      createLocally = lib.mkOption {
        type = lib.types.bool;
        default = true;
        description = "Whether to configure and enable a local PostgreSQL instance on this machine.";
      };

      host = lib.mkOption {
        type = lib.types.str;
        default = "/run/postgresql";
        description = "PostgreSQL host or Unix domain socket directory.";
      };

      port = lib.mkOption {
        type = lib.types.port;
        default = 5432;
        description = "PostgreSQL TCP or socket port.";
      };

      name = lib.mkOption {
        type = lib.types.str;
        default = "tan";
        description = "PostgreSQL database name.";
      };

      user = lib.mkOption {
        type = lib.types.str;
        default = "tan";
        description = "PostgreSQL database user.";
      };

      url = lib.mkOption {
        type = lib.types.nullOr lib.types.str;
        default = null;
        description = "Explicit PostgreSQL connection URL. Overrides host/port/user/name when set (avoid putting secrets directly in the Nix store; prefer environmentFile).";
      };
    };
  };

  config = lib.mkIf cfg.enable {
    assertions = [
      {
        assertion =
          cfg.features.frontend
          || cfg.features.api
          || cfg.features.imageVariantWorker
          || cfg.features.validationWorker
          || cfg.features.taggerWorker
          || cfg.features.importWorker;
        message = "services.tan.features must enable at least one feature.";
      }
      {
        assertion = !cfg.features.imageVariantWorker || cfg.features.imageVariantWorkerConcurrency >= 1;
        message = "services.tan.features.imageVariantWorkerConcurrency must be at least 1.";
      }
      {
        assertion = !cfg.features.validationWorker || cfg.features.validationWorkerConcurrency >= 1;
        message = "services.tan.features.validationWorkerConcurrency must be at least 1.";
      }
      {
        assertion = !cfg.features.taggerWorker || cfg.features.taggerWorkerConcurrency >= 1;
        message = "services.tan.features.taggerWorkerConcurrency must be at least 1.";
      }
      {
        assertion = !cfg.features.importWorker || cfg.features.importWorkerConcurrency >= 1;
        message = "services.tan.features.importWorkerConcurrency must be at least 1.";
      }
    ];

    services.postgresql = lib.mkIf (cfg.database.createLocally && usesDatabase) {
      enable = true;
      extensions = ps: [
        ps.pgvector
        ps.pgroonga
        (defaultPackages.vchord.override { postgresql = config.services.postgresql.package; })
      ];
      settings.shared_preload_libraries = [ "vchord" ];
      ensureDatabases = [ cfg.database.name ];
      ensureUsers = [
        {
          name = cfg.database.user;
          ensureDBOwnership = true;
        }
      ];
    };

    systemd.services.tan-db-extensions = lib.mkIf (cfg.database.createLocally && usesDatabase) {
      description = "Ensure PostgreSQL extensions for tan are installed";
      after = [ "postgresql.service" ];
      requires = [ "postgresql.service" ];
      before = [ "tan.service" ];
      requiredBy = [ "tan.service" ];
      serviceConfig = {
        Type = "oneshot";
        RemainAfterExit = true;
        User = "postgres";
        ExecStart =
          let
            pg = config.services.postgresql.package;
            sql = "CREATE EXTENSION IF NOT EXISTS vchord CASCADE; CREATE EXTENSION IF NOT EXISTS pgroonga;";
          in
          "${pg}/bin/psql -v ON_ERROR_STOP=1 -d ${lib.escapeShellArg cfg.database.name} -c ${lib.escapeShellArg sql}";
      };
    };

    users.users = lib.mkIf (cfg.user == "tan") {
      tan = {
        isSystemUser = true;
        group = cfg.group;
        home = "/var/lib/tan";
      };
    };

    users.groups = lib.mkIf (cfg.group == "tan") {
      tan = { };
    };

    systemd.services.tan = {
      description = "tan self-hosted anime image library";
      wantedBy = [ "multi-user.target" ];
      after =
        [ "network.target" ]
        ++ lib.optional (cfg.database.createLocally && usesDatabase) "postgresql.service";
      requires = lib.optional (cfg.database.createLocally && usesDatabase) "postgresql.service";

      environment =
        {
          TAN_LISTEN_ADDR = cfg.listenAddress;
          TAN_COOKIE_NAME = cfg.cookieName;
          TAN_COOKIE_SECURE = lib.boolToString cfg.cookieSecure;
          TAN_SESSION_TTL = cfg.sessionTTL;
          TAN_AUTO_MIGRATE = lib.boolToString cfg.autoMigrate;
          TAN_TRUST_PROXY = lib.boolToString cfg.trustProxy;
          TAN_STORAGE_DIR = cfg.storageDir;
          TAN_ENABLE_FRONTEND = lib.boolToString cfg.features.frontend;
          TAN_ENABLE_API = lib.boolToString cfg.features.api;
          TAN_ENABLE_IMAGE_VARIANT_WORKER = lib.boolToString cfg.features.imageVariantWorker;
          TAN_IMAGE_VARIANT_WORKER_CONCURRENCY = toString cfg.features.imageVariantWorkerConcurrency;
          TAN_ENABLE_VALIDATION_WORKER = lib.boolToString cfg.features.validationWorker;
          TAN_VALIDATION_WORKER_CONCURRENCY = toString cfg.features.validationWorkerConcurrency;
          TAN_ENABLE_TAGGER_WORKER = lib.boolToString cfg.features.taggerWorker;
          TAN_TAGGER_WORKER_CONCURRENCY = toString cfg.features.taggerWorkerConcurrency;
          TAN_ENABLE_IMPORT_WORKER = lib.boolToString cfg.features.importWorker;
          TAN_IMPORT_WORKER_CONCURRENCY = toString cfg.features.importWorkerConcurrency;
          TAN_MODEL_CACHE_DIR = cfg.modelCacheDir;
        }
        // lib.optionalAttrs usesONNX {
          TAN_ONNXRUNTIME_LIB_PATH = onnxruntimeLibPath;
          TAN_ONNX_EXECUTION_PROVIDER = cfg.onnx.executionProvider;
          TAN_ONNX_CUDA_DEVICE_ID = toString cfg.onnx.cudaDeviceId;
          TAN_ONNX_OPENVINO_DEVICE_TYPE = cfg.onnx.openvinoDeviceType;
          TAN_ONNX_INTRA_OP_THREADS = toString cfg.onnx.intraOpThreads;
          TAN_ONNX_INTER_OP_THREADS = toString cfg.onnx.interOpThreads;
          TAN_ONNX_IDLE_TIMEOUT = cfg.onnx.idleTimeout;
        }
        // lib.optionalAttrs cfg.features.importWorker {
          TAN_GALLERY_DL_BIN = lib.getExe cfg.galleryDlPackage;
        }
        // lib.optionalAttrs cfg.features.frontend {
          TAN_STATIC_DIR = "${cfg.frontendPackage}";
        }
        // lib.optionalAttrs (cfg.trustedOrigins != [ ]) {
          TAN_TRUSTED_ORIGINS = lib.concatStringsSep "," cfg.trustedOrigins;
        }
        // lib.optionalAttrs usesDatabase {
          TAN_DATABASE_NAME = cfg.database.name;
          TAN_DATABASE_USER = cfg.database.user;
          TAN_DATABASE_PORT = toString cfg.database.port;
        }
        // lib.optionalAttrs (usesDatabase && cfg.database.url != null) {
          TAN_DATABASE_URL = cfg.database.url;
        }
        // lib.optionalAttrs (usesDatabase && cfg.database.url == null && isUnixSocket) {
          TAN_DATABASE_SOCKET = cfg.database.host;
        }
        // lib.optionalAttrs (usesDatabase && cfg.database.url == null && !isUnixSocket) {
          TAN_DATABASE_URL = "postgres://${cfg.database.user}@${cfg.database.host}:${toString cfg.database.port}/${cfg.database.name}";
        };

      serviceConfig = {
        Type = "simple";
        User = cfg.user;
        Group = cfg.group;
        ExecStart = "${lib.getExe cfg.package} serve";
        Restart = "on-failure";
        RestartSec = "5s";
        StateDirectory = "tan";
        StateDirectoryMode = "0750";

        # Hardening
        NoNewPrivileges = true;
        PrivateTmp = true;
        PrivateDevices = !usesONNX;
        ProtectSystem = "strict";
        ProtectHome = true;
        ProtectKernelTunables = true;
        ProtectKernelModules = true;
        ProtectKernelLogs = true;
        ProtectControlGroups = true;
        ProtectClock = true;
        ProtectHostname = true;
        RestrictAddressFamilies = [
          "AF_UNIX"
          "AF_INET"
          "AF_INET6"
        ];
        RestrictNamespaces = true;
        RestrictRealtime = true;
        RestrictSUIDSGID = true;
        LockPersonality = true;
        MemoryDenyWriteExecute = !usesONNX;
        SystemCallArchitectures = "native";
        SystemCallFilter = [
          "@system-service"
          "~@privileged"
          "~@resources"
        ];
        CapabilityBoundingSet = "";
        AmbientCapabilities = "";
        UMask = "0027";
      }
      // lib.optionalAttrs usesONNX {
        SupplementaryGroups = [
          "render"
          "video"
        ];
      }
      // lib.optionalAttrs (readWritePaths != [ ]) {
        ReadWritePaths = readWritePaths;
      }
      // lib.optionalAttrs (cfg.environmentFile != null) {
        EnvironmentFile = cfg.environmentFile;
      };
    };

    systemd.tmpfiles.rules =
      lib.optional usesCustomStorageDir "d '${cfg.storageDir}' 0750 ${cfg.user} ${cfg.group} -"
      ++ lib.optional usesCustomModelCacheDir "d '${cfg.modelCacheDir}' 0750 ${cfg.user} ${cfg.group} -";
  };
}
