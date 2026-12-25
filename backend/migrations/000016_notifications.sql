CREATE TABLE notifications (
    id bigint GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(user_id),
    event_key text NOT NULL,
    category text NOT NULL CHECK (category IN
        ('collaboration','contribution','governance','market','asset','system')),
    kind text NOT NULL,
    project_id uuid REFERENCES projects(project_id),
    resource text NOT NULL,
    binding_id uuid REFERENCES wallet_bindings(binding_id),
    summary varchar(200) NOT NULL,
    created_at timestamptz NOT NULL DEFAULT clock_timestamp(),
    read_at timestamptz,
    invalidated_at timestamptz,
    UNIQUE (user_id, event_key)
);
CREATE INDEX notifications_inbox ON notifications (user_id, id DESC)
    WHERE invalidated_at IS NULL;

CREATE INDEX notifications_project_category ON notifications (user_id, project_id, category, id DESC)
    WHERE invalidated_at IS NULL;

CREATE VIEW inbox AS
SELECT n.* FROM notifications n
WHERE n.invalidated_at IS NULL AND (
    n.binding_id IS NULL OR EXISTS (
        SELECT 1 FROM wallet_bindings b
        WHERE b.binding_id=n.binding_id AND b.user_id=n.user_id AND b.revoked_at IS NULL
    )
);
