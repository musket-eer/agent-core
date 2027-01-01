package llm

import (
	"agent-core/internal/lessonharness"
	"encoding/json"
	"testing"
)

func TestServerDisplayPlans(t *testing.T) {
	for _, tc := range []struct{ variant, body, op string }{
		{"graph", `"graph":{"nodes":[{"id":"a","label":"A"},{"id":"b","label":"B"}],"edges":[{"from":"a","to":"b","directed":true}]}`, "arrow"},
		{"flow_diagram", `"flowDiagram":{"stages":[{"id":"a","label":"A"}]}`, "node"},
		{"chart", `"chart":{"labels":["A","B"],"type":"bar","series":[{"name":"change","values":[-1,3]}]}`, "bar"},
		{"timeline", `"timeline":{"events":[{"label":"Trigger","atK":0.1}]}`, "point"},
		{"heatmap", `"heatmap":{"values":[[1,2]]}`, "cell"},
		{"table", `"table":{"headers":["A"],"rows":[["B"]]}`, "row"},
		{"coordinate_plane", `"coordinatePlane":{"curves":[{"points":[{"xk":0,"yk":0},{"xk":1,"yk":1}]}]}`, "path"},
		{"field", `"field":{"vectors":[{"xk":0.5,"yk":0.5,"dxk":0.25}]}`, "arrow"},
		{"character_scene", `"characters":[{"name":"A"}]`, "person"},
		{"stack_queue", `"stackQueue":{"items":["A","B"]}`, "node"},
		{"set_diagram", `"setDiagram":{"sets":[{"label":"A","xk":0.5,"yk":0.5,"rk":0.1}]}`, "oval"},
		{"chat", `"chat":{"participants":[{"id":"a","name":"Ana"}],"messages":[{"speakerId":"a","text":"Yes"}]}`, "row"},
		{"tree", `"tree":{"nodes":[{"id":"a","label":"Root"}]}`, "node"},
		{"shapes", `"shapes":[{"kind":"triangle","xk":0.4,"yk":0.3,"wk":0.2,"hk":0.2}]`, "triangle"},
	} {
		t.Run(tc.variant, func(t *testing.T) {
			var d PedagogicalDiagramNode
			if err := json.Unmarshal([]byte(`{"payload":{"durationSec":5,"variant":"`+tc.variant+`",`+tc.body+`}}`), &d); err != nil {
				t.Fatal(err)
			}
			p := slideDisplay(AnimatedSlideContentResponse{PedagogicalDiagram: &d})
			if p == nil || p.Version != "display-v1" || p.Strategy != tc.variant {
				t.Fatal(p)
			}
			if err := p.Layout(); err != nil {
				t.Fatal(err)
			}
			found := false
			for _, s := range p.Steps {
				if s.Op == tc.op {
					found = true
				}
				if s.At < 0 || s.MS <= 0 || s.At+s.MS > p.DurationMS {
					t.Fatal(s)
				}
			}
			if !found {
				t.Fatal("missing " + tc.op)
			}
		})
	}
}

func TestDisplayDoesNotTrustModelDrawingInstructions(t *testing.T) {
	raw := `{"topicId":"sample","explanation":"Two times three.","keyPoints":["Multiply."],"displayPlan":{"strategy":"script"},"execution":{"kind":"calculation","title":"Multiply","params":{"operation":"multiply","a":2,"b":3}}}`
	r, violations, err, _ := parseAndValidateAnimatedSlideOutput(raw, "sample", slideValidationPolicy{})
	if err != nil || len(violations) > 0 || r.DisplayPlan != nil || r.ExecutedArtifact == nil || r.ExecutedArtifact.DisplayPlan.Strategy != "calculation" {
		t.Fatalf("%v %v %+v", err, violations, r)
	}
}

func TestMotionSamples(t *testing.T) {
	r, err := lessonharness.Execute([]byte(`{"kind":"projectile","title":"Flight","params":{"speed":20,"angle":45,"gravity":9.81}}`))
	if err != nil {
		t.Fatal(err)
	}
	p := r.DisplayPlan
	f := p.Steps[len(p.Steps)-1].Frames
	if len(f) != 61 || f[0][0] != 100 || f[30][1] > 55 || f[60][2] != 1 {
		t.Fatal(f)
	}
}
