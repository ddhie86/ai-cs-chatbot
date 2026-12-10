-- SPDX-License-Identifier: MIT
-- Copyright (c) 2026 Dedy Setiawan
ALTER TABLE conversations
    ADD COLUMN IF NOT EXISTS access_token_hash BYTEA;
