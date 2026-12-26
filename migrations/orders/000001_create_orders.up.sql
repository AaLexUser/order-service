CREATE TABLE orders (
    id          BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    status      TEXT        NOT NULL CHECK (status IN ('new', 'processing', 'completed', 'cancelled')),
    total_price BIGINT      NOT NULL CHECK (total_price > 0),
    created_at  TIMESTAMPTZ NOT NULL
);

-- The composite primary key keeps the item order from the request and serves lookups by order_id.
CREATE TABLE order_items (
    order_id BIGINT  NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    position INTEGER NOT NULL,
    name     TEXT    NOT NULL CHECK (btrim(name) <> ''),
    quantity BIGINT  NOT NULL CHECK (quantity > 0),
    price    BIGINT  NOT NULL CHECK (price > 0),
    PRIMARY KEY (order_id, position)
);

CREATE TABLE order_status_history (
    id         BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    order_id   BIGINT      NOT NULL REFERENCES orders (id) ON DELETE CASCADE,
    status     TEXT        NOT NULL CHECK (status IN ('new', 'processing', 'completed', 'cancelled')),
    changed_at TIMESTAMPTZ NOT NULL
);

CREATE INDEX order_status_history_order_id_id_idx ON order_status_history (order_id, id);
