import Darwin
import Darwin.bsm.libbsm
import Foundation

/// Safe local process context captured at the moment a live network flow
/// matches a rule.
///
/// Only non-secret identity fields are extracted (PID, binary path, enclosing
/// app bundle, script file or safe tool subcommand, working directory, and
/// parent process chain). Environment variables, raw inline code, URLs, and
/// arbitrary command-line flags or credentials are never read or forwarded.
public struct ProcessContext: Codable, Equatable, Sendable {
    /// Process ID from the flow's audit token.
    public let pid: Int32?
    /// Full path to the running binary verified against the audit token.
    public let executablePath: String?
    /// Enclosing `.app` bundle name (from the binary or an ancestor app), if any.
    public let appName: String?
    /// Safe script path, Python `-m` module, or package/build subcommand.
    public let script: String?
    /// Current working directory of the process when the connection matched.
    public let workingDirectory: String?
    /// Concise ancestor chain leading to this process (for example `"Cursor → zsh"`).
    public let parentProcess: String?

    public init(
        pid: Int32? = nil,
        executablePath: String? = nil,
        appName: String? = nil,
        script: String? = nil,
        workingDirectory: String? = nil,
        parentProcess: String? = nil
    ) {
        self.pid = pid
        self.executablePath = executablePath
        self.appName = appName
        self.script = script
        self.workingDirectory = workingDirectory
        self.parentProcess = parentProcess
    }

    public var isEmpty: Bool {
        pid == nil && executablePath == nil && appName == nil && script == nil
            && workingDirectory == nil && parentProcess == nil
    }

    /// Captures process context synchronously from a live flow's `audit_token_t`.
    ///
    /// Called only after a flow matches a filter rule, never on routine traffic.
    /// Uses in-kernel `libproc` and `sysctl` lookups only, and re-verifies the
    /// audit token after reading PID-indexed fields so a recycled PID can never
    /// attach context from an unrelated process.
    public static func inspect(auditTokenData: Data?) -> ProcessContext? {
        guard let data = auditTokenData,
              data.count == MemoryLayout<audit_token_t>.size else {
            return nil
        }

        var token = audit_token_t()
        _ = withUnsafeMutableBytes(of: &token) { dst in
            data.copyBytes(to: dst)
        }

        let pid = audit_token_to_pid(token)
        let uid = audit_token_to_euid(token)
        let execPath = resolveExecutablePath(token: &token)
        let execName = execPath?.split(separator: "/").last.map(String.init)
        let directApp = execPath.flatMap(appBundleName(from:))

        var script: String?
        var cwd: String?
        var parentChain: String?
        var ancestorApp: String?

        if pid > 0 {
            if let argv = readArgv(pid: pid) {
                script = extractScript(executableName: execName, argv: argv)
            }
            cwd = readWorkingDirectory(pid: pid)
            let ancestry = readAncestry(pid: pid, expectedUID: uid)
            parentChain = ancestry.parentChain
            ancestorApp = ancestry.appName

            // Re-verify the exact audit token generation after PID-indexed
            // reads so a fast process exit + PID reuse cannot misattribute
            // another process's arguments, cwd, or parent.
            if let verifiedPath = resolveExecutablePath(token: &token) {
                if let execPath, verifiedPath != execPath {
                    script = nil
                    cwd = nil
                    parentChain = nil
                    ancestorApp = nil
                }
            } else {
                // Process already exited before we finished inspecting it;
                // keep only what the audit token itself proved.
                script = nil
                cwd = nil
                parentChain = nil
                ancestorApp = nil
            }
        }

        let ctx = ProcessContext(
            pid: pid > 0 ? pid : nil,
            executablePath: sanitizeField(execPath, maxLength: 512),
            appName: sanitizeField(directApp ?? ancestorApp, maxLength: 128),
            script: sanitizeField(script, maxLength: 256),
            workingDirectory: sanitizeField(cwd, maxLength: 512),
            parentProcess: sanitizeField(parentChain, maxLength: 160)
        )
        return ctx.isEmpty ? nil : ctx
    }

    // MARK: - Pure parsing helpers (unit tested directly)

    /// Extracts the outermost `.app` bundle display name from an executable path.
    ///
    /// For example, `/Applications/Cursor.app/Contents/Frameworks/Cursor Helper.app/...`
    /// returns `"Cursor"`.
    public static func appBundleName(from path: String) -> String? {
        for component in path.split(separator: "/") {
            if component.hasSuffix(".app") && component.count > 4 {
                let name = String(component.dropLast(4))
                if !name.isEmpty { return name }
            }
        }
        return nil
    }

