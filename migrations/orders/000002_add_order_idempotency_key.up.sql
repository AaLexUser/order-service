-- Set only for orders created by the cart checkout. NULLs do not conflict with each other,
-- so orders created through the REST API are not affected.
ALTER TABLE orders ADD COLUMN idempotency_key TEXT UNIQUE;
