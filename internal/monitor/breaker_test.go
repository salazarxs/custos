package monitor

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

// feed aplica una secuencia de chequeos ('.' bien, 'x' mal) y devuelve el estado y los eventos en orden.
func feed(b Breaker, c Config, st State, seq string) (State, []string) {
	var events []string
	for _, r := range seq {
		res := okResult(20)
		if r == 'x' {
			res = badResult("timeout")
		}
		var ev *Event
		st, _, ev = Evaluate(st, res, c, b, t0)
		if ev != nil {
			events = append(events, ev.Kind)
		}
	}
	return st, events
}

func TestBreaker(t *testing.T) {
	both := Breaker{Enabled: true, Consecutive: 2, Percent: 40, Window: 5}
	percent := Breaker{Enabled: true, Percent: 40, Window: 5}
	cases := []struct {
		name     string
		b        Breaker
		seq      string
		degraded bool
		events   []string
	}{
		{"fallos seguidos", both, ".xx", true, []string{EventDegraded}},
		{"se estabiliza", both, "xx.", false, []string{EventDegraded, EventStable}},
		{"porcentaje con la ventana completa", percent, "x.x..", true, []string{EventDegraded}},
		{"ventana incompleta", percent, "x.x.", false, nil},
		{"el fallo sale de la ventana", percent, "x.x...", false, []string{EventDegraded, EventStable}},
		{"caído manda y no avisa estable", both, "xxx", false, []string{EventDegraded, EventDown}},
		{"la recuperación no se tapa", percent, "xxx..", true, []string{EventDown, EventUp, EventDegraded}},
		{"desactivado", Breaker{Consecutive: 1, Percent: 1, Window: 5}, "x.x..", false, nil},
	}
	for _, tc := range cases {
		st, events := feed(tc.b, cfg3(), State{Status: StatusUp}, tc.seq)
		if st.Degraded != tc.degraded || !slices.Equal(events, tc.events) {
			t.Errorf("%s: degraded=%v eventos=%v, quería %v %v", tc.name, st.Degraded, events, tc.degraded, tc.events)
		}
	}
}

func TestBreakerWindowOf64(t *testing.T) {
	b := Breaker{Enabled: true, Percent: 100, Window: 64}
	c := Config{Retries: 100}
	st, _ := feed(b, c, State{}, strings.Repeat("x", 63))
	if st.Degraded {
		t.Fatal("con la ventana incompleta no dispara")
	}
	if st, _ = feed(b, c, st, "xx"); !st.Degraded || st.RecentN != 64 {
		t.Errorf("degraded=%v n=%d", st.Degraded, st.RecentN)
	}
}

func TestBreakerValidate(t *testing.T) {
	ok := []Breaker{{Window: 5}, {Consecutive: 20, Percent: 100, Window: 64}}
	bad := []Breaker{{Consecutive: -1, Window: 5}, {Consecutive: 21, Window: 5}, {Percent: 101, Window: 5}, {Percent: -1, Window: 5}, {Window: 4}, {Window: 65}}
	for _, b := range ok {
		if err := b.Validate(); err != nil {
			t.Errorf("%+v: %v", b, err)
		}
	}
	for _, b := range bad {
		if err := b.Validate(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%+v: err = %v", b, err)
		}
	}
}
