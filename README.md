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
| Antigravity | `.gemini/antigravity` or `.gemini/antigravity-cli` (`agy -p /usage` or local IDE language server) | Antigravity IDE / App / `agy` |
| OpenAI (Codex) | `.codex/auth.json` | `codex` |
| OpenCode (Go and Zen) | `.local/share/opencode/auth.json` or the [environment variables below](#opencode) | `opencode` |
| Z.AI | `ZAI_API_KEY` or `Z_AI_API_KEY` environment variable | Z.AI API console |

Everything found is tracked automatically; there is no onboarding step.
A panel shows each account's plan, its rate-limit windows with reset
countdowns, and — where available — month-to-date spend.

Z.AI quota tracking supports Coding Plan keys. Export your key as `ZAI_API_KEY`
before you start tokenpoor.

### OpenCode

The Go panel shows the percentage used and the reset time for the 5-hour,
weekly, and monthly limits. Zen shows the workspace's model spend for the
current UTC month. The [usage export](https://opencode.ai/docs/console/api/usage-export/)
excludes hosted services such as web search. OpenCode does not publish the
remaining prepaid balance through this API.

Set `OPENCODE_API_KEY` to use one key for Go and Zen on the default account.
This key takes priority over `opencode-go` and `opencode` in `auth.json`.
You can override it for each product:

- `OPENCODE_GO_API_KEY` selects the Go key. Use a key covered by your
  [Go subscription](https://opencode.ai/docs/console/go/#usage).
- `OPENCODE_USAGE_KEY` selects the key for Zen spend. In the
  [Console](https://opencode.ai/console), use an owner, admin, or service
  account key with **Usage > Read** (`usage:read`). A **Models only** key
  cannot export spend.

Environment keys also work without `auth.json`. If you change permissions on
the same rejected export key, restart tokenpoor to retry it.

### Anthropic and OpenAI spend

Spend is real pay-as-you-go money (subscription fees are never counted).
It needs an **org admin key**, supplied via environment variable:

- Anthropic: `ANTHROPIC_ADMIN_KEY`
- OpenAI: `OPENAI_ADMIN_KEY`

Without an admin key, the panel shows that spend is unavailable.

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

By default, tokenpoor checks quotas and spend once a minute. Reset
countdowns update locally every second. When a provider rate-limits a fetch (HTTP 429), tokenpoor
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

# Increase quota to "2m" if a provider frequently returns HTTP 429.
[intervals]
quota   = "60s"   # refresh accounts and quota windows
balance = "60s"   # minimum interval between spend requests
rescan  = "5m"    # rediscover credential stores
```

## Notes

The Anthropic and OpenAI usage endpoints are undocumented and unstable;
tokenpoor treats them defensively and reports failures honestly instead
of inventing numbers. All figures shown are the provider's own — never
estimates.
