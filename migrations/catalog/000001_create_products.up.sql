CREATE TABLE products (
    id    BIGINT PRIMARY KEY,
    name  TEXT   NOT NULL UNIQUE CHECK (btrim(name) <> ''),
    price BIGINT NOT NULL CHECK (price > 0)
);
