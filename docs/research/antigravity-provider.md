# Research: Google Antigravity quota monitoring

## Summary

Google Antigravity exposes official, structured quota windows and reset timestamps via two read-only local paths:

1. **Primary (`agy` CLI)**: `agy -p /usage --output-format json` returns a structured JSON envelope (`command.data.groups[].buckets[]`) with `remaining_fraction`, `window` (`"weekly"`, `"5h"`), and RFC3339 `reset_time`, with zero model turns/tokens consumed (`num_turns: 0`, `total_tokens: 0`). This works even when no `agy` TUI session is open and avoids `agy 1.2.2+`'s CSRF-protected local loopback ports (which reject tokenless requests with `401 missing CSRF token`).
2. **Fallback (Antigravity IDE)**: When `agy` is not installed, `tokenpoor` queries the running IDE `language_server` process's Connect-RPC API (`GetUserStatus`, `RetrieveUserQuotaSummary`, `GetCommandModelConfigs`) using its `--csrf_token`.

Both paths are strictly read-only, never touch or refresh OAuth tokens (ADR-0004), avoid replaying internal tokens against Google's cloud backend, and require no SQLite or OS-keyring dependencies.

## Findings

1. **Local discovery vs. cloud token replay** — Antigravity IDE stores OAuth tokens inside VS Code's SQLite `state.vscdb` (nested base64-encoded protobuf), while `agy` CLI prefers the OS keyring with a fallback file under `~/.gemini/antigravity-cli/`. Direct Google OAuth access tokens expire hourly, and replaying them against `daily-cloudcode-pa.googleapis.com` outside official clients risks account restrictions and would require token refresh (violating ADR-0004). Querying the running local `language_server` daemon avoids all of these issues.

2. **Presence detection** — Antigravity installations create state directories under `$HOME`: `.gemini/antigravity`, `.gemini/antigravity-cli`, `.config/Antigravity`, `.config/Antigravity IDE` (Linux), or `Library/Application Support/Antigravity` / `Antigravity IDE` (macOS). Checking for these directories gates discovery cleanly so machines without Antigravity never report it, while machines with Antigravity installed show an honest `not_running` state when the app/CLI is closed and recover automatically once it starts.

3. **Process and port discovery** — Running Antigravity instances expose local loopback listeners via either the standalone `agy` CLI/hub binary (`agy`, `agy --hub`) or the IDE's `language_server_*` binary (e.g., `language_server_linux_x64`, `language_server_macos_arm`) with `--app_data_dir antigravity*` (or an `antigravity` executable path), optional `--csrf_token <token>`, and optional `--extension_server_port <port>`.
   - On Linux, `/proc/<pid>/cmdline`, `/proc/<pid>/fd`, and `/proc/net/tcp{,6}` yield matching PIDs, flags, and listening loopback TCP ports in pure Go without external commands.
   - On macOS, `ps -ax -o pid=,command=` and `lsof -nP -a -p <pid> -iTCP -sTCP:LISTEN` yield the same data.
   - The language server serves Connect-RPC over HTTPS with a dynamically generated self-signed loopback certificate, and/or plain HTTP on `--extension_server_port`.

4. **RPC contract (`GetUserStatus` / `GetCommandModelConfigs`)** —
   - Primary endpoint: `POST /exa.language_server_pb.LanguageServerService/GetUserStatus`
   - Fallback endpoint: `POST /exa.language_server_pb.LanguageServerService/GetCommandModelConfigs`
   - Headers: `Content-Type: application/json`, `Connect-Protocol-Version: 1`, and `X-Codeium-Csrf-Token: <token>` when present.
   - Request body: `{"metadata":{"ideName":"antigravity","extensionName":"antigravity","ideVersion":"unknown","locale":"en"}}`.
   - Plan precedence: `userStatus.userTier.name` is authoritative (e.g. `"Google AI Ultra"`) because `planStatus.planInfo.planName` can report a generic `"Pro"` label even on higher tiers; fall back to `planDisplayName`, `planName`, and `userTier.id`.
   - Model quotas live in `userStatus.cascadeModelConfigData.clientModelConfigs[]` (or top-level `clientModelConfigs[]` for `GetCommandModelConfigs`). Each entry has `label`, `modelOrAlias.model`, and optional `quotaInfo: { remainingFraction, resetTime, isExhausted }`.

5. **Proto3 zero-value omission and variant grouping** —
   - `remainingFraction` is remaining quota in `[0.0, 1.0]`; tokenpoor renders percent used: `(1 - remainingFraction) * 100`.
   - In proto3 JSON serialization, `0.0` floats are omitted when quota is exhausted, leaving only `resetTime` (or `isExhausted: true`) inside `quotaInfo`. Treat a non-nil `quotaInfo` with nil `remainingFraction` and a non-empty `resetTime` (or `isExhausted: true`) as 100% used.
   - Effort/mode variants of the same model (e.g. `Gemini 3.1 Pro (High)` and `Gemini 3.1 Pro (Low)`) share one quota pool; normalizing trailing `(High)`/`(Low)`/`(Medium)`/`(Thinking)` qualifiers deduplicates rows while keeping distinct model pools separate.

## Gaps

- Because Antigravity exposes quota via its local language server, live data is only available while Antigravity IDE, Antigravity App, or `agy` is running.
- The local Connect-RPC endpoints are internal and undocumented; parsing stays defensive and reports failures honestly.
