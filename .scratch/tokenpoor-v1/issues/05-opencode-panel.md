# 05 — opencode panel (minimal: no usage API exists yet)

**What to build:** With opencode's credential store present, one opencode panel appears showing what is honestly knowable today: the account's discovered products (Zen key, Go key) and a typed "no usage API available" state explaining that opencode exposes no API-key-accessible usage or balance endpoint (see `docs/research/provider-endpoints.md`, verified 2026-08-04). The provider module owns the seam so that Go's dollar windows ($12/5-hour, $30/weekly, $60/monthly) and the Zen balance light up in this panel the day opencode ships an endpoint — without touching anything outside the module.

Rescoped from "Go windows + Zen balance" after ticket 01 research found the gateway has inference/model routes only and the console data sits behind cookie-auth server functions.

Discovery detail from research: the opencode store also duplicates the ChatGPT OAuth login (same account id as `~/.codex/auth.json`) — Discovery must dedupe by account id so only one OpenAI panel renders.

**Blocked by:** 01 — Research; 02 — Walking skeleton.

**Status:** ready-for-agent

- [ ] Fixture opencode `auth.json` → Snapshot with the account, its products, and a typed no-usage-API unavailability reason
- [ ] Panel renders the products and the "no usage API yet" state — not an error state
- [ ] The duplicated ChatGPT OAuth entry in the opencode store does not create a second OpenAI panel
- [ ] Balance/quota cadence plumbing (60s tier) exists in the module, dormant until an endpoint appears
