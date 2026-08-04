# tokenpoor v1 — spec

Status: ready-for-agent

## Problem Statement

I hold several LLM accounts — a Claude subscription, a ChatGPT subscription, opencode (Go subscription + Zen prepaid credits), plus platform API keys — and there is no single place to see where I stand. Each provider hides its rate-limit windows, plan usage, resets, and spend in a different dashboard or nowhere at all. When an agent stops mid-task I don't know which limit I hit, when it lifts, or whether I should switch tools; and I have no glanceable view of what my API keys are costing me.

## Solution

`tokenpoor` is a zero-setup terminal dashboard. You run one binary; Discovery scans the credential stores already on the machine (Claude Code, Codex, opencode, env vars) and a panel appears for every account found — no configuration. Each panel shows the Plan name, one progress bar per limit window with % used and a live "resets in…" countdown, and — where a working admin key or credit balance exists — Spend. Quota refreshes every 10 seconds, balances every 60, countdowns tick every second, and the whole thing never writes to anything except its own config file.

## User Stories

1. As a user, I want to run `tokenpoor` with no configuration and see a panel for every LLM account discoverable on my machine, so that setup costs me nothing.
2. As a Claude subscriber, I want my panel to show the Plan name reported by the provider (e.g. Max 5x), so that I know which tier tokenpoor thinks I'm on.
3. As a Claude subscriber, I want to see my 5-hour session window as a progress bar with % used and a countdown to its reset, so that I know whether I can keep working right now.
4. As a Claude subscriber, I want to see my weekly window(s) — including any model-specific weekly window the provider reports — with % used and reset countdowns, so that I can pace heavy usage across the week.
5. As a ChatGPT/Codex subscriber, I want the same treatment for the limit windows Codex reports, so that both my coding agents are visible side by side.
6. As an opencode Go subscriber, I want to see the 5-hour, weekly, and monthly dollar-denominated windows as bars with resets, so that I know how much Go headroom remains.
7. As an opencode Zen user, I want to see my prepaid credit balance, so that I know when auto-reload will kick in.
8. As an Anthropic API customer with an admin key discovered, I want to see month-to-date API Spend, so that I know what my key usage is costing.
9. As an OpenAI API customer with an admin key discovered, I want the same month-to-date Spend, so that both platforms are covered.
10. As a user without an admin key for a platform, I want the panel to say spend is unavailable and why, so that I know it's a missing capability, not a bug.
11. As a user whose OAuth access token has expired, I want the panel to say "token expired — re-auth with claude/codex", so that I know exactly how to fix it (and that tokenpoor won't try).
12. As a user, I want a discovered account I don't care about to be hideable via an ignore entry in the config file, so that the dashboard stays relevant.
13. As a user with a credential tokenpoor can't discover (password manager, unusual path), I want to add it in the config file, so that it appears like any discovered account.
14. As a user, I want quota data refreshed every 10 seconds and balances/spend every 60 seconds automatically, so that the dashboard is always current without me doing anything.
15. As a user, I want reset countdowns to tick down every second between fetches, so that the display feels live.
16. As a user, I want to press `r` to force an immediate refresh of everything, so that I can check the effect of something I just did.
17. As a user, I want a provider that errors (network down, API changed) to show an error state in its panel while other panels keep working, so that one bad provider never blanks the dashboard.
18. As a user, I want tokenpoor to rescan for credentials periodically (~5 minutes) and on manual refresh, so that a token refreshed by Claude Code or a newly exported key appears without restarting.
19. As a user, I want the guarantee that tokenpoor never writes to another app's credential store and never spends a refresh token, so that it can never log me out of my coding tools.
20. As a user, I want to quit with `q`/`Ctrl-C`, so that the tool behaves like every other TUI.
21. As a user, I want panels to lay out sensibly when the terminal is narrow or resized, so that it works in a side pane.
22. As a user on a machine with none of the known credential stores, I want a friendly empty state explaining what Discovery looked for, so that first-run failure is self-diagnosing.
23. As a user, I want each fetched value to show its staleness when a refresh is failing (e.g. "as of 14:02"), so that I never mistake stale data for live data.

## Implementation Decisions

- **Two modules, one primary seam.** The **Engine** owns Discovery, credential classification/probing, provider fetching, and normalization into per-account **Snapshots**. The **TUI** (Bubble Tea) consumes Snapshots and knows nothing about HTTP or files. The Snapshot boundary is the primary test seam.
- **Provider interface.** Each provider module turns discovered credentials into a Snapshot: plan name, a list of limit windows (label, % used, reset timestamp), spend/balance figures, or typed unavailability reasons (expired token, no admin capability, endpoint error). v1 ships three provider modules: Anthropic, OpenAI, opencode (Zen + Go in one panel). Adding a provider must touch nothing outside its own module plus a registration point.
- **Discovery (ADR-0001).** Scans well-known credential stores — `~/.claude/.credentials.json`, `~/.codex/auth.json`, opencode's `auth.json`, and conventional env vars (`ANTHROPIC_API_KEY`, `ANTHROPIC_ADMIN_KEY`, `OPENAI_ADMIN_KEY`, …). Everything found is tracked; the config file (XDG path, tokenpoor's only writable file) holds ignore entries and manual credential entries.
- **Probe, never assume.** Keys are classified by self-describing prefix where possible (e.g. Anthropic admin key prefix); otherwise capability is verified with a single probe call at discovery time. Spend renders only for proven admin capability.
- **Read-only invariant (ADR-0004).** Expired tokens are reported, never refreshed. Recovery happens via the periodic Discovery rescan after the owning CLI refreshes its own token.
- **Official numbers only (ADR-0003).** Only provider-reported windows, percentages, and reset timestamps are rendered. No local log parsing, no estimation, no burn rate.
- **Stateless.** No database, no cache files. Everything is fetched fresh; in-memory only.
- **Refresh cadence.** Quota fetch 10s; spend/balance fetch 60s; Discovery rescan ~5min; `r` forces all; countdowns tick locally at 1s. Intervals are constants with config overrides.
- **Concurrency.** One goroutine per provider fetch, fanned in as Bubble Tea messages; a slow provider must never block rendering or other providers.
- **Injectable environment.** Provider base URLs, the credential-store root, and the clock are injectable so the Engine can run entirely against fixtures and fake HTTP servers in tests.
- **Endpoint research precedes provider work.** The exact request/response shapes (Anthropic OAuth usage endpoint + where plan tier lives; Codex limit endpoint; opencode Zen balance + Go usage endpoints; both admin billing APIs) are known-unknowns to be pinned down in a research ticket before or alongside each provider module.
- Go + Bubble Tea (ADR-0002), with Lip Gloss for styling. Single binary.

