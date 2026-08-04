# 07 — Config file

**What to build:** tokenpoor's single writable file (XDG config path) supplements Discovery without replacing it (ADR-0001): ignore entries hide a discovered account; manual credential entries add one Discovery can't see (password manager, unusual path) which then behaves exactly like a discovered account; interval overrides tune the refresh cadences. No config file at all remains fully supported and is the default experience.

**Blocked by:** 02 — Walking skeleton.

**Status:** ready-for-agent

- [ ] Ignored account no longer renders a panel
- [ ] Manually added credential produces a panel indistinguishable from a discovered one
- [ ] Cadence overrides respected; defaults (10s/60s/5min) apply when absent
- [ ] Missing or empty config file → identical behaviour to today
- [ ] Malformed config → clear startup error naming the problem, not a crash