    /// Extracts a safe script path, module name, or tool subcommand from `argv`
    /// without returning arbitrary CLI flags, URLs, inline code, or credentials.
    public static func extractScript(executableName: String?, argv: [String]) -> String? {
        guard argv.count > 1 else { return nil }
        let rawName = (executableName ?? argv[0].split(separator: "/").last.map(String.init) ?? "").lowercased()
        guard !rawName.isEmpty else { return nil }
        let args = Array(argv.dropFirst())

        if isTransferTool(rawName) {
            // Never copy URLs, headers, or auth flags from transfer utilities.
            return nil
        }

        if isInterpreter(rawName) {
            return extractInterpreterTarget(tool: rawName, args: args)
        }

        if isSubcommandTool(rawName) {
            return extractSubcommand(tool: rawName, args: args)
        }

        return nil
    }

    /// Parses `argv[0..<argc]` from a raw `KERN_PROCARGS2` buffer, stopping
    /// immediately after `argc` arguments so environment variables are never read.
    package static func parseProcArgs2(_ buffer: Data) -> [String]? {
        let headerSize = MemoryLayout<Int32>.size
        guard buffer.count >= headerSize else { return nil }

        let argc: Int32 = buffer.withUnsafeBytes { raw in
            raw.loadUnaligned(as: Int32.self)
        }
        guard argc > 0, argc <= 512 else { return nil }

        let bytes = [UInt8](buffer)
        var i = headerSize

        // Skip saved exec_path string up to its NUL terminator.
        while i < bytes.count && bytes[i] != 0 { i += 1 }
        // Skip padding NULs between exec_path and argv[0].
        while i < bytes.count && bytes[i] == 0 { i += 1 }

        let limit = min(Int(argc), 32)
        var argv: [String] = []
        argv.reserveCapacity(limit)

        while i < bytes.count && argv.count < limit {
            let start = i
            while i < bytes.count && bytes[i] != 0 { i += 1 }
            let arg = String(decoding: bytes[start..<i], as: UTF8.self)
            argv.append(arg)
            i += 1
        }
        return argv.isEmpty ? nil : argv
    }

    /// Collapses a bottom-up list of ancestor `(name, path)` pairs into a concise
    /// display chain (top-down, skipping `launchd` and deduplicating app helpers)
    /// and identifies the nearest enclosing `.app` name.
    package static func formatAncestry(_ ancestors: [(name: String, path: String)]) -> (parentChain: String?, appName: String?) {
        var appName: String?
        var labels: [String] = []
        for entry in ancestors {
            let lower = entry.name.lowercased()
            if lower == "launchd" || lower.isEmpty { continue }
            let bundleApp = appBundleName(from: entry.path)
            if appName == nil, let bundleApp {
                appName = bundleApp
            }
            let label = bundleApp ?? entry.name
            if labels.last != label {
                labels.append(label)
            }
            if labels.count >= 3 { break }
        }
        guard !labels.isEmpty else { return (nil, appName) }
        // Reverse from bottom-up (immediate parent first) to top-down ("Cursor → zsh").
        let chain = labels.reversed().joined(separator: " → ")
        return (chain, appName)
    }

    // MARK: - Interpreter & subcommand classifiers

    private static let interpreterNames: Set<String> = [
        "sh", "bash", "zsh", "fish", "dash", "csh", "tcsh", "ksh",
        "python", "python2", "python3", "pypy", "pypy3",
        "node", "nodejs", "deno", "bun",
        "ruby", "irb", "perl", "php", "lua", "osascript", "swift",
    ]

    private static let interpreterVersionedPrefixes = [
        "python", "pypy", "ruby", "perl", "php", "node",
    ]

    private static let subcommandToolNames: Set<String> = [
        "npm", "npx", "pnpm", "pnpx", "yarn", "yarnpkg", "corepack",
        "pip", "pip3", "pipx", "uv", "poetry", "pdm", "conda", "mamba",
        "cargo", "rustc", "rustup", "go", "gem", "bundle", "bundler", "rake",
        "composer", "mvn", "gradle", "gradlew", "sbt", "nuget",
        "brew", "make", "cmake", "ninja", "bazel", "just", "mise", "asdf",
        "git", "gh", "docker", "podman", "kubectl", "helm", "terraform", "ansible",
        "dotnet",
    ]

    private static let transferToolNames: Set<String> = [
        "curl", "wget", "http", "https", "xh",
        "nc", "ncat", "netcat", "socat", "telnet", "ftp", "sftp", "scp", "rsync", "ssh",
        "dig", "nslookup", "host", "openssl",
    ]

    private static func isInterpreter(_ name: String) -> Bool {
        if interpreterNames.contains(name) { return true }
        return matchesVersioned(name, prefixes: interpreterVersionedPrefixes)
    }

    private static func isSubcommandTool(_ name: String) -> Bool {
        if subcommandToolNames.contains(name) { return true }
        return matchesVersioned(name, prefixes: ["pip"])
    }

