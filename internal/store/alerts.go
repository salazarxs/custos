package store

import (
	"context"
	"encoding/json"

	"custos/internal/monitor"
)

// Breaker devuelve la regla del circuit breaker (la fila la crea la migración 0005).
func (s *Store) Breaker(ctx context.Context) (monitor.Breaker, error) {
	var (
		enabled bool
		params  string
		b       monitor.Breaker
	)
	if err := s.db.QueryRowContext(ctx, `SELECT enabled, params FROM alert_rules WHERE id = 'breaker'`).Scan(&enabled, &params); err != nil {
		return b, err
	}
	if err := json.Unmarshal([]byte(params), &b); err != nil {
		return b, err
	}
	b.Enabled = enabled
	return b, nil
}

// SaveBreaker guarda la regla. b debe estar validado.
func (s *Store) SaveBreaker(ctx context.Context, b monitor.Breaker) error {
	params, err := json.Marshal(b)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx, `UPDATE alert_rules SET enabled = ?, params = ? WHERE id = 'breaker'`, b.Enabled, string(params))
	return err
}
