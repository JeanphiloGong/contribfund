CREATE TABLE wallet_bindings (
    binding_id uuid PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(user_id),
    chain_id bigint NOT NULL,
    wallet_address varchar(42) NOT NULL,
    nonce_hash char(64) NOT NULL,
    verified_at timestamptz NOT NULL,
    revoked_at timestamptz,
    created_at timestamptz NOT NULL
);

CREATE UNIQUE INDEX wallet_bindings_active_address
    ON wallet_bindings (chain_id, wallet_address) WHERE revoked_at IS NULL;
CREATE UNIQUE INDEX wallet_bindings_active_user
    ON wallet_bindings (user_id, chain_id) WHERE revoked_at IS NULL;
