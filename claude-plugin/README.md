# Flare

![Flare](icon.png)

Flare is a menu bar app for developers on macOS. It tells you which known vulnerabilities affect the tools on your Mac, the dependencies in your code, and your Docker images. It says how urgent each one is, and what to do.

This Claude plugin starts Flare's local MCP server. Claude can then read your findings and help you fix them. The server runs on your Mac. It uses the engine inside the installed Flare app, so it never ships a second copy of the engine.

## Requirements

1. Install [Flare](https://flarescan.dev) in `/Applications`.
2. Open Flare and turn on agent access in Settings, Agent Access. The app asks you before it turns access on.
3. Add this plugin in Claude Code or in Cowork on your Mac. Chat on claude.ai does not start a local MCP server.

## What Claude can do

With agent access on, Claude can list the updates to do, open one update, read a finding, follow a repo fix plan, mark a finding as not relevant, and run a dry scan to check that a fix worked. Flare never runs a fix itself. You or Claude run the commands it names.

## Privacy

Flare matches on your Mac. The MCP tools give findings to Claude on the same Mac. Those findings can then go to your model provider. Turn agent access off when you do not want that.

## License

MIT. The LICENSE file in this folder is the full text.