    private static func isTransferTool(_ name: String) -> Bool {
        transferToolNames.contains(name)
    }

    private static func matchesVersioned(_ name: String, prefixes: [String]) -> Bool {
        for prefix in prefixes where name.hasPrefix(prefix) {
            let suffix = name.dropFirst(prefix.count)
            guard let first = suffix.first, first.isNumber else { continue }
            if suffix.allSatisfy({ $0.isNumber || $0 == "." }) { return true }
        }
        return false
    }

    /// Flags that consume the immediately following argv token as a flag value
    /// rather than the target script path.
    private static let valueTakingFlags: Set<String> = [
        "-r", "--require", "--import", "--loader", "--experimental-loader",
        "--conditions", "-C", "--env-file", "--env-file-if-exists",
        "--openssl-config", "--icu-data-dir", "--title", "--redirect-warnings",
        "--diagnostic-dir", "--cpu-prof-dir", "--heap-prof-dir",
        "-W", "-X", "-I", "-o", "-f", "-l", "--cwd", "--config",
    ]

    private static func extractInterpreterTarget(tool: String, args: [String]) -> String? {
        var i = 0
        while i < args.count {
            let arg = args[i]
            if arg == "--" {
                if i + 1 < args.count {
                    return safeScriptToken(args[i + 1])
                }
                return nil
            }
            // Deno and Bun often take a subcommand (`run`, `test`, `exec`) before the script.
            if (tool == "deno" || tool == "bun"), i == 0,
               ["run", "test", "exec", "x", "install", "add"].contains(arg) {
                if arg == "run" || arg == "test" {
                    i += 1
                    continue
                }
                return "\(tool) \(arg)"
            }
            if arg == "-e" || arg == "--eval" || arg == "-p" || arg == "--print" {
                return "inline script (\(arg))"
            }
            if arg == "-c" {
                return "inline command (-c)"
            }
            if arg == "-m" {
                if i + 1 < args.count, let mod = safeModuleName(args[i + 1]) {
                    return "-m \(mod)"
                }
                return nil
            }
            if arg.hasPrefix("-") {
                if !arg.contains("=") && valueTakingFlags.contains(arg) {
                    i += 2
                } else {
                    i += 1
                }
                continue
            }
            return safeScriptToken(arg)
        }
        return nil
    }

    private static func extractSubcommand(tool: String, args: [String]) -> String? {
        var tokens: [String] = []
        var i = 0
        while i < args.count && tokens.count < 2 {
            let arg = args[i]
            if arg == "--" { break }
            if arg.hasPrefix("-") {
                if !arg.contains("=") && ["-C", "-f", "-p", "--prefix", "--cwd", "--dir", "--manifest-path", "--context", "-n", "--namespace"].contains(arg) {
                    i += 2
                } else {
                    i += 1
                }
                continue
            }
            guard let safe = safeSubcommandToken(arg) else { break }
            tokens.append(safe)
            // Only keep a second token for `run <script>`, `exec <cmd>`, or `compose <subcmd>`.
            if tokens.count == 1 && !["run", "exec", "x", "compose", "buildx"].contains(safe) {
                break
            }
            i += 1
        }
        guard !tokens.isEmpty else { return nil }
        return "\(tool) \(tokens.joined(separator: " "))"
    }

    private static func safeScriptToken(_ token: String) -> String? {
        let trimmed = token.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, trimmed.count <= 256 else { return nil }
        // Reject URLs, inline assignments, and control characters.
        if trimmed.contains("://") || trimmed.contains("=") || trimmed.contains("\n") || trimmed.contains("\r") {
            return nil
        }
        return trimmed
    }

    private static func safeModuleName(_ token: String) -> String? {
        let trimmed = token.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, trimmed.count <= 100 else { return nil }
        let allowed = CharacterSet.alphanumerics.union(CharacterSet(charactersIn: "._-"))
        guard trimmed.unicodeScalars.allSatisfy({ allowed.contains($0) }) else { return nil }
        return trimmed
    }

    private static func safeSubcommandToken(_ token: String) -> String? {
        let trimmed = token.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty, trimmed.count <= 64 else { return nil }
        if trimmed.contains("://") || trimmed.contains("=") || trimmed.contains("@") || trimmed.contains("/") {
            return nil
        }
        let allowed = CharacterSet.alphanumerics.union(CharacterSet(charactersIn: "._-:"))
        guard trimmed.unicodeScalars.allSatisfy({ allowed.contains($0) }) else { return nil }
        return trimmed
    }

