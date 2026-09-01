# tokenpoor

A terminal UI that tracks your LLM subscriptions and API keys across
providers in one place: rate-limit windows and when they reset, plan
usage, and month-to-date API spend.

It reads the credential stores the official CLIs already write, so there
is nothing to log into. Discovery is strictly read-only — tokenpoor never
writes to or refreshes anyone else's credentials.

## Providers

| Provider | Credential store (under `$HOME`) | Written by |
| --- | --- | --- |
| Anthropic (Claude subscription) | `.claude/.credentials.json` | `claude` |
| OpenAI (Codex) | `.codex/auth.json` | `codex` |
| opencode | `.local/share/opencode/auth.json` | `opencode` |
| Z.AI | `ZAI_API_KEY` or `Z_AI_API_KEY` environment variable | Z.AI API console |

Everything found is tracked automatically; there is no onboarding step.
A panel shows each account's plan, its rate-limit windows with reset
countdowns, and — where available — month-to-date spend.

### API spend

Spend is real pay-as-you-go money (subscription fees are never counted).
It needs an **org admin key**, supplied via environment variable:

- Anthropic: `ANTHROPIC_ADMIN_KEY`
- OpenAI: `OPENAI_ADMIN_KEY`

Without one, the panel says so rather than guessing. opencode exposes no
usage API and is shown as such. Z.AI quota tracking currently supports
Coding Plan keys; export one as `ZAI_API_KEY` before starting tokenpoor.

## Install

Requires Go 1.25+.

```sh
make install            # builds and installs to ~/.local/bin (no sudo)
```

Make sure `~/.local/bin` is on your `PATH`. For a system-wide install:

```sh
make install PREFIX=/usr/local SUDO=sudo
```

Or build cross-compiled binaries into `dist/` (linux and macOS, amd64 and
arm64):

```sh
make build
```

Or with the Go toolchain directly, from a checkout:

```sh
go build -o tokenpoor ./cmd/tokenpoor
```

## Usage

```sh
tokenpoor
```

Keys:

- `r` — refresh now (rescans credential stores and refetches)
- `q` / `Ctrl-C` — quit

Data refreshes on its own: quota windows on a fast cadence, spend on a
slower one. When a provider rate-limits a fetch (HTTP 429), tokenpoor
backs off and keeps showing the last good data, stamped with when it was
fetched, rather than hammering the endpoint.

## Configuration

Optional. Without a config file you get the full default experience.

tokenpoor reads `~/.config/tokenpoor/config.toml` (XDG). It is the only
file tokenpoor writes against — and even then only reads it. Use it to
hide accounts, point at credential files in unusual locations, or tune
refresh intervals:

```toml
# Hide discovered accounts by their panel id.
ignore = ["anthropic:claude-subscription"]

# Supplement discovery with a credential file in a non-standard path.
[[accounts]]
provider = "anthropic"
credentials_path = "/path/to/.credentials.json"

# Override refresh cadences (Go duration strings). Bump `quota` if a
# provider starts rate-limiting you.
[intervals]
quota   = "60s"   # rate-limit / usage windows
balance = "60s"   # API spend
rescan  = "5m"    # rediscover credential stores
```

## Notes

The Anthropic and OpenAI usage endpoints are undocumented and unstable;
tokenpoor treats them defensively and reports failures honestly instead
of inventing numbers. All figures shown are the provider's own — never
estimates.
