package sensors

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"gopkg.in/yaml.v3"
)

func init() {
	Register("weather", newWeather)
}

// Overridable for tests.
var (
	WeatherGeoURL      = "https://geocoding-api.open-meteo.com/v1/search"
	WeatherForecastURL = "https://api.open-meteo.com/v1/forecast"
	WeatherCacheDir    = "" // "" = os.UserCacheDir()/s1panel
	weatherHTTP        = &http.Client{Timeout: 10 * time.Second}
)

const weatherMinRate = 5 * time.Minute

var wmoCodes = map[int]string{
	0: "Clear sky", 1: "Mainly clear", 2: "Partly cloudy", 3: "Overcast",
	45: "Fog", 48: "Depositing rime fog",
	51: "Light drizzle", 53: "Moderate drizzle", 55: "Dense drizzle",
	56: "Light freezing drizzle", 57: "Dense freezing drizzle",
	61: "Slight rain", 63: "Moderate rain", 65: "Heavy rain",
	66: "Light freezing rain", 67: "Heavy freezing rain",
	71: "Slight snow fall", 73: "Moderate snow fall", 75: "Heavy snow fall", 77: "Snow grains",
	80: "Slight rain showers", 81: "Moderate rain showers", 82: "Violent rain showers",
	85: "Slight snow showers", 86: "Heavy snow showers",
	95: "Thunderstorm", 96: "Thunderstorm with slight hail", 99: "Thunderstorm with heavy hail",
}

var windDirections = []string{"N", "NE", "E", "SE", "S", "SW", "W", "NW"}

type weatherSettings struct {
	base     `yaml:",inline"`
	Name     string `yaml:"name"`
	Country  string `yaml:"country"`
	Forecast int    `yaml:"forecast"`
	Imperial *bool  `yaml:"imperial"`
}

type geoLocation struct {
	Name      string  `json:"name"`
	Admin1    string  `json:"admin1"`
	Admin2    string  `json:"admin2"`
	Admin3    string  `json:"admin3"`
	Latitude  float64 `json:"latitude"`
	Longitude float64 `json:"longitude"`
}

type unitVal struct {
	ok    bool
	value float64
	unit  string
}

type weatherState struct {
	have       bool
	isDay      bool
	code       int
	temp       unitVal
	tmin, tmax unitVal
	wind, dir  unitVal
	precip     unitVal
}

type weatherSensor struct {
	env      Env
	s        weatherSettings
	imperial bool
	label    string
	th       Throttle
	fault    faultOnce
	mu       sync.Mutex
	loc      *geoLocation
	st       weatherState
	rate     time.Duration
	started  bool
	stopped  bool
	stop     chan struct{}
	done     chan struct{}
}

func forecastLabel(f int) string {
	switch f {
	case 0:
		return "current"
	case 1:
		return "today"
	case 2:
		return "tomorrow"
	case 3:
		return "day+2nd"
	case 4:
		return "day+3rd"
	}
	return "day+" + strconv.Itoa(f-1) + "th"
}

func newWeather(node *yaml.Node, env Env) (Sensor, error) {
	s := weatherSettings{
		Name:    "nyc",
		Country: "US",
	}
	if err := decode(node, &s); err != nil {
		return nil, err
	}
	if s.Forecast < 0 {
		s.Forecast = 0
	}
	if s.Forecast > 7 {
		s.Forecast = 7
	}
	w := &weatherSensor{env: env, s: s, label: forecastLabel(s.Forecast),
		stop: make(chan struct{}), done: make(chan struct{})}
	if s.Imperial != nil {
		w.imperial = *s.Imperial
	} else {
		w.imperial = s.Country == "US"
	}
	return w, nil
}

func (w *weatherSensor) Name() string {
	return w.label + "_weather_" + w.s.Name
}

func (w *weatherSensor) Stop() {
	w.mu.Lock()
	started := w.started
	if !w.stopped {
		w.stopped = true
		close(w.stop)
	}
	w.mu.Unlock()
	if started {
		<-w.done
	}
}

func cacheFile(name, country string) string {
	dir := WeatherCacheDir
	if dir == "" {
		d, err := os.UserCacheDir()
		if err != nil {
			return ""
		}
		dir = filepath.Join(d, "s1panel")
	}
	key := strings.Map(func(r rune) rune {
		if r == '/' || r == os.PathSeparator || r < ' ' {
			return '_'
		}
		return r
	}, strings.ToLower(name+"_"+country))
	return filepath.Join(dir, "geo_"+key+".json")
}

