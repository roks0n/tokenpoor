# 02 — Walking skeleton: Anthropic panel live

**What to build:** Running `tokenpoor` with a Claude Code credential file present shows one live panel: the account's Plan name and its limit windows (5-hour, weekly, any model-specific weekly the provider reports) as progress bars with % used and reset countdowns that tick every second. Quota refetches every 10 seconds; `q`/`Ctrl-C` quits. This is the tracer bullet through every layer: Discovery → Anthropic provider → Snapshot → TUI.

Also establishes the Engine test harness all later tickets reuse: injectable credential-store root, provider base URL, and clock, so tests run against fixture files and a fake HTTP server.

**Blocked by:** 01 — Research: provider endpoints & auth file formats.

**Status:** ready-for-agent

- [ ] With a fixture credential file and fake API, the Engine produces a Snapshot with plan name, windows, percentages, and reset times
- [ ] Live run against a real `~/.claude/.credentials.json` renders the panel with ticking countdowns
- [ ] Quota refetch at 10s; countdown ticks at 1s between fetches
- [ ] tokenpoor never writes to the credential store (ADR-0004)
- [ ] No estimation anywhere — only provider-reported numbers (ADR-0003)
