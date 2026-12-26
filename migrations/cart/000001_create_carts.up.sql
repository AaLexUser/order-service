CREATE TABLE carts (
    user_id  BIGINT PRIMARY KEY,
    revision UUID NOT NULL DEFAULT gen_random_uuid()
);

CREATE TABLE cart_items (
    user_id    BIGINT NOT NULL REFERENCES carts (user_id) ON DELETE CASCADE,
    product_id BIGINT NOT NULL,
    quantity   BIGINT NOT NULL CHECK (quantity BETWEEN 1 AND 1000),
    PRIMARY KEY (user_id, product_id)
);
