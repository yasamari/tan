{ ... }:
{
  perSystem =
    {
      pkgs,
      lib,
      self',
      ...
    }:
    let
      version = "0.1.0";

      vchord = pkgs.callPackage ./vchord.nix {
        postgresql = pkgs.postgresql;
      };

      onnxruntimeLib = "${pkgs.onnxruntime}/lib/libonnxruntime${pkgs.stdenv.hostPlatform.extensions.sharedLibrary}";

      tan-gallery-dl = pkgs.gallery-dl.overridePythonAttrs (old: {
        dependencies =
          (old.dependencies or [ ])
          ++ [
            pkgs.python3Packages.psycopg
          ]
          ++ lib.optional (pkgs.python3Packages ? psycopg-c) pkgs.python3Packages.psycopg-c;
        pythonImportsCheck = (old.pythonImportsCheck or [ ]) ++ [ "psycopg" ];
      });

      tan-backend = pkgs.buildGoModule {
        pname = "tan-backend";
        inherit version;
        src = ../backend;
        subPackages = [ "cmd/tan" ];
        vendorHash = "sha256-3vqlarDGBz+xd2HT/GH95F3aox1p6cmUKNdklsZHTvo=";

        nativeBuildInputs = [ pkgs.pkg-config ];
        buildInputs = [ pkgs.vips ];

        meta = with lib; {
          description = "Self-hosted anime image library backend server";
          mainProgram = "tan";
          license = licenses.mit;
        };
      };

      tan-frontend = pkgs.stdenv.mkDerivation (finalAttrs: {
        pname = "tan-frontend";
        inherit version;
        src = ../frontend;

        pnpmDeps = pkgs.fetchPnpmDeps {
          inherit (finalAttrs) pname version src;
          pnpm = pkgs.pnpm;
          fetcherVersion = 5;
          hash = "sha256-7D524n4jHsbHRUWG1YeyfnW4krFFTi9jsXRXBBAkGxI=";
        };

        nativeBuildInputs = [
          pkgs.nodejs
          pkgs.pnpm
          pkgs.pnpmConfigHook
        ];

        buildPhase = ''
          runHook preBuild
          pnpm build
          runHook postBuild
        '';

        installPhase = ''
          runHook preInstall
          mkdir -p "$out"
          cp -r build/* "$out/"
          runHook postInstall
        '';

        meta = with lib; {
          description = "Self-hosted anime image library SPA frontend";
          license = licenses.mit;
        };
      });

      tan = pkgs.symlinkJoin {
        name = "tan-${version}";
        paths = [ tan-backend ];
        nativeBuildInputs = [ pkgs.makeWrapper ];
        postBuild = ''
          mkdir -p "$out/share/tan"
          ln -s "${tan-frontend}" "$out/share/tan/www"
          wrapProgram "$out/bin/tan" \
            --set-default TAN_STATIC_DIR "$out/share/tan/www" \
            --set-default TAN_ONNXRUNTIME_LIB_PATH "${onnxruntimeLib}" \
            --set-default TAN_GALLERY_DL_BIN "${lib.getExe tan-gallery-dl}"
        '';
        meta = tan-backend.meta;
      };

      hash-password = pkgs.writeShellApplication {
        name = "tan-hash-password";
        runtimeInputs = [ pkgs.mkpasswd ];
        text = ''
          if [ -t 0 ] || [ $# -gt 0 ]; then
            exec mkpasswd -m bcrypt -R 12 "$@"
          else
            exec mkpasswd -m bcrypt -R 12 -s
          fi
        '';
      };
    in
    {
      packages = {
        inherit
          tan-backend
          tan-frontend
          tan-gallery-dl
          tan
          vchord
          ;
        default = tan;
      };

      apps.hash-password = {
        type = "app";
        program = lib.getExe hash-password;
      };
    };
}
