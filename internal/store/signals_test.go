package store

import (
	"errors"
	"testing"
	"time"

	"custos/internal/metrics"
)

func TestSignalTargetsAndSeries(t *testing.T) {
	st, err := Open(t.Context(), t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := t.Context()

	tg := metrics.Target{Name: "api", URL: "http://x/metrics", Include: []string{"^http_"}, Exclude: []string{}}
	tg, err = st.SaveTarget(ctx, tg)
	if err != nil || tg.ID == 0 {
		t.Fatal(tg.ID, err)
	}
	if _, err := st.SaveTarget(ctx, metrics.Target{Name: "api"}); !errors.Is(err, ErrTargetNameTaken) {
		t.Errorf("nombre repetido: %v", err)
	}
	tg.Container = "web"
	if _, err := st.SaveTarget(ctx, tg); err != nil {
		t.Fatal(err)
	}
	if got, err := st.Target(ctx, tg.ID); err != nil || got.Container != "web" || got.Include[0] != "^http_" {
		t.Fatal(got, err)
	}
	if _, err := st.SaveTarget(ctx, metrics.Target{ID: 999, Name: "z"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("editar uno inexistente: %v", err)
	}

	base := time.Unix(1_800_000_000, 0) // múltiplo de 900
	two, four := 2.0, 4.0
	for i, v := range []*float64{&two, &four} {
		err := st.InsertSignals(ctx, base.Add(time.Duration(i)*10*time.Second), map[int64]metrics.Signals{tg.ID: {RPS: v}, 999: {RPS: v}})
		if err != nil {
			t.Fatal(err)
		}
	}
	now := base.Add(time.Hour)
	if err := st.RollupMetrics(ctx, base.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	pts, err := st.SignalSeries(ctx, tg.ID, Range24h, now)
	if err != nil || len(pts) != 1 || *pts[0].RPS != 3 || pts[0].ErrorPct != nil {
		t.Fatalf("agregado: %+v %v", pts, err)
	}

	if err := st.PurgeMetrics(ctx, base.Add(25*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if pts, _ := st.SignalSeries(ctx, tg.ID, Range1h, base.Add(time.Minute)); len(pts) != 0 {
		t.Errorf("las crudas no se purgaron: %+v", pts)
	}

	if err := st.DeleteTarget(ctx, tg.ID); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM signal_metrics`).Scan(&n); err != nil || n != 0 {
		t.Errorf("quedó historial: %d %v", n, err)
	}
	if err := st.DeleteTarget(ctx, tg.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("borrar dos veces: %v", err)
	}
}
