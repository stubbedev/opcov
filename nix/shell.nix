{
  perSystem = {
    config,
    lib,
    opcov,
    phpAsan,
    phpBuilds,
    phpDebug,
    phpShell,
    phpVmBuilds,
    pkgs,
    self',
    ...
  }: let
    inherit (pkgs.stdenv) hostPlatform;

    shell = {
      php,
      checks ? {},
      packages ? [],
      env ? {},
    }:
      (opcov.craneLib.devShell.override {
        mkShell = pkgs.mkShell.override {
          stdenv = opcov.craneLib.stdenvSelector pkgs;
        };
      }) {
        inherit checks;

        packages = with pkgs;
          [
            config.treefmt.build.wrapper
            cargo-deny
            cargo-fuzz
            cargo-nextest
            cargo-shear
            sccache
            bacon
            just
            jq
            git
            gh
            mago
            opcov.go
            gopls
            golangci-lint
            rustPlatform.bindgenHook
          ]
          ++ packages;

        env =
          opcov.cargoEnv
          // opcov.phptEnv php
          // {
            RUSTC_WRAPPER = lib.getExe pkgs.sccache;
            CGO_ENABLED = "0";
            GOTOOLCHAIN = "local";
          }
          // env;
      };

    shellFor = php:
      shell {
        inherit php;
        inherit (self') checks;
        packages = [php php.packages.composer];
      };
  in {
    devShells =
      {default = shellFor phpShell;}
      // lib.mapAttrs (_: shellFor) (phpBuilds // phpVmBuilds)
      // lib.optionalAttrs (hostPlatform.isLinux && hostPlatform.isx86_64) {
        php85-debug = shell {
          php = phpDebug;
          packages = [phpDebug.unwrapped pkgs.valgrind];
          env = {
            USE_TRACKED_ALLOC = "1";
            VALGRIND_OPTS = lib.concatStringsSep " " [
              "--leak-check=full"
              "--track-origins=yes"
              "--keep-debuginfo=yes"
              "--trace-children-skip=/bin/*,/sbin/*,/usr/*,*/${opcov.cli.meta.mainProgram}"
              "--suppressions=${pkgs.writeText "opcov-valgrind.supp" ''
                # std keeps a thread's handle in a TLS slot (pointing past the Arc header) until a pthread key destructor runs, which never happens for the main thread; report::digests creates the handle through std::thread::scope.
                {
                   rust-std-main-thread-handle
                   Memcheck:Leak
                   match-leak-kinds: possible
                   fun:malloc
                   ...
                   fun:_RNvNtNtCs*_3std6thread7current12init_current
                }
                # glibc caches the stacks of joined threads for reuse, and a cached thread's TLS vector is referenced only from its thread control block in that stack; report::digests joins every thread it spawns.
                {
                   glibc-cached-thread-tls-vector
                   Memcheck:Leak
                   match-leak-kinds: possible
                   fun:calloc
                   fun:allocate_dtv
                   fun:_dl_allocate_tls
                   fun:pthread_create@@GLIBC_*
                }
                # Xdebug's MINIT reads /proc/self/mountinfo into an 8 KiB stack buffer and splits it as a C string; a mountinfo of 8 KiB or more leaves the buffer without a terminating NUL, so the split reads past it. compat/xdebug-develop.phpt loads Xdebug in a child PHP.
                {
                   xdebug-mountinfo-unterminated
                   Memcheck:Cond
                   ...
                   fun:read_systemd_private_tmp_directory
                }
              ''}"
            ];
          };
        };
        php85-asan = shell {
          php = phpAsan;
          packages = [phpAsan.unwrapped];
          env = {
            CARGO_BUILD_TARGET = hostPlatform.rust.rustcTarget;
            CARGO_UNSTABLE_BUILD_STD = "std";
            CARGO_PROFILE_DEV_CODEGEN_BACKEND = "llvm";
            RUSTFLAGS = "-Zsanitizer=address ${opcov.cargoEnv.CARGO_BUILD_RUSTFLAGS}";
            CFLAGS = "-fsanitize=address,undefined -fno-sanitize=object-size -fno-sanitize-recover=undefined -fno-omit-frame-pointer";
            NIX_CFLAGS_COMPILE = "-DZEND_TRACK_ARENA_ALLOC";
            USE_ZEND_ALLOC = "0";
            ZEND_DONT_UNLOAD_MODULES = "1";
            ASAN_OPTIONS = "detect_leaks=1:abort_on_error=1";
            UBSAN_OPTIONS = "print_stacktrace=1:halt_on_error=1";
            TEST_PHP_ARGS = "--asan";
          };
        };
      };
  };
}
