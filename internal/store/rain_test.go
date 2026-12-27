package store

import (
	"context"
	"fmt"
	"io"
	"math"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	influxdb2 "github.com/influxdata/influxdb-client-go/v2"
)

var (
	rainStart = time.Date(2026, 12, 27, 5, 0, 0, 0, time.UTC)
	newYear   = time.Date(2027, 1, 1, 5, 0, 0, 0, time.UTC) // midnight in Toronto
)

// hourly returns hourly readings, the first `before` of them ahead of start.
func hourly(start time.Time, before int, mm ...float64) []rainReading {
	var out []rainReading
	for i, v := range mm {
		out = append(out, rainReading{start.Add(time.Duration(i-before) * time.Hour), v})
	}
	return out
}

func TestRainAccumulation(t *testing.T) {
	cases := []struct {
		name   string
		start  time.Time
		before int
		mm     []float64
		want   float64
	}{
		{"steady rain", rainStart, 0, []float64{570, 571, 571, 574}, 4},
		{"single reading", rainStart, 0, []float64{570}, 0},
		{"rain before the window is excluded", rainStart, 2, []float64{560, 565, 570, 572}, 2},

		{"opens mid-glitch", rainStart, 1, []float64{577.8, 0, 0, 577.8}, 0},
		{"opens mid-glitch, then rain", rainStart, 1, []float64{577.8, 0, 577.8, 579.8}, 2},
		{"opens in a glitch that counts up", rainStart, 3, []float64{570, 0, 2, 2, 573}, 3},
		{"opens in a glitch with no earlier level", rainStart, 0, []float64{0, 0, 577.8}, 0},
		{"glitch with rain during it", rainStart, 0, []float64{570, 572, 0, 0, 573, 574}, 4},
		{"glitch with heavy rain during it", rainStart, 0, []float64{570, 0, 0, 600, 601}, 31},
		{"glitch counting up", rainStart, 0, []float64{570, 0, 1, 2, 573}, 3},
		{"two glitches", rainStart, 0, []float64{570, 0, 571, 0, 572}, 2},
		{"glitch in progress", rainStart, 0, []float64{570, 572, 0, 0}, 2},
		{"glitch in progress above zero", rainStart, 0, []float64{570, 100, 101}, 0},
		{"slight fall", rainStart, 0, []float64{577.8, 577.5, 577.5}, 0},
		{"slight fall and back", rainStart, 0, []float64{577.8, 577.5, 577.8, 578.8}, 1},
		{"partial drop", rainStart, 0, []float64{577.8, 400, 577.8}, 0},
		{"recovers in steps", rainStart, 0, []float64{577.8, 0, 400, 577.8}, 0},
		{"recovers slightly lower", rainStart, 0, []float64{572, 0, 571.5, 573}, 1},
		{"spike", rainStart, 0, []float64{577.8, 1000, 577.8, 578.8}, 1},
		{"long low spike", rainStart, 0, []float64{577.8, 700, 700, 700, 577.8}, 0},
		{"spike in progress", rainStart, 0, []float64{570, 571, 5700}, 1},
		{"low counter", rainStart, 0, []float64{1, 0, 1}, 0},

		{"reset", newYear, 2, []float64{577, 578, 0, 0, 3, 5}, 5},
		{"window spans the reset", newYear.Add(-2 * time.Hour), 0, []float64{577, 578, 0, 0, 3, 5}, 6},
		{"rain in the first reading after the reset", newYear.Add(-time.Hour), 0, []float64{578, 1.5, 2}, 2},
		{"glitch after the reset", newYear.Add(-time.Hour), 0, []float64{577.8, 0, 5, 0, 5}, 5},
		{"glitch after a reset before the window", newYear.Add(3 * time.Hour), 4, []float64{577.8, 0, 5, 5, 5, 0, 5}, 0},
		{"glitch just before the reset", newYear.Add(-4 * time.Hour), 0, []float64{577, 0, 0, 578, 0, 2}, 3},
		{"glitch runs into the reset", newYear.Add(-3 * time.Hour), 0, []float64{577, 0, 0, 0, 3}, 3},
		{"climbs past a low old level after the reset", newYear.Add(-time.Hour), 0, []float64{10, 0, 4, 9, 12, 0, 12}, 12},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := rainAccumulation(hourly(c.start, c.before, c.mm...), c.start)
			if got == nil {
				t.Fatal("got nil result")
			}
			if math.Abs(got.RainMm-c.want) > 1e-6 {
				t.Errorf("RainMm = %v, want %v", got.RainMm, c.want)
			}
			if !got.ActualStart.Equal(c.start) {
				t.Errorf("ActualStart = %v, want %v", got.ActualStart, c.start)
			}
		})
	}
}

func TestRainAccumulation_NoReadingsInWindow(t *testing.T) {
	if got := rainAccumulation(hourly(rainStart, 2, 570, 571), rainStart); got != nil {
		t.Errorf("got %+v, want nil", got)
	}
	if got := rainAccumulation(nil, rainStart); got != nil {
		t.Errorf("got %+v, want nil", got)
	}
}

