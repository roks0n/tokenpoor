# Research: first-party Z.AI quota monitoring

## Summary

Z.AI has first-party implementation evidence for `GET https://api.z.ai/api/monitor/usage/quota/limit`, authenticated with the GLM Coding Plan key in `Authorization` **without adding `Bearer`**. However, this is exposed by Z.AI's official Coding Plan plugin, not its public API reference; the first-party code only establishes a partial response contract and does **not** expose remaining/total values or reset timestamps for token quota. A tokenpoor provider should therefore be Coding-Plan-only initially and parse defensively.

## Findings

1. **API auth and bases** — Z.AI's public API uses `Authorization: Bearer <API key>` and the general pay-as-you-go base is `https://api.z.ai/api/paas/v4/`. Coding Plan calls use dedicated bases: `https://api.z.ai/api/anthropic`, `https://api.z.ai/api/coding/paas/v4`, or `https://api.z.ai/api/v1`, depending on protocol. Do not confuse these model-call bases with the monitor host. [Public API introduction](https://docs.z.ai/api-reference/introduction) · [Coding Plan quick start](https://docs.z.ai/devpack/quick-start)

2. **Quota request contract (first-party source)** — Z.AI's official `zai-org/zai-coding-plugins` implementation derives the origin from `ANTHROPIC_BASE_URL`, then calls `GET {origin}/api/monitor/usage/quota/limit` with no query parameters. Its exact request headers are `Authorization: <ANTHROPIC_AUTH_TOKEN>` (raw key; no `Bearer` prefix), `Accept-Language: en-US,en`, and `Content-Type: application/json`. Global origin is `https://api.z.ai`; the same source also supports `https://open.bigmodel.cn`/`dev.bigmodel.cn` for China. [Official query script, endpoint selection](https://github.com/zai-org/zai-coding-plugins/blob/main/plugins/glm-plan-usage/skills/usage-query-skill/scripts/query-usage.mjs#L13-L65) · [request construction](https://github.com/zai-org/zai-coding-plugins/blob/main/plugins/glm-plan-usage/skills/usage-query-skill/scripts/query-usage.mjs#L111-L126)

