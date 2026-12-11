CREATE TABLE project_rules (
    rule_id uuid PRIMARY KEY,
    project_id uuid NOT NULL REFERENCES projects(project_id),
    version integer NOT NULL CHECK (version > 0),
    rule_hash text NOT NULL,
    min_shares bigint NOT NULL CHECK (min_shares > 0),
    max_shares bigint NOT NULL CHECK (max_shares >= min_shares),
    approver_gitea_id bigint NOT NULL,
    source_commit_sha text NOT NULL,
    UNIQUE (project_id, version),
    UNIQUE (project_id, rule_id)
);
CREATE TABLE contribution_events (
    contribution_id text PRIMARY KEY,
    project_id uuid NOT NULL REFERENCES projects(project_id),
    pr_number bigint NOT NULL CHECK (pr_number > 0),
    author_gitea_id bigint NOT NULL,
    title text NOT NULL,
    merge_commit_sha text NOT NULL,
    base_branch text NOT NULL,
    rule_id uuid NOT NULL,
    recipient text,
    amount bigint CHECK (amount > 0),
    reason text,
    reviewer uuid REFERENCES users(user_id),
    tx_hash text UNIQUE,
    issued boolean NOT NULL DEFAULT false,
    FOREIGN KEY (project_id, rule_id) REFERENCES project_rules(project_id, rule_id),
    UNIQUE (project_id, pr_number),
    UNIQUE (project_id, merge_commit_sha)
);
CREATE TABLE gitea_deliveries (delivery_id text PRIMARY KEY);
