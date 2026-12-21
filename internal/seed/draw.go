package seed

import (
	"image"
	"math"
)

// Tiny raster drawing helpers used only to synthesize placeholder demo images.
// (Real product photos go through the media pipeline instead.)

type rgba struct{ R, G, B, A uint8 }

var (
	colBlack  = rgba{17, 17, 17, 255}
	colWhite  = rgba{255, 255, 255, 255}
	colYellow = rgba{255, 205, 17, 255}
	colGray   = rgba{201, 206, 212, 255}
)

type canvas struct {
	img *image.RGBA
	w   int
	h   int
}

func newCanvas(w, h int) *canvas {
	return &canvas{img: image.NewRGBA(image.Rect(0, 0, w, h)), w: w, h: h}
}

func (c *canvas) blend(x, y int, col rgba) {
	if x < 0 || y < 0 || x >= c.w || y >= c.h || col.A == 0 {
		return
	}
	i := c.img.PixOffset(x, y)
	if col.A == 255 {
		c.img.Pix[i], c.img.Pix[i+1], c.img.Pix[i+2], c.img.Pix[i+3] = col.R, col.G, col.B, 255
		return
	}
	sa := uint32(col.A)
	ia := 255 - sa
	px := func(dst, src uint8) uint8 { return uint8((uint32(src)*sa + uint32(dst)*ia + 127) / 255) }
	c.img.Pix[i] = px(c.img.Pix[i], col.R)
	c.img.Pix[i+1] = px(c.img.Pix[i+1], col.G)
	c.img.Pix[i+2] = px(c.img.Pix[i+2], col.B)
	c.img.Pix[i+3] = 255
}

func (c *canvas) gradientTopLeft(top, bottom rgba) {
	for y := 0; y < c.h; y++ {
		for x := 0; x < c.w; x++ {
			t := float64(x+y) / float64(c.w+c.h-2)
			c.blend(x, y, rgba{
				uint8(float64(top.R) + (float64(bottom.R)-float64(top.R))*t),
				uint8(float64(top.G) + (float64(bottom.G)-float64(top.G))*t),
				uint8(float64(top.B) + (float64(bottom.B)-float64(top.B))*t), 255,
			})
		}
	}
}

func (c *canvas) gradientVertical(top, bottom rgba) {
	for y := 0; y < c.h; y++ {
		t := float64(y) / float64(c.h-1)
		col := rgba{
			uint8(float64(top.R) + (float64(bottom.R)-float64(top.R))*t),
			uint8(float64(top.G) + (float64(bottom.G)-float64(top.G))*t),
			uint8(float64(top.B) + (float64(bottom.B)-float64(top.B))*t), 255,
		}
		for x := 0; x < c.w; x++ {
			c.blend(x, y, col)
		}
	}
}

func (c *canvas) grid(step int, col rgba) {
	for x := 0; x < c.w; x += step {
		for y := 0; y < c.h; y++ {
			c.blend(x, y, col)
		}
	}
	for y := 0; y < c.h; y += step {
		for x := 0; x < c.w; x++ {
			c.blend(x, y, col)
		}
	}
}

func (c *canvas) rect(x0, y0, x1, y1 float64, col rgba) {
	for y := int(math.Floor(y0)); y < int(math.Ceil(y1)); y++ {
		for x := int(math.Floor(x0)); x < int(math.Ceil(x1)); x++ {
			c.blend(x, y, col)
		}
	}
}

func inRoundRect(x, y, x0, y0, x1, y1, r float64) bool {
	if x < x0 || x > x1 || y < y0 || y > y1 {
		return false
	}
	cx := math.Max(x0+r, math.Min(x, x1-r))
	cy := math.Max(y0+r, math.Min(y, y1-r))
	dx, dy := x-cx, y-cy
	return dx*dx+dy*dy <= r*r+0.0001
}

func (c *canvas) roundRect(x0, y0, x1, y1, r float64, col rgba) {
	for y := int(math.Floor(y0)); y <= int(math.Ceil(y1)); y++ {
		for x := int(math.Floor(x0)); x <= int(math.Ceil(x1)); x++ {
			if inRoundRect(float64(x)+0.5, float64(y)+0.5, x0, y0, x1, y1, r) {
				c.blend(x, y, col)
			}
		}
	}
}

