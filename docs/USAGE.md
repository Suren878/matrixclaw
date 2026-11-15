# Usage, cost and run traces

Every model generation of a native run is a `run_steps` row: model,
provider, tokens (prompt, cache read, cache write, output, reasoning), stop
reason, latency, retries and, since migration 010, its cost in USD. `/usage`
sums it, spend limits stop runs on it, and `/trace` shows a run step by step.
External agents (Codex, Claude Code) report no steps and cost nothing here.

## Prices

A step is priced when it is recorded, at the price its model has then, at
the provider of the model that made it (a fallback's for a step on a
fallback model, the compact model's for a summary it wrote):
`run_steps.cost_usd` and `cache_savings_usd` are stored with the step, so a
later price change, or a price set in setup.json afterwards, never rewrites
history. A model whose price is unknown leaves both NULL: `/usage` still
shows its tokens and says how many steps had no price, and its spend counts
toward no limit. Nothing is guessed: an unknown model, a gateway reselling a
known model, or a step without reported usage has no cost.

A model's price is the first of:

1. `providers[].prices` in setup.json, by model id, then `"*"` for every model
   of the provider;
2. what the provider's own model listing reported (OpenRouter-shaped
   listings: per-token `pricing` with `prompt`, `completion`,
   `input_cache_read`, `input_cache_write` and long-prompt or UTC-hour
   overrides), learned whenever the provider's models are listed and kept in
   `runtime/context-windows.json` with the other model metadata;
3. the built-in table (`internal/providers/pricing_table.go`): Standard-tier
   list prices of OpenAI, Anthropic (5-minute cache writes, the only cache
   the Anthropic adapter asks for), Gemini (paid
   tier), DeepSeek, xAI and Z.AI, read from their pricing pages on
   2026-11-14, with each provider's long-prompt prices, DeepSeek's peak hours
   and announced price changes from their dates. A dated snapshot
   (`gpt-5.4-mini-2026-03-17`, `claude-sonnet-4-5-20250929`) costs what its
   model does.

ChatGPT (Codex) sign-in, Qwen, Kimi, MiniMax and the other gateways have no
built-in price. Free-tier Gemini keys pay nothing, but the table holds the
paid prices; set `"*": {"input": 0, "output": 0}` on such a provider.

```json
{
  "id": "local",
  "name": "Local",
  "type": "openai-compatible",
  "base_url": "http://127.0.0.1:8000/v1",
  "model": "qwen3-coder",
  "prices": {
    "*": {"input": 0, "output": 0},
    "big-model": {"input": 1.2, "cached_input": 0.12, "cache_write": 1.5, "output": 4.8}
  }
}
```

Prices are USD per million tokens; `cached_input` and `cache_write` default to
`input`. Cost is `uncached prompt x input + cache reads x cached_input +
cache writes x cache_write + output x output` (output includes reasoning).
Cache savings are what the cache reads and writes saved against the input
price; writes priced above input make them smaller.

## /usage

`/usage` (TUI and Telegram, `GET /v1/sessions/{id}/usage`) covers the session
with its subagents: cost, cache savings, tokens, by provider and model (a
fallback model's steps under its own provider) and by day in
`daemon.timezone`, and where the session and the day stand against their
limits. `/usage days` (`GET /v1/usage?days=14`) covers every session over the
last two weeks. The TUI header shows the session's cost so far after the
context measure.

## Spend limits

| Limit | Set with | Counts |
|---|---|---|
| Session | `daemon.spend.session` (default for every session), `/budget spend 5`, `/budget spend off` (`PUT /v1/sessions/{id}/budget` `spend_usd`, owner only) | the top-level session with all its subagents |
| Day | `daemon.spend.day` | every session since midnight in `daemon.timezone` |

They sit next to the step, active-time and token budgets: before each step
the engine asks what is spent; once a limit is reached the step is the
tool-less final turn and the run completes with stop reason
`budget_exhausted`. A note tells the user which limit stopped it and how to
raise it; `/continue` goes on once it is raised (the session limit with
`/budget spend`, the daily one in setup.json). At 80% of the nearest limit
the model is told to wrap up, as with the other budgets. A subagent counts
against its top-level session's limit, so a parent's limit stops its
children too.

## /trace

`/trace` opens the trace of the session's latest run, `/trace runs` its
recent runs, and `GET /v1/runs/{id}/trace` returns it. It is a read model over
`runs`, `run_steps`, the run's messages and `tasks`:

- each step: model, provider, start, latency, tokens, cost (or price
  unknown), stop reason, retries with the error kind of the last failed
  attempt, the reply it streamed, and the tool calls journaled after it with
  their input, result status, result and how long the tool ran;
- summary steps (`compact`), fallback rows naming the model a run left, and
  the summary boundaries with the prompt
  estimates around them;
- engine notes: loop-guard warnings, budget and output-limit notes,
  completion checks;
- the subagents the run started, with their cost, each opening its own trace.

Tool durations (`duration_ms` in the tool result) and step retries are
recorded from migration 010 on; older steps show neither.
