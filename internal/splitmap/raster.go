package splitmap

import (
	"image"
	"image/color"
	"image/draw"
	"math"

	"golang.org/x/image/vector"
)

// pen fills thick lines as quads; x/image/vector only fills paths, it cannot
// stroke them.
type pen struct {
	img  *image.RGBA
	path *vector.Rasterizer
}

func (p pen) begin() {
	p.path.Reset(p.img.Bounds().Dx(), p.img.Bounds().Dy())
}

func (p pen) polyline(points [][2]float64, weight float64, stroke color.RGBA) {
	if len(points) < 2 {
		return
	}

	half := math.Max(weight/2, 0.5)

	for i := 0; i+1 < len(points); i++ {
		p.segment(points[i], points[i+1], half, stroke)
	}

	if weight > 1 {
		for i := 1; i+1 < len(points); i++ {
			p.disc(points[i], half, stroke)
		}
	}
}

func (p pen) segment(from, target [2]float64, half float64, stroke color.RGBA) {
	deltaX := target[0] - from[0]

	deltaY := target[1] - from[1]
	length := math.Hypot(deltaX, deltaY)

	if length < 1e-9 {
		return
	}

	normalX := -deltaY / length * half

	normalY := deltaX / length * half

	quad := [8]float32{
		float32(from[0] + normalX), float32(from[1] + normalY),
		float32(target[0] + normalX), float32(target[1] + normalY),
		float32(target[0] - normalX), float32(target[1] - normalY),
		float32(from[0] - normalX), float32(from[1] - normalY),
	}

	p.fillQuad(quad, stroke)
}

func (p pen) disc(center [2]float64, radius float64, stroke color.RGBA) {
	if radius <= 0 {
		return
	}

	const segments = 12

	p.begin()

	for i := 0; i <= segments; i++ {
		angle := 2 * math.Pi * float64(i) / segments
		pixelX := center[0] + radius*math.Cos(angle)

		pixelY := center[1] + radius*math.Sin(angle)
		if i == 0 {
			p.path.MoveTo(float32(pixelX), float32(pixelY))

			continue
		}

		p.path.LineTo(float32(pixelX), float32(pixelY))
	}

	p.path.ClosePath()
	p.path.Draw(p.img, p.img.Bounds(), image.NewUniform(stroke), image.Point{})
}

func (p pen) fillQuad(quad [8]float32, stroke color.RGBA) {
	p.begin()

	p.path.MoveTo(quad[0], quad[1])
	p.path.LineTo(quad[2], quad[3])
	p.path.LineTo(quad[4], quad[5])
	p.path.LineTo(quad[6], quad[7])
	p.path.ClosePath()

	p.path.Draw(p.img, p.img.Bounds(), image.NewUniform(stroke), image.Point{})
}

func (p pen) rect(rect image.Rectangle, stroke color.RGBA) {
	uniform := image.NewUniform(stroke)

	draw.Draw(p.img, image.Rect(rect.Min.X, rect.Min.Y, rect.Max.X, rect.Min.Y+1),
		uniform, image.Point{}, draw.Over)
	draw.Draw(p.img, image.Rect(rect.Min.X, rect.Max.Y-1, rect.Max.X, rect.Max.Y),
		uniform, image.Point{}, draw.Over)
	draw.Draw(p.img, image.Rect(rect.Min.X, rect.Min.Y, rect.Min.X+1, rect.Max.Y),
		uniform, image.Point{}, draw.Over)
	draw.Draw(p.img, image.Rect(rect.Max.X-1, rect.Min.Y, rect.Max.X, rect.Max.Y),
		uniform, image.Point{}, draw.Over)
}
