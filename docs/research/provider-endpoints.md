# Provider endpoints & auth file formats (ticket 01 research)

Researched 2026-08-04, on this machine (Linux, real credentials, read-only) plus primary sources. All secrets redacted to prefixes. Anything marked **unstable** is undocumented and may change without notice.

## Anthropic (Claude subscription)

### Credential file — `~/.claude/.credentials.json`

```json
{
  "claudeAiOauth": {
    "accessToken": "sk-ant-o…",          // OAuth access token (108 chars)
    "refreshToken": "sk-ant-o…",         // never use; ADR-0004
    "expiresAt": 1785902543614,           // epoch milliseconds
    "refreshTokenExpiresAt": 1788420062614,
    "scopes": ["user:file_upload", "user:inference", "user:mcp_servers", "user:profile", "user:sessions:claude_code"],
    "subscriptionType": "max",
    "rateLimitTier": "default_claude_max_5x"
  }
}
```

**Caution:** the file's `rateLimitTier` can be stale — this file said `default_claude_max_5x` while the live profile endpoint reported `default_claude_max_20x`. Treat the profile endpoint as the authority for Plan; the file only for credentials and expiry. (Observed on this machine, 2026-08-04.)

### Usage endpoint — **unstable** (undocumented OAuth API)

`GET https://api.anthropic.com/api/oauth/usage`
Headers: `Authorization: Bearer <accessToken>`, `anthropic-beta: oauth-2025-04-20`

Observed response (2026-08-04, HTTP 200, trimmed to the fields that matter):

```json
{
  "five_hour": {"utilization": 2.0, "resets_at": "2026-08-05T00:59:59.317638+00:00"},
  "seven_day": {"utilization": 9.0, "resets_at": "2026-08-08T10:59:59.317659+00:00"},
  "limits": [
    {"kind": "session",       "group": "session", "percent": 2, "severity": "normal", "resets_at": "…", "scope": null, "is_active": false},
    {"kind": "weekly_all",    "group": "weekly",  "percent": 9, "severity": "normal", "resets_at": "…", "scope": null, "is_active": true},
    {"kind": "weekly_scoped", "group": "weekly",  "percent": 5, "severity": "normal", "resets_at": "…",
     "scope": {"model": {"id": null, "display_name": "Fable"}, "surface": null}, "is_active": false}
  ],
  "extra_usage": {"is_enabled": false, "…": "…"},
  "spend": {"used": {"amount_minor": 0, "currency": "USD", "exponent": 2}, "enabled": false, "…": "…"}
}
```

The `limits[]` array is the general form (session / weekly_all / weekly_scoped with per-model scope) — prefer it over the legacy `five_hour`/`seven_day` top-level fields. `severity` ("normal"/…) can drive bar colouring. Dollar fields are null on this plan but exist in the schema (`limit_dollars`, `used_dollars`).

### Plan/profile endpoint — **unstable**

`GET https://api.anthropic.com/api/oauth/profile` (same headers) → HTTP 200:

- `account`: `has_claude_max` / `has_claude_pro`, email, display name
- `organization`: `rate_limit_tier` (e.g. `"default_claude_max_20x"` — the authoritative Plan), `organization_type` (`"claude_max"`), `subscription_status` (`"active"`)

## OpenAI (ChatGPT/Codex subscription)

### Credential file — `~/.codex/auth.json`

```json
{
  "auth_mode": "chatgpt",
  "OPENAI_API_KEY": null,
  "tokens": {
    "id_token": "eyJ…",        // JWT (~2093 chars)
    "access_token": "eyJ…",    // JWT (~1701 chars)
    "refresh_token": "rt.1.…", // never use; ADR-0004
    "account_id": "d71d4603-…" // UUID
  },
  "last_refresh": "2026-07-…"  // ISO timestamp
}
```

No explicit expiry field: expiry lives in the JWTs' `exp` claim (decode locally, never verify remotely). **Plan tier** is in both JWTs under the claim namespace `https://api.openai.com/auth`: `chatgpt_plan_type` (observed `"plus"`), plus `chatgpt_subscription_active_until`. Decode = base64url of the JWT payload segment; purely local and read-only.

### Usage endpoint — **unstable** (Codex backend API)

`GET https://chatgpt.com/backend-api/wham/usage`
Headers: `Authorization: Bearer <access_token>`, `chatgpt-account-id: <account_id>`

Existence confirmed on 2026-08-04: with an expired token it returns structured JSON `{"error": {"code": "token_expired", …}, "status": 401}` — which is also exactly tokenpoor's expired-token detection signal. Path style alternative `https://chatgpt.com/backend-api/codex/usage` returns HTML (not an API) — use the `wham` path with ChatGPT auth.

Live sample captured 2026-08-04 with a fresh token (HTTP 200, trimmed, ids redacted):

```json
{
  "email": "…", "plan_type": "plus",
  "rate_limit": {
    "allowed": false, "limit_reached": true,
    "primary_window": {"used_percent": 100, "limit_window_seconds": 604800, "reset_after_seconds": 299867, "reset_at": 1786175577},
    "secondary_window": null
  },
  "credits": {"has_credits": false, "balance": "0"},
  "rate_limit_reset_credits": {"available_count": 0}
}
```

