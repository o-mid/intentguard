ALTER TABLE plan_steps
    ADD COLUMN IF NOT EXISTS payload_hash TEXT NOT NULL DEFAULT '',
    ADD COLUMN IF NOT EXISTS approved_payload_hash TEXT;
