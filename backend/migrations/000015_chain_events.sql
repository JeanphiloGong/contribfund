-- One canonical block per height, including blocks without matching logs.
CREATE TABLE chain_blocks (
    chain_id bigint NOT NULL,
    block_number bigint NOT NULL,
    block_hash bytea NOT NULL,
    parent_hash bytea NOT NULL,
    PRIMARY KEY (chain_id, block_number)
);

CREATE TABLE chain_events (
    chain_id bigint NOT NULL,
    block_number bigint NOT NULL,
    block_hash bytea NOT NULL,
    transaction_hash bytea NOT NULL,
    transaction_index integer NOT NULL,
    log_index integer NOT NULL,
    contract_address bytea NOT NULL,
    topics bytea[] NOT NULL,
    data bytea NOT NULL,
    PRIMARY KEY (chain_id, block_hash, transaction_hash, log_index),
    FOREIGN KEY (chain_id, block_number) REFERENCES chain_blocks
);

CREATE INDEX chain_events_source_order ON chain_events
    (chain_id, contract_address, block_number, transaction_index, log_index);

-- Each deployment and event selection backfills independently.
CREATE TABLE chain_event_cursors (
    chain_id bigint NOT NULL,
    contract_address bytea NOT NULL,
    deployment_tx_hash bytea NOT NULL,
    scope text NOT NULL,
    block_number bigint NOT NULL,
    block_hash bytea NOT NULL,
    PRIMARY KEY (chain_id, contract_address, deployment_tx_hash, scope),
    FOREIGN KEY (chain_id, block_number) REFERENCES chain_blocks
);
