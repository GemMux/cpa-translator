> [!IMPORTANT]
> **Target the `develop` branch (not `main`)** — `main` is reserved exclusively for release merges from `develop`. All upstream ports, protocol bugfixes, tests, and dependency PRs must target `develop`.
> **请将目标分支设为 `develop`（而非 `main`）** — `main` 仅用于从 `develop` 合并发布正式版本。

## Summary

<!-- Describe what this PR ports or fixes and why. -->

## Verification Checklist

- [ ] Target branch is set to `develop` (not `main`)
- [ ] Changes stay strictly within retained Google Gemini / Interactions translator, thinking, and signature paths
- [ ] `builtin.SetExternalPreviousResponseResolver` and zero pruned provider/server dependencies are preserved
- [ ] `.github/upstream-sync-base` updated (if porting upstream `router-for-me/CLIProxyAPI` commits)
- [ ] `go vet ./...` and `go test -race -count=1 ./...` pass
