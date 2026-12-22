# tokenpoor

A TUI that tracks LLM subscriptions and API keys across providers: session/rate-limit status, plan usage, spend, and subscription cost.

## Language

**Provider**:
An LLM vendor integrated behind the common provider interface (auth check, rate-limit status, usage, spend). Supported providers are Anthropic, Antigravity, OpenAI, opencode, and Z.AI; others are added as new provider modules. A provider may expose several products (e.g. opencode's Zen prepaid credits and Go subscription) in one panel.
_Avoid_: vendor, service, platform

**Discovery**:
The startup scan of well-known credential stores (CLI auth files, env vars) that determines which accounts to track. Everything found is tracked automatically; the config file only ignores or supplements (see ADR-0001).
_Avoid_: onboarding, setup

**Spend**:
Real money paid to a provider for API pay-as-you-go usage (including prepaid credits). v1 excludes subscription fees entirely, and never includes the hypothetical API-equivalent value of subscription usage.
_Avoid_: cost, usage value, savings

**Plan**:
The subscription tier a provider account is on (e.g. Claude Max 5x, ChatGPT Plus), as reported by the provider. v1 shows the plan name but not its price.
_Avoid_: tier, subscription level

**Moonshot**:
The provider behind Kimi. Kimi is Moonshot AI's product, not a separate provider. (Not in v1.)
_Avoid_: Kimi (as a provider name)