    private static func sanitizeField(_ value: String?, maxLength: Int) -> String? {
        guard let raw = value?.trimmingCharacters(in: .whitespacesAndNewlines), !raw.isEmpty else {
            return nil
        }
        let cleaned = String(raw.unicodeScalars.filter { $0.value >= 0x20 && $0.value != 0x7F })
        guard !cleaned.isEmpty else { return nil }
        if cleaned.count <= maxLength { return cleaned }
        return String(cleaned.prefix(maxLength - 1)) + "…"
    }

    /// Exposes the real Darwin kernel lookups for the current test process so
    /// unit tests verify struct layout and sysctl parsing on this macOS version.
    package static func inspectCurrentProcessForTests() -> (
        argv: [String]?, cwd: String?, parentChain: String?, appName: String?
    ) {
        let pid = getpid()
        let uid = geteuid()
        let argv = readArgv(pid: pid)
        let cwd = readWorkingDirectory(pid: pid)
        let ancestry = readAncestry(pid: pid, expectedUID: uid)
        return (argv, cwd, ancestry.parentChain, ancestry.appName)
    }

    // MARK: - Kernel lookups (Darwin libproc & sysctl)

    private static func resolveExecutablePath(token: inout audit_token_t) -> String? {
        var pathBuffer = [CChar](repeating: 0, count: 4096)
        guard proc_pidpath_audittoken(&token, &pathBuffer, UInt32(pathBuffer.count)) > 0 else { return nil }
        let bytes = pathBuffer.prefix { $0 != 0 }.map { UInt8(bitPattern: $0) }
        let path = String(decoding: bytes, as: UTF8.self)
        return path.isEmpty ? nil : path
    }

    private static func readArgv(pid: pid_t) -> [String]? {
        var mib: [Int32] = [CTL_KERN, KERN_PROCARGS2, pid]
        var size = 0
        guard sysctl(&mib, UInt32(mib.count), nil, &size, nil, 0) == 0, size > 0 else {
            return nil
        }
        // XNU zero-fills leading bytes if KERN_PROCARGS2 is called with a
        // buffer smaller than the process's arg/env block, so allocate the
        // queried size (bounded at 1 MB) and stop parsing immediately after
        // argc so environment variables are never read.
        guard size <= 1024 * 1024 else { return nil }
        var data = Data(count: size)
        var actualSize = size
        let result = data.withUnsafeMutableBytes { ptr -> Int32 in
            sysctl(&mib, UInt32(mib.count), ptr.baseAddress, &actualSize, nil, 0)
        }
        guard result == 0, actualSize >= MemoryLayout<Int32>.size else {
            return nil
        }
        if actualSize < data.count {
            data.count = actualSize
        }
        return parseProcArgs2(data)
    }

    private static func readWorkingDirectory(pid: pid_t) -> String? {
        var vnodeInfo = proc_vnodepathinfo()
        let size = Int32(MemoryLayout<proc_vnodepathinfo>.size)
        guard proc_pidinfo(pid, PROC_PIDVNODEPATHINFO, 0, &vnodeInfo, size) == size else {
            return nil
        }
        return withUnsafePointer(to: &vnodeInfo.pvi_cdir.vip_path) { ptr in
            ptr.withMemoryRebound(to: CChar.self, capacity: Int(MAXPATHLEN)) { cstr in
                let path = String(cString: cstr)
                return path.isEmpty ? nil : path
            }
        }
    }

    private static func readAncestry(pid: pid_t, expectedUID: UInt32) -> (parentChain: String?, appName: String?) {
        var ancestors: [(name: String, path: String)] = []
        var currentPID = pid
        var visited: Set<pid_t> = [pid]

        for _ in 0..<5 {
            var bsdInfo = proc_bsdinfo()
            let size = Int32(MemoryLayout<proc_bsdinfo>.size)
            guard proc_pidinfo(currentPID, PROC_PIDTBSDINFO, 0, &bsdInfo, size) == size else {
                break
            }
            // Verify the starting process still belongs to the same user.
            if currentPID == pid && bsdInfo.pbi_uid != expectedUID {
                return (nil, nil)
            }
            let ppid = pid_t(bsdInfo.pbi_ppid)
            guard ppid > 1, !visited.contains(ppid) else { break }
            visited.insert(ppid)

            var pathBuf = [CChar](repeating: 0, count: 4096)
            let pathLen = proc_pidpath(ppid, &pathBuf, UInt32(pathBuf.count))
            let parentPath: String
            let parentName: String
            if pathLen > 0 {
                let bytes = pathBuf.prefix { $0 != 0 }.map { UInt8(bitPattern: $0) }
                parentPath = String(decoding: bytes, as: UTF8.self)
                parentName = parentPath.split(separator: "/").last.map(String.init) ?? ""
            } else {
                parentPath = ""
                parentName = ""
            }
            if !parentName.isEmpty {
                ancestors.append((name: parentName, path: parentPath))
            }
            currentPID = ppid
        }

        return formatAncestry(ancestors)
    }
}
