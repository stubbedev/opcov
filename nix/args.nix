{inputs, ...}: {
  perSystem = {pkgs, ...}: {
    _module.args.opcov = import ./build.nix {inherit (inputs) crane devtools rust-overlay;} pkgs;
  };
}
