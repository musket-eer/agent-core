package lessonharness

import (
	"encoding/json"
	"math"
	"testing"
)

func TestExecute(t *testing.T) {
	tests := []struct {
		name, raw string
		check     func(Result) bool
	}{
		{"calculation", `{"kind":"calculation","title":"Multiply","params":{"operation":"multiply","a":6,"b":7}}`, func(r Result) bool { return r.Metrics[0].Value == 42 }},
		{"function", `{"kind":"function_plot","title":"Quadratic","params":{"a":1,"b":0,"c":0,"xMin":-2,"xMax":2}}`, func(r Result) bool { return len(r.Points) == 61 && r.Points[30].Y == 0 && r.Points[0].Y == 4 }},
		{"projectile", `{"kind":"projectile","title":"Trajectory","params":{"speed":20,"angle":45,"gravity":9.81}}`, func(r Result) bool { return math.Abs(r.Metrics[0].Value-400.0/9.81) < 1e-8 && r.Points[60].Y < 1e-8 }},
		{"diagram", `{"kind":"diagram","title":"Dependency","params":{"nodes":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"edges":[{"from":"a","to":"b"}]}}`, func(r Result) bool { return len(r.Points) == 2 && len(r.Edges) == 1 && r.Points[0].X != r.Points[1].X }},
		{"map", `{"kind":"map","title":"Locations","params":{"nodes":[{"id":"a","label":"Point A","lat":1,"lon":2}]}}`, func(r Result) bool { return r.Points[0].X == 2 && r.Points[0].Y == 1 }},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			r, e := Execute([]byte(test.raw))
			if e != nil {
				t.Fatal(e)
			}
			if !test.check(r) || r.Version != Version {
				t.Fatalf("unexpected result: %+v", r)
			}
			if _, e := json.Marshal(r); e != nil {
				t.Fatal(e)
			}
		})
	}
}
func TestRejectInvalid(t *testing.T) {
	for _, raw := range []string{
		`{"kind":"shell","title":"Run","params":{"command":"echo x"}}`,
		`{"kind":"calculation","title":"Divide","params":{"operation":"divide","a":1,"b":0}}`,
		`{"kind":"calculation","title":"Missing","params":{"operation":"add","b":2}}`,
		`{"kind":"calculation","title":"Injected","params":{"operation":"add","a":1,"b":2,"script":"x"}}`,
		`{"kind":"map","title":"Invalid","params":{"nodes":[{"id":"a","label":"A","lat":91,"lon":0}]}}`,
		`{"kind":"diagram","title":"Invalid","params":{"nodes":[{"id":"a","label":"A"}],"edges":[{"from":"a","to":"b"}]}}`,
		`{"kind":"projectile","title":"Invalid","params":{"speed":20,"angle":45,"gravity":0}}`,
	} {
		if _, err := Execute([]byte(raw)); err == nil {
			t.Errorf("accepted %s", raw)
		}
	}
}
