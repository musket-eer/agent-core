package chatgpt

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strings"

	"agent-core/internal/lessonharness"
	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
)

// A static preview accompanies the harness data in clients without an animation player.
func preview(plan lessonharness.Result) ([]byte, error) {
	const width, height = 1080, 640
	im := image.NewRGBA(image.Rect(0, 0, width, height))
	ink := image.NewUniform(color.RGBA{20, 42, 66, 255})
	grid := image.NewUniform(color.RGBA{213, 226, 231, 255})
	teal := image.NewUniform(color.RGBA{0, 116, 110, 255})
	fill := func(r image.Rectangle, c image.Image) { draw.Draw(im, r, c, image.Point{}, draw.Src) }
	fill(im.Bounds(), image.NewUniform(color.RGBA{249, 252, 253, 255}))
	ft, err := opentype.Parse(goregular.TTF)
	if err != nil {
		return nil, err
	}
	face, err := opentype.NewFace(ft, &opentype.FaceOptions{Size: 18, DPI: 88})
	if err != nil {
		return nil, err
	}
	defer face.Close()
	label := func(s string, x, y, max int, c image.Image) {
		s = strings.Join(strings.Fields(s), " ")
		d := font.Drawer{Dst: im, Src: c, Face: face}
		chars := []rune(s)
		for len(chars) > 0 && d.MeasureString(s).Ceil() > max {
			chars = chars[:len(chars)-1]
			s = string(chars) + "…"
		}
		d.Dot = fixed.P(x-d.MeasureString(s).Ceil()/2, y)
		d.DrawString(s)
	}
	line := func(a, b image.Point, c image.Image) {
		dx, dy := b.X-a.X, b.Y-a.Y
		n := max(1, absInt(dx), absInt(dy))
		for i := 0; i <= n; i++ {
			x, y := a.X+dx*i/n, a.Y+dy*i/n
			fill(image.Rect(x-2, y-2, x+2, y+2), c)
		}
	}
	label(plan.Title, width/2, 38, 990, ink)
	bounds := plan.Bounds
	coords := func(p lessonharness.Point) image.Point {
		return image.Pt(130+int(880*(p.X-bounds.XMin)/(bounds.XMax-bounds.XMin)), 550-int(455*(p.Y-bounds.YMin)/(bounds.YMax-bounds.YMin)))
	}
	if plan.Kind == "diagram" {
		centers := map[string]image.Point{}
		for i, p := range plan.Points {
			centers[p.ID] = image.Pt(180+360*(i%3), 130+135*(i/3))
		}
		for _, edge := range plan.Edges {
			a, b := centers[edge.From], centers[edge.To]
			line(a, b, teal)
			angle := math.Atan2(float64(b.Y-a.Y), float64(b.X-a.X))
			mid := image.Pt((a.X+b.X)/2, (a.Y+b.Y)/2)
			for _, da := range []float64{-0.6, 0.6} {
				line(mid, mid.Sub(image.Pt(int(16*math.Cos(angle+da)), int(16*math.Sin(angle+da)))), teal)
			}
		}
		for _, p := range plan.Points {
			pt := centers[p.ID]
			box := image.Rect(pt.X-144, pt.Y-32, pt.X+144, pt.Y+32)
			fill(box, ink)
			label(p.Label, pt.X, pt.Y+7, 270, image.White)
		}
	} else {
		for i := 0; i <= 4; i++ {
			x, y := 130+220*i, 550-455*i/4
			fill(image.Rect(x, 95, x+2, 551), grid)
			fill(image.Rect(130, y, 1011, y+2), grid)
			label(fmt.Sprintf("%.4g", bounds.XMin+(bounds.XMax-bounds.XMin)*float64(i)/4), x, 584, 130, ink)
			label(fmt.Sprintf("%.4g", bounds.YMin+(bounds.YMax-bounds.YMin)*float64(i)/4), 64, y+7, 120, ink)
		}
		label(plan.XLabel, 570, 623, 400, ink)
		label(plan.YLabel, 160, 78, 300, ink)
		for i := 1; i < len(plan.Points); i++ {
			line(coords(plan.Points[i-1]), coords(plan.Points[i]), teal)
		}
	}
	var out bytes.Buffer
	err = png.Encode(&out, im)
	return out.Bytes(), err
}
func absInt(x int) int {
	if x < 0 {
		return -x
	}
	return x
}
