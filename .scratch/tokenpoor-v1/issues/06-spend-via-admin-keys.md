# 06 — Spend via admin keys

**What to build:** Discovery classifies found API keys (self-describing prefixes where they exist, e.g. Anthropic's admin prefix) and proves admin capability with a single probe call — never assuming. When a working admin key is discovered (env vars like `ANTHROPIC_ADMIN_KEY`/`OPENAI_ADMIN_KEY`, or config), the Anthropic and OpenAI panels gain month-to-date API Spend, refetched at the 60s cadence. Without one, the panel shows "spend unavailable — no admin key found".

**Blocked by:** 02 — Walking skeleton; 04 — OpenAI/Codex panel.

**Status:** ready-for-agent

- [ ] Prefix classification covers documented key formats; ambiguous keys are probed exactly once at discovery
- [ ] Probe 200 → Spend renders; 401/403 → typed unavailable reason, no retry storm
- [ ] Month-to-date Spend shown for both platforms with working admin keys, at 60s cadence
- [ ] A regular `ANTHROPIC_API_KEY` alone never lights up Spend
