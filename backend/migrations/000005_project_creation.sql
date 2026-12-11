CREATE TABLE projects (
    project_id uuid PRIMARY KEY,
    owner_id uuid NOT NULL REFERENCES users(user_id),
    gitea_owner varchar(64) NOT NULL,
    slug varchar(64) NOT NULL,
    display_name varchar(120) NOT NULL,
    description varchar(2000) NOT NULL,
    chain_id bigint NOT NULL CHECK (chain_id = 44005),
    token_symbol varchar(12) NOT NULL,
    initial_owner varchar(42) NOT NULL,
    status text NOT NULL DEFAULT 'provisioning' CHECK (status IN ('provisioning', 'active', 'failed')),
    gitea_repository_id bigint UNIQUE,
    token_contract_address varchar(42),
    deployment_tx_hash varchar(66),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (gitea_owner, slug),
    UNIQUE (chain_id, token_symbol),
    CHECK (status <> 'active' OR
        (gitea_repository_id IS NOT NULL AND token_contract_address IS NOT NULL AND deployment_tx_hash IS NOT NULL))
);
CREATE TABLE project_provisioning (
    operation_id uuid PRIMARY KEY,
    project_id uuid NOT NULL UNIQUE REFERENCES projects(project_id),
    step text NOT NULL DEFAULT 'create_repository' CHECK (step IN ('create_repository', 'deploy_token')),
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'running', 'confirmed', 'failed', 'unknown')),
    attempts integer NOT NULL DEFAULT 0,
    signed_transaction bytea,
    next_retry_at timestamptz NOT NULL DEFAULT now(),
    last_error_code text,
    updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE idempotency_keys (
    user_id uuid NOT NULL REFERENCES users(user_id),
    key varchar(255) NOT NULL,
    request_hash text NOT NULL,
    project_id uuid NOT NULL REFERENCES projects(project_id),
    PRIMARY KEY (user_id, key)
);
