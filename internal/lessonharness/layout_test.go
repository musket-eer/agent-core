package lessonharness

import "testing"

func TestLayoutMovesLabelsAwayFromFutureStrokes(t *testing.T) {
	p := NewDisplay("map", "Route")
	p.Label(300, 120, "Start", 0)
	p.Label(300, 120, "Finish", 20)
	p.Line(100, 120, 600, 120, 1000, 1, false)
	if err := p.Layout(); err != nil {
		t.Fatal(err)
	}
	a, b := p.Steps[0], p.Steps[1]
	if a.DY == 0 || b.DY == 0 || a.DY == b.DY || a.TextWidth <= 0 {
		t.Fatal(p)
	}
}
func TestLayoutRejectsCrowding(t *testing.T) {
	for _, s := range []DrawStep{
		{Op: "node", X: 220, Y: 205, W: 140, H: 44},
		{Op: "person", X: 4, Y: 10},
		{Op: "node", X: 400, Y: 200, W: 60, H: 44, Text: "Too many words for this space"},
	} {
		p := NewDisplay("graph", "Example")
		p.Add(DrawStep{Op: "node", X: 200, Y: 200, W: 120, H: 44})
		p.Add(s)
		if p.Layout() == nil {
			t.Fatal(s)
		}
	}
}
func TestLayoutPreservesSetIntersection(t *testing.T) {
	p := NewDisplay("set_diagram", "Intersection")
	for _, x := range []float64{330, 470} {
		p.Add(DrawStep{Op: "oval", X: x, Y: 200, W: 220, H: 220, Text: "Set"})
	}
	if err := p.Layout(); err != nil {
		t.Fatal(err)
	}
}

func TestNetworkCues(t *testing.T) {
	p := NewDisplay("diagram", "Sequence")
	p.Network([]Point{{ID: "a", Label: "A", X: 120, Y: 200}, {ID: "b", Label: "B", X: 400, Y: 200}, {ID: "c", Label: "C", X: 680, Y: 200}}, []Edge{{From: "a", To: "b", Label: "feeds"}, {From: "b", To: "c"}}, nil)
	if err := p.Layout(); err != nil {
		t.Fatal(err)
	}
	if len(p.Cues) != 2 || p.Cues[0].Until > p.Cues[1].At {
		t.Fatal(p.Cues)
	}
	for i, c := range p.Cues {
		if p.Steps[c.Focus[0]].At != c.At || p.Steps[c.Focus[1]].Text != []string{"A", "B"}[i] || p.Steps[c.Focus[2]].Text != []string{"B", "C"}[i] {
			t.Fatal(c)
		}
	}
}

func TestFlightCues(t *testing.T) {
	r, err := Execute([]byte(`{"kind":"projectile","title":"Flight","params":{"speed":35,"angle":30,"gravity":10}}`))
	if err != nil {
		t.Fatal(err)
	}
	p := r.DisplayPlan
	s := p.Steps[len(p.Steps)-1]
	if len(p.Cues) != 4 || p.Cues[1].At != s.At+(s.MS-s.HoldMS)/2 || p.Cues[2].At != p.Cues[1].At+s.HoldMS || p.Cues[3].At != s.At+s.MS || !s.Project {
		t.Fatal(p.Cues)
	}
}
