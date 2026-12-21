package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/alecthomas/kong"
	"github.com/dl-alexandre/agweather-go"
	"github.com/dl-alexandre/agweather-go/cdec"
)

func invoke(t *testing.T, s weather.Sources, args ...string) (string, error) {
	t.Helper()
	var flags cli
	parser, err := kong.New(&flags, kong.Writers(io.Discard, io.Discard))
	if err != nil {
		t.Fatal(err)
	}
	ctx, err := parser.Parse(coordinateArgs(args))
	if err != nil {
		return "", err
	}
	var out bytes.Buffer
	err = flags.run(ctx.Selected().Path(), time.Date(2026, 12, 21, 2, 0, 0, 0, time.UTC), s, &out, io.Discard)
	return out.String(), err
}

func TestOfflineCatalog(t *testing.T) {
	var s weather.Sources
	text, err := invoke(t, s, "stations", "nearby", "--lat", "41.8946", "--lon", "-124.1650")
	if err != nil || !strings.Contains(text, "DR2") || !strings.Contains(text, "1.32") {
		t.Fatal(text, err)
	}
	file := filepath.Join(t.TempDir(), "sites.json")
	if err := os.WriteFile(file, []byte(`[{"name":"field","latitude":40,"longitude":-120,"stations":[{"provider":"CDEC","id":"ABC","name":"Local","latitude":40,"longitude":-120}]}]`), 0600); err != nil {
		t.Fatal(err)
	}
	text, err = invoke(t, s, "--catalog", file, "stations", "list")
	if err != nil || !strings.Contains(text, "ABC") || strings.Contains(text, "DR2") {
		t.Fatal(text, err)
	}
}

func TestSaveAndReplay(t *testing.T) {
	file := filepath.Join(t.TempDir(), "rain.json")
	s := weather.Sources{Gauge: func(id string, from, to time.Time) (map[string]cdec.GaugeDay, error) {
		if id != "DR2" || from.Format(time.DateOnly) != "2026-12-18" || to.Format(time.DateOnly) != "2026-12-19" {
			t.Fatalf("%s, %s, %s", id, from, to)
		}
		return map[string]cdec.GaugeDay{"2026-12-18": {MM: 0}, "2026-12-19": {MM: 6.858}}, nil
	}}
	args := []string{"rainfall", "--location", "smith-river", "--days", "2", "--save", file, "--format", "json"}
	data, err := invoke(t, s, args...)
	var r weather.Report
	if err != nil || json.Unmarshal([]byte(data), &r) != nil || r.TotalMM == nil || *r.TotalMM != 6.858 || r.Covered != 2 {
		t.Fatal(data, err)
	}
	if _, err = invoke(t, s, args...); err == nil {
		t.Fatal("overwrote existing snapshot")
	}
	offline, err := invoke(t, weather.Sources{}, "show", file, "--format", "json")
	if err != nil || offline != data {
		t.Fatal(offline, err)
	}
}

func TestIrrigation(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprint(w, `{"Data":{"Providers":[{"Records":[{"Date":"2026-12-19","DayAsceEto":{"Value":"4.5"}}]}]}}`)
	}))
	defer srv.Close()
	s := weather.NewSources("fixture")
	s.CIMIS.SetBaseURL(srv.URL)
	args := []string{"irrigation", "--location", "smith-river", "--kc", "0.8", "--effective-rainfall-mm", "1", "--days"}
	data, err := invoke(t, s, append(args, "1")...)
	if err != nil || !strings.Contains(data, "net irrigation 2.600 mm") {
		t.Fatal(data, err)
	}
	if _, err := invoke(t, s, append(args, "2")...); err == nil {
		t.Fatal("calculated with missing ET")
	}
}

func TestInvalidOptions(t *testing.T) {
	for _, args := range [][]string{
		{"rainfall", "--location", "unknown"},
		{"rainfall", "--location", "smith-river", "--days", "0"},
		{"rainfall", "--location", "smith-river", "--start", "2026-01-01", "--days", "7"},
		{"compare", "--location", "smith-river", "--start", "2026-12-12", "--end", "2026-12-11"},
		{"stations", "nearby", "--lat", "99", "--lon", "-120"},
	} {
		if _, err := invoke(t, weather.Sources{}, args...); err == nil {
			t.Errorf("accepted %v", args)
		}
	}
}

func TestScreenLegacyRainfall(t *testing.T) {
	f := filepath.Join(t.TempDir(), "legacy.json")
	input := `{"site":{"name":"smith-river"},"metric":"precipitation","days":[
	{"date":"2026-06-20","observations":[
	{"station":{"provider":"CIMIS","id":"263"},"mm":0},
	{"station":{"provider":"CDEC","id":"DR2"},"mm":68.326}],
	"selected":{"station":{"provider":"CIMIS","id":"263"},"mm":0}}]}`
	if err := os.WriteFile(f, []byte(input), 0600); err != nil {
		t.Fatal(err)
	}
	out, err := invoke(t, weather.Sources{}, "show", f)
	if err != nil || !strings.Contains(out, "gauge_disagreement") || !strings.Contains(out, "68.326") || !strings.Contains(out, "Period total 0 mm") {
		t.Fatal(out, err)
	}
	data, err := invoke(t, weather.Sources{}, "show", f, "--format", "json")
	var report weather.Report
	if err != nil || json.Unmarshal([]byte(data), &report) != nil || !report.RainScreened || report.Days[0].Anomaly != weather.GaugeDisagreement {
		t.Fatal(data, err)
	}
}

func TestUnverifiedRainfall(t *testing.T) {
	s := weather.Sources{Gauge: func(string, time.Time, time.Time) (map[string]cdec.GaugeDay, error) {
		return map[string]cdec.GaugeDay{"2026-12-19": {MM: 25.654}}, nil
	}}
	out, err := invoke(t, s, "rainfall", "--location", "smith-river", "--days", "1")
	if err != nil || !strings.Contains(out, "unverified_cdec") || !strings.Contains(out, "25.654") {
		t.Fatal(out, err)
	}
}
