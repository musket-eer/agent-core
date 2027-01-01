package llm

import (
	"agent-core/internal/lessonharness"
	"fmt"
	"math"
)

// The model supplies lesson semantics. Only validated values reach this layout pass.
func slideDisplay(r AnimatedSlideContentResponse) *lessonharness.DisplayPlan {
	p := lessonharness.NewDisplay("", r.TopicID)
	row := func(at int, cells ...string) { p.Add(lessonharness.DrawStep{Op: "row", At: at, Cells: cells}) }
	unit := func(v float64) float64 { return max(0, min(1, v)) }
	var points []lessonharness.Point
	var edges []lessonharness.Edge
	var directed []bool
	node := func(id, label string, x, y float64) {
		if label == "" {
			label = id
		}
		points = append(points, lessonharness.Point{ID: id, Label: label, X: 100 + 600*unit(x), Y: 40 + 320*unit(y)})
	}
	edge := func(from, to, label string, arrow bool) {
		edges = append(edges, lessonharness.Edge{From: from, To: to, Label: label})
		directed = append(directed, arrow)
	}
	switch {
	case r.PedagogicalDiagram != nil:
		d := r.PedagogicalDiagram.Payload
		p.Strategy = d.Variant
		p.Title = d.Title
		switch d.Variant {
		case "graph", "tree":
			var nodes []DiagramGraphNode
			var links []DiagramGraphEdge
			if d.Variant == "tree" {
				nodes, links = d.Tree.Nodes, d.Tree.Edges
			} else {
				nodes, links = d.Graph.Nodes, d.Graph.Edges
			}
			for _, n := range nodes {
				node(n.ID, n.Label, n.XK, n.YK)
			}
			for _, e := range links {
				edge(e.From, e.To, e.Label, e.Directed || d.Variant == "tree")
			}
		case "flow_diagram":
			for _, n := range d.FlowDiagram.Stages {
				node(n.ID, n.Label, n.XK, n.YK)
			}
			for _, e := range d.FlowDiagram.Links {
				edge(e.From, e.To, e.Label, true)
			}
		case "chart":
			drawChart(p, d.Chart)
		case "coordinate_plane":
			p.Line(60, 350, 750, 350, 0, 4, true)
			p.Line(60, 350, 60, 28, 0, 4, true)
			for i, c := range d.CoordinatePlane.Curves {
				var path []lessonharness.Point
				for _, pt := range c.Points {
					path = append(path, lessonharness.Point{X: 60 + 680*unit(pt.XK), Y: 350 - 310*unit(pt.YK)})
				}
				p.Trace(path, 350+i*350, 1800, i%3+1, false)
			}
			for i, q := range d.CoordinatePlane.Points {
				p.Add(lessonharness.DrawStep{Op: "point", X: 60 + 680*unit(q.XK), Y: 350 - 310*unit(q.YK), Text: q.Label, Tone: 2, At: 500 + i*150})
			}
		case "timeline":
			p.Height = max(250, float64(len(d.Timeline.Events))*60+50)
			p.Line(80, 40, 80, p.Height-38, 0, 4, false)
			for i, e := range d.Timeline.Events {
				y := 48 + float64(i)*60
				at := max(i*300, int(unit(e.AtK)*3100))
				p.Add(lessonharness.DrawStep{Op: "point", X: 80, Y: y, At: at, Tone: 2})
				p.Add(lessonharness.DrawStep{Op: "node", X: 430, Y: y, W: 610, H: 46, Text: e.Label, At: at, Tone: 1})
			}
		case "table":
			row(0, d.Table.Headers...)
			for i, cells := range d.Table.Rows {
				row(400+i*420, cells...)
			}
		case "chat":
			names := map[string]string{}
			for _, c := range d.Chat.Participants {
				names[c.ID] = c.Name
			}
			for i, m := range d.Chat.Messages {
				row(max(i*650, int(min(20, max(0, m.AtSec))*1000)), names[m.SpeakerID], m.Text)
			}
		case "stack_queue":
			p.Height = max(240, 60*float64(len(d.StackQueue.Items))+50)
			for i, item := range d.StackQueue.Items {
				y := 45 + float64(i)*60
				if d.StackQueue.Mode == "stack" {
					y = p.Height - y
				}
				p.Add(lessonharness.DrawStep{Op: "node", X: 400, Y: y, W: 320, H: 48, Text: item, Tone: i%3 + 1, At: i * 400})
			}
		case "heatmap":
			lo, hi := d.Heatmap.Values[0][0], d.Heatmap.Values[0][0]
			cols := 1
			for _, values := range d.Heatmap.Values {
				cols = max(cols, len(values))
				for _, v := range values {
					lo = min(lo, v)
					hi = max(hi, v)
				}
			}
			w := 660 / float64(cols)
			p.Height = 75 + float64(len(d.Heatmap.Values))*48
			for j, label := range d.Heatmap.LabelsX {
				if j < cols {
					p.Label(110+(float64(j)+.5)*w, 27, label, 0)
				}
			}
			for i, values := range d.Heatmap.Values {
				y := 68 + 48*float64(i)
				if i < len(d.Heatmap.LabelsY) {
					p.Label(52, y, d.Heatmap.LabelsY[i], 0)
				}
				for j, v := range values {
					intensity := .4
					if hi > lo {
						intensity = (v - lo) / (hi - lo)
					}
					p.Add(lessonharness.DrawStep{Op: "cell", X: 110 + (float64(j)+.5)*w, Y: y, W: w - 3, H: 45, Text: fmt.Sprintf("%.3g", v), Tone: 5 + int(intensity*4), At: i*170 + j*45})
				}
			}
		case "field":
			for i, v := range d.Field.Vectors {
				p.Line(50+700*unit(v.XK), 350-300*unit(v.YK), 50+700*unit(v.XK+v.DXK), 350-300*unit(v.YK+v.DYK), i*90, 1, true)
			}
		case "set_diagram":
			for i, c := range d.SetDiagram.Sets {
				diameter := max(50, 640*unit(c.RK))
				p.Add(lessonharness.DrawStep{Op: "oval", X: 800 * unit(c.XK), Y: 400 * unit(c.YK), W: diameter, H: diameter, Text: c.Label, At: i * 500, Tone: i%3 + 1})
			}
		case "shapes":
			for i, s := range d.Shapes {
				p.Add(lessonharness.DrawStep{Op: s.Kind, X: 800 * unit(s.XK), Y: 400 * unit(s.YK), W: max(20, 800*unit(s.WK)), H: max(20, 400*unit(s.HK)), Text: s.Label, Tone: i%3 + 1, At: i * 120})
			}
		case "character_scene":
			for i, c := range d.Characters {
				p.Add(lessonharness.DrawStep{Op: "person", X: 60 + 680*unit(c.XK), Y: 80 + 220*unit(c.YK), Text: c.Name, Tone: i%3 + 1, At: i * 350})
			}
		}
	case r.SketchPath != nil:
		p.Strategy = "sketch"
		p.Title = r.SketchPath.Title
		for _, n := range r.SketchPath.Nodes {
			node(n.ID, n.Label, n.XK, n.YK)
		}
		for _, e := range r.SketchPath.Edges {
			edge(e.From, e.To, e.Label, r.SketchPath.Draw.ShowArrowheads)
		}
	case len(r.Equations) > 0:
		p.Strategy = "equations"
		p.Title = ""
		for i, e := range r.Equations {
			row(i*1100, e)
		}
	}
	if len(points) > 0 {
		// Missing coordinates are common on generated graphs. Separate coincident nodes.
		overlap := false
		for i, a := range points {
			for _, b := range points[:i] {
				if math.Abs(a.X-b.X) < 158 && math.Abs(a.Y-b.Y) < 48 {
					overlap = true
				}
			}
		}
		if overlap {
			rows := (len(points) + 2) / 3
			p.Height = max(320, float64(rows)*105)
			for i := range points {
				n := min(3, len(points)-3*(i/3))
				points[i].X = 400 + (float64(i%3)-float64(n-1)/2)*260
				points[i].Y = (float64(i/3) + .5) * p.Height / float64(rows)
			}
		}
		p.Network(points, edges, directed)
	}
	if r.PedagogicalDiagram != nil {
		// Fit the reveal sequence to the authored duration while leaving time for reading.
		seconds := r.PedagogicalDiagram.Payload.DurationSec
		if seconds >= 2 && seconds <= 30 && len(p.Steps) > 0 {
			end := 1
			for _, s := range p.Steps {
				end = max(end, s.At+s.MS)
			}
			factor := min(2, seconds*1000/float64(end))
			for i := range p.Steps {
				s := &p.Steps[i]
				s.At = int(float64(s.At) * factor)
				s.MS = max(1, int(float64(s.MS)*factor))
			}
			p.DurationMS = int(seconds*1000) + 1800
		}
	}
	if len(p.Steps) == 0 {
		return nil
	}
	return p
}

