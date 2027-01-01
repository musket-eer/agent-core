package lessonharness

import "fmt"

// Cue targets stable step indices. It never changes the underlying data.
type Cue struct {
	At      int    `json:"at"`
	Until   int    `json:"until"`
	Caption string `json:"caption"`
	Focus   []int  `json:"focus,omitempty"`
}

func (p *DisplayPlan) flight(r Result) {
	i := len(p.Steps) - 1
	trace := &p.Steps[i]
	trace.At, trace.MS, trace.HoldMS = 900, 7200, 2400
	trace.Project = true
	peak := trace.At + (trace.MS-trace.HoldMS)/2
	fall := peak + trace.HoldMS
	land := trace.At + trace.MS
	p.DurationMS = land + 3200
	p.Cues = []Cue{
		{0, peak, "Gravity slows the climb. Horizontal speed stays constant.", nil},
		{peak, fall, fmt.Sprintf("At %.3g s the vertical speed is zero. Height reaches %.4g m.", r.Metrics[2].Value/2, r.Metrics[1].Value), nil},
		{fall, land, "Gravity accelerates the fall. Equal time still gives equal horizontal distance.", nil},
		{land, p.DurationMS, fmt.Sprintf("Range = horizontal speed × flight time = %.4g m/s × %.4g s ≈ %.4g m.", r.Metrics[0].Value/r.Metrics[2].Value, r.Metrics[2].Value, r.Metrics[0].Value), nil},
	}
}

// Compare marks only within one series, after the last bar has settled.
func (p *DisplayPlan) compareBars() {
	var bars []int
	end := 0
	for i, s := range p.Steps {
		if s.Op != "bar" {
			continue
		}
		if s.Tone != 1 {
			return
		}
		bars = append(bars, i)
		end = max(end, s.At+s.MS)
	}
	if len(bars) < 2 {
		return
	}
	label := func(i int) string {
		for _, s := range p.Steps {
			if s.Op == "label" && s.X == p.Steps[i].X && s.Y > 325 {
				return s.Text
			}
		}
		return ""
	}
	best := bars[0]
	for _, i := range bars {
		if p.Steps[i].H < p.Steps[best].H {
			best = i
		}
	}
	at := end + 300
	if at > 51000 {
		return
	}
	var top []int
	for _, i := range bars {
		if p.Steps[i].H == p.Steps[best].H {
			top = append(top, i)
		}
	}
	if len(top) == 1 && label(best) != "" {
		p.Cues = append(p.Cues, Cue{at, at + 2700, fmt.Sprintf("%s has the highest value, %s.", label(best), p.Steps[best].Text), top})
		at += 2700
	}
	for j, i := range bars {
		for _, k := range bars[:j] {
			if p.Steps[k].H == p.Steps[i].H && label(k) != "" && label(i) != "" {
				p.Cues = append(p.Cues, Cue{at, at + 3000, fmt.Sprintf("%s and %s give the same value, %s.", label(k), label(i), p.Steps[i].Text), []int{k, i}})
				p.DurationMS = max(p.DurationMS, at+3800)
				return
			}
		}
	}
	if len(p.Cues) > 0 {
		p.DurationMS = max(p.DurationMS, at+800)
	}
}

func (p *DisplayPlan) choreograph() {
	if len(p.Cues) > 0 {
		return
	}
	if p.Strategy == "chart" {
		p.compareBars()
		return
	}
	links := 0
	for _, s := range p.Steps {
		if len(s.link) > 0 {
			links++
		}
	}
	if links > 12 {
		return
	}
	// Network connections are scheduled after slide timing has been normalized.
	for i, s := range p.Steps {
		if len(s.link) == 0 {
			continue
		}

		at := s.At
		if n := len(p.Cues); n > 0 {
			at = max(at, p.Cues[n-1].Until)
		}
		delay := at - s.At
		p.Steps[i].At = at
		for _, j := range s.link {
			if p.Steps[j].Op == "label" {
				p.Steps[j].At += delay
			}
		}
		until := at + max(1600, s.MS+700)
		p.Cues = append(p.Cues, Cue{at, until, s.caption, append([]int{i}, s.link...)})
		p.DurationMS = max(p.DurationMS, until+900)
	}
}
