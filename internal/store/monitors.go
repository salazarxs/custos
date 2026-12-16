package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"custos/internal/monitor"
)

const (
	checkRetention = 7 * 24 * time.Hour
	eventRetention = 365 * 24 * time.Hour
	dayRetention   = 365 * 24 * time.Hour
	secondsPerDay  = 86400
)

const monitorColumns = `id, name, kind, target, settings, interval_s, timeout_s, retries, recover_after, slow_ms, paused,
	status, fail_streak, ok_streak, status_since, last_check_at, last_latency_ms, last_message, cert_expires_at, cert_warn,
	degraded, recent_fails, recent_n`

type scanner interface{ Scan(dest ...any) error }

func scanMonitor(row scanner) (monitor.Monitor, error) {
	var (
		m                             monitor.Monitor
		settings                      string
		paused, certWarn              int
		since, lastCheck, certExpires int64
		recentFails                   int64
	)
	err := row.Scan(&m.ID, &m.Name, &m.Kind, &m.Target, &settings, &m.IntervalS, &m.TimeoutS, &m.Retries, &m.RecoverAfter, &m.SlowMS, &paused,
		&m.State.Status, &m.State.FailStreak, &m.State.OkStreak, &since, &lastCheck, &m.State.LastLatencyMS, &m.State.LastMessage, &certExpires, &certWarn,
		&m.State.Degraded, &recentFails, &m.State.RecentN)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return monitor.Monitor{}, ErrNotFound
		}
		return monitor.Monitor{}, err
	}
	if err := json.Unmarshal([]byte(settings), &m.Settings); err != nil {
		return monitor.Monitor{}, err
	}
	m.Paused = paused != 0
	m.State.CertWarn = certWarn != 0
	m.State.RecentFails = uint64(recentFails)
	m.State.Since = unixOrZero(since)
	m.State.LastCheckAt = unixOrZero(lastCheck)
	if certExpires != 0 {
		t := time.Unix(certExpires, 0).UTC()
		m.State.CertExpires = &t
	}
	return m, nil
}

func unixOrZero(sec int64) time.Time {
	if sec == 0 {
		return time.Time{}
	}
	return time.Unix(sec, 0).UTC()
}

func unixOrNil(t time.Time) int64 {
	if t.IsZero() {
		return 0
	}
	return t.Unix()
}

// CreateMonitor guarda un monitor nuevo. cfg debe estar normalizado.
func (s *Store) CreateMonitor(ctx context.Context, cfg monitor.Config) (monitor.Monitor, error) {
	settings, err := json.Marshal(cfg.Settings)
	if err != nil {
		return monitor.Monitor{}, err
	}
	now := time.Now().Unix()
	res, err := s.db.ExecContext(ctx,
		`INSERT INTO monitors (name, kind, target, settings, interval_s, timeout_s, retries, recover_after, slow_ms, paused, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, 0, ?, ?)`,
		cfg.Name, cfg.Kind, cfg.Target, string(settings), cfg.IntervalS, cfg.TimeoutS, cfg.Retries, cfg.RecoverAfter, cfg.SlowMS, now, now)
	if err != nil {
		return monitor.Monitor{}, err
	}
	id, err := res.LastInsertId()
	if err != nil {
		return monitor.Monitor{}, err
	}
	return s.Monitor(ctx, id)
}

