ALTER TABLE accounts DROP CONSTRAINT IF EXISTS accounts_balance_not_negative;
DROP TABLE IF EXISTS outbox_events;
