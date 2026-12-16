package store

import (
	"context"
	"database/sql"
	"math"
	"time"

	"custos/internal/metrics"
)

// Resoluciones guardadas, en segundos.
const (
	resRaw    = 10
	resMinute = 60
	resQuart  = 900
)

const (
	rawRetention    = 24 * time.Hour
	minuteRetention = 7 * 24 * time.Hour
	quartRetention  = 30 * 24 * time.Hour
)

// Range es el rango de tiempo que pide la pantalla de métricas.
type Range string

const (
	Range1h  Range = "1h"
	Range24h Range = "24h"
	Range7d  Range = "7d"
	Range30d Range = "30d"
)

// ParseRange valida el valor de ?range=.
func ParseRange(s string) (Range, bool) {
	switch r := Range(s); r {
	case Range1h, Range24h, Range7d, Range30d:
		return r, true
	}
	return "", false
}

// resolution devuelve la resolución en segundos y la duración que cubre el rango.
func (r Range) resolution() (res int, span time.Duration) {
	switch r {
	case Range1h:
		return resRaw, time.Hour
	case Range24h:
		return resMinute, 24 * time.Hour
	case Range7d:
		return resQuart, 7 * 24 * time.Hour
	}
	return resQuart, 30 * 24 * time.Hour
}

// Step es la separación entre puntos del rango, en segundos.
func (r Range) Step() int {
	res, _ := r.resolution()
	return res
}

func nullFloat(v float64) any {
	if math.IsNaN(v) || v < 0 {
		return nil
	}
	return v
}

