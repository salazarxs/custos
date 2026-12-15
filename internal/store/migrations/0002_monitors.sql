CREATE TABLE monitors (
    id              INTEGER PRIMARY KEY,
    name            TEXT    NOT NULL,
    kind            TEXT    NOT NULL CHECK (kind IN ('http', 'tcp', 'ping', 'dns', 'docker')),
    target          TEXT    NOT NULL,
    settings        TEXT    NOT NULL DEFAULT '{}',
    interval_s      INTEGER NOT NULL,
    timeout_s       INTEGER NOT NULL,
    retries         INTEGER NOT NULL,
    slow_ms         INTEGER NOT NULL,
    paused          INTEGER NOT NULL DEFAULT 0,
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL,

    -- Estado de ejecución: se guarda para que un reinicio conserve la racha de fallos y no repita eventos.
    status          TEXT    NOT NULL DEFAULT '',   -- '' = aún sin chequeos; up | slow | pending | down
    fail_streak     INTEGER NOT NULL DEFAULT 0,
    status_since    INTEGER NOT NULL DEFAULT 0,
    last_check_at   INTEGER NOT NULL DEFAULT 0,
    last_latency_ms REAL    NOT NULL DEFAULT 0,
    last_message    TEXT    NOT NULL DEFAULT '',
    cert_expires_at INTEGER NOT NULL DEFAULT 0,
    cert_warn       INTEGER NOT NULL DEFAULT 0
);

-- Resultados crudos (7 días). status alimenta las barras; ok indica si cuenta como "arriba" en el uptime
-- (un fallo que aún no agota los reintentos es "pendiente" y cuenta como arriba).
CREATE TABLE checks (
    monitor_id INTEGER NOT NULL REFERENCES monitors(id) ON DELETE CASCADE,
    ts         INTEGER NOT NULL,
    status     TEXT    NOT NULL CHECK (status IN ('up', 'slow', 'down')),
    ok         INTEGER NOT NULL,
    latency_ms REAL    NOT NULL,
    message    TEXT    NOT NULL
);

CREATE INDEX checks_monitor_ts ON checks(monitor_id, ts);

-- Resumen por día UTC (1 año). day = segundos Unix / 86400.
CREATE TABLE monitor_daily (
    monitor_id  INTEGER NOT NULL REFERENCES monitors(id) ON DELETE CASCADE,
    day         INTEGER NOT NULL,
    total       INTEGER NOT NULL,
    up          INTEGER NOT NULL,
    latency_sum REAL    NOT NULL,
    latency_n   INTEGER NOT NULL,
    PRIMARY KEY (monitor_id, day)
);

CREATE TABLE monitor_events (
    id         INTEGER PRIMARY KEY,
    monitor_id INTEGER NOT NULL REFERENCES monitors(id) ON DELETE CASCADE,
    ts         INTEGER NOT NULL,
    kind       TEXT    NOT NULL,
    message    TEXT    NOT NULL
);

CREATE INDEX monitor_events_monitor_ts ON monitor_events(monitor_id, ts);
