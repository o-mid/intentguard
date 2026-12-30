ALTER TABLE plan_steps
    DROP COLUMN IF EXISTS approved_payload_hash,
    DROP COLUMN IF EXISTS payload_hash;
