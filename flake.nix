{
  description = "erv の開発環境";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";

  outputs =
    { nixpkgs, ... }:
    let
      forAllSystems = nixpkgs.lib.genAttrs [
        "aarch64-darwin"
        "x86_64-linux"
      ];
      pkgsFor = system: import nixpkgs { inherit system; };
    in
    {
      devShells = forAllSystems (
        system:
        let
          pkgs = pkgsFor system;
          checkTools = [
            # erv は git の履歴から宣言型のスキーマを読み、テストは git のリポジトリを組む
            pkgs.git
            pkgs.go_1_27
            pkgs.go-task
            pkgs.golangci-lint
            pkgs.lefthook
            pkgs.python314
            pkgs.uv
            pkgs.nixfmt
            # 書き出す画面（web/）を React と Vite で作る（#15）
            pkgs.nodejs_26
            pkgs.pnpm_12
          ];
          checkEnv = {
            GOTOOLCHAIN = "local";
            UV_PYTHON_DOWNLOADS = "never";
            UV_PYTHON_PREFERENCE = "only-system";
          };
        in
        {
          # 画面の画像と動画を撮る道具は手元だけに入れる（#25）。CI では撮らないので ci には入れない
          # ブラウザは playwright-core と同じ版の Playwright の chromium を Nix から使い、ネットから落とさない
          default = pkgs.mkShellNoCC (
            checkEnv
            // {
              packages = checkTools ++ [ pkgs.ffmpeg-headless ];
              PLAYWRIGHT_BROWSERS_PATH = pkgs.playwright-driver.browsers.override {
                withChromium = false;
                withFirefox = false;
                withWebkit = false;
              };
              PLAYWRIGHT_SKIP_VALIDATE_HOST_REQUIREMENTS = "true";
            }
          );
          # go test -race は Linux では cgo と C のコンパイラが要る（macOS では要らない）
          # mkShell にすると macOS で xcrun が入れ替わり git が動かなくなるので、Linux にだけ C のコンパイラを足す
          ci = pkgs.mkShellNoCC (
            checkEnv
            // {
              packages = checkTools ++ pkgs.lib.optional pkgs.stdenv.hostPlatform.isLinux pkgs.stdenv.cc;
            }
          );
        }
      );

      formatter = forAllSystems (system: (pkgsFor system).nixfmt-tree);
    };
}
