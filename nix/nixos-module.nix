{ self }:
{ config, lib, pkgs, ... }:
let
  cfg = config.services.tan;
  system = pkgs.stdenv.hostPlatform.system;
  defaultPackages = self.packages.${system};
  usesDatabase = cfg.features.api || cfg.features.imageVariantWorker;
  usesStorage = cfg.features.api || cfg.features.imageVariantWorker;
  isUnixSocket = lib.hasPrefix "/" cfg.database.host;
  usesCustomStorageDir =
    usesStorage
    && cfg.storageDir != "/var/lib/tan"
    && !lib.hasPrefix "/var/lib/tan/" cfg.storageDir;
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

    allowRegistration = lib.mkOption {
      type = lib.types.bool;
      default = false;
      description = "Whether to allow new user registration after the initial admin user has been created.";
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

    maxUploadBytes = lib.mkOption {
      type = lib.types.int;
      default = 50 * 1024 * 1024;
      description = "Maximum allowed size in bytes for a single uploaded image file.";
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
    };

    environmentFile = lib.mkOption {
      type = lib.types.nullOr lib.types.path;
      default = null;
      description = "Optional environment file containing secrets (e.g. TAN_DATABASE_URL).";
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
        assertion = cfg.features.frontend || cfg.features.api || cfg.features.imageVariantWorker;
        message = "services.tan.features must enable at least one feature (frontend, api, or imageVariantWorker).";
      }
      {
        assertion = !cfg.features.imageVariantWorker || cfg.features.imageVariantWorkerConcurrency >= 1;
        message = "services.tan.features.imageVariantWorkerConcurrency must be at least 1.";
      }
    ];

    services.postgresql = lib.mkIf (cfg.database.createLocally && usesDatabase) {
      enable = true;
      ensureDatabases = [ cfg.database.name ];
      ensureUsers = [
        {
          name = cfg.database.user;
          ensureDBOwnership = true;
        }
      ];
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
          TAN_ALLOW_REGISTRATION = lib.boolToString cfg.allowRegistration;
          TAN_AUTO_MIGRATE = lib.boolToString cfg.autoMigrate;
          TAN_TRUST_PROXY = lib.boolToString cfg.trustProxy;
          TAN_STORAGE_DIR = cfg.storageDir;
          TAN_MAX_UPLOAD_BYTES = toString cfg.maxUploadBytes;
          TAN_ENABLE_FRONTEND = lib.boolToString cfg.features.frontend;
          TAN_ENABLE_API = lib.boolToString cfg.features.api;
          TAN_ENABLE_IMAGE_VARIANT_WORKER = lib.boolToString cfg.features.imageVariantWorker;
          TAN_IMAGE_VARIANT_WORKER_CONCURRENCY = toString cfg.features.imageVariantWorkerConcurrency;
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
        PrivateDevices = true;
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
        MemoryDenyWriteExecute = true;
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
      // lib.optionalAttrs usesCustomStorageDir {
        ReadWritePaths = [ cfg.storageDir ];
      }
      // lib.optionalAttrs (cfg.environmentFile != null) {
        EnvironmentFile = cfg.environmentFile;
      };
    };

    systemd.tmpfiles.rules = lib.mkIf usesCustomStorageDir [
      "d '${cfg.storageDir}' 0750 ${cfg.user} ${cfg.group} -"
    ];
  };
}