## Testing Decisions

- Tests exercise external behaviour at the Engine seam: given fixture credential files in a temp directory and canned HTTP responses from a local fake server, assert on the Snapshots produced. No test touches a real API, real credential store, or the network.
- Error paths are first-class test cases: expired token, non-admin key probe failure, provider 500s/timeouts, malformed responses, empty discovery.
- Provider modules get table-driven tests sharing the same fixture harness; a new provider should be testable by dropping in fixtures.
- The TUI gets thin tests: countdown/staleness formatting and panel state selection from a given Snapshot. Full-frame golden tests only if they prove cheap to maintain.
- Greenfield repo: the fixture harness built for the first provider is the prior art all later providers follow.

## Out of Scope

- Subscription prices / fee tracking (cut in grilling; Plan name only).
- Burn rate, forecasts, API-equivalent value, any estimation (ADR-0003).
- History, trends, or any persistent store.
- Providers beyond the three v1 modules (OpenRouter is the natural first addition).
- Desktop notifications when a limit lifts.
- OAuth token refresh (ADR-0004).
- One-shot / `--json` output mode.
- macOS keychain and Windows credential stores (Linux file-based stores first).

## Further Notes

- The two reference projects: zai-usage-resets is the data philosophy (render official quota verbatim); Claude-Code-Usage-Monitor is the visual reference (live panels, bars, countdowns) — explicitly *not* its estimation machinery.
- Undocumented endpoints (opencode console, Codex) may change; provider modules should fail into their panel error state, never crash the app.
