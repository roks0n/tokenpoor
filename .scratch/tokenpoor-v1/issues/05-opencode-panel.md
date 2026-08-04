# 05 — opencode panel

**What to build:** With opencode's credential store present, one opencode panel shows both products: the Go subscription's three dollar-denominated windows ($12/5-hour, $30/weekly, $60/monthly) as bars with resets when subscribed, and the Zen prepaid credit balance. Introduces the slower Spend/balance cadence: balances refetch every 60 seconds (quota stays at 10).

**Blocked by:** 01 — Research; 02 — Walking skeleton.

**Status:** ready-for-agent

- [ ] Fixture auth + fake API → Snapshot with Go windows and Zen balance
- [ ] Go windows render with dollar-based % used and reset countdowns
- [ ] Zen balance renders and refetches at 60s, not 10s
- [ ] Not subscribed to Go / no Zen credits → that section shows a typed unavailable state, panel still renders