func getJSON(ctx context.Context, u string, out any) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	resp, err := weatherHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("http status %d", resp.StatusCode)
	}
	return json.NewDecoder(http.MaxBytesReader(nil, resp.Body, 1<<20)).Decode(out)
}

// geocode resolves the location, using a disk cache to spare the API.
func (w *weatherSensor) geocode(ctx context.Context) (*geoLocation, error) {
	cf := cacheFile(w.s.Name, w.s.Country)
	if cf != "" {
		if b, err := os.ReadFile(cf); err == nil {
			var g geoLocation
			if json.Unmarshal(b, &g) == nil && (g.Latitude != 0 || g.Longitude != 0) {
				return &g, nil
			}
		}
	}
	q := url.Values{
		"name":    {w.s.Name},
		"count":   {"1"},
		"country": {w.s.Country},
	}
	var res struct {
		Results []geoLocation `json:"results"`
	}
	if err := getJSON(ctx, WeatherGeoURL+"?"+q.Encode(), &res); err != nil {
		return nil, err
	}
	if len(res.Results) == 0 {
		return nil, errors.New("location not found")
	}
	g := res.Results[0]
	if cf != "" {
		if b, err := json.Marshal(g); err == nil {
			_ = os.MkdirAll(filepath.Dir(cf), 0o755)
			_ = os.WriteFile(cf, b, 0o644)
		}
	}
	return &g, nil
}

type forecastResp struct {
	Current      map[string]json.RawMessage `json:"current_weather"`
	CurrentUnits map[string]string          `json:"current_weather_units"`
	Daily        map[string]json.RawMessage `json:"daily"`
	DailyUnits   map[string]string          `json:"daily_units"`
}

func rawFloat(m map[string]json.RawMessage, key string, daily bool) (float64, bool) {
	r, ok := m[key]
	if !ok {
		return 0, false
	}
	if daily {
		var a []*float64
		if json.Unmarshal(r, &a) != nil || len(a) == 0 || a[0] == nil {
			return 0, false
		}
		return *a[0], true
	}
	var f *float64
	if json.Unmarshal(r, &f) != nil || f == nil {
		return 0, false
	}
	return *f, true
}

func (w *weatherSensor) fetch(ctx context.Context, loc *geoLocation) (weatherState, error) {
	q := url.Values{
		"latitude":  {strconv.FormatFloat(loc.Latitude, 'f', -1, 64)},
		"longitude": {strconv.FormatFloat(loc.Longitude, 'f', -1, 64)},
		"timezone":  {"auto"},
	}
	daily := w.s.Forecast > 0
	if daily {
		// local date (upstream used the UTC date, wrong near midnight)
		d := w.env.now().AddDate(0, 0, w.s.Forecast-1).Format("2006-01-02")
		q.Set("start_date", d)
		q.Set("end_date", d)
		q.Set("daily", "temperature_2m_max,temperature_2m_min,weathercode,precipitation_sum,windspeed_10m_max,winddirection_10m_dominant")
	} else {
		q.Set("current_weather", "true")
	}
	if w.imperial {
		q.Set("wind_speed_unit", "mph")
		q.Set("temperature_unit", "fahrenheit")
		q.Set("precipitation_unit", "inch")
	}
	var r forecastResp
	if err := getJSON(ctx, WeatherForecastURL+"?"+q.Encode(), &r); err != nil {
		return weatherState{}, err
	}
	data, units := r.Current, r.CurrentUnits
	if daily {
		data, units = r.Daily, r.DailyUnits
	}
	if data == nil {
		return weatherState{}, errors.New("no weather data")
	}
	st := weatherState{have: true, isDay: true}
	get := func(key string, floor bool) unitVal {
		v, ok := rawFloat(data, key, daily)
		if !ok {
			return unitVal{}
		}
		if floor {
			v = math.Floor(v)
		}
		return unitVal{ok: true, value: v, unit: units[key]}
	}
	if daily {
		st.tmin = get("temperature_2m_min", true)
		st.tmax = get("temperature_2m_max", true)
		st.wind = get("windspeed_10m_max", true)
		st.dir = get("winddirection_10m_dominant", false)
		st.precip = get("precipitation_sum", false)
		st.temp = st.tmax
	} else {
		if v, ok := rawFloat(data, "is_day", false); ok {
			st.isDay = v != 0
		}
		st.temp = get("temperature", true)
		st.wind = get("windspeed", true)
		st.dir = get("winddirection", false)
		// current weather has no min/max: couple them to the temperature
		st.tmin, st.tmax = st.temp, st.temp
	}
	if v, ok := rawFloat(data, "weathercode", daily); ok && units["weathercode"] == "wmo code" {
		st.code = int(v)
	}
	return st, nil
}

