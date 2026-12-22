{
  crane,
  devtools,
  rust-overlay,
}: pkgs: let
  inherit (pkgs) lib;
  inherit (pkgs.stdenv) hostPlatform;
  inherit ((lib.importTOML ../Cargo.toml).workspace.package) repository version;
  description = "Opcode-level line, branch-outcome and loop coverage for PHP";

  rustToolchain = (rust-overlay.lib.mkRustBin {} pkgs).selectLatestNightlyWith (toolchain:
    toolchain.default.override {
      extensions = [
        "miri"
        "rust-analyzer"
        "rust-src"
        "rustc-codegen-cranelift-preview"
      ];
    });

  craneLib = ((crane.mkLib pkgs).overrideToolchain rustToolchain).overrideScope (_: _: {
    stdenvSelector = p:
      if p.stdenv.hostPlatform.isLinux
      then p.stdenvAdapters.useMoldLinker p.clangStdenv
      else p.clangStdenv;
  });

  cargoEnv = {
    CARGO_BUILD_RUSTFLAGS = "-Zthreads=8";
  };

  phpEnv = php: {
    PHP_CONFIG = "${lib.getDev php.unwrapped}/bin/php-config";
    PHP_RUN_TESTS = "${lib.getDev php.unwrapped}/lib/build/run-tests.php";
  };

  extensionPath = extension: "${extension}/lib/php/extensions/${extension.extensionName}.so";

  phptEnv = php:
    phpEnv php
    // {
      OPCOV_PCNTL_EXTENSION = extensionPath php.extensions.pcntl;
    }
    // lib.optionalAttrs (php.extensions ? opcache) {
      OPCOV_OPCACHE_EXTENSION = extensionPath php.extensions.opcache;
    }
    // lib.optionalAttrs (!php.extensions.pcov.meta.broken) {
      OPCOV_PCOV_EXTENSION = extensionPath php.extensions.pcov;
    }
    // lib.optionalAttrs (!php.extensions.xdebug.meta.broken) {
      OPCOV_XDEBUG_EXTENSION = extensionPath php.extensions.xdebug;
    };

  sources = lib.fileset.unions [
    (craneLib.fileset.commonCargoSources ../.)
    ../crates
    ../schema
    ../.config
    ../tests/phpt/keys/fixtures
    ../docs/cli.md
    ../docs/troubleshooting.md
  ];

  commonArgs =
    cargoEnv
    // {
      pname = "opcov";
      inherit version;
      src = lib.fileset.toSource {
        root = ../.;
        fileset = sources;
      };
      strictDeps = true;
      nativeBuildInputs = [pkgs.rustPlatform.bindgenHook];
    };

  cargoArtifacts = craneLib.buildDepsOnly commonArgs;

  meta = {
    homepage = repository;
    license = lib.licenses.mit;
    platforms = lib.platforms.unix;
  };

  extension = php: features:
    craneLib.buildPackage (commonArgs
      // phpEnv php
      // {
        pname = "opcov-ext";
        inherit cargoArtifacts;
        cargoExtraArgs = lib.concatStringsSep " " (["--locked" "--package" "opcov-ext"] ++ map (feature: "--features ${feature}") features);
        doCheck = false;
        postInstall = ''
          mkdir -p "$out/lib/php/extensions"
          mv "$out/lib/libopcov_ext${hostPlatform.extensions.sharedLibrary}" "$out/lib/php/extensions/opcov.so"
        '';
        passthru.extensionName = "opcov";
        meta =
          meta
          // {
            description = "${description} (PHP extension for PHP ${php.version}${lib.optionalString php.ztsSupport " ZTS"})";
          };
      });

  inherit (devtools.packages.${hostPlatform.system}) go;

  cli = pkgs.buildGoModule.override {inherit go;} {
    pname = "opcov-cli";
    inherit version;
    src = lib.fileset.toSource {
      root = ../.;
      fileset =
        lib.fileset.difference
        (lib.fileset.unions [../go.mod ../go.sum ../cmd ../internal])
        (lib.fileset.fileFilter (file: lib.hasSuffix "_test.go" file.name) ../.);
    };
    vendorHash = "sha256-fAOP5f3vxL5Ef9Tx1phzmOkmNRlEZfhfaczfu6vYSdI=";
    subPackages = ["cmd/opcov"];
    env.CGO_ENABLED = "0";
    ldflags = ["-s" "-w" "-X main.version=${version}"];
    doCheck = false;
    meta =
      meta
      // {
        inherit description;
        mainProgram = "opcov";
      };
  };
in {
  inherit cargoArtifacts cargoEnv cli commonArgs craneLib extension go phpEnv phptEnv repository rustToolchain sources version;
}
