package logs

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTailFileFollowsAppendsAndRotation(t *testing.T) {
	old := filePoll
	filePoll = time.Millisecond
	t.Cleanup(func() { filePoll = old })

	path := filepath.Join(t.TempDir(), "a.log")
	write := func(flag int, s string) {
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|flag, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		f.WriteString(s)
	}
	write(os.O_TRUNC, "vieja\nuno\n2026-01-02T03:04:05Z dos\nmed")

	ctx, cancel := context.WithCancel(t.Context())
	lines := make(chan Line, 16)
	done := make(chan error)
	go func() { done <- TailFile(ctx, path, 3, func(l Line) { lines <- l }) }()
	next := func(want string) Line {
		t.Helper()
		select {
		case l := <-lines:
			if l.Text != want || l.Time.IsZero() {
				t.Fatalf("línea %+v, quería %q", l, want)
			}
			return l
		case <-time.After(5 * time.Second):
			t.Fatalf("no llegó %q", want)
			return Line{}
		}
	}
	next("uno")
	if l := next("dos"); l.Time.Year() != 2026 {
		t.Errorf("marca de tiempo = %v", l.Time)
	}
	write(os.O_APPEND, "ia\n")
	next("media")
	write(os.O_TRUNC, "t\n") // truncado
	next("t")
	if err := os.Rename(path, path+".1"); err != nil {
		t.Fatal(err)
	}
	write(os.O_TRUNC, "rotada\n")
	next("rotada")
	cancel()
	<-done

	link := path + ".link"
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if err := TailFile(t.Context(), link, 1, func(Line) {}); err != errNotRegular {
		t.Errorf("enlace simbólico: %v", err)
	}
}

func TestReadJournal(t *testing.T) {
	in := `{"MESSAGE":"hola","__REALTIME_TIMESTAMP":"12000000","PRIORITY":"6"}
{"MESSAGE":[97,100,105,243,115],"PRIORITY":"3"}
{"MESSAGE":null}
`
	var got []Line
	if err := readJournal(strings.NewReader(in), "a.service", func(l Line) { got = append(got, l) }); err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Text != "hola" || got[0].Time.Unix() != 12 || got[0].Stderr || got[1].Text != "adi\xf3s" || !got[1].Stderr {
		t.Errorf("%+v", got)
	}
}
