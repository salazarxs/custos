package logs

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"time"
)

// ErrNoJournal: no hay journalctl, como dentro de la imagen de contenedor.
var ErrNoJournal = errors.New("journald no disponible")

const maxUnits = 500

// shortcut: journald se lee a través de journalctl, así que solo funciona en modo directo; en Docker/Podman
// haría falta leer el formato binario del journal.
func journalctl(ctx context.Context, root string, args ...string) (*exec.Cmd, error) {
	bin, err := exec.LookPath("journalctl")
	if err != nil {
		return nil, ErrNoJournal
	}
	if root != "" && root != "/" {
		args = append(args, "--root="+root)
	}
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.WaitDelay = time.Second
	return cmd, nil
}

// Units devuelve los servicios que han escrito en el journal.
func Units(ctx context.Context, root string) ([]string, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd, err := journalctl(ctx, root, "--field=_SYSTEMD_UNIT")
	if err != nil {
		return nil, err
	}
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("leer las unidades del journal: %w", err)
	}
	units := []string{}
	for _, u := range strings.Fields(string(out)) {
		if strings.HasSuffix(u, ".service") {
			units = append(units, u)
		}
	}
	slices.Sort(units)
	return units[:min(len(units), maxUnits)], nil
}

// Journal sigue una unidad de systemd hasta que ctx se cancela.
func Journal(ctx context.Context, root, unit string, tail int, since time.Time, emit func(Line)) error {
	args := []string{"--output=json", "--all", "--follow", "--no-pager", "--lines=" + strconv.Itoa(tail), "--unit=" + unit}
	if !since.IsZero() {
		args = append(args, fmt.Sprintf("--since=@%d.%06d", since.Unix(), since.Nanosecond()/1000))
	}
	cmd, err := journalctl(ctx, root, args...)
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	readErr := readJournal(out, unit, emit)
	if readErr != nil {
		cmd.Process.Kill()
	}
	return errors.Join(readErr, cmd.Wait())
}

// readJournal interpreta la salida de journalctl --output=json: un objeto por línea.
func readJournal(r io.Reader, unit string, emit func(Line)) error {
	dec := json.NewDecoder(bufio.NewReader(r))
	for {
		var e struct {
			Message  json.RawMessage `json:"MESSAGE"`
			Time     string          `json:"__REALTIME_TIMESTAMP"`
			Priority string          `json:"PRIORITY"`
		}
		if err := dec.Decode(&e); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		text, ok := journalMessage(e.Message)
		if !ok {
			continue
		}
		line := Line{Container: unit, Text: text[:min(len(text), maxLine)]}
		if us, err := strconv.ParseInt(e.Time, 10, 64); err == nil {
			line.Time = time.UnixMicro(us)
		}
		p, err := strconv.Atoi(e.Priority)
		line.Stderr = err == nil && p <= 3
		emit(line)
	}
}

// journalMessage: MESSAGE es un texto, o un array de bytes si no es UTF-8 imprimible.
func journalMessage(raw json.RawMessage) (string, bool) {
	var s string
	if json.Unmarshal(raw, &s) == nil {
		return s, s != ""
	}
	var nums []int
	if json.Unmarshal(raw, &nums) != nil {
		return "", false
	}
	b := make([]byte, len(nums))
	for i, n := range nums {
		b[i] = byte(n)
	}
	return string(b), len(b) > 0
}
