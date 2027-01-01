package lessonharness

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"
)

// Plans contain drawing data only. No executable markup, styles or external URLs.
type DisplayPlan struct {
	Setup      *DisplayPlan `json:"setup,omitempty"`
	Cues       []Cue        `json:"cues,omitempty"`
	Version    string       `json:"version"`
	Strategy   string       `json:"strategy"`
	Title      string       `json:"title"`
	DurationMS int          `json:"durationMs"`
	Height     float64      `json:"height"`
	Steps      []DrawStep   `json:"steps"`
}

type DrawStep struct {
	Carry     int  `json:"carry,omitempty"`
	HoldMS    int  `json:"holdMs,omitempty"`
	Project   bool `json:"project,omitempty"`
	link      []int
	caption   string
	TextWidth float64      `json:"textWidth,omitempty"`
	DX        float64      `json:"dx,omitempty"`
	DY        float64      `json:"dy,omitempty"`
	Op        string       `json:"op"`
	At        int          `json:"at"`
	MS        int          `json:"ms"`
	X         float64      `json:"x"`
	Y         float64      `json:"y"`
	W         float64      `json:"w,omitempty"`
	H         float64      `json:"h,omitempty"`
	Text      string       `json:"text,omitempty"`
	Path      string       `json:"path,omitempty"`
	Tone      int          `json:"tone,omitempty"`
	Cells     []string     `json:"cells,omitempty"`
	Frames    [][3]float64 `json:"frames,omitempty"`
}

func NewDisplay(strategy, title string) *DisplayPlan {
	return &DisplayPlan{Version: "display-v1", Strategy: strategy, Title: title, Height: 400, DurationMS: 6000}
}
func (p *DisplayPlan) Add(s DrawStep) {
	if s.MS == 0 {
		s.MS = 350
	}
	p.Steps = append(p.Steps, s)
	p.DurationMS = max(p.DurationMS, s.At+s.MS+1800)
}
func (p *DisplayPlan) Label(x, y float64, label string, at int) {
	if label != "" {
		p.Add(DrawStep{Op: "label", X: x, Y: y, Text: label, At: at})
	}
}
func (p *DisplayPlan) Line(x, y, u, v float64, at, tone int, arrow bool) {
	op := "path"
	if arrow {
		op = "arrow"
	}
	p.Add(DrawStep{Op: op, Path: fmt.Sprintf("M%.2f %.2f L%.2f %.2f", x, y, u, v), Tone: tone, At: at, MS: 500})
}
func (p *DisplayPlan) Axes(b Bounds, xLabel, yLabel string) {
	for i := 0; i <= 4; i++ {
		t := float64(i) / 4
		x, y := 100+t*620, 330-t*276
		p.Line(x, 54, x, 330, 0, 0, false)
		p.Line(100, y, 720, y, 0, 0, false)
		p.Label(x, 353, fmt.Sprintf("%.4g", b.XMin+t*(b.XMax-b.XMin)), 0)
		p.Label(51, y, fmt.Sprintf("%.4g", b.YMin+t*(b.YMax-b.YMin)), 0)
	}
	p.Label(410, 382, xLabel, 0)
	p.Label(123, 25, yLabel, 0)
	if b.XMin < 0 && b.XMax > 0 {
		x := 100 - 620*b.XMin/(b.XMax-b.XMin)
		p.Line(x, 54, x, 330, 100, 4, false)
	}
	if b.YMin < 0 && b.YMax > 0 {
		y := 330 + 276*b.YMin/(b.YMax-b.YMin)
		p.Line(100, y, 720, y, 100, 4, false)
	}
}

// Trace encodes the actual samples rather than re-fitting or downsampling the curve.
func (p *DisplayPlan) Trace(points []Point, at, ms, tone int, moving bool) {
	if len(points) == 0 {
		return
	}
	var path strings.Builder
	s := DrawStep{Op: "path", At: at, MS: ms, Tone: tone}
	distance := 0.0
	for i, q := range points {
		if i == 0 {
			path.WriteByte('M')
		} else {
			path.WriteByte('L')
		}
		fmt.Fprintf(&path, "%.2f %.2f ", q.X, q.Y)
		if moving {
			if i > 0 {
				distance += math.Hypot(q.X-points[i-1].X, q.Y-points[i-1].Y)
			}
			s.Frames = append(s.Frames, [3]float64{q.X, q.Y, distance})
		}
	}
	if distance > 0 {
		for i := range s.Frames {
			s.Frames[i][2] /= distance
		}
	}
	s.Path = path.String()
	p.Add(s)
}