Notes: `plan_type` and `email` come straight from the response (no JWT decode needed for display; the JWT `exp` claim is still the local expiry check). Windows are `primary_window`/`secondary_window` with `used_percent`, `limit_window_seconds` (604800 = weekly; 18000 = 5-hour), and `reset_at` epoch **seconds** (unlike Anthropic's ISO strings and the auth files' epoch ms). `limit_reached: true` marks the exceeded state. `credits.balance` exists for pay-per-use credits (future Spend interest).

## opencode (Zen + Go)

### Credential file — `~/.local/share/opencode/auth.json`

```json
{
  "opencode":    {"type": "api",   "key": "sk-HJ4Bq…"},   // Zen API key (67 chars, plain "sk-" prefix)
  "opencode-go": {"type": "api",   "key": "sk-HJ4Bq…"},   // Go — same key value as Zen on this machine
  "openai":      {"type": "oauth", "refresh": "rt.1.…", "access": "eyJ…", "expires": 1786123705776, "accountId": "…"}
}
```

Top-level keys are provider ids; entries are `type: "api"` (key) or `type: "oauth"` (access/refresh/expires-ms). The `openai` oauth entry duplicates the Codex ChatGPT login (same account UUID) — Discovery should dedupe accounts found in multiple stores (same `account_id` ⇒ one panel).

### Usage/balance endpoints — **none exist** (spec-impacting finding)

- The Zen gateway exposes only inference + model routes: `zen/v1/{chat,messages.ts,models.ts,models/,responses.ts}` (repo anomalyco/opencode, `packages/console/app/src/routes/zen/`, branch dev, 2026-08-04). No usage, balance, or credits route.
- Probed with the real key on 2026-08-04: `zen/v1/usage`, `zen/v1/balance`, `zen/v1/credits`, `zen/go/v1/usage`, `api/usage`, `api/balance`, `api/workspace` → all HTTP 404.
- The console's Go/usage pages (`packages/console/app/src/routes/workspace/[id]/usage/…`, `…/go/…`) are SolidStart server functions behind browser session cookies — not callable with the API key.
- Confirmed at source level 2026-08-05: the Go page's rolling/weekly/monthly numbers come from `queryLiteSubscription` (`workspace/[id]/go/lite-section.tsx`) — `"use server"` + `withActor`, reading `LiteTable.rollingUsage/weeklyUsage/monthlyUsage` and shaping them via `Subscription.analyzeRollingUsage/analyzeWeeklyUsage/analyzeMonthlyUsage`. Server-function RPC ids are build artifacts (unstable across deploys) and the auth is the browser session cookie, so tokenpoor cannot and should not call it (ADR-0003/0004). Unblocks when opencode ships an API-key-authenticated usage route (e.g. `GET /zen/go/v1/usage`).

**Consequence:** ticket 05 as specced (Go windows + Zen balance) cannot be built today. The opencode panel can show discovery/auth presence and products only, with a typed "no usage API available" state, until opencode ships an endpoint.

## Admin billing APIs (Spend)

### Anthropic Admin API — documented

`GET https://api.anthropic.com/v1/organizations/cost_report?starting_at=…`
Headers: `x-api-key: <admin key>`, `anthropic-version: 2023-06-01`
Docs: https://docs.anthropic.com/en/api/administration-api (Usage & Cost Admin API). Endpoint existence verified 2026-08-04 (structured 401 without key). Requires an **Admin API key**, prefix `sk-ant-admin…`; regular keys are `sk-ant-api03…` (observed: this machine's `ANTHROPIC_API_KEY` is `sk-ant-api03…` → correctly classified non-admin by prefix alone).

### OpenAI Admin API — documented

`GET https://api.openai.com/v1/organization/costs?start_time=<epoch>`
Header: `Authorization: Bearer <admin key>`
Docs: https://platform.openai.com/docs/api-reference/usage (Costs endpoint). Endpoint existence verified 2026-08-04 (structured 401 without key). Requires an **org Admin key** created at platform.openai.com/settings/organization/admin-keys (`sk-admin-…` prefix); project keys are `sk-proj-…`.

### Key classification rules (Discovery)

| Prefix | Meaning | Spend-capable |
|---|---|---|
| `sk-ant-admin…` | Anthropic admin key | yes |
| `sk-ant-api…` | Anthropic regular API key | no |
| `sk-ant-o…` | Anthropic OAuth token (Claude Code) | n/a (subscription) |
| `sk-admin-…` | OpenAI admin key | yes |
| `sk-proj-…` / other `sk-…` OpenAI | OpenAI project/legacy key | no |
| `sk-or-v1-…` | OpenRouter key (observed in env as `OPENROUTER_OPENAI_API_KEY`) | future provider |
| `sk-…` (67 chars, opencode store) | opencode Zen/Go key | no endpoint today |

Prefixes are self-describing enough that the admin probe is only needed for ambiguity; a probe = one GET to the respective cost endpoint (200 ⇒ admin, 401/403 ⇒ not).

**Live verification 2026-08-05** (real admin keys, org spend $0): both endpoints returned HTTP 200 with the expected structures. Anthropic `cost_report` buckets are **per-day and paginated** (`has_more`/`next_page` — a month spans pages; the provider module follows them). OpenAI `costs` with `limit=31` covers a month in one page. Amount-field parsing (`amount` decimal string for Anthropic, `amount.value` for OpenAI) is still unverified against a non-zero month; observed key prefixes: `sk-ant-admin01…`, `sk-admin-…`.