// A new level that lasts is believed, but the jump to it isn't rain.
func TestRainAccumulation_GaugeReplaced(t *testing.T) {
	for _, levels := range [][2]float64{{570, 0}, {0, 570}} {
		readings := hourly(rainStart, 0, levels[0])
		for h := 1; h <= 72; h++ {
			mm := levels[1]
			if h >= 60 {
				mm += 5
			}
			readings = append(readings, rainReading{rainStart.Add(time.Duration(h) * time.Hour), mm})
		}
		if got := rainAccumulation(readings, rainStart); math.Abs(got.RainMm-5) > 1e-6 {
			t.Errorf("%v -> %v: RainMm = %v, want 5", levels[0], levels[1], got.RainMm)
		}
	}
}

func TestRainAccumulation_DataGaps(t *testing.T) {
	day := 24 * time.Hour
	cases := []struct {
		name     string
		readings []rainReading
		want     float64
	}{
		{"rain while offline", []rainReading{{rainStart.Add(-20 * day), 400}, {rainStart.Add(-15 * day), 550}}, 150},
		{"offline over the reset", []rainReading{{newYear.Add(-day), 30}, {newYear.Add(5 * day), 60}}, 60},
		{"offline after the reset", []rainReading{{newYear.Add(-time.Hour), 30}, {newYear, 0}, {newYear.Add(5 * day), 60}}, 60},
	}
	for _, c := range cases {
		if got := rainAccumulation(c.readings, c.readings[0].t); math.Abs(got.RainMm-c.want) > 1e-6 {
			t.Errorf("%s: RainMm = %v, want %v", c.name, got.RainMm, c.want)
		}
	}
}

// Generates rain, corrupts the readings, and compares with the true total.
func TestRainAccumulation_RandomGlitches(t *testing.T) {
	// Heavy rain during a glitch just before the yearly reset is missed, and some
	// overlapping glitches can't be told from rain, so a few totals are wrong.
	// They must not be wrong by a year's rain.
	for _, c := range []struct {
		name       string
		maxGlitch  int
		minExact   float64
		maxTooHigh float64
	}{
		{"one glitch", 1, 0.998, 0},
		{"constant glitches", 1000, 0.97, 100},
	} {
		t.Run(c.name, func(t *testing.T) {
			const runs = 3000
			exact := 0
			for seed := range uint64(runs) {
				got, want := randomRain(seed, c.maxGlitch)
				if math.Abs(got-want) < 1e-6 {
					exact++
				} else if got-want > c.maxTooHigh {
					t.Errorf("seed %d: RainMm = %.2f, want %.2f", seed, got, want)
				}
			}
			if exact < int(runs*c.minExact) {
				t.Errorf("%d of %d totals exact, want at least %v%%", exact, runs, c.minExact*100)
			}
		})
	}
}

func randomRain(seed uint64, maxGlitches int) (got, want float64) {
	const step = 5 * time.Minute
	rng := rand.New(rand.NewPCG(seed, 0))
	begin := newYear.Add(-time.Duration(rng.IntN(9*24)) * time.Hour)
	start := begin.Add(rainLookback)
	n := int((rainLookback + 5*24*time.Hour) / step)

	readings := make([]rainReading, n)
	fallen := make([]float64, n) // true rain since the first reading
	corrupt := make([]bool, n)
	level, rate := 30+rng.Float64()*800, 0.0
	resetIdx := -1
	for i := range readings {
		at := begin.Add(time.Duration(i) * step)
		if i > 0 && at.Equal(newYear) {
			level, resetIdx = 0, i
		}
		// Showers of about 2 hours, up to 12 mm/h, and dry the rest of the time.
		if rate > 0 && rng.IntN(24) == 0 {
			rate = 0
		} else if rate == 0 && rng.IntN(200) == 0 {
			rate = rng.Float64()
		}
		if i > 0 {
			level += rate
			fallen[i] = fallen[i-1] + rate
		}
		readings[i] = rainReading{at, level}
	}

	// Glitches of up to 8 hours, not overlapping the reset or the end.
	i := 1 + rng.IntN(200)
	if maxGlitches == 1 {
		i = 1 + rng.IntN(n-100)
	}
	for g := 0; g < maxGlitches; i += 1 + rng.IntN(400) {
		end := i + 1 + rng.IntN(96)
		if end >= n {
			break
		}
		if i <= resetIdx && resetIdx <= end {
			i = end
			continue
		}
		g++
		kind, frac, spike := rng.IntN(3), rng.Float64(), 200+rng.Float64()*5000
		base := readings[i].mm
		for ; i < end; i++ {
			corrupt[i] = true
			switch kind {
			case 0:
				readings[i].mm = 0
			case 1:
				readings[i].mm = base * frac
			case 2:
				readings[i].mm = base + spike
			}
		}
	}

	// If the window opens during a glitch, it counts from the last good reading.
	first := int(rainLookback / step)
	for corrupt[first] {
		first--
	}
	return rainAccumulation(readings, start).RainMm, fallen[n-1] - fallen[first]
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
