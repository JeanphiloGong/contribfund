ALTER TABLE reward_decisions ADD UNIQUE (project_id, decision_id);

CREATE TABLE contributions (
    decision_id uuid PRIMARY KEY,
    project_id uuid NOT NULL,
    merge_sha text NOT NULL,
    merge_key bytea NOT NULL CHECK (octet_length(merge_key) = 32),
    FOREIGN KEY (project_id, decision_id) REFERENCES reward_decisions(project_id, decision_id),
    CONSTRAINT one_contribution_per_merge UNIQUE (project_id, merge_key)
);

CREATE TABLE reward_attempts (
    tx_hash varchar(66) PRIMARY KEY,
    decision_id uuid NOT NULL REFERENCES contributions(decision_id),
    signed_transaction bytea NOT NULL,
    status text NOT NULL DEFAULT 'submitted' CHECK (status IN ('submitted', 'confirmed', 'reverted')),
    block_hash varchar(66),
    created_at timestamptz NOT NULL DEFAULT now()
);

CREATE UNIQUE INDEX one_open_award ON reward_attempts (decision_id) WHERE status <> 'reverted';
