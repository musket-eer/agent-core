// Package lessonharness executes a bounded catalog of pure educational tools.
// It has no filesystem, network, shell, credentials, or arbitrary-code capability.
package lessonharness

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
)

const Version = "lesson-harness-v1"
const MaxRequestBytes = 16 << 10

type Request struct {
	Kind   string          `json:"kind"`
	Title  string          `json:"title"`
	Params json.RawMessage `json:"params"`
}
type Point struct {
	ID    string  `json:"id,omitempty"`
	Label string  `json:"label,omitempty"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
}
type Edge struct {
	From  string `json:"from"`
	To    string `json:"to"`
	Label string `json:"label,omitempty"`
}
type Metric struct {
	Label string  `json:"label"`
	Value float64 `json:"value"`
	Unit  string  `json:"unit,omitempty"`
}
type Bounds struct {
	XMin float64 `json:"xMin"`
	XMax float64 `json:"xMax"`
	YMin float64 `json:"yMin"`
	YMax float64 `json:"yMax"`
}
type Control struct {
	Key   string  `json:"key"`
	Label string  `json:"label"`
	Min   float64 `json:"min"`
	Max   float64 `json:"max"`
	Step  float64 `json:"step"`
}
type Result struct {
	DisplayPlan *DisplayPlan `json:"displayPlan,omitempty"`
	Version     string       `json:"version"`
	Request     Request      `json:"request"`
	Kind        string       `json:"kind"`
	Title       string       `json:"title"`
	Formula     string       `json:"formula,omitempty"`
	Note        string       `json:"note,omitempty"`
	Points      []Point      `json:"points,omitempty"`
	Edges       []Edge       `json:"edges,omitempty"`
	Metrics     []Metric     `json:"metrics,omitempty"`
	Bounds      *Bounds      `json:"bounds,omitempty"`
	Controls    []Control    `json:"controls,omitempty"`
	XLabel      string       `json:"xLabel,omitempty"`
	YLabel      string       `json:"yLabel,omitempty"`
}

func decode(raw []byte, dst interface{}) error {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.DisallowUnknownFields()
	if err := d.Decode(dst); err != nil {
		return err
	}
	if err := d.Decode(new(interface{})); err != io.EOF {
		return errors.New("expected exactly one JSON object")
	}
	return nil
}
func bounded(n, lo, hi float64) bool {
	return !math.IsNaN(n) && !math.IsInf(n, 0) && n >= lo && n <= hi
}
func validText(s string, max int) bool        { return strings.TrimSpace(s) != "" && len(s) <= max }
func value(p *float64, min, max float64) bool { return p != nil && bounded(*p, min, max) }

// Execute validates a single model-authored tool request and returns only
// deterministic results. Each tool has bounded input, loops and output.
func Execute(raw []byte) (Result, error) {
	if len(raw) == 0 || len(raw) > MaxRequestBytes {
		return Result{}, errors.New("execution request exceeds size limit")
	}
	var req Request
	if err := decode(raw, &req); err != nil {
		return Result{}, fmt.Errorf("execution request: %w", err)
	}
	if !validText(req.Title, 120) {
		return Result{}, errors.New("execution title must contain 1-120 characters")
	}
	result := Result{Version: Version, Request: req, Kind: req.Kind, Title: req.Title}
	switch req.Kind {
	case "calculation":
		var p struct {
			Operation string   `json:"operation"`
			A         *float64 `json:"a"`
			B         *float64 `json:"b,omitempty"`
		}
		if err := decode(req.Params, &p); err != nil {
			return Result{}, err
		}
		if !value(p.A, -10000, 10000) {
			return Result{}, errors.New("a must be between -10000 and 10000")
		}
		a := *p.A
		var b, n float64
		if p.Operation != "sqrt" {
			if !value(p.B, -10000, 10000) {
				return Result{}, errors.New("b must be between -10000 and 10000")
			}
			b = *p.B
		}
		switch p.Operation {
		case "add":
			n = a + b
			result.Formula = "a + b"
		case "subtract":
			n = a - b
			result.Formula = "a − b"
		case "multiply":
			n = a * b
			result.Formula = "a × b"
		case "divide":
			if b == 0 {
				return Result{}, errors.New("division by zero")
			}
			n = a / b
			result.Formula = "a ÷ b"
		case "power":
			if !bounded(b, -10, 10) {
				return Result{}, errors.New("exponent must be between -10 and 10")
			}
			n = math.Pow(a, b)
			result.Formula = "a raised to b"
		case "sqrt":
			if a < 0 {
				return Result{}, errors.New("square root requires nonnegative a")
			}
			n = math.Sqrt(a)
			result.Formula = "√a"
		default:
			return Result{}, errors.New("unsupported calculation operation")
		}
		if !bounded(n, -1e12, 1e12) {
			return Result{}, errors.New("calculation result is outside the finite supported range")
		}
		result.Metrics = []Metric{{Label: "Result", Value: n}}
		minA := -10000.0
		if p.Operation == "sqrt" {
			minA = 0
		}
		result.Controls = []Control{{Key: "a", Label: "a", Min: minA, Max: 10000, Step: 0.1}}
		if p.Operation != "sqrt" {
			minB, maxB := -10000.0, 10000.0
			if p.Operation == "power" {
				minB, maxB = -10, 10
			}
			result.Controls = append(result.Controls, Control{Key: "b", Label: "b", Min: minB, Max: maxB, Step: 0.1})
		}
	case "function_plot":
		var p struct {
			A    *float64 `json:"a"`
			B    *float64 `json:"b"`
			C    *float64 `json:"c"`
			XMin *float64 `json:"xMin"`
			XMax *float64 `json:"xMax"`
		}
		if err := decode(req.Params, &p); err != nil {
			return Result{}, err
		}
		if !value(p.A, -20, 20) || !value(p.B, -20, 20) || !value(p.C, -20, 20) || !value(p.XMin, -100, 100) || !value(p.XMax, -100, 100) || *p.XMax-*p.XMin < 0.01 {
			return Result{}, errors.New("invalid polynomial coefficients or x domain")
		}
		result.Formula = "y = ax² + bx + c"
		result.XLabel, result.YLabel = "x", "y"
		minY, maxY := math.Inf(1), math.Inf(-1)
		for i := 0; i <= 60; i++ {
			x := *p.XMin + (*p.XMax-*p.XMin)*float64(i)/60
			y := *p.A*x*x + *p.B*x + *p.C
			result.Points = append(result.Points, Point{X: x, Y: y})
			minY = math.Min(minY, y)
			maxY = math.Max(maxY, y)
		}
		if minY == maxY {
			minY--
			maxY++
		}
		result.Bounds = &Bounds{XMin: *p.XMin, XMax: *p.XMax, YMin: minY, YMax: maxY}
		result.Controls = []Control{{Key: "a", Label: "Quadratic coefficient a", Min: -20, Max: 20, Step: 0.1}, {Key: "b", Label: "Linear coefficient b", Min: -20, Max: 20, Step: 0.1}, {Key: "c", Label: "Intercept c", Min: -20, Max: 20, Step: 0.1}}
	case "projectile":
		var p struct {
			Speed   *float64 `json:"speed"`
			Angle   *float64 `json:"angle"`
			Gravity *float64 `json:"gravity"`
		}
		if err := decode(req.Params, &p); err != nil {
			return Result{}, err
		}
		if !value(p.Speed, 1, 100) || !value(p.Angle, 5, 85) || !value(p.Gravity, 0.1, 30) {
			return Result{}, errors.New("invalid speed, launch angle or gravity")
		}
		rad := *p.Angle * math.Pi / 180
		vx, vy := *p.Speed*math.Cos(rad), *p.Speed*math.Sin(rad)
		duration := 2 * vy / *p.Gravity
		distance := vx * duration
		height := vy * vy / (2 * *p.Gravity)
		for i := 0; i <= 60; i++ {
			t := duration * float64(i) / 60
			result.Points = append(result.Points, Point{X: vx * t, Y: math.Max(0, vy*t-0.5**p.Gravity*t*t)})
		}
		result.Formula = "x = v cos(θ)t; y = v sin(θ)t − gt²/2"
		result.Note = "Idealized level-ground trajectory with constant gravity and no air resistance."
		result.XLabel, result.YLabel = "Distance (m)", "Height (m)"
		result.Bounds = &Bounds{XMin: 0, XMax: distance, YMin: 0, YMax: height}
		result.Metrics = []Metric{{Label: "Range", Value: distance, Unit: "m"}, {Label: "Maximum height", Value: height, Unit: "m"}, {Label: "Flight time", Value: duration, Unit: "s"}}
		result.Controls = []Control{{Key: "speed", Label: "Launch speed (m/s)", Min: 1, Max: 100, Step: 1}, {Key: "angle", Label: "Launch angle (°)", Min: 5, Max: 85, Step: 1}, {Key: "gravity", Label: "Gravity (m/s²)", Min: 0.1, Max: 30, Step: 0.1}}
	case "diagram", "map":
		var p struct {
			Nodes []struct {
				ID    string   `json:"id"`
				Label string   `json:"label"`
				Lat   *float64 `json:"lat,omitempty"`
				Lon   *float64 `json:"lon,omitempty"`
			} `json:"nodes"`
			Edges []Edge `json:"edges,omitempty"`
		}
		if err := decode(req.Params, &p); err != nil {
			return Result{}, err
		}
		if len(p.Nodes) < 1 || len(p.Nodes) > 12 || len(p.Edges) > 24 {
			return Result{}, errors.New("diagram/map accepts 1-12 nodes and at most 24 edges")
		}
		ids := map[string]bool{}
		for i, n := range p.Nodes {
			if !validText(n.ID, 64) || !validText(n.Label, 100) || ids[n.ID] {
				return Result{}, errors.New("node IDs must be unique and labels nonempty")
			}
			ids[n.ID] = true
			point := Point{ID: n.ID, Label: n.Label}
			if req.Kind == "map" {
				if !value(n.Lat, -90, 90) || !value(n.Lon, -180, 180) {
					return Result{}, errors.New("invalid map coordinates")
				}
				point.X, point.Y = *n.Lon, *n.Lat
			} else {
				// One row/column per layer on a deterministic grid.
				point.X = float64(i % 3)
				point.Y = -float64(i / 3)
			}
			result.Points = append(result.Points, point)
		}
		for _, edge := range p.Edges {
			if !ids[edge.From] || !ids[edge.To] || edge.From == edge.To || len(edge.Label) > 100 {
				return Result{}, errors.New("invalid edge endpoint or label")
			}
			result.Edges = append(result.Edges, edge)
		}
		if req.Kind == "map" {
			result.Bounds = &Bounds{XMin: -180, XMax: 180, YMin: -90, YMax: 90}
			result.XLabel, result.YLabel = "Longitude (°)", "Latitude (°)"
			result.Note = "Equirectangular coordinate plot. Place names, supplied coordinates and connections are not independently verified; lines are not navigation routes."
		} else {
			result.Bounds = &Bounds{XMin: -0.5, XMax: 2.5, YMin: -math.Max(0.5, float64((len(p.Nodes)-1)/3)+0.5), YMax: 0.5}
			result.Note = "Deterministic layout; relationships reflect the supplied lesson model."
		}
	default:
		return Result{}, errors.New("unknown lesson execution tool")
	}
	result.DisplayPlan = displayResult(result)
	if err := result.DisplayPlan.Layout(); err != nil {
		return Result{}, err
	}
	return result, nil
}
