ALTER TABLE monitors ADD COLUMN degraded    INTEGER NOT NULL DEFAULT 0;
ALTER TABLE monitors ADD COLUMN recent_fails INTEGER NOT NULL DEFAULT 0; -- bits: los últimos 64 chequeos, 1 = falló
ALTER TABLE monitors ADD COLUMN recent_n    INTEGER NOT NULL DEFAULT 0;

-- Una fila por regla de alerta; params es JSON propio de cada una.
CREATE TABLE alert_rules (
    id      TEXT PRIMARY KEY,
    enabled INTEGER NOT NULL,
    params  TEXT    NOT NULL DEFAULT '{}'
);

INSERT INTO alert_rules (id, enabled, params) VALUES ('breaker', 1, '{"consecutive":2,"percent":25,"window":20}');
