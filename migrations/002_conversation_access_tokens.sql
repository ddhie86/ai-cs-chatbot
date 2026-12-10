ALTER TABLE conversations
    ADD COLUMN IF NOT EXISTS access_token_hash BYTEA;
