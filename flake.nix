{
  description = "ele-a-be Hub — private control plane";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

  outputs =
    { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" ];
      forAll = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
      version = "0.19.0";
    in
    {
      packages = forAll (
        pkgs:
        let
          frontend = pkgs.buildNpmPackage {
            pname = "hub-web";
            inherit version;
            src = ./web;
            npmDepsHash = "sha256-/7VexJycO/do8vlnXZWXtEvXckYjHTbJxhO9a+qq5us=";
            nativeBuildInputs = [ pkgs.nodejs ];
            installPhase = ''
              runHook preInstall
              mkdir -p $out
              cp -r dist $out/dist
              runHook postInstall
            '';
          };
          hub = pkgs.buildGoModule {
            pname = "hub";
            inherit version;
            src = ./.;
            vendorHash = "sha256-XThTBAVyJXsAPbraZj9fcd3UBxIm21nk8odFAJkaCtw=";
            ldflags = [
              "-s"
              "-w"
              "-X main.version=${version}"
            ];
            preBuild = ''
              rm -rf web/dist
              cp -r ${frontend}/dist web/dist
            '';
            meta.mainProgram = "hub";
          };
        in
        {
          default = hub;
          inherit hub frontend;
        }
      );

      checks = forAll (pkgs: {
        default = self.packages.${pkgs.stdenv.hostPlatform.system}.default;
      });

      devShells = forAll (pkgs: {
        default = pkgs.mkShell {
          packages = [
            pkgs.go
            pkgs.gopls
            pkgs.nodejs
          ];
        };
      });
    };
}
