CREATE TABLE reward_decisions (
    decision_id uuid PRIMARY KEY,
    project_id uuid NOT NULL REFERENCES projects(project_id),
    pr_number bigint NOT NULL CHECK (pr_number > 0),
    head_sha text NOT NULL,
    reviewer_id uuid NOT NULL REFERENCES users(user_id),
    recipient_id bigint NOT NULL,
    recipient varchar(42),
    amount numeric(78,0) NOT NULL CHECK (amount >= 0 AND amount < power(2::numeric, 256)),
    reason text NOT NULL CHECK (btrim(reason) <> ''),
    status text NOT NULL DEFAULT 'merging' CHECK (status IN (
        'reserving', 'cancelling', 'merging', 'cancelled', 'merged',
        'no_reward', 'submitted', 'retry', 'confirmed'
    )),
    reserve_tx_hash varchar(66) UNIQUE,
    cancel_tx_hash varchar(66) UNIQUE,
    created_at timestamptz NOT NULL DEFAULT now(),
    CHECK (amount > 0 OR (
        status IN ('merging', 'cancelled', 'no_reward')
        AND reserve_tx_hash IS NULL AND cancel_tx_hash IS NULL
    )),
    CHECK (amount = 0 OR status IN ('reserving', 'cancelled') OR reserve_tx_hash IS NOT NULL),
    CHECK ((amount = 0) = (recipient IS NULL))
);

CREATE UNIQUE INDEX one_live_decision ON reward_decisions (project_id, pr_number)
    WHERE status <> 'cancelled';
