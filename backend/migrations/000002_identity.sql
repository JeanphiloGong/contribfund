CREATE TABLE users (
    user_id uuid PRIMARY KEY,
    gitea_user_id bigint NOT NULL UNIQUE,
    gitea_login varchar(64) NOT NULL,
    display_name varchar(120),
    avatar_url text,
    created_at timestamptz NOT NULL,
    updated_at timestamptz NOT NULL
);

CREATE TABLE oauth_states (
    state_hash char(64) PRIMARY KEY,
    return_to text NOT NULL,
    expires_at timestamptz NOT NULL,
    consumed_at timestamptz,
    created_at timestamptz NOT NULL
);

CREATE TABLE sessions (
    session_id_hash char(64) PRIMARY KEY,
    user_id uuid NOT NULL REFERENCES users(user_id),
    expires_at timestamptz NOT NULL,
    last_seen_at timestamptz NOT NULL,
    created_at timestamptz NOT NULL
);

CREATE INDEX sessions_user_expiry_idx ON sessions (user_id, expires_at);
CREATE INDEX oauth_states_expiry_idx ON oauth_states (expires_at);