// InsertMetrics guarda una muestra del host y de sus contenedores en una sola transacción.
func (s *Store) InsertMetrics(ctx context.Context, hostID string, at time.Time, h metrics.HostSample, cs []metrics.ContainerSample) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	ts := at.Unix()
	if _, err := tx.ExecContext(ctx,
		`INSERT OR REPLACE INTO host_metrics (host_id, res, ts, cpu, mem_used, mem_total, load1, load5, load15, temp, net_rx, net_tx, disk_read, disk_write)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		hostID, resRaw, ts, h.CPU, h.MemUsed, h.MemTotal, h.Load1, h.Load5, h.Load15, nullFloat(h.TempC), h.NetRx, h.NetTx, h.DiskRead, h.DiskWrite); err != nil {
		return err
	}
	if len(cs) > 0 {
		stmt, err := tx.PrepareContext(ctx,
			`INSERT OR REPLACE INTO container_metrics (host_id, name, res, ts, cpu, mem, mem_limit, net_rx, net_tx, restarts)
			 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`)
		if err != nil {
			return err
		}
		defer stmt.Close()
		for _, c := range cs {
			if _, err := stmt.ExecContext(ctx, hostID, c.Name, resRaw, ts, c.CPU, c.Mem, c.MemLimit, nullFloat(c.NetRx), nullFloat(c.NetTx), c.Restarts); err != nil {
				return err
			}
		}
	}
	return tx.Commit()
}

// RollupMetrics agrega las muestras en bloques completos de 1 min y de 15 min. Es idempotente: cada
// bloque se inserta una sola vez y retoma desde el último agregado, así que tras una caída se pone al día.
func (s *Store) RollupMetrics(ctx context.Context, now time.Time) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	for _, step := range []struct{ from, to int }{{resRaw, resMinute}, {resMinute, resQuart}} {
		until := now.Unix() / int64(step.to) * int64(step.to) // solo bloques que ya terminaron
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO host_metrics (host_id, res, ts, cpu, mem_used, mem_total, load1, load5, load15, temp, net_rx, net_tx, disk_read, disk_write)
			SELECT host_id, ?1, ts / ?1 * ?1, AVG(cpu), CAST(AVG(mem_used) AS INTEGER), MAX(mem_total), AVG(load1), AVG(load5), AVG(load15),
			       AVG(temp), AVG(net_rx), AVG(net_tx), AVG(disk_read), AVG(disk_write)
			FROM host_metrics h
			WHERE res = ?2 AND ts < ?3
			  AND ts >= COALESCE((SELECT MAX(ts) FROM host_metrics WHERE host_id = h.host_id AND res = ?1), 0)
			GROUP BY host_id, ts / ?1`, step.to, step.from, until); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO container_metrics (host_id, name, res, ts, cpu, mem, mem_limit, net_rx, net_tx, restarts)
			SELECT host_id, name, ?1, ts / ?1 * ?1, AVG(cpu), CAST(AVG(mem) AS INTEGER), MAX(mem_limit),
			       AVG(net_rx), AVG(net_tx), MAX(restarts)
			FROM container_metrics c
			WHERE res = ?2 AND ts < ?3
			  AND ts >= COALESCE((SELECT MAX(ts) FROM container_metrics WHERE host_id = c.host_id AND name = c.name AND res = ?1), 0)
			GROUP BY host_id, name, ts / ?1`, step.to, step.from, until); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `
			INSERT OR IGNORE INTO signal_metrics (target_id, res, ts, rps, error_pct, p95_ms, saturation)
			SELECT target_id, ?1, ts / ?1 * ?1, AVG(rps), AVG(error_pct), AVG(p95_ms), AVG(saturation)
			FROM signal_metrics s
			WHERE res = ?2 AND ts < ?3
			  AND ts >= COALESCE((SELECT MAX(ts) FROM signal_metrics WHERE target_id = s.target_id AND res = ?1), 0)
			GROUP BY target_id, ts / ?1`, step.to, step.from, until); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// PurgeMetrics borra lo que ya salió de la retención de cada resolución.
func (s *Store) PurgeMetrics(ctx context.Context, now time.Time) error {
	for _, r := range []struct {
		res  int
		keep time.Duration
	}{{resRaw, rawRetention}, {resMinute, minuteRetention}, {resQuart, quartRetention}} {
		cutoff := now.Add(-r.keep).Unix()
		for _, table := range []string{"host_metrics", "container_metrics", "signal_metrics"} {
			if _, err := s.db.ExecContext(ctx, `DELETE FROM `+table+` WHERE res = ? AND ts < ?`, r.res, cutoff); err != nil {
				return err
			}
		}
	}
	return nil
}

// HostPoint es un punto de la serie del host. T son segundos Unix.
type HostPoint struct {
	T         int64
	CPU       float64
	MemUsed   int64
	NetRx     float64
	NetTx     float64
	DiskRead  float64
	DiskWrite float64
}

// HostSeries devuelve la serie del host para un rango, en orden cronológico.
func (s *Store) HostSeries(ctx context.Context, hostID string, r Range, now time.Time) ([]HostPoint, error) {
	res, span := r.resolution()
	rows, err := s.db.QueryContext(ctx,
		`SELECT ts, cpu, mem_used, net_rx, net_tx, disk_read, disk_write FROM host_metrics
		 WHERE host_id = ? AND res = ? AND ts >= ? ORDER BY ts`, hostID, res, now.Add(-span).Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []HostPoint{}
	for rows.Next() {
		var p HostPoint
		if err := rows.Scan(&p.T, &p.CPU, &p.MemUsed, &p.NetRx, &p.NetTx, &p.DiskRead, &p.DiskWrite); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// HostStats son los datos de 24 h que acompañan a las tarjetas. Un puntero nulo significa "sin datos".
type HostStats struct {
	CPUAvg24h  *float64
	TempMax24h *float64
}

func (s *Store) HostStats(ctx context.Context, hostID string, now time.Time) (HostStats, error) {
	var cpu, temp sql.NullFloat64
	err := s.db.QueryRowContext(ctx,
		`SELECT AVG(cpu), MAX(temp) FROM host_metrics WHERE host_id = ? AND res = ? AND ts >= ?`,
		hostID, resMinute, now.Add(-24*time.Hour).Unix()).Scan(&cpu, &temp)
	if err != nil {
		return HostStats{}, err
	}
	var st HostStats
	if cpu.Valid {
		st.CPUAvg24h = &cpu.Float64
	}
	if temp.Valid {
		st.TempMax24h = &temp.Float64
	}
	return st, nil
}

// ContainerPoint es un punto de la serie de un contenedor.
type ContainerPoint struct {
	T        int64
	CPU      float64
	Mem      int64
	MemLimit int64
	Restarts int
}

// ContainerSeries devuelve la serie de un contenedor para un rango, en orden cronológico.
func (s *Store) ContainerSeries(ctx context.Context, hostID, name string, r Range, now time.Time) ([]ContainerPoint, error) {
	res, span := r.resolution()
	rows, err := s.db.QueryContext(ctx,
		`SELECT ts, cpu, mem, mem_limit, restarts FROM container_metrics
		 WHERE host_id = ? AND name = ? AND res = ? AND ts >= ? ORDER BY ts`, hostID, name, res, now.Add(-span).Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ContainerPoint{}
	for rows.Next() {
		var p ContainerPoint
		if err := rows.Scan(&p.T, &p.CPU, &p.Mem, &p.MemLimit, &p.Restarts); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// RestartsSince cuenta los reinicios de cada contenedor desde since, a partir de las muestras crudas.
// Solo incluye los que se reiniciaron.
func (s *Store) RestartsSince(ctx context.Context, hostID string, since time.Time) (map[string]int, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT name, MAX(restarts) - MIN(restarts) FROM container_metrics
		 WHERE host_id = ? AND res = ? AND ts >= ? GROUP BY name HAVING MAX(restarts) > MIN(restarts)`,
		hostID, resRaw, since.Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var name string
		var n int
		if err := rows.Scan(&name, &n); err != nil {
			return nil, err
		}
		out[name] = n
	}
	return out, rows.Err()
}
