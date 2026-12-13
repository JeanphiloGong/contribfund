CREATE TABLE wallet_nonces (
    nonce_hash char(64) PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(user_id),
    chain_id bigint NOT NULL,
    wallet_address varchar(42) NOT NULL,
    message text NOT NULL,
    expires_at timestamptz NOT NULL,
    consumed_at timestamptz
);
