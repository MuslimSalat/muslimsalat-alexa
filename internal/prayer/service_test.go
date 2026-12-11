package prayer

import (
	"context"
	"net/url"
	"testing"
	"time"
)

type recorder struct {
	queries []url.Values
	paths   []string
}

func (r *recorder) Get(ctx context.Context, path string, q url.Values) ([]byte, error) {
	r.paths = append(r.paths, path)
	r.queries = append(r.queries, q)
	return []byte(`{"status_valid":1,"city":"London","country":"UK","timezone_name":"Europe/London","prayer_method_name":"Regent's Park Mosque",
	"latitude":"51.5","longitude":"-0.12","qibla_direction":"118.99",
	"items":[{"date_for":"2026-12-11","fajr":"6:11 am","shurooq":"7:53 am","dhuhr":"11:59 am","asr":"1:37 pm","maghrib":"3:54 pm","isha":"5:31 pm","hijri_date":"1448-07-02"}]}`), nil
}

// With no method and no Asr chosen, the API picks the local mosque: neither may be sent (apps/SPEC.md section 2).
func TestNoMethodUnlessChosen(t *testing.T) {
	r := &recorder{}
	s := NewService(r, nil, func() time.Time { return time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC) })
	tt, err := s.Month(context.Background(), Key{Place: "London"}, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	q := r.queries[0]
	if q.Has("method") || q.Has("asr") || q.Get("ramadan") != "1" || q.Get("date") != "2026-12-01" || r.paths[0] != "/London/monthly.json" {
		t.Errorf("query %v path %s", q, r.paths[0])
	}
	if tt.Info.MethodName != "Regent's Park Mosque" || tt.Loc.String() != "Europe/London" {
		t.Errorf("info %+v", tt.Info)
	}
	if got := tt.Days[0].Maghrib.At.Format("15:04 MST"); got != "15:54 GMT" {
		t.Errorf("maghrib %s", got)
	}
	_, _ = s.Month(context.Background(), Key{Place: "London", Asr: "hanafi"}, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC))
	if q := r.queries[1]; q.Get("asr") != "hanafi" || q.Has("method") {
		t.Errorf("chosen asr: %v", q)
	}
	// cached: no third call
	_, _ = s.Month(context.Background(), Key{Place: "london"}, time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC))
	if len(r.queries) != 2 {
		t.Errorf("%d calls", len(r.queries))
	}
	if p := PathPlace("51.5074,-0.1278"); p != "51.5074,-0.1278" {
		t.Errorf("path place %s", p)
	}
}
