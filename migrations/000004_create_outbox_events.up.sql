-- Events are stored in the same transaction as the payment and sent to Kafka afterwards.
CREATE TABLE IF NOT EXISTS outbox_events (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    topic       VARCHAR(100) NOT NULL,
    message_key VARCHAR(100) NOT NULL,
    payload     JSONB        NOT NULL,
    created_at  TIMESTAMPTZ  NOT NULL DEFAULT NOW()
);

-- The last line of defense against a balance below zero.
ALTER TABLE accounts ADD CONSTRAINT accounts_balance_not_negative CHECK (balance_cents >= 0);