3. **First-party response schema is only partial** — the official script accepts either an envelope `{ "data": ... }` or an unwrapped body. For `data.limits[]`, it recognizes:
   - `TOKENS_LIMIT`: `{ "type": "TOKENS_LIMIT", "percentage": number }`, labeled as the 5-hour token window;
   - `TIME_LIMIT`: `{ "type": "TIME_LIMIT", "percentage": number, "currentValue": number, "usage": number, "usageDetails": unknown }`, labeled as monthly MCP usage. Here `currentValue` is current usage and `usage` is total allowance (the script misspells its output key as `totol`).

   No first-party schema/type definition was found for `remaining`, `nextResetTime`, plan level, success/code fields, weekly rows, or `usageDetails` members. Preserve unknown fields and treat every numeric field as optional. [Official response mapper](https://github.com/zai-org/zai-coding-plugins/blob/main/plugins/glm-plan-usage/skills/usage-query-skill/scripts/query-usage.mjs#L86-L109) · [envelope handling](https://github.com/zai-org/zai-coding-plugins/blob/main/plugins/glm-plan-usage/skills/usage-query-skill/scripts/query-usage.mjs#L143-L150)

4. **Windows and resets** — official plan documentation says every plan has a dynamically refreshed 5-hour credit limit and a weekly limit that resets every 7 days. It does not specify a quota-response timestamp field. Moreover, an issue in Z.AI's own plugin repository explicitly reports that `/api/monitor/usage/quota/limit` did not contain reset time. **Severity: high implementation risk** if tokenpoor promises exact resets; show window duration from plan docs, but leave reset time unknown unless the live response supplies a validated field. [Coding Plan allowance/reset rules](https://docs.z.ai/devpack/overview) · [first-party issue #20](https://github.com/zai-org/zai-coding-plugins/issues/20)

5. **Which keys work** — first-party evidence is limited to **GLM Coding Plan keys**: the plugin is explicitly Coding-Plan-only, reads the same key configured as `ANTHROPIC_AUTH_TOKEN`, and Coding Plan docs require subscribing before obtaining the applicable key. Team Plan keys are explicitly not interchangeable with other Z.AI keys. There is no first-party evidence that an ordinary pay-as-you-go Open Platform key returns quota data from this monitor endpoint. **Severity: high compatibility risk**: do not probe or advertise PAYG keys as supported without a live test; classify absence/403/empty limits as unsupported rather than zero usage. [Official plugin README](https://github.com/zai-org/zai-coding-plugins/blob/main/plugins/glm-plan-usage/README.md) · [Coding Plan key rules](https://docs.z.ai/devpack/quick-start)

6. **Conventional environment variables** — `ZAI_API_KEY` is Z.AI's documented SDK/API convention. Coding Plan's official Claude setup and official quota plugin use `ANTHROPIC_AUTH_TOKEN` together with `ANTHROPIC_BASE_URL`. Z.AI's official MCP tooling separately uses `Z_AI_API_KEY`; this is a real first-party convention but is MCP-specific. Suggested tokenpoor precedence: `ZAI_API_KEY`, then `Z_AI_API_KEY`, and optionally read `ANTHROPIC_AUTH_TOKEN` only when `ANTHROPIC_BASE_URL` has an exact trusted Z.AI/BigModel host. [Official Python SDK guide](https://docs.z.ai/guides/develop/python/introduction) · [official Claude setup](https://docs.z.ai/devpack/tool/claude) · [official MCP environment variables](https://docs.z.ai/devpack/mcp/vision-mcp-server)

7. **Local credential stores discoverable from official Z.AI tooling/docs** —
   - `~/.chelper/config.yaml` from Z.AI's official `@z_ai/coding-helper`, containing `plan` and plaintext `api_key`; [official npm package metadata/README](https://registry.npmjs.org/@z_ai/coding-helper)
   - `~/.claude/settings.json` with `env.ANTHROPIC_AUTH_TOKEN` and `env.ANTHROPIC_BASE_URL`, written by Z.AI's documented Claude setup; [official Claude setup](https://docs.z.ai/devpack/tool/claude)
   - `~/.pi/agent/auth.json`, where Z.AI's Pi setup says `/login zai` saves credentials. The exact JSON schema is not documented there, so reuse tokenpoor's existing Pi-auth reader rather than inventing another parser. [official Z.AI Pi guide](https://docs.z.ai/devpack/tool/pi)

## Implementation facts

- Endpoint: `GET https://api.z.ai/api/monitor/usage/quota/limit`.
- Header proven by Z.AI's quota plugin: `Authorization: <key>` (raw, no prefix), plus `Accept-Language: en-US,en` and `Content-Type: application/json`.
- Scope: GLM Coding Plan only until proven otherwise; region must match the configured Z.AI/BigModel host.
- Parse `data.limits` defensively. Officially consumed fields are `type`, `percentage`, and for `TIME_LIMIT`, `currentValue`, `usage`, `usageDetails`.
- `usage` means total allowance and `currentValue` means consumed for `TIME_LIMIT`; remaining can be derived as `max(usage-currentValue, 0)` only when both are present.
- Do not fabricate token totals, remaining amounts, weekly classification, or reset timestamps from the current first-party contract.

## Sources

- Kept: [Z.AI Coding Plugins](https://github.com/zai-org/zai-coding-plugins) — first-party executable quota request and parser.
- Kept: [Z.AI API introduction](https://docs.z.ai/api-reference/introduction) — public API base and Bearer auth.
- Kept: [Coding Plan quick start](https://docs.z.ai/devpack/quick-start) and [overview](https://docs.z.ai/devpack/overview) — key scope, dedicated bases, quota windows.
- Kept: [Official Coding Helper npm metadata](https://registry.npmjs.org/@z_ai/coding-helper) — local credential path/schema.
- Kept: [Z.AI Claude](https://docs.z.ai/devpack/tool/claude) and [Pi](https://docs.z.ai/devpack/tool/pi) guides — local credential locations.
- Dropped: third-party quota dashboards and live-payload reports — useful corroboration, but excluded because the requested standard was first-party evidence and their schemas/auth recommendations conflict.

## Gaps

No public first-party OpenAPI/schema for the monitor endpoint was found. Exact `remaining`/total fields for token or credit rows, weekly-row encoding, reset timestamp names/units, behavior for PAYG keys, and current response variants require sanitized live probes with a Coding Plan key (and separately a PAYG key) before implementation can claim support.
