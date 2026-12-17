# claude-plugin: the Claude directory plugin

The plugin folder submitted to Anthropic's directory (`claude.ai/directory/manage`). It packages Flare's local MCP server for Claude Code and for Cowork on the Mac. Chat on claude.ai ignores a local server.

## Layout

- `.claude-plugin/plugin.json`: the manifest the directory and every Claude app read.
- `.mcp.json`: starts `server/flare-mcp`, which `exec`s the installed `/Applications/Flare.app/.../flare-engine mcp`. Same reason as the Desktop Extension: the plugin never ships or runs an older engine than the app.
- `skills/fix-with-flare/`: when and how to use the `flare_*` tools.
- `LICENSE`, `README.md`, `icon.png`: what the directory listing needs.

`scripts/build-mcpb.sh` copies `server/flare-mcp` into `build/Flare.mcpb`. This folder is the only committed copy of that launcher.

## Rules

- No top-level `bin/`: that stops Cowork and claude.ai from installing the plugin.
- No remote MCP URL: findings stay on the Mac (`docs/conventions/inventory-stays-on-the-mac.md`).
- Raise `version` in `plugin.json` when the plugin folder changes for a directory release.
- Before a submit, run `claude plugin validate --profile directory ./claude-plugin` from the repo root.

## Owner steps after this folder exists

Submit from a paid Claude account at `claude.ai/directory/manage`: Plugin bundle, repository `deiu/flare`, plugin path `claude-plugin`. The launcher reaches outside the plugin into `/Applications/Flare.app`; the directory may hold that for a human reviewer. An agent never submits.
