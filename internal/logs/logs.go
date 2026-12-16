// Package logs interpreta el flujo de logs de Docker. No guarda nada.
package logs

import (
	"bytes"
	"encoding/binary"
	"io"
	"strings"
	"time"
)

// maxLine acota la memoria ante una salida sin saltos de línea; lo que sobra se descarta.
const maxLine = 16 << 10

// Line es una línea de log de un contenedor.
type Line struct {
	Container string
	Time      time.Time
	Stderr    bool
	Text      string
}

// Read lee el flujo hasta que termina y llama a emit por cada línea. Sin TTY, Docker antepone a cada
// trozo una cabecera de 8 bytes: el primero dice el flujo (2 = stderr) y los cuatro últimos la longitud.
func Read(r io.Reader, container string, tty bool, emit func(Line)) error {
	stdout := &lineBuffer{container: container, emit: emit}
	stderr := &lineBuffer{container: container, emit: emit, stderr: true}
	defer stdout.flush()
	defer stderr.flush()

	chunk := make([]byte, 4<<10)
	if tty {
		_, err := io.CopyBuffer(stdout, struct{ io.Reader }{r}, chunk)
		return err
	}
	var head [8]byte
	for {
		if _, err := io.ReadFull(r, head[:]); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		dst := stdout
		if head[0] == 2 {
			dst = stderr
		}
		frame := io.LimitReader(r, int64(binary.BigEndian.Uint32(head[4:])))
		if _, err := io.CopyBuffer(dst, struct{ io.Reader }{frame}, chunk); err != nil {
			return err
		}
	}
}

// lineBuffer junta trozos hasta completar una línea.
type lineBuffer struct {
	container string
	stderr    bool
	emit      func(Line)
	buf       []byte
}

func (l *lineBuffer) Write(p []byte) (int, error) {
	n := len(p)
	for {
		i := bytes.IndexByte(p, '\n')
		part := p
		if i >= 0 {
			part = p[:i]
		}
		l.buf = append(l.buf, part[:min(len(part), maxLine-len(l.buf))]...)
		if i < 0 {
			return n, nil
		}
		l.flush()
		p = p[i+1:]
	}
}

// flush emite lo acumulado, separando la marca de tiempo que añade timestamps=1.
func (l *lineBuffer) flush() {
	if len(l.buf) == 0 {
		return
	}
	text := strings.TrimSuffix(string(l.buf), "\r")
	l.buf = l.buf[:0]
	line := Line{Container: l.container, Stderr: l.stderr, Text: text}
	stamp, rest, _ := strings.Cut(text, " ")
	if t, err := time.Parse(time.RFC3339Nano, stamp); err == nil {
		line.Time, line.Text = t, rest
	}
	l.emit(line)
}
