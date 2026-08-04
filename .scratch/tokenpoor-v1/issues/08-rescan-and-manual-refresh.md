# 08 — Rescan & manual refresh

**What to build:** Discovery re-runs every ~5 minutes and on demand, so the dashboard heals itself without restarting: after the owning CLI refreshes an expired token, the "token expired" panel returns to live data on the next rescan; a newly exported key or new credential file gets a panel. Pressing `r` forces everything — rescan and all fetches — immediately.

**Blocked by:** 03 — Honest failure states.

**Status:** ready-for-agent

- [ ] Replacing an expired fixture token with a fresh one → panel recovers on next rescan without restart
- [ ] Adding a new credential file/env source → new panel appears within a rescan cycle
- [ ] `r` triggers immediate rescan + refetch of quota and balances
- [ ] Rescan stays read-only on all credential stores (ADR-0004)
