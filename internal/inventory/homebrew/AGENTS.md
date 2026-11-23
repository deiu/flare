# internal/inventory/homebrew: the Homebrew scan

Reads the Cellar and Caskroom folders and never runs `brew`. It gives one formula or cask component per installed version folder. `CaskTokens` gives the installed cask tokens before the resolve.
