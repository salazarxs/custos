-- Métricas del servidor y de sus contenedores. host_id deja conectar agentes remotos sin migrar datos.
-- res es la resolución en segundos: 10 (crudo, 24 h), 60 (7 d) y 900 (30 d). Una sola tabla por tipo
-- hace que el agregado y las consultas sean el mismo SQL con otra res.
CREATE TABLE host_metrics (
    host_id    TEXT    NOT NULL,
    res        INTEGER NOT NULL,
    ts         INTEGER NOT NULL,
    cpu        REAL    NOT NULL,
    mem_used   INTEGER NOT NULL,
    mem_total  INTEGER NOT NULL,
    load1      REAL    NOT NULL,
    load5      REAL    NOT NULL,
    load15     REAL    NOT NULL,
    temp       REAL,             -- NULL si no hay sensor
    net_rx     REAL    NOT NULL, -- bytes por segundo
    net_tx     REAL    NOT NULL,
    disk_read  REAL    NOT NULL,
    disk_write REAL    NOT NULL,
    PRIMARY KEY (host_id, res, ts)
) WITHOUT ROWID;

CREATE TABLE container_metrics (
    host_id   TEXT    NOT NULL,
    name      TEXT    NOT NULL,
    res       INTEGER NOT NULL,
    ts        INTEGER NOT NULL,
    cpu       REAL    NOT NULL,  -- % de todos los núcleos del servidor
    mem       INTEGER NOT NULL,
    mem_limit INTEGER NOT NULL,  -- 0 = sin límite
    net_rx    REAL,              -- NULL si el contenedor usa la red del servidor o no se pudo leer
    net_tx    REAL,
    restarts  INTEGER NOT NULL,  -- RestartCount absoluto: los reinicios de un periodo salen de restar dos valores
    PRIMARY KEY (host_id, name, res, ts)
) WITHOUT ROWID;