func drawChart(p *lessonharness.DisplayPlan, c *DiagramChart) {
	lo, hi := 0., 0.
	for _, s := range c.Series {
		for _, v := range s.Values {
			lo = min(lo, v)
			hi = max(hi, v)
		}
	}
	if hi == lo {
		hi = lo + 1
	}
	scale := func(v float64) float64 { return 325 - 250*(v-lo)/(hi-lo) }
	width := 660 / float64(len(c.Labels))
	for i := 0; i <= 4; i++ {
		v := lo + float64(i)*(hi-lo)/4
		p.Line(90, scale(v), 750, scale(v), 0, 0, false)
		p.Label(46, scale(v), fmt.Sprintf("%.3g", v), 0)
	}
	p.Line(90, scale(0), 750, scale(0), 0, 4, false)
	for j, label := range c.Labels {
		p.Label(90+width*(float64(j)+.5), 358, label, 100)
	}
	for i, s := range c.Series {
		tone := i%3 + 1
		p.Add(lessonharness.DrawStep{Op: "label", X: 110 + float64(i)*190, Y: 32, Text: s.Name, Tone: tone})
		var line []lessonharness.Point
		for j, v := range s.Values {
			if j >= len(c.Labels) {
				break
			}
			x := 90 + width*(float64(j)+.5)
			if c.Type == "line" {
				line = append(line, lessonharness.Point{X: x, Y: scale(v)})
				p.Add(lessonharness.DrawStep{Op: "point", X: x, Y: scale(v), At: 500 + j*160, Tone: tone})
			} else {
				w := width * .76 / float64(len(c.Series))
				p.Add(lessonharness.DrawStep{Op: "bar", X: x + (float64(i)-float64(len(c.Series)-1)/2)*w, Y: scale(0), W: w * .92, H: scale(v) - scale(0), Tone: tone, At: 350 + j*180 + i*85, MS: 600, Text: fmt.Sprintf("%.4g", v)})
			}
		}
		p.Trace(line, 350, 160*len(line), tone, false)
	}
}
