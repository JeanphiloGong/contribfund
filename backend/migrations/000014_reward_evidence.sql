CREATE TABLE reward_evidence (
    decision_id uuid PRIMARY KEY REFERENCES reward_decisions(decision_id),
    policy varchar(42) NOT NULL REFERENCES reward_policies(policy),
    role_key varchar(66) NOT NULL,
    member_version bigint NOT NULL CHECK (member_version>0),
    wallet varchar(42) NOT NULL,
    expires bigint NOT NULL CHECK (expires>0),
    call_data bytea NOT NULL CHECK (octet_length(call_data)>4)
);
