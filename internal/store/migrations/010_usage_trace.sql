-- What each model step cost and how it ran, for /usage, spend limits and
-- /trace. cost_usd and cache_savings_usd are priced when the step is recorded
-- and stay NULL when the model's price is unknown; provider_id is the
-- configured provider, message_id the reply the step streamed.
ALTER TABLE run_steps ADD COLUMN provider_id TEXT NOT NULL DEFAULT '';
ALTER TABLE run_steps ADD COLUMN message_id TEXT NOT NULL DEFAULT '';
ALTER TABLE run_steps ADD COLUMN retries INTEGER NOT NULL DEFAULT 0;
ALTER TABLE run_steps ADD COLUMN retry_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE run_steps ADD COLUMN cost_usd REAL;
ALTER TABLE run_steps ADD COLUMN cache_savings_usd REAL;
CREATE INDEX idx_run_steps_created_at ON run_steps(created_at);

-- A session's spend limit in USD; NULL inherits daemon.spend.session, 0 is unlimited.
ALTER TABLE session_budgets ADD COLUMN spend_usd REAL;
