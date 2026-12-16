package api

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"custos/internal/monitor"
)

// Un código sin traducción dejaría el mensaje en español en la interfaz en inglés.
func TestEveryErrorCodeHasTranslation(t *testing.T) {
	en, err := os.ReadFile("../../web/src/i18n/en.ts")
	if err != nil {
		t.Fatal(err)
	}
	files, err := filepath.Glob("../*/*.go")
	if err != nil {
		t.Fatal(err)
	}
	re := regexp.MustCompile(`(?:writeError\(w, [\w.]+, |coded\.New\(|invalid\(|Code: )"([a-z_]+)"`)
	seen := 0
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range re.FindAllStringSubmatch(string(src), -1) {
			seen++
			if !strings.Contains(string(en), "'errors."+m[1]+"':") {
				t.Errorf("%s: el código %q no está en en.ts", f, m[1])
			}
		}
	}
	if seen < 40 {
		t.Fatalf("solo se encontraron %d códigos: la expresión regular dejó de coincidir", seen)
	}
}

func TestValidationErrorCarriesCodeAndParams(t *testing.T) {
	cfg := monitor.Config{Name: "x", IntervalS: 1}
	rec := httptest.NewRecorder()
	writeCodedErr(rec, httptest.NewRequest(http.MethodPost, "/", nil), http.StatusBadRequest, cfg.Normalize())
	var body struct {
		Error, Code string
		Params      map[string]int
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if body.Code != "interval_range" || body.Params["n"] != monitor.MinInterval || !strings.HasPrefix(body.Error, "El intervalo") {
		t.Errorf("respuesta inesperada: %s", rec.Body)
	}
}