// UpdateMonitor cambia la definición. Si cambian el tipo o el destino el estado se reinicia: ya es otro chequeo.
// No toca "paused". Devuelve ErrNotFound si no existe.
func (s *Store) UpdateMonitor(ctx context.Context, cfg monitor.Config) (monitor.Monitor, error) {
	settings, err := json.Marshal(cfg.Settings)
	if err != nil {
		return monitor.Monitor{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return monitor.Monitor{}, err
	}
	defer tx.Rollback()

	var kind, target string
	if err := tx.QueryRowContext(ctx, `SELECT kind, target FROM monitors WHERE id = ?`, cfg.ID).Scan(&kind, &target); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return monitor.Monitor{}, ErrNotFound
		}
		return monitor.Monitor{}, err
	}
	if _, err := tx.ExecContext(ctx,
		`UPDATE monitors SET name = ?, kind = ?, target = ?, settings = ?, interval_s = ?, timeout_s = ?, retries = ?, recover_after = ?, slow_ms = ?, updated_at = ?
		 WHERE id = ?`,
		cfg.Name, cfg.Kind, cfg.Target, string(settings), cfg.IntervalS, cfg.TimeoutS, cfg.Retries, cfg.RecoverAfter, cfg.SlowMS, time.Now().Unix(), cfg.ID); err != nil {
		return monitor.Monitor{}, err
	}
	if kind != string(cfg.Kind) || target != cfg.Target {
		if _, err := tx.ExecContext(ctx,
			`UPDATE monitors SET status = '', fail_streak = 0, ok_streak = 0, status_since = 0, last_check_at = 0, last_latency_ms = 0,
			 last_message = '', cert_expires_at = 0, cert_warn = 0,
			 degraded = 0, recent_fails = 0, recent_n = 0 WHERE id = ?`, cfg.ID); err != nil {
			return monitor.Monitor{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return monitor.Monitor{}, err
	}
	return s.Monitor(ctx, cfg.ID)
}

// DeleteMonitor borra el monitor con sus chequeos, resúmenes y eventos (ON DELETE CASCADE).
func (s *Store) DeleteMonitor(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM monitors WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// SetPaused pausa o reanuda un monitor.
func (s *Store) SetPaused(ctx context.Context, id int64, paused bool) (monitor.Monitor, error) {
	res, err := s.db.ExecContext(ctx, `UPDATE monitors SET paused = ?, updated_at = ? WHERE id = ?`, paused, time.Now().Unix(), id)
	if err != nil {
		return monitor.Monitor{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return monitor.Monitor{}, ErrNotFound
	}
	return s.Monitor(ctx, id)
}

// Monitor devuelve un monitor o ErrNotFound.
func (s *Store) Monitor(ctx context.Context, id int64) (monitor.Monitor, error) {
	return scanMonitor(s.db.QueryRowContext(ctx, `SELECT `+monitorColumns+` FROM monitors WHERE id = ?`, id))
}

// Monitors devuelve todos, por orden de creación.
func (s *Store) Monitors(ctx context.Context) ([]monitor.Monitor, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+monitorColumns+` FROM monitors ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []monitor.Monitor{}
	for rows.Next() {
		m, err := scanMonitor(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

// RecordCheck guarda un chequeo, actualiza el resumen del día y el estado del monitor, y el evento si lo hay,
// todo en una transacción. Devuelve ErrNotFound si el monitor ya no existe.
func (s *Store) RecordCheck(ctx context.Context, c monitor.Check, st monitor.State, ev *monitor.Event) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()

	var certExpires int64
	if st.CertExpires != nil {
		certExpires = st.CertExpires.Unix()
	}
	res, err := tx.ExecContext(ctx,
		`UPDATE monitors SET status = ?, fail_streak = ?, ok_streak = ?, status_since = ?, last_check_at = ?, last_latency_ms = ?,
		 last_message = ?, cert_expires_at = ?, cert_warn = ?,
		 degraded = ?, recent_fails = ?, recent_n = ? WHERE id = ?`,
		st.Status, st.FailStreak, st.OkStreak, unixOrNil(st.Since), c.TS.Unix(), c.LatencyMS, c.Message, certExpires, st.CertWarn,
		st.Degraded, int64(st.RecentFails), st.RecentN, c.MonitorID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}

	if _, err := tx.ExecContext(ctx,
		`INSERT INTO checks (monitor_id, ts, status, ok, latency_ms, message) VALUES (?, ?, ?, ?, ?, ?)`,
		c.MonitorID, c.TS.Unix(), c.Status, c.OK, c.LatencyMS, c.Message); err != nil {
		return err
	}

	// Solo los chequeos que responden y miden tiempo cuentan para el promedio de latencia.
	var latencySum float64
	var latencyN int
	if c.Status != monitor.CheckDown && c.LatencyMS > 0 {
		latencySum, latencyN = c.LatencyMS, 1
	}
	up := 0
	if c.OK {
		up = 1
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO monitor_daily (monitor_id, day, total, up, latency_sum, latency_n) VALUES (?, ?, 1, ?, ?, ?)
		 ON CONFLICT (monitor_id, day) DO UPDATE SET total = total + 1, up = up + excluded.up,
		 latency_sum = latency_sum + excluded.latency_sum, latency_n = latency_n + excluded.latency_n`,
		c.MonitorID, c.TS.Unix()/secondsPerDay, up, latencySum, latencyN); err != nil {
		return err
	}

	if ev != nil {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO monitor_events (monitor_id, ts, kind, message) VALUES (?, ?, ?, ?)`,
			ev.MonitorID, ev.TS.Unix(), ev.Kind, ev.Message); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// RecentStatuses devuelve el estado de los últimos n chequeos de cada monitor, del más viejo al más nuevo.
func (s *Store) RecentStatuses(ctx context.Context, ids []int64, n int) (map[int64][]string, error) {
	out := make(map[int64][]string, len(ids))
	for _, id := range ids {
		statuses, err := s.recentStatuses(ctx, id, n)
		if err != nil {
			return nil, err
		}
		out[id] = statuses
	}
	return out, nil
}

func (s *Store) recentStatuses(ctx context.Context, id int64, n int) ([]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT status FROM checks WHERE monitor_id = ? ORDER BY ts DESC, rowid DESC LIMIT ?`, id, n)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	statuses := []string{}
	for rows.Next() {
		var st string
		if err := rows.Scan(&st); err != nil {
			return nil, err
		}
		statuses = append(statuses, st)
	}
	slices.Reverse(statuses)
	return statuses, rows.Err()
}

// Stats son los números del panel de detalle. Un campo nil significa "sin datos": la UI muestra "—".
type Stats struct {
	AvgLatency24h *float64 `json:"avg_24h_ms"`
	Uptime24h     *float64 `json:"uptime_24h"` // porcentaje, 0–100
	Uptime30d     *float64 `json:"uptime_30d"`
}

// Stats calcula el promedio y el uptime de 24 h (de los chequeos crudos) y el de 30 d (de los resúmenes diarios).
func (s *Store) Stats(ctx context.Context, id int64, now time.Time) (Stats, error) {
	var st Stats

	var total, up sql.NullInt64
	var avg sql.NullFloat64
	if err := s.db.QueryRowContext(ctx,
		`SELECT COUNT(*), SUM(ok), AVG(CASE WHEN status != 'down' AND latency_ms > 0 THEN latency_ms END)
		 FROM checks WHERE monitor_id = ? AND ts >= ?`, id, now.Add(-24*time.Hour).Unix()).Scan(&total, &up, &avg); err != nil {
		return Stats{}, err
	}
	if total.Int64 > 0 {
		st.Uptime24h = percent(up.Int64, total.Int64)
	}
	if avg.Valid {
		st.AvgLatency24h = &avg.Float64
	}

	if err := s.db.QueryRowContext(ctx,
		`SELECT SUM(total), SUM(up) FROM monitor_daily WHERE monitor_id = ? AND day > ?`,
		id, now.Unix()/secondsPerDay-30).Scan(&total, &up); err != nil {
		return Stats{}, err
	}
	if total.Int64 > 0 {
		st.Uptime30d = percent(up.Int64, total.Int64)
	}
	return st, nil
}

func percent(part, total int64) *float64 {
	p := float64(part) / float64(total) * 100
	return &p
}

// LatencyPoint es un tramo de la serie de tiempo de respuesta. MS es nil si en el tramo no hubo medición.
type LatencyPoint struct {
	T    time.Time `json:"t"`
	MS   *float64  `json:"ms"`
	Down bool      `json:"down"`
}

// LatencySeries devuelve count tramos de duración bucket que terminan en now, del más viejo al más nuevo.
func (s *Store) LatencySeries(ctx context.Context, id int64, now time.Time, bucket time.Duration, count int) ([]LatencyPoint, error) {
	step := int64(bucket.Seconds())
	end := now.Unix() - now.Unix()%step + step // el tramo en curso es el último
	from := end - step*int64(count)

	points := make([]LatencyPoint, count)
	for i := range points {
		points[i].T = time.Unix(from+int64(i)*step, 0).UTC()
	}

	rows, err := s.db.QueryContext(ctx,
		`SELECT (ts - ?) / ?, AVG(CASE WHEN status != 'down' AND latency_ms > 0 THEN latency_ms END), MIN(ok) = 0
		 FROM checks WHERE monitor_id = ? AND ts >= ? GROUP BY 1`, from, step, id, from)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var idx int
		var avg sql.NullFloat64
		var down bool
		if err := rows.Scan(&idx, &avg, &down); err != nil {
			return nil, err
		}
		if idx < 0 || idx >= count {
			continue
		}
		if avg.Valid {
			points[idx].MS = &avg.Float64
		}
		points[idx].Down = down
	}
	return points, rows.Err()
}

// Events devuelve los últimos eventos del monitor, del más reciente al más viejo.
func (s *Store) Events(ctx context.Context, id int64, limit int) ([]monitor.Event, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, monitor_id, ts, kind, message FROM monitor_events WHERE monitor_id = ? ORDER BY ts DESC, id DESC LIMIT ?`, id, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []monitor.Event{}
	for rows.Next() {
		var e monitor.Event
		var ts int64
		if err := rows.Scan(&e.ID, &e.MonitorID, &ts, &e.Kind, &e.Message); err != nil {
			return nil, err
		}
		e.TS = time.Unix(ts, 0).UTC()
		out = append(out, e)
	}
	return out, rows.Err()
}

// PurgeMonitorData borra lo que pasó su retención: chequeos de más de 7 días y eventos y resúmenes de más de un año.
func (s *Store) PurgeMonitorData(ctx context.Context, now time.Time) error {
	for _, q := range []struct {
		sql    string
		cutoff int64
	}{
		{`DELETE FROM checks WHERE ts < ?`, now.Add(-checkRetention).Unix()},
		{`DELETE FROM monitor_events WHERE ts < ?`, now.Add(-eventRetention).Unix()},
		{`DELETE FROM monitor_daily WHERE day < ?`, now.Add(-dayRetention).Unix() / secondsPerDay},
	} {
		if _, err := s.db.ExecContext(ctx, q.sql, q.cutoff); err != nil {
			return err
		}
	}
	return nil
}
