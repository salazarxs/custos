-- SQLite no permite cambiar un CHECK: se rehace la tabla. migrate() desactiva las claves foráneas,
-- así que el DROP no arrastra en cascada los chequeos, resúmenes ni eventos.
CREATE TABLE monitors_new (
    id              INTEGER PRIMARY KEY,
    name            TEXT    NOT NULL,
    kind            TEXT    NOT NULL CHECK (kind IN ('http', 'tcp', 'ping', 'dns', 'docker', 'grpc')),
    target          TEXT    NOT NULL,
    settings        TEXT    NOT NULL DEFAULT '{}',
    interval_s      INTEGER NOT NULL,
    timeout_s       INTEGER NOT NULL,
    retries         INTEGER NOT NULL,
    recover_after   INTEGER NOT NULL DEFAULT 1,
    slow_ms         INTEGER NOT NULL,
    paused          INTEGER NOT NULL DEFAULT 0,
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL,

    status          TEXT    NOT NULL DEFAULT '',
    fail_streak     INTEGER NOT NULL DEFAULT 0,
    ok_streak       INTEGER NOT NULL DEFAULT 0,
    status_since    INTEGER NOT NULL DEFAULT 0,
    last_check_at   INTEGER NOT NULL DEFAULT 0,
    last_latency_ms REAL    NOT NULL DEFAULT 0,
    last_message    TEXT    NOT NULL DEFAULT '',
    cert_expires_at INTEGER NOT NULL DEFAULT 0,
    cert_warn       INTEGER NOT NULL DEFAULT 0
);

INSERT INTO monitors_new (id, name, kind, target, settings, interval_s, timeout_s, retries, slow_ms, paused, created_at,
    updated_at, status, fail_streak, status_since, last_check_at, last_latency_ms, last_message, cert_expires_at, cert_warn)
SELECT id, name, kind, target, settings, interval_s, timeout_s, retries, slow_ms, paused, created_at,
    updated_at, status, fail_streak, status_since, last_check_at, last_latency_ms, last_message, cert_expires_at, cert_warn
FROM monitors;

DROP TABLE monitors;
ALTER TABLE monitors_new RENAME TO monitors;
