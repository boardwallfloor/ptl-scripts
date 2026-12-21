package seed

import (
	"image"
	"math"
)

// drawPlaceholder renders a synthetic 800x600 placeholder product image for one of
// the demo category icons and one of four composition variants.
func drawPlaceholder(icon string, variant int) image.Image {
	c := newCanvas(800, 600)

	drawIcon := func(cx, cy, s float64) {
		X := func(x float64) float64 { return cx + x*s }
		Y := func(y float64) float64 { return cy + y*s }
		switch icon {
		case "lamp":
			// light rays
			c.line(X(-70), Y(-66), X(-88), Y(-84), 5*s, rgba{0, 0, 0, 70})
			c.line(X(70), Y(-66), X(88), Y(-84), 5*s, rgba{0, 0, 0, 70})
			// shade with outline
			c.polygon([][2]float64{{X(-34), Y(-86)}, {X(34), Y(-86)}, {X(84), Y(12)}, {X(-84), Y(12)}}, colBlack)
			c.polygon([][2]float64{{X(-26), Y(-78)}, {X(26), Y(-78)}, {X(72), Y(4)}, {X(-72), Y(4)}}, colYellow)
			c.rect(X(-9), Y(12), X(9), Y(86), colBlack)
			c.roundRect(X(-58), Y(82), X(58), Y(98), 8*s, colBlack)
			c.circleStroke(X(0), Y(-22), 16*s, 4*s, colWhite, colBlack)
		case "headphones":
			// headband arc
			prevX, prevY := 0.0, 0.0
			for i := 0; i <= 40; i++ {
				a := math.Pi + math.Pi*float64(i)/40
				px, py := X(84*math.Cos(a)), Y(8+84*math.Sin(a))
				if i > 0 {
					c.line(prevX, prevY, px, py, 18*s, colBlack)
				}
				prevX, prevY = px, py
			}
			for i := 0; i <= 40; i++ {
				a := math.Pi + math.Pi*float64(i)/40
				px, py := X(70*math.Cos(a)), Y(8+70*math.Sin(a))
				if i > 0 {
					c.line(prevX, prevY, px, py, 5*s, colYellow)
				}
				prevX, prevY = px, py
			}
			// cups
			c.roundRectStroke(X(-96), Y(-8), X(-42), Y(86), 24*s, 5*s, colYellow, colBlack)
			c.roundRect(X(-80), Y(10), X(-66), Y(68), 7*s, colBlack)
			c.roundRect(X(42), Y(-8), X(96), Y(86), 24*s, colBlack)
			c.roundRect(X(66), Y(10), X(80), Y(68), 7*s, colYellow)
		case "pump":
			c.roundRect(X(-46), Y(-94), X(28), Y(-78), 5*s, colBlack)
			c.roundRect(X(26), Y(-92), X(60), Y(-80), 4*s, colBlack)
			c.rect(X(-16), Y(-78), X(0), Y(-44), colBlack)
			c.roundRectStroke(X(-28), Y(-46), X(24), Y(-30), 5*s, 5*s, colGray, colBlack)
			c.roundRectStroke(X(-52), Y(-30), X(52), Y(88), 20*s, 5*s, colWhite, colBlack)
			c.roundRectStroke(X(-34), Y(-6), X(34), Y(54), 8*s, 5*s, colYellow, colBlack)
			c.line(X(-18), Y(16), X(18), Y(16), 5*s, colBlack)
			c.line(X(-18), Y(30), X(8), Y(30), 5*s, colBlack)
		default: // bottle
			c.roundRect(X(-30), Y(-94), X(30), Y(-68), 8*s, colBlack)
			c.rect(X(-22), Y(-68), X(22), Y(-56), colGray)
			c.roundRect(X(-44), Y(-58), X(44), Y(92), 20*s, colBlack)
			c.roundRect(X(-39), Y(-53), X(39), Y(87), 16*s, colWhite)
			c.rect(X(-39), Y(2), X(39), Y(42), colYellow)
			c.circle(X(0), Y(22), 9*s, colBlack)
			c.line(X(-27), Y(-30), X(-27), Y(-2), 6*s, rgba{0, 0, 0, 40})
		}
	}

	base := map[string]float64{"bottle": 2.0, "lamp": 2.0, "headphones": 1.86, "pump": 2.0}[icon]
	if base == 0 {
		base = 2.0
	}

	switch variant % 4 {
	case 0:
		c.gradientTopLeft(rgba{248, 248, 249, 255}, rgba{231, 234, 238, 255})
		c.grid(40, rgba{0, 0, 0, 12})
		c.polygon([][2]float64{{800, 0}, {800, 96}, {704, 0}}, colYellow)
		c.ellipse(400, 474, 178, 17, rgba{0, 0, 0, 18})
		drawIcon(400, 262, base)
	case 1:
		c.gradientVertical(rgba{245, 246, 248, 255}, rgba{236, 238, 241, 255})
		c.grid(40, rgba{0, 0, 0, 12})
		c.circle(400, 260, 236, rgba{0, 0, 0, 30})
		c.circle(400, 260, 233, rgba{240, 242, 245, 255})
		c.circle(400, 260, 206, colYellow)
		c.rect(42, 42, 62, 62, colBlack)
		drawIcon(400, 262, base*0.86)
	case 2:
		c.gradientTopLeft(rgba{28, 28, 28, 255}, rgba{12, 12, 12, 255})
		c.grid(40, rgba{255, 255, 255, 14})
		c.polygon([][2]float64{{800, 600}, {800, 352}, {486, 600}}, colYellow)
		c.polygon([][2]float64{{0, 0}, {96, 0}, {0, 104}}, colYellow)
		c.roundRect(268, 128, 532, 392, 36, colWhite)
		c.ellipse(400, 400, 112, 10, rgba{0, 0, 0, 34})
		drawIcon(400, 260, base*0.62)
	default:
		c.gradientTopLeft(rgba{241, 243, 245, 255}, rgba{228, 231, 235, 255})
		c.grid(40, rgba{0, 0, 0, 12})
		band := rotatedPoly([][2]float64{{-120, 150}, {920, 150}, {920, 282}, {-120, 282}}, 400, 300, -24)
		c.polygon(band, colYellow)
		c.circle(400, 262, 214, colWhite)
		c.circleStroke(400, 262, 214, 3, colWhite, rgba{0, 0, 0, 26})
		drawIcon(400, 262, base*0.88)
	}
	return c.img
}
