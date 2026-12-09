package webui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func testFS() fstest.MapFS {
	return fstest.MapFS{
		"index.html":    {Data: []byte("<html>SPA</html>")},
		"assets/app.js": {Data: []byte("console.log(1)")},
		"favicon.svg":   {Data: []byte("<svg/>")},
	}
}

func get(t *testing.T, h http.Handler, method, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestServesExistingFile(t *testing.T) {
	rec := get(t, NewHandler(testFS()), "GET", "/assets/app.js")
	if rec.Code != 200 || rec.Body.String() != "console.log(1)" {
		t.Fatalf("estado %d, cuerpo %q", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("Cache-Control"); got != "public, max-age=31536000, immutable" {
		t.Errorf("Cache-Control = %q", got)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "javascript") {
		t.Errorf("Content-Type = %q", ct)
	}
}

func TestServesOtherStaticFilesWithShortCache(t *testing.T) {
	rec := get(t, NewHandler(testFS()), "GET", "/favicon.svg")
	if rec.Code != 200 {
		t.Fatalf("estado %d", rec.Code)
	}
	if got := rec.Header().Get("Cache-Control"); got != "public, max-age=3600" {
		t.Errorf("Cache-Control = %q", got)
	}
}

func TestIndexIsNotCached(t *testing.T) {
	for _, target := range []string{"/", "/index.html"} {
		rec := get(t, NewHandler(testFS()), "GET", target)
		if rec.Code != 200 || rec.Body.String() != "<html>SPA</html>" {
			t.Errorf("%s: estado %d, cuerpo %q", target, rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
			t.Errorf("%s: Cache-Control = %q", target, got)
		}
	}
}

func TestSPAFallbackForRoutes(t *testing.T) {
	for _, target := range []string{"/monitores", "/monitores/nuevo", "/assets"} {
		rec := get(t, NewHandler(testFS()), "GET", target)
		if rec.Code != 200 || rec.Body.String() != "<html>SPA</html>" {
			t.Errorf("%s: estado %d, cuerpo %q", target, rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Cache-Control"); got != "no-cache" {
			t.Errorf("%s: Cache-Control = %q", target, got)
		}
	}
}

func TestMissingAssetIs404(t *testing.T) {
	for _, target := range []string{"/assets/falta.js", "/otro.ico", "/assets/sub/falta.css"} {
		rec := get(t, NewHandler(testFS()), "GET", target)
		if rec.Code != 404 {
			t.Errorf("%s: estado %d, quería 404", target, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "SPA") {
			t.Errorf("%s: no debería devolver index.html", target)
		}
	}
}

func TestPathTraversalDoesNotEscape(t *testing.T) {
	fsys := testFS()
	fsys["secreto.txt"] = &fstest.MapFile{Data: []byte("root:x:0:0")}
	h := NewHandler(fstest.MapFS{"index.html": fsys["index.html"], "assets/app.js": fsys["assets/app.js"]})

	for _, target := range []string{"/../../etc/passwd", "/assets/../../secreto.txt", "/..%2f..%2fsecreto.txt"} {
		rec := get(t, h, "GET", target)
		if strings.Contains(rec.Body.String(), "root:") {
			t.Errorf("%s: filtró contenido fuera del FS", target)
		}
		if rec.Code != 200 && rec.Code != 404 {
			t.Errorf("%s: estado %d", target, rec.Code)
		}
	}
}

func TestPostIsRejected(t *testing.T) {
	rec := get(t, NewHandler(testFS()), "POST", "/")
	if rec.Code != 405 {
		t.Errorf("estado %d, quería 405", rec.Code)
	}
	if allow := rec.Header().Get("Allow"); allow != "GET, HEAD" {
		t.Errorf("Allow = %q", allow)
	}
}

func TestHeadReturnsHeadersWithoutBody(t *testing.T) {
	rec := get(t, NewHandler(testFS()), "HEAD", "/monitores")
	if rec.Code != 200 || rec.Body.Len() != 0 {
		t.Errorf("estado %d, cuerpo %q", rec.Code, rec.Body.String())
	}
}

func TestMissingBuildReturns503(t *testing.T) {
	for _, fsys := range []fstest.MapFS{{}, {".gitkeep": {}}} {
		for _, target := range []string{"/", "/monitores", "/assets/app.js"} {
			rec := get(t, NewHandler(fsys), "GET", target)
			if rec.Code != 503 {
				t.Errorf("%s: estado %d, quería 503", target, rec.Code)
			}
			if !strings.Contains(rec.Body.String(), "La interfaz no está compilada. Ejecuta make build.") {
				t.Errorf("%s: cuerpo %q", target, rec.Body.String())
			}
		}
	}
}
