# internal/inventory/runtimes: the runtime scan

Finds node, python and the Go standard library from nvm, pyenv, asdf, Homebrew, the official installers, the Command Line Tools and the Go module cache (manager `gotoolchain`), and never runs them.

- `ToolchainFolder(home)` is the `<home>/go/pkg/mod/golang.org` folder that it reads. The engine also gives it to the toolchain command check of `internal/finding`.
