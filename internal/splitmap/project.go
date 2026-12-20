package splitmap

import "math"

type Projection struct {
	// maxY flips mercator's northward y axis to the canvas' southward y axis.
	offsetX, offsetY float64
	scale            float64
	maxY             float64
}

func NewProjection(width, height float64, insets [4]float64) Projection {
	southWestX, southWestY := mercator(MapBounds[0][1], MapBounds[0][0])
	northEastX, northEastY := mercator(MapBounds[1][1], MapBounds[1][0])

	left := insets[3]
	right := width - insets[1]
	top := insets[0]
	bottom := height - insets[2]

	boundsWidth := northEastX - southWestX
	boundsHeight := northEastY - southWestY

	scale := math.Min((right-left)/boundsWidth, (bottom-top)/boundsHeight)

	offsetX := left + ((right-left)-boundsWidth*scale)/2 - southWestX*scale
	offsetY := top + ((bottom-top)-boundsHeight*scale)/2

	return Projection{
		offsetX: offsetX,
		offsetY: offsetY,
		scale:   scale,
		maxY:    northEastY,
	}
}

func (p Projection) Pixel(point Point) (float64, float64) {
	x, y := mercator(point.Lon, point.Lat)

	return p.offsetX + x*p.scale, p.offsetY + (p.maxY-y)*p.scale
}

func mercator(lon, lat float64) (float64, float64) {
	const maxLat = 85.0511287798
	if lat > maxLat {
		lat = maxLat
	} else if lat < -maxLat {
		lat = -maxLat
	}

	rad := lat * math.Pi / 180

	return lon * math.Pi / 180, math.Log(math.Tan(math.Pi/4 + rad/2))
}
