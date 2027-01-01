package lessonharness

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

type rect struct{ x, y, w, h float64 }

func (a rect) hits(b rect) bool {
	return math.Abs(a.x-b.x)*2 < a.w+b.w && math.Abs(a.y-b.y)*2 < a.h+b.h
}
func (a rect) fits(height float64) bool {
	return a.x >= a.w/2+2 && a.x <= 798-a.w/2 && a.y >= a.h/2+2 && a.y <= height-a.h/2-2
}

type segment struct{ x, y, u, v, padding float64 }

// Clip the complete stroke to the padded text box, including future animation frames.
func (s segment) crosses(b rect) bool {
	lo, hi := 0., 1.
	for _, axis := range [][3]float64{{s.x - b.x, s.u - s.x, b.w/2 + s.padding}, {s.y - b.y, s.v - s.y, b.h/2 + s.padding}} {
		a, d, r := axis[0], axis[1], axis[2]
		if d == 0 {
			if math.Abs(a) > r {
				return false
			}
			continue
		}
		l, h := (-r-a)/d, (r-a)/d
		lo = max(lo, min(l, h))
		hi = min(hi, max(l, h))
	}
	return lo <= hi
}

func width(text string) float64 {
	w := 0.
	for _, r := range text {
		switch {
		case strings.ContainsRune(" ilIj.,:!'|", r):
			w += 5
		case strings.ContainsRune("MW@%wm", r):
			w += 14
		case r >= 0x2e80:
			w += 16
		case r >= 'A' && r <= 'Z':
			w += 11
		default:
			w += 9
		}
	}
	return w
}

// Layout reserves all geometry before placing any text. Coordinates of measured
// data (including coincident samples) must never be moved to make space.
func (p *DisplayPlan) Layout() error {
	if p == nil || len(p.Steps) == 0 {
		return fmt.Errorf("empty display")
	}
	if len(p.Steps) > 256 {
		return fmt.Errorf("too many drawing steps, simplify the scene")
	}
	boxes := map[int]rect{}
	var strokes []segment
	for i, s := range p.Steps {
		b := rect{s.X, s.Y, s.W, s.H}
		switch s.Op {
		case "row", "label":
			continue
		case "arrow", "path":
			fields := strings.Fields(strings.NewReplacer("M", " ", "L", " ").Replace(s.Path))
			padding := 3.0
			if len(s.Frames) > 0 {
				padding = 9
			}
			var x, y float64
			for j := 0; j+1 < len(fields); j += 2 {
				u, _ := strconv.ParseFloat(fields[j], 64)
				v, _ := strconv.ParseFloat(fields[j+1], 64)
				if j > 0 {
					strokes = append(strokes, segment{x, y, u, v, padding})
				}
				x, y = u, v
			}
			continue
		case "point":
			b.w, b.h = 16, 16
		case "person":
			b.y += 4
			b.w, b.h = 56, 114
		case "bar":
			b.y += s.H / 2
			b.h = math.Abs(s.H)
		}
		if !b.fits(p.Height) {
			return fmt.Errorf("%s %d outside stage, move inward or reduce size", s.Op, i)
		}
		if p.Strategy != "set_diagram" && s.Op != "point" && s.Op != "bar" {
			for _, other := range boxes {
				if b.hits(other) {
					return fmt.Errorf("overlapping %s at step %d, separate the objects", s.Op, i)
				}
			}
		}
		boxes[i] = b
	}
	var labels []rect
	for i := range p.Steps {
		s := &p.Steps[i]
		if s.Text == "" || s.Op == "bar" {
			continue
		}
		w := width(s.Text)
		if w == 0 {
			continue
		}
		x, y := s.X, s.Y
		if s.Op == "point" {
			y -= 22
		}
		if s.Op == "person" {
			y += 78
		}
		inside := s.Op != "point" && s.Op != "person" && s.Op != "label"
		if inside {
			limit := s.W - 14
			if s.Op == "oval" || s.Op == "diamond" || s.Op == "triangle" {
				limit = s.W * .45
			}
			if w > limit && w*.85 <= limit {
				w = limit
			}
			if w > limit || s.H < 26 {
				return fmt.Errorf("label too large for %s %d, shorten it or enlarge the shape", s.Op, i)
			}
		}
		placed := false
		for _, offset := range [][2]float64{{0, 0}, {0, -26}, {0, 26}, {0, 44}, {0, -48}, {-32, 0}, {32, 0}, {-48, -26}, {48, -26}, {-48, 26}, {48, 26}} {
			if inside && offset != [2]float64{} {
				break
			}
			b := rect{x + offset[0], y + offset[1], w + 8, 24}
			if !inside {
				b.x = max(b.w/2+3, min(797-b.w/2, b.x))
			}
			if !b.fits(p.Height) {
				continue
			}
			ok := true
			for j, other := range boxes {
				if i == j && inside {
					continue
				}
				if b.hits(other) && !(p.Strategy == "set_diagram" && inside) {
					ok = false
					break
				}
			}
			for _, other := range labels {
				if b.hits(other) {
					ok = false
					break
				}
			}
			for _, line := range strokes {
				if line.crosses(b) {
					ok = false
					break
				}
			}
			if !ok {
				continue
			}
			s.TextWidth = w
			s.DX = b.x - s.X
			s.DY = b.y - s.Y
			labels = append(labels, b)
			placed = true
			break
		}
		if !placed {
			return fmt.Errorf("no clear space for %s label at step %d, shorten labels or use fewer elements", s.Op, i)
		}
	}
	p.choreograph()
	return nil
}
