package metrics

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Límites de un scrape: el endpoint es de una app del usuario y no puede agotar la memoria de Custos.
const (
	maxScrapeBytes  = 4 << 20
	maxScrapeSeries = 20_000
)

var errScrapeTooBig = errors.New("la respuesta supera el límite de 4 MiB o 20000 series")

// Series es una muestra del formato de texto de Prometheus u OpenMetrics.
type Series struct {
	Name   string
	Labels map[string]string // nil si no tiene
	Value  float64           // puede ser NaN o infinito
}

// ParseText lee la exposición en texto. Comentarios (# HELP, # TYPE, # EOF) y marcas de tiempo se ignoran.
func ParseText(r io.Reader) ([]Series, error) {
	lr := &io.LimitedReader{R: r, N: maxScrapeBytes + 1}
	sc := bufio.NewScanner(lr)
	sc.Buffer(nil, maxScrapeBytes+1)
	var out []Series
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" || line[0] == '#' {
			continue
		}
		s, ok := parseLine(line)
		if !ok {
			if lr.N <= 0 {
				return nil, errScrapeTooBig
			}
			return nil, fmt.Errorf("la línea %d no tiene formato de métricas de Prometheus", n)
		}
		if len(out) == maxScrapeSeries {
			return nil, errScrapeTooBig
		}
		out = append(out, s)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if lr.N <= 0 {
		return nil, errScrapeTooBig
	}
	return out, nil
}

func parseLine(line string) (Series, bool) {
	i := strings.IndexAny(line, "{ \t")
	if i < 0 || !metricName.MatchString(line[:i]) {
		return Series{}, false
	}
	s := Series{Name: line[:i]}
	rest := line[i:]
	if rest[0] == '{' {
		var ok bool
		if s.Labels, rest, ok = parseLabels(rest[1:]); !ok {
			return Series{}, false
		}
	}
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return Series{}, false
	}
	v, err := strconv.ParseFloat(fields[0], 64)
	s.Value = v
	return s, err == nil
}

// parseLabels lee a="x",b="y"} y devuelve lo que queda detrás de la llave.
func parseLabels(s string) (map[string]string, string, bool) {
	var labels map[string]string
	for {
		s = strings.TrimLeft(s, " \t,")
		if strings.HasPrefix(s, "}") {
			return labels, s[1:], true
		}
		name, rest, ok := strings.Cut(s, "=")
		rest = strings.TrimLeft(rest, " \t")
		if !ok || !strings.HasPrefix(rest, `"`) {
			return nil, "", false
		}
		end := 1
		for end < len(rest) && rest[end] != '"' {
			if rest[end] == '\\' {
				end++
			}
			end++
		}
		if end >= len(rest) {
			return nil, "", false
		}
		value := rest[1:end]
		if strings.Contains(value, `\`) {
			value = labelEscapes.Replace(value)
		}
		if labels == nil {
			labels = map[string]string{}
		}
		labels[strings.TrimSpace(name)] = value
		s = rest[end+1:]
	}
}

var labelEscapes = strings.NewReplacer(`\\`, `\`, `\"`, `"`, `\n`, "\n")
