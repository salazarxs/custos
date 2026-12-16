package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"custos/internal/coded"
	"custos/internal/metrics"
)

// ErrTargetNameTaken: ya hay un objetivo con ese nombre.
var ErrTargetNameTaken = coded.New("target_name_taken", "Ya existe un objetivo con ese nombre")

const targetColumns = `id, name, url, include, exclude, requests_metric, latency_metric, saturation_metric, container`

func scanTarget(row scanner) (metrics.Target, error) {
	var (
		t                metrics.Target
		include, exclude string
	)
	err := row.Scan(&t.ID, &t.Name, &t.URL, &include, &exclude, &t.Requests, &t.Latency, &t.Saturation, &t.Container)
	if errors.Is(err, sql.ErrNoRows) {
		return t, ErrNotFound
	}
	if err != nil {
		return t, err
	}
	if err := json.Unmarshal([]byte(include), &t.Include); err != nil {
		return t, err
	}
	return t, json.Unmarshal([]byte(exclude), &t.Exclude)
}

// Targets devuelve los objetivos ordenados por nombre.
func (s *Store) Targets(ctx context.Context) ([]metrics.Target, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+targetColumns+` FROM scrape_targets ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []metrics.Target{}
	for rows.Next() {
		t, err := scanTarget(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	return out, rows.Err()
}

// Target devuelve un objetivo o ErrNotFound.
func (s *Store) Target(ctx context.Context, id int64) (metrics.Target, error) {
	return scanTarget(s.db.QueryRowContext(ctx, `SELECT `+targetColumns+` FROM scrape_targets WHERE id = ?`, id))
}

// SaveTarget crea el objetivo (ID 0) o lo actualiza. t debe estar validado.
func (s *Store) SaveTarget(ctx context.Context, t metrics.Target) (metrics.Target, error) {
	include, err := json.Marshal(t.Include)
	if err != nil {
		return t, err
	}
	exclude, err := json.Marshal(t.Exclude)
	if err != nil {
		return t, err
	}
	args := []any{t.Name, t.URL, string(include), string(exclude), t.Requests, t.Latency, t.Saturation, t.Container}
	query := `INSERT INTO scrape_targets (name, url, include, exclude, requests_metric, latency_metric, saturation_metric, container)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`
	if t.ID != 0 {
		query = `UPDATE scrape_targets SET name = ?, url = ?, include = ?, exclude = ?, requests_metric = ?, latency_metric = ?,
			saturation_metric = ?, container = ? WHERE id = ?`
		args = append(args, t.ID)
	}
	res, err := s.db.ExecContext(ctx, query, args...)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE constraint failed") {
			return t, ErrTargetNameTaken
		}
		return t, err
	}
	if t.ID == 0 {
		t.ID, err = res.LastInsertId()
		return t, err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return t, errors.Join(err, ErrNotFound)
	}
	return t, nil
}

// DeleteTarget borra el objetivo y su historial.
func (s *Store) DeleteTarget(ctx context.Context, id int64) error {
	res, err := s.db.ExecContext(ctx, `DELETE FROM scrape_targets WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return errors.Join(err, ErrNotFound)
	}
	return nil
}

// InsertSignals guarda una tanda de señales. Ignora los objetivos borrados entretanto.
func (s *Store) InsertSignals(ctx context.Context, at time.Time, signals map[int64]metrics.Signals) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for id, g := range signals {
		if _, err := tx.ExecContext(ctx,
			`INSERT OR REPLACE INTO signal_metrics (target_id, res, ts, rps, error_pct, p95_ms, saturation)
			 SELECT id, ?, ?, ?, ?, ?, ? FROM scrape_targets WHERE id = ?`,
			resRaw, at.Unix(), g.RPS, g.ErrorPct, g.P95Ms, g.Saturation, id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// SignalPoint es un punto de la serie de un objetivo. T son segundos Unix.
type SignalPoint struct {
	T int64
	metrics.Signals
}

// SignalSeries devuelve la serie de un objetivo para un rango, en orden cronológico.
func (s *Store) SignalSeries(ctx context.Context, id int64, r Range, now time.Time) ([]SignalPoint, error) {
	res, span := r.resolution()
	rows, err := s.db.QueryContext(ctx,
		`SELECT ts, rps, error_pct, p95_ms, saturation FROM signal_metrics
		 WHERE target_id = ? AND res = ? AND ts >= ? ORDER BY ts`, id, res, now.Add(-span).Unix())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SignalPoint{}
	for rows.Next() {
		var p SignalPoint
		if err := rows.Scan(&p.T, &p.RPS, &p.ErrorPct, &p.P95Ms, &p.Saturation); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}