// Network accepts stage coordinates in an 800-unit wide viewport.
func (p *DisplayPlan) Network(points []Point, edges []Edge, directed []bool) {
	indices := map[string]int{}
	start := len(p.Steps)
	byID := map[string]Point{}
	for i, n := range points {
		indices[n.ID] = i
		byID[n.ID] = n
	}
	for i, e := range edges {
		a, ok := byID[e.From]
		b, found := byID[e.To]
		if !ok || !found {
			continue
		}
		dx, dy := b.X-a.X, b.Y-a.Y
		cut := math.Min(.42, 1/math.Max(math.Abs(dx)/82, math.Abs(dy)/26))
		at := 400 + len(points)*240 + i*550
		p.Line(a.X+cut*dx, a.Y+cut*dy, b.X-cut*dx, b.Y-cut*dy, at, 2, i >= len(directed) || directed[i])
		idx := len(p.Steps) - 1
		step := &p.Steps[idx]
		step.link = []int{indices[e.From], indices[e.To]}
		sep := " → "
		if step.Op == "path" {
			sep = " ↔ "
		}
		if e.Label != "" {
			step.link = append(step.link, idx+1)
			sep = "  " + e.Label + "  "
		}
		step.caption = a.Label + sep + b.Label
		p.Label((a.X+b.X)/2, (a.Y+b.Y)/2-11, e.Label, at+300)
	}
	// Edges draw behind nodes. Resolve endpoint indices once all edge labels are known.
	for _, edge := range p.Steps[start:] {
		if len(edge.link) > 0 {
			edge.link[0] += len(p.Steps)
			edge.link[1] += len(p.Steps)
		}
	}
	for i, n := range points {
		p.Add(DrawStep{Op: "node", X: n.X, Y: n.Y, W: 156, H: 44, Text: n.Label, At: i * 240, Tone: 1 + i%3})
	}
}

func displayResult(r Result) *DisplayPlan {
	p := NewDisplay(r.Kind, r.Title)
	if r.Kind == "calculation" {
		var args struct{ A, B float64 }
		if err := json.Unmarshal(r.Request.Params, &args); err != nil {
			return nil
		}
		formula := strings.NewReplacer("a ", fmt.Sprintf("%g ", args.A), "√a", fmt.Sprintf("√%g", args.A), " b", fmt.Sprintf(" %g", args.B)).Replace(r.Formula)
		p.Add(DrawStep{Op: "row", Cells: []string{formula}})
		p.Add(DrawStep{Op: "row", Cells: []string{fmt.Sprintf("= %.8g", r.Metrics[0].Value)}, At: 900, Tone: 1})
		return p
	}
	points := append([]Point(nil), r.Points...)
	if r.Kind == "diagram" {
		cols := min(3, len(points))
		rows := (len(points) + cols - 1) / cols
		for i := range points {
			row := i / cols
			n := min(cols, len(points)-row*cols)
			col := i % cols
			if row%2 == 1 {
				col = n - 1 - col
			}
			points[i].X = 400 + 260*(float64(col)-float64(n-1)/2)
			points[i].Y = 200 + 98*(float64(row)-float64(rows-1)/2)
		}
		p.Network(points, r.Edges, nil)
		return p
	}
	b := *r.Bounds
	p.Axes(b, r.XLabel, r.YLabel)
	byID := map[string]Point{}
	for i, q := range points {
		q.X = 100 + 620*(q.X-b.XMin)/(b.XMax-b.XMin)
		q.Y = 330 - 276*(q.Y-b.YMin)/(b.YMax-b.YMin)
		points[i] = q
		byID[q.ID] = q
	}
	if r.Kind == "map" {
		for i, e := range r.Edges {
			a, b := byID[e.From], byID[e.To]
			p.Line(a.X, a.Y, b.X, b.Y, 600+i*150, 2, false)
			p.Label((a.X+b.X)/2, (a.Y+b.Y)/2-10, e.Label, 800+i*150)
		}
		for i, q := range points {
			p.Add(DrawStep{Op: "point", X: q.X, Y: q.Y, Text: q.Label, At: 300 + i*180, Tone: 1})
		}
	} else {
		p.Trace(points, 550, 3100, 1, true)
		if r.Kind == "function_plot" {
			p.polynomial(r, points)
		}
		if r.Kind == "projectile" {
			p.flight(r)
		}
	}
	return p
}
