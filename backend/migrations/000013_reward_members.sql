CREATE TABLE reward_policies (
    project_id uuid PRIMARY KEY REFERENCES project_contracts(project_id),
    policy varchar(42) NOT NULL UNIQUE CHECK (policy ~ '^0x[0-9a-f]{40}$'),
    verifier varchar(42) NOT NULL CHECK (verifier ~ '^0x[0-9a-f]{40}$'),
    revision text NOT NULL CHECK (btrim(revision)<>'')
);
CREATE TABLE reward_members (
    project_id uuid REFERENCES reward_policies(project_id),
    user_id uuid REFERENCES users(user_id),
    role_key varchar(66) NOT NULL CHECK (role_key ~ '^0x[0-9a-f]{64}$'),
    version bigint NOT NULL CHECK (version > 0),
    wallet varchar(42) NOT NULL CHECK (wallet ~ '^0x[0-9a-f]{40}$'),
    active boolean NOT NULL,
    PRIMARY KEY(project_id,user_id)
);
