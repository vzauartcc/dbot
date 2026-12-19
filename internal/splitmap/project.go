package splitmap

import "math"

// Projection converts WGS84 coordinates to canvas pixels the way Leaflet does:
// Web Mercator (EPSG:3857) fitted to the viewport bounds.
type Projection struct {
	// offsetX/offsetY place the fitted viewport on the canvas; scale is pixels
	// per mercator unit, shared by both axes so the map is not distorted.
	offsetX, offsetY float64
	scale            float64
	// maxY flips mercator's northward y axis to the canvas' southward y axis.
	maxY float64
}

// NewProjection builds a projection that fits MapBounds into a width x height
// canvas, leaving the given insets [top, right, bottom, left] in pixels.
func NewProjection(width, height float64, insets [4]float64) Projection {
	southWestX, southWestY := mercator(MapBounds[0][1], MapBounds[0][0])
	northEastX, northEastY := mercator(MapBounds[1][1], MapBounds[1][0])

	left := insets[3]
	right := width - insets[1]
	top := insets[0]
	bottom := height - insets[2]

	boundsWidth := northEastX - southWestX
	// Mercator y grows north, so the north edge has the larger value.
	boundsHeight := northEastY - southWestY

	scale := math.Min((right-left)/boundsWidth, (bottom-top)/boundsHeight)

	// Center the fitted bounds inside the available area.
	offsetX := left + ((right-left)-boundsWidth*scale)/2 - southWestX*scale
	offsetY := top + ((bottom-top)-boundsHeight*scale)/2

	return Projection{
		offsetX: offsetX,
		offsetY: offsetY,
		scale:   scale,
		maxY:    northEastY,
	}
}

// Pixel converts a WGS84 point to canvas pixel coordinates. The returned y
// grows downward, as image rows do.
func (p Projection) Pixel(point Point) (float64, float64) {
	x, y := mercator(point.Lon, point.Lat)

	return p.offsetX + x*p.scale, p.offsetY + (p.maxY-y)*p.scale
}

func mercator(lon, lat float64) (float64, float64) {
	// Clamp to the Web Mercator latitude limits to keep the math finite.
	const maxLat = 85.0511287798
	if lat > maxLat {
		lat = maxLat
	} else if lat < -maxLat {
		lat = -maxLat
	}

	rad := lat * math.Pi / 180

	return lon * math.Pi / 180, math.Log(math.Tan(math.Pi/4 + rad/2))
}
