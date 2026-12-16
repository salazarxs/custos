package logs

import (
	"encoding/binary"
	"strings"
	"testing"
)

func frame(stream byte, s string) string {
	head := [8]byte{0: stream}
	binary.BigEndian.PutUint32(head[4:], uint32(len(s)))
	return string(head[:]) + s
}

func TestRead(t *testing.T) {
	const ts = "2026-12-16T10:00:00.5Z "
	cases := map[string]struct {
		in   string
		tty  bool
		want []string // "stream|texto"
	}{
		"multiplexado, con líneas partidas entre tramas": {
			in:   frame(1, ts+"ho") + frame(2, ts+"fallo\n") + frame(1, "la\n"+ts+"sin salto"),
			want: []string{"err|fallo", "out|hola", "out|sin salto"},
		},
		"tty": {in: ts + "uno\r\n" + ts + "dos\r\n", tty: true, want: []string{"out|uno", "out|dos"}},
		"línea enorme recortada": {
			in:   frame(1, ts+strings.Repeat("x", 3*maxLine)+"\n") + frame(1, ts+"sigue\n"),
			want: []string{"out|" + strings.Repeat("x", maxLine-len(ts)), "out|sigue"},
		},
		"trama cortada": {in: frame(1, ts+"entera\n") + "\x01\x00", want: []string{"out|entera"}},
	}
	for name, c := range cases {
		var got []string
		Read(strings.NewReader(c.in), "web", c.tty, func(l Line) {
			if l.Time.IsZero() || l.Container != "web" {
				t.Errorf("%s: línea sin hora o contenedor: %+v", name, l)
			}
			stream := "out|"
			if l.Stderr {
				stream = "err|"
			}
			got = append(got, stream+l.Text)
		})
		if strings.Join(got, "\n") != strings.Join(c.want, "\n") {
			t.Errorf("%s: %.200q", name, got)
		}
	}
}
