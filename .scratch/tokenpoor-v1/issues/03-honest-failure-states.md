# 03 — Honest failure states

**What to build:** Every way a panel can lack live data renders as a truthful, self-diagnosing state instead of an error or a blank: an expired OAuth token shows "token expired — re-auth with claude" (or the owning CLI's name); a provider fetch failure shows an error state in that panel while other panels keep updating; when refreshes are failing, previously fetched values show their staleness ("as of 14:02"); and when Discovery finds nothing at all, an empty state explains exactly which credential stores were checked.

**Blocked by:** 02 — Walking skeleton: Anthropic panel live.

**Status:** ready-for-agent

- [ ] Expired-token fixture → panel shows re-auth instruction naming the owning CLI
- [ ] Provider 500/timeout/malformed-response fixtures → typed error state in that panel only
- [ ] Stale values are labelled with their fetch time once a refresh fails
- [ ] Empty discovery → friendly state listing scanned locations
- [ ] The app never crashes on any of the above (undocumented endpoints may change)
