{inputs, ...}: {
  imports = [inputs.treefmt-nix.flakeModule];

  perSystem = {
    lib,
    opcov,
    ...
  }: {
    treefmt = {
      projectRootFile = "flake.nix";
      settings.excludes = ["vendor/**"];
      programs = {
        actionlint.enable = true;
        alejandra.enable = true;
        gofmt.enable = true;
        just.enable = true;
        rustfmt = {
          enable = true;
          package = opcov.rustToolchain;
          inherit ((lib.importTOML ../Cargo.toml).workspace.package) edition;
        };
        taplo.enable = true;
        yamlfmt = {
          enable = true;
          settings.formatter.retain_line_breaks_single = true;
        };
      };
    };
  };
}
