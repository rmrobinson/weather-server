package store

import (
	"context"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	influxdb2 "github.com/influxdata/influxdb-client-go/v2"
)

var rainStart = time.Date(2026, 12, 27, 5, 0, 0, 0, time.UTC)

// accumulate feeds hourly readings, the first `before` of them ahead of the window.
func accumulate(before int, readings ...float64) *RainAccumulationResult {
	a := rainAccumulator{start: rainStart}
	for i, v := range readings {
		a.add(rainStart.Add(time.Duration(i-before)*time.Hour), v)
	}
	return a.result()
}

func TestRainAccumulator(t *testing.T) {
	cases := []struct {
		name     string
		before   int
		readings []float64
		want     float64
	}{
		{"steady rain", 0, []float64{570, 571, 571, 574}, 4},
		{"single reading", 0, []float64{570}, 0},
		{"rain before the window is excluded", 2, []float64{560, 565, 570, 572}, 2},
		{"window opens mid-glitch", 1, []float64{577.8, 0, 0, 577.8}, 0},
		{"rain resumes after a glitch the window opened in", 1, []float64{577.8, 0, 577.8, 579.8}, 2},
		{"glitch inside the window", 0, []float64{570, 572, 0, 0, 573, 574}, 4},
		{"glitch counting up from zero", 0, []float64{570, 0, 1, 2, 573}, 3},
		{"two glitches", 0, []float64{570, 0, 571, 0, 572}, 2},
		{"glitch still in progress", 0, []float64{570, 572, 0, 0}, 2},
		{"new year reset", 0, []float64{577, 578, 0, 0, 3, 5}, 6},
		{"reset with rain in the first reading", 0, []float64{578, 1.5, 2}, 2},
		{"reset before the window", 2, []float64{578, 0, 1, 4}, 3},
		{"counter climbs past its old level after a reset", 0, []float64{10, 0, 4, 9, 12}, 12},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := accumulate(c.before, c.readings...)
			if got == nil {
				t.Fatal("got nil result")
			}
			if math.Abs(got.RainMm-c.want) > 1e-6 {
				t.Errorf("RainMm = %v, want %v", got.RainMm, c.want)
			}
			if !got.ActualStart.Equal(rainStart) {
				t.Errorf("ActualStart = %v, want %v", got.ActualStart, rainStart)
			}
		})
	}
}

func TestRainAccumulator_NoReadingsInWindow(t *testing.T) {
	if got := accumulate(2, 570, 571); got != nil {
		t.Errorf("got %+v, want nil", got)
	}
}

// Checks the query reads far enough back to see past a glitch at the start.
func TestQueryRainAccumulation(t *testing.T) {
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		query = string(body)
		w.Header().Set("Content-Type", "text/csv")
		fmt.Fprint(w, "#datatype,string,long,dateTime:RFC3339,double\r\n#group,false,false,false,false\r\n#default,_result,,,\r\n,result,table,_time,_value\r\n")
		for _, row := range []string{"2026-12-26T20:00:00Z,577.7992", "2026-12-27T00:00:00Z,0", "2026-12-27T05:00:08Z,0", "2026-12-27T07:00:00Z,577.7992", "2026-12-27T19:00:00Z,579"} {
			fmt.Fprintf(w, ",,0,%s\r\n", row)
		}
	}))
	defer srv.Close()

	client := influxdb2.NewClient(srv.URL, "token")
	defer client.Close()
	s := testStore()
	s.queryAPI = client.QueryAPI("org")

	got, err := s.QueryRainAccumulation(context.Background(), rainStart, rainStart.Add(14*time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if math.Abs(got.RainMm-1.2008) > 1e-6 {
		t.Errorf("RainMm = %v, want 1.2008", got.RainMm)
	}
	if want := rainStart.Add(8 * time.Second); !got.ActualStart.Equal(want) {
		t.Errorf("ActualStart = %v, want %v", got.ActualStart, want)
	}
	if !strings.Contains(query, "start: 2026-12-25T05:00:00Z") {
		t.Errorf("query does not look back 48h: %s", query)
	}
}
