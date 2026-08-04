# 01 — Research: provider endpoints & auth file formats

**What to build:** No code. A cited research doc (checked into the repo) that pins down every known-unknown the provider modules depend on, from primary sources: the Anthropic OAuth usage endpoint (request/response shape, where the Plan tier lives, window/reset fields); the Codex/ChatGPT limit endpoint and where its plan name lives; the opencode Zen balance endpoint and Go usage endpoint; the Anthropic and OpenAI admin billing/cost APIs (auth requirements, month-to-date shape); and the exact on-disk formats of `~/.claude/.credentials.json`, `~/.codex/auth.json`, and opencode's `auth.json` (fields, expiry representation, key prefixes for classification).

**Blocked by:** None — can start immediately.

**Status:** resolved

- [ ] Each endpoint documented with URL, auth header, and a real (redacted) response sample
- [ ] Plan-tier field identified for Anthropic, OpenAI, and opencode Go
- [ ] Admin key prefixes/classification rules documented for both platforms
- [ ] Credential file formats documented incl. expiry fields
- [ ] Every claim cited to a primary source (official docs, or the actual API/file on this machine)
- [ ] Undocumented/unstable endpoints flagged as such

## Answer

Full findings in `docs/research/provider-endpoints.md`. Summary:

- **Anthropic**: `GET api.anthropic.com/api/oauth/usage` (Bearer OAuth token + `anthropic-beta: oauth-2025-04-20`) returns a `limits[]` array (session / weekly_all / weekly_scoped) with `percent`, `severity`, `resets_at`, per-model scope — captured live. Plan tier from `/api/oauth/profile` → `organization.rate_limit_tier`; the credential file's copy can be stale. Both endpoints undocumented/unstable.
- **OpenAI/Codex**: `GET chatgpt.com/backend-api/wham/usage` (Bearer access_token + `chatgpt-account-id`) confirmed; expired token yields structured `token_expired` JSON (our detection signal). Plan tier is the `chatgpt_plan_type` JWT claim, decoded locally. Live response sample still needed in ticket 04 after re-auth.
- **opencode**: NO usage/balance API exists for API keys (gateway routes probed → 404; console uses cookie-auth server functions). Ticket 05 as written cannot be built — needs rescoping.
- **Admin billing**: Anthropic `/v1/organizations/cost_report` (`sk-ant-admin…` keys) and OpenAI `/v1/organization/costs` (`sk-admin-…` keys) both verified live; prefix classification table documented — this machine's `ANTHROPIC_API_KEY` is `sk-ant-api03…` (non-admin, as designed).
- All three credential file formats documented with expiry semantics; the opencode store duplicates the ChatGPT login → Discovery must dedupe by account id.
