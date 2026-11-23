# internal/gocall: the Go call check

Runs the govulncheck source analysis on a Go module against Flare's Go records, in a child process, and says which vulnerable functions the code calls.

- `Main` is the hidden `gocall` subcommand of `flare-engine` and `flare-harness`, the child process. It is not for people.
- `MainForTests` (`testmain.go`) lets a test binary stand in for the child.
