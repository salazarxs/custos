// Package webui sirve la SPA compilada, embebida en el binario.
package webui

import (
	"bytes"
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

// dist se llena con `make build` (copia web/dist aquí). En el repo solo existe .gitkeep.
//
//go:embed all:dist
var embedded embed.FS

const missingBuildMessage = "La interfaz no está compilada. Ejecuta make build.\n"

// Handler sirve la interfaz embebida en el binario.
func Handler() http.Handler {
	sub, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err) // dist se embebe al compilar: que falte es un error de compilación, no de ejecución
	}
	return NewHandler(sub)
}

// NewHandler sirve fsys como una SPA:
//   - un archivo que existe se sirve tal cual (los de assets/ llevan hash, así que se cachean un año);
//   - una ruta sin extensión (/monitores) recibe index.html para que la resuelva el router del navegador;
//   - un archivo con extensión que no existe es un 404, no index.html;
//   - si no hay index.html (la interfaz no se compiló) responde 503 con un aviso.
func NewHandler(fsys fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
			return
		}

		index, err := fs.ReadFile(fsys, "index.html")
		if err != nil {
			w.Header().Set("Content-Type", "text/plain; charset=utf-8")
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte(missingBuildMessage))
			return
		}

		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" || name == "index.html" {
			serve(w, r, "index.html", index, "no-cache")
			return
		}

		if data, err := fs.ReadFile(fsys, name); err == nil {
			cache := "public, max-age=3600"
			if strings.HasPrefix(name, "assets/") {
				cache = "public, max-age=31536000, immutable"
			}
			serve(w, r, name, data, cache)
			return
		}

		if path.Ext(name) != "" {
			http.Error(w, "No encontrado", http.StatusNotFound)
			return
		}
		serve(w, r, "index.html", index, "no-cache")
	})
}

func serve(w http.ResponseWriter, r *http.Request, name string, data []byte, cacheControl string) {
	w.Header().Set("Cache-Control", cacheControl)
	http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
}
