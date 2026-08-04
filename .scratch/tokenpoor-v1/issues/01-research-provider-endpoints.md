# 01 — Research: provider endpoints & auth file formats

**What to build:** No code. A cited research doc (checked into the repo) that pins down every known-unknown the provider modules depend on, from primary sources: the Anthropic OAuth usage endpoint (request/response shape, where the Plan tier lives, window/reset fields); the Codex/ChatGPT limit endpoint and where its plan name lives; the opencode Zen balance endpoint and Go usage endpoint; the Anthropic and OpenAI admin billing/cost APIs (auth requirements, month-to-date shape); and the exact on-disk formats of `~/.claude/.credentials.json`, `~/.codex/auth.json`, and opencode's `auth.json` (fields, expiry representation, key prefixes for classification).

**Blocked by:** None — can start immediately.

**Status:** ready-for-agent

- [ ] Each endpoint documented with URL, auth header, and a real (redacted) response sample
- [ ] Plan-tier field identified for Anthropic, OpenAI, and opencode Go
- [ ] Admin key prefixes/classification rules documented for both platforms
- [ ] Credential file formats documented incl. expiry fields
- [ ] Every claim cited to a primary source (official docs, or the actual API/file on this machine)
- [ ] Undocumented/unstable endpoints flagged as such
