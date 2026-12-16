package logs

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"time"
)

// tailBytes es lo máximo que se lee del final de un archivo al abrirlo.
const tailBytes = 64 << 10

// Variable solo para que los tests no esperen.
var filePoll = time.Second

var errNotRegular = errors.New("no es un archivo normal")

// TailFile emite las últimas tail líneas de un archivo y lo sigue hasta que ctx se cancela.
// Sigue también las rotaciones: si el archivo se sustituye o se trunca, vuelve a empezar.
// Las líneas sin marca de tiempo llevan la hora de lectura.
func TailFile(ctx context.Context, path string, tail int, emit func(Line)) error {
	f, info, err := openRegular(path)
	if err != nil {
		return err
	}
	defer func() { f.Close() }()

	buf := &lineBuffer{container: path, emit: func(l Line) {
		if l.Time.IsZero() {
			l.Time = time.Now()
		}
		emit(l)
	}}

	offset := info.Size()
	if tail > 0 {
		start := max(0, offset-tailBytes)
		data := make([]byte, offset-start)
		n, err := f.ReadAt(data, start)
		if err != nil && err != io.EOF {
			return err
		}
		offset = start + int64(n)
		buf.Write(lastLines(data[:n], tail, start > 0))
	}

	chunk := make([]byte, 4<<10)
	ticker := time.NewTicker(filePoll)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
		now, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue // a mitad de una rotación
		}
		if err != nil {
			return err
		}
		if !os.SameFile(info, now) || now.Size() < offset {
			next, nextInfo, err := openRegular(path)
			if err != nil {
				return err
			}
			// Lo último escrito en el archivo viejo antes de rotarlo.
			if !os.SameFile(info, nextInfo) {
				io.CopyBuffer(buf, struct{ io.Reader }{io.NewSectionReader(f, offset, tailBytes)}, chunk)
			}
			buf.flush()
			f.Close()
			f, info, offset = next, nextInfo, 0
		}
		n, err := io.CopyBuffer(buf, struct{ io.Reader }{io.NewSectionReader(f, offset, 1<<62)}, chunk)
		offset += n
		if err != nil {
			return err
		}
	}
}

// openRegular rechaza enlaces simbólicos, tuberías y directorios: una tubería bloquearía la apertura y un
// enlace puesto en /var/log podría apuntar a cualquier archivo que Custos pueda leer.
func openRegular(path string) (*os.File, os.FileInfo, error) {
	before, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	if !before.Mode().IsRegular() {
		return nil, nil, errNotRegular
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, nil, err
	}
	info, err := f.Stat()
	if err != nil || !os.SameFile(before, info) {
		f.Close()
		return nil, nil, errNotRegular
	}
	return f, info, nil
}

// lastLines recorta data a sus últimas n líneas. partial: data empieza a mitad de una línea.
func lastLines(data []byte, n int, partial bool) []byte {
	if partial {
		if i := bytes.IndexByte(data, '\n'); i >= 0 {
			data = data[i+1:]
		}
	}
	end := len(data)
	if end > 0 && data[end-1] == '\n' {
		end--
	}
	for ; n > 0; n-- {
		i := bytes.LastIndexByte(data[:end], '\n')
		if i < 0 {
			return data
		}
		end = i
	}
	return data[end+1:]
}
