# internal/lock: the single-run lock

An advisory file lock that lets one process at a time work on a state. Both `flare-pipeline` (a run or an upload; `upload` exits 3 while a run holds it) and `flare-engine` (the engine lock) use it, so its message names neither.