func (w *weatherSensor) collect() {
	defer close(w.done)
	base, stopAll := context.WithCancel(context.Background())
	defer stopAll()
	go func() {
		select {
		case <-w.stop:
			stopAll() // abort a request in flight so Stop never waits for the HTTP timeout
		case <-base.Done():
		}
	}()
	backoff := 30 * time.Second
	for {
		ctx, cancel := context.WithTimeout(base, 30*time.Second)
		w.mu.Lock()
		loc := w.loc
		w.mu.Unlock()
		var err error
		if loc == nil {
			loc, err = w.geocode(ctx)
			if err == nil {
				w.mu.Lock()
				w.loc = loc
				w.mu.Unlock()
			}
		}
		var st weatherState
		if err == nil {
			st, err = w.fetch(ctx, loc)
		}
		cancel()
		if base.Err() != nil {
			return
		}
		w.mu.Lock()
		wait := w.rate
		if wait < weatherMinRate {
			wait = weatherMinRate
		}
		if err != nil {
			w.fault.fail(w.env, "weather "+w.s.Name+": update failed", err)
			wait = backoff
			if backoff < weatherMinRate {
				backoff *= 2
			}
		} else {
			w.fault.ok()
			backoff = 30 * time.Second
			w.st = st
		}
		w.mu.Unlock()
		t := time.NewTimer(wait)
		select {
		case <-w.stop:
			t.Stop()
			return
		case <-t.C:
		}
	}
}

func (w *weatherSensor) Sample(rate time.Duration, format string) Reading {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.rate == 0 || rate < w.rate {
		w.rate = rate
	}
	if !w.started && !w.stopped {
		w.started = true
		go w.collect()
	}
	st := w.st
	var mn, mx float64 // upstream: min = imperial flag, max = is_day flag
	flags := func() {
		if w.imperial {
			mn = 1
		}
		if st.isDay {
			mx = 1
		}
	}
	val := func(u unitVal) string {
		if !u.ok {
			return ""
		}
		return num(u.value)
	}
	loc := func(f func(*geoLocation) string) string {
		if w.loc == nil || f(w.loc) == "" {
			return "n/a"
		}
		return f(w.loc)
	}
	out := Format(format, func(key string) (string, bool) {
		switch key {
		case "0":
			return loc(func(g *geoLocation) string { return g.Name }), true
		case "1":
			return loc(func(g *geoLocation) string { return g.Admin1 }), true
		case "2":
			return loc(func(g *geoLocation) string { return g.Admin2 }), true
		case "3":
			return loc(func(g *geoLocation) string { return g.Admin3 }), true
		case "4":
			flags()
			return strconv.Itoa(st.code), true
		case "5":
			if d, ok := wmoCodes[st.code]; ok {
				return d, true
			}
			return "alien weather", true
		case "6":
			if st.isDay {
				return "1", true
			}
			return "0", true
		case "7":
			flags()
			return val(st.temp), true
		case "8":
			return st.temp.unit, true
		case "9":
			flags()
			return val(st.tmin), true
		case "10":
			return st.tmin.unit, true
		case "11":
			flags()
			return val(st.tmax), true
		case "12":
			return st.tmax.unit, true
		case "13":
			flags()
			return val(st.wind), true
		case "14":
			return st.wind.unit, true
		case "15":
			return val(st.dir), true
		case "16":
			return st.dir.unit, true
		case "17":
			return windDirections[int(math.Round(st.dir.value/45))%8], true
		case "18":
			flags()
			return val(st.precip), true
		case "19":
			return st.precip.unit, true
		}
		return "null", true
	})
	return Reading{Value: out, Min: mn, Max: mx}
}
