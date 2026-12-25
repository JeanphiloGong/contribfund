CREATE TABLE projects (
    project_id uuid PRIMARY KEY,
    owner_id uuid NOT NULL REFERENCES users(user_id),
    gitea_owner varchar(64) NOT NULL,
    name varchar(64) NOT NULL,
    description varchar(2000) NOT NULL,
    gitea_repository_id bigint UNIQUE CHECK (gitea_repository_id > 0),
    idempotency_key varchar(255) NOT NULL,
    request_hash text NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (owner_id, idempotency_key)
);
CREATE UNIQUE INDEX projects_owner_name ON projects (lower(gitea_owner), lower(name));

CREATE TABLE project_contracts (
    project_id uuid PRIMARY KEY REFERENCES projects(project_id),
    chain_id bigint NOT NULL CHECK (chain_id = 44005),
    initial_owner varchar(42) NOT NULL,
    allocation jsonb NOT NULL,
    plan_signature bytea NOT NULL CHECK (octet_length(plan_signature) = 65),
    status text NOT NULL DEFAULT 'pending' CHECK (status IN ('pending','deploying','deployed','failed')),
    signed_transaction bytea,
    deployment_tx_hash varchar(66),
    contract_address varchar(42),
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (chain_id, contract_address),
    CHECK ((signed_transaction IS NULL) = (deployment_tx_hash IS NULL)),
    CHECK ((status = 'deployed') = (contract_address IS NOT NULL)),
    CHECK (status <> 'pending' OR signed_transaction IS NULL),
    CHECK (status NOT IN ('deploying','deployed') OR signed_transaction IS NOT NULL)
);
