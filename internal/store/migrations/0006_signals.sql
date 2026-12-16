-- Endpoints /metrics de las apps del usuario y sus señales doradas, con las mismas resoluciones que host_metrics.
CREATE TABLE scrape_targets (
    id                INTEGER PRIMARY KEY AUTOINCREMENT,
    name              TEXT NOT NULL UNIQUE,
    url               TEXT NOT NULL,
    include           TEXT NOT NULL, -- JSON: lista de regex
    exclude           TEXT NOT NULL,
    requests_metric   TEXT NOT NULL,
    latency_metric    TEXT NOT NULL,
    saturation_metric TEXT NOT NULL,
    container         TEXT NOT NULL
);

CREATE TABLE signal_metrics (
    target_id  INTEGER NOT NULL REFERENCES scrape_targets (id) ON DELETE CASCADE,
    res        INTEGER NOT NULL,
    ts         INTEGER NOT NULL,
    rps        REAL, -- NULL = sin datos
    error_pct  REAL,
    p95_ms     REAL,
    saturation REAL,
    PRIMARY KEY (target_id, res, ts)
) WITHOUT ROWID;
