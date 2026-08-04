# 09 — Responsive layout polish

**What to build:** The dashboard stays legible at any terminal size now that all real panel shapes exist: panels reflow (stack on narrow terminals, e.g. a tmux side pane; grid when wide), resize is handled live, bars degrade gracefully when short on columns, and a help footer shows the keys (`r` refresh, `q` quit).

**Blocked by:** 04 — OpenAI/Codex panel; 05 — opencode panel.

**Status:** ready-for-agent

- [ ] All panels legible at ~60-column width; no wrapped garbage
- [ ] Live resize reflows without artifacts
- [ ] Help footer lists keybindings
- [ ] Wide terminals use the space (side-by-side panels)
