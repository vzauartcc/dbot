package splitmap

import (
	"image"
	"image/color"
	"image/draw"
	"math"

	"golang.org/x/image/vector"
)

// stroke rasterizes thick lines as filled quads. The x/image/vector rasterizer
// only fills paths with the non-zero winding rule, so outlines cannot be drawn
// with a pen: instead every segment becomes a quad (a rectangle for the common
// two point case) that is filled.
type pen struct {
	img *image.RGBA
}

// strokePolyline draws a connected series of segments.
func (p pen) polyline(points [][2]float64, weight float64, c color.RGBA) {
	if len(points) < 2 {
		return
	}

	half := math.Max(weight/2, 0.5)

	for i := 0; i+1 < len(points); i++ {
		p.segment(points[i], points[i+1], half, c)
	}

	// Round off the joints so sharp turns do not show as notches.
	if weight > 1 {
		for i := 1; i+1 < len(points); i++ {
			p.disc(points[i], half, c)
		}
	}
}

// segment draws a single stroke segment between two pixel points.
func (p pen) segment(a, b [2]float64, half float64, c color.RGBA) {
	dx := b[0] - a[0]
	dy := b[1] - a[1]
	length := math.Hypot(dx, dy)

	if length < 1e-9 {
		return
	}

	nx := -dy / length * half
	ny := dx / length * half

	quad := [8]float32{
		float32(a[0] + nx), float32(a[1] + ny),
		float32(b[0] + nx), float32(b[1] + ny),
		float32(b[0] - nx), float32(b[1] - ny),
		float32(a[0] - nx), float32(a[1] - ny),
	}

	p.fillQuad(quad, c)
}

// disc fills a small circle, used for polyline joints.
func (p pen) disc(center [2]float64, radius float64, c color.RGBA) {
	if radius <= 0 {
		return
	}

	bounds := p.img.Bounds()
	path := vector.NewRasterizer(bounds.Dx(), bounds.Dy())

	const segments = 12

	for i := 0; i <= segments; i++ {
		angle := 2 * math.Pi * float64(i) / segments
		x := center[0] + radius*math.Cos(angle)
		y := center[1] + radius*math.Sin(angle)

		if i == 0 {
			path.MoveTo(float32(x), float32(y))

			continue
		}

		path.LineTo(float32(x), float32(y))
	}

	path.ClosePath()
	path.Draw(p.img, bounds, image.NewUniform(c), image.Point{})
}

// fillQuad fills a convex polygon described by interleaved x/y pairs.
func (p pen) fillQuad(quad [8]float32, c color.RGBA) {
	bounds := p.img.Bounds()
	path := vector.NewRasterizer(bounds.Dx(), bounds.Dy())

	path.MoveTo(quad[0], quad[1])
	path.LineTo(quad[2], quad[3])
	path.LineTo(quad[4], quad[5])
	path.LineTo(quad[6], quad[7])
	path.ClosePath()

	path.Draw(p.img, bounds, image.NewUniform(c), image.Point{})
}

// cross is a tiny plus shaped mark used to stroke a rectangle outline.
func (p pen) rect(rect image.Rectangle, c color.RGBA) {
	draw.Draw(p.img, image.Rect(rect.Min.X, rect.Min.Y, rect.Max.X, rect.Min.Y+1),
		image.NewUniform(c), image.Point{}, draw.Over)
	draw.Draw(p.img, image.Rect(rect.Min.X, rect.Max.Y-1, rect.Max.X, rect.Max.Y),
		image.NewUniform(c), image.Point{}, draw.Over)
	draw.Draw(p.img, image.Rect(rect.Min.X, rect.Min.Y, rect.Min.X+1, rect.Max.Y),
		image.NewUniform(c), image.Point{}, draw.Over)
	draw.Draw(p.img, image.Rect(rect.Max.X-1, rect.Min.Y, rect.Max.X, rect.Max.Y),
		image.NewUniform(c), image.Point{}, draw.Over)
}