func (c *canvas) roundRectStroke(x0, y0, x1, y1, r, w float64, fill, stroke rgba) {
	c.roundRect(x0, y0, x1, y1, r, stroke)
	c.roundRect(x0+w, y0+w, x1-w, y1-w, math.Max(0, r-w), fill)
}

func (c *canvas) circle(cx, cy, r float64, col rgba) {
	c.ellipse(cx, cy, r, r, col)
}

func (c *canvas) ellipse(cx, cy, rx, ry float64, col rgba) {
	for y := int(math.Floor(cy - ry)); y <= int(math.Ceil(cy+ry)); y++ {
		for x := int(math.Floor(cx - rx)); x <= int(math.Ceil(cx+rx)); x++ {
			dx := (float64(x) + 0.5 - cx) / rx
			dy := (float64(y) + 0.5 - cy) / ry
			if dx*dx+dy*dy <= 1 {
				c.blend(x, y, col)
			}
		}
	}
}

func (c *canvas) circleStroke(cx, cy, r, w float64, fill, stroke rgba) {
	c.circle(cx, cy, r, stroke)
	c.circle(cx, cy, r-w, fill)
}

// polygon fills a simple polygon using the even-odd rule (scanline).
func (c *canvas) polygon(pts [][2]float64, col rgba) {
	minY, maxY := math.Inf(1), math.Inf(-1)
	minX, maxX := math.Inf(1), math.Inf(-1)
	for _, p := range pts {
		minY = math.Min(minY, p[1])
		maxY = math.Max(maxY, p[1])
		minX = math.Min(minX, p[0])
		maxX = math.Max(maxX, p[0])
	}
	for y := int(math.Floor(minY)); y <= int(math.Ceil(maxY)); y++ {
		fy := float64(y) + 0.5
		var xs []float64
		for i := 0; i < len(pts); i++ {
			a, b := pts[i], pts[(i+1)%len(pts)]
			if (a[1] <= fy && b[1] > fy) || (b[1] <= fy && a[1] > fy) {
				xs = append(xs, a[0]+(fy-a[1])*(b[0]-a[0])/(b[1]-a[1]))
			}
		}
		for i := 0; i+1 < len(xs); i += 2 {
			for x := int(math.Floor(xs[i])); x <= int(math.Ceil(xs[i+1])); x++ {
				if float64(x)+0.5 >= xs[i] && float64(x)+0.5 <= xs[i+1] {
					c.blend(x, y, col)
				}
			}
		}
	}
}

// line draws a thick segment with round caps.
func (c *canvas) line(x0, y0, x1, y1, w float64, col rgba) {
	minX := math.Min(x0, x1) - w
	maxX := math.Max(x0, x1) + w
	minY := math.Min(y0, y1) - w
	maxY := math.Max(y0, y1) + w
	dx, dy := x1-x0, y1-y0
	l2 := dx*dx + dy*dy
	h := w / 2
	for y := int(math.Floor(minY)); y <= int(math.Ceil(maxY)); y++ {
		for x := int(math.Floor(minX)); x <= int(math.Ceil(maxX)); x++ {
			px, py := float64(x)+0.5, float64(y)+0.5
			t := 0.0
			if l2 > 0 {
				t = math.Max(0, math.Min(1, ((px-x0)*dx+(py-y0)*dy)/l2))
			}
			qx, qy := x0+t*dx, y0+t*dy
			if (px-qx)*(px-qx)+(py-qy)*(py-qy) <= h*h {
				c.blend(x, y, col)
			}
		}
	}
}

// rotate rotates a point around (cx, cy) by deg degrees.
func rotate(x, y, cx, cy, deg float64) (float64, float64) {
	a := deg * math.Pi / 180
	dx, dy := x-cx, y-cy
	return cx + dx*math.Cos(a) - dy*math.Sin(a), cy + dx*math.Sin(a) + dy*math.Cos(a)
}

func rotatedPoly(pts [][2]float64, cx, cy, deg float64) [][2]float64 {
	out := make([][2]float64, len(pts))
	for i, p := range pts {
		rx, ry := rotate(p[0], p[1], cx, cy, deg)
		out[i] = [2]float64{rx, ry}
	}
	return out
}
