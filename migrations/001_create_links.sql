CREATE TABLE links (
    short_code      TEXT            PRIMARY KEY,
    long_url        TEXT            NOT NULL,
    expires_at      TIMESTAMPTZ,     
    created_at      TIMESTAMPTZ     NOT NULL DEFAULT now()
);