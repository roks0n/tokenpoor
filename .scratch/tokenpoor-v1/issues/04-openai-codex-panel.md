# 04 — OpenAI/Codex panel

**What to build:** With a Codex CLI credential file present, a second panel appears: the ChatGPT Plan name and the limit windows Codex reports, as bars with % used and ticking reset countdowns — identical treatment to the Anthropic panel. This ticket proves the Provider seam: it may touch only the new provider module plus the registration point.

**Blocked by:** 01 — Research; 02 — Walking skeleton.

**Status:** resolved

- [x] Fixture `auth.json` + fake API → Snapshot with plan name and windows
- [x] Live run shows Anthropic and OpenAI panels side by side, refreshing independently
- [x] A failure in one provider leaves the other panel updating
- [x] Diff touches only the new provider module + registration
