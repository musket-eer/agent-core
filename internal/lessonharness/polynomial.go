package lessonharness

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
)

// The setup and plot share the same viewport. Carry is a one-based reference
// into the setup steps so a direct jump can reconstruct the starting pose.
func (p *DisplayPlan) polynomial(r Result, points []Point) {
	var c struct{ A, B, C float64 }
	if json.Unmarshal(r.Request.Params, &c) != nil {
		return
	}
	formula := ""
	for i, v := range []float64{c.A, c.B, c.C} {
		if v == 0 {
			continue
		}
		if v < 0 {
			formula += " − "
		} else if formula != "" {
			formula += " + "
		}
		if math.Abs(v) != 1 || i == 2 {
			formula += strconv.FormatFloat(math.Abs(v), 'g', -1, 64)
		}
		formula += []string{"x²", "x", ""}[i]
	}
	if formula == "" {
		formula = "0"
	}
	formula = "y = " + formula
	if width(formula) > 440 {
		return
	}
	setup := NewDisplay("function_plot", "From rule to coordinates")
	setup.Add(DrawStep{Op: "label", X: 400, Y: 105, Text: formula, Tone: 1, MS: 600})
	var targets []DrawStep
	targets = append(targets, DrawStep{Op: "label", X: 400, Y: 25, Text: formula, Tone: 1, At: 420, MS: 900, Carry: 1})
	for j, i := range []int{0, 30, 60} {
		q := r.Points[i]
		x := 140 + 260*float64(j)
		tone := []int{2, 3, 1}[j]
		at := 950 + 950*j
		label := fmt.Sprintf("(%.6g, %.6g)", q.X, q.Y)
		if width(label) > 230 {
			return
		}
		setup.Add(DrawStep{Op: "point", X: x, Y: 228, Tone: tone, At: at})
		targets = append(targets, DrawStep{Op: "point", X: points[i].X, Y: points[i].Y, Tone: tone, At: 420, MS: 1500, Carry: len(setup.Steps)})
		setup.Add(DrawStep{Op: "label", X: x, Y: 264, Tone: tone, Text: label, At: at})
	}
	setup.Cues = []Cue{{0, setup.DurationMS, "Choose three inputs. Substitute each x into the rule to get its matching y.", nil}}
	if setup.Layout() != nil {
		return
	}
	p.Setup = setup
	for i := range p.Steps {
		s := &p.Steps[i]
		s.At += 1350
		if len(s.Frames) > 0 {
			s.At = 2600
			s.MS = 3600
		}
	}
	for _, s := range targets {
		p.Add(s)
	}
	p.DurationMS = 8700
	p.Cues = []Cue{
		{0, 2600, "Each pair becomes a point. Its x sets the horizontal position and its y sets the height.", nil},
		{2600, 6200, "Follow the rule across the interval. Every new input adds a point to the graph.", nil},
		{6200, p.DurationMS, "The equation and the graph describe the same relationship.", nil},
	}
}
