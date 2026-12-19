// Package splitmap renders the ZAU high/low altitude sector split as images.
//
// The styling logic is a port of ui/src/components/split/SplitMap.vue so the
// generated maps match the web UI: same palettes, same corridor color blends,
// same legend grouping and the same special corridor labels.
package splitmap

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// Identifier is a sector id that the API emits either as a JSON string or as a
// JSON number depending on the endpoint. It always normalizes to a string
// without surrounding quotes.
type Identifier string

func (id *Identifier) UnmarshalJSON(data []byte) error {
	data = bytes.TrimSpace(data)
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		*id = ""

		return nil
	}

	if data[0] == '"' {
		var s string

		err := json.Unmarshal(data, &s)
		if err != nil {
			return fmt.Errorf("decode identifier: %w", err)
		}

		*id = Identifier(s)

		return nil
	}

	var number json.Number

	err := json.Unmarshal(data, &number)
	if err != nil {
		return fmt.Errorf("decode identifier: %w", err)
	}

	*id = Identifier(number.String())

	return nil
}

// Point is a WGS84 coordinate. GeoJSON uses lon/lat order, while label anchors
// from the API use lat/lng order; both are converted at parse time.
type Point struct {
	Lon float64
	Lat float64
}

// Polygon is a list of rings; ring 0 is the outer ring, any further rings are
// holes.
type Polygon [][]Point

// Geometry is a decoded GeoJSON geometry. Only the geometry types the split
// endpoints actually emit are supported.
type Geometry struct {
	Type     string
	Polygons []Polygon
	Line     []Point
}

// UnmarshalJSON decodes a GeoJSON geometry object.
func (g *Geometry) UnmarshalJSON(data []byte) error {
	var raw struct {
		Type        string          `json:"type"`
		Coordinates json.RawMessage `json:"coordinates"`
	}

	err := json.Unmarshal(data, &raw)
	if err != nil {
		return fmt.Errorf("decode geometry: %w", err)
	}

	g.Type = raw.Type

	switch raw.Type {
	// Only the geometry types the split endpoints emit are decoded.
	case "Polygon":
		var rings [][][]float64

		err := json.Unmarshal(raw.Coordinates, &rings)
		if err != nil {
			return fmt.Errorf("decode polygon: %w", err)
		}

		g.Polygons = []Polygon{ringsToPolygon(rings)}
	case "MultiPolygon":
		var polys [][][][]float64

		err := json.Unmarshal(raw.Coordinates, &polys)
		if err != nil {
			return fmt.Errorf("decode multipolygon: %w", err)
		}

		g.Polygons = make([]Polygon, 0, len(polys))
		for _, rings := range polys {
			g.Polygons = append(g.Polygons, ringsToPolygon(rings))
		}
	case "LineString":
		coords, err := coordsToPoints(raw.Coordinates)
		if err != nil {
			return err
		}

		g.Line = coords
	}

	return nil
}

func ringsToPolygon(rings [][][]float64) Polygon {
	out := make(Polygon, 0, len(rings))
	for _, ring := range rings {
		points := make([]Point, 0, len(ring))
		for _, c := range ring {
			if len(c) < 2 {
				continue
			}

			points = append(points, Point{Lon: c[0], Lat: c[1]})
		}

		out = append(out, points)
	}

	return out
}

func coordsToPoints(data json.RawMessage) ([]Point, error) {
	var coords [][]float64

	err := json.Unmarshal(data, &coords)
	if err != nil {
		return nil, fmt.Errorf("decode linestring: %w", err)
	}

	points := make([]Point, 0, len(coords))
	for _, coord := range coords {
		if len(coord) < 2 {
			continue
		}

		points = append(points, Point{Lon: coord[0], Lat: coord[1]})
	}

	return points, nil
}

// Properties are the feature properties the split endpoints attach to sectors
// and borders. Sector ids and border types live on different endpoints, so
// unused fields stay zero.
type Properties struct {
	ID          Identifier `json:"id"`
	Name        string     `json:"name"`
	Area        string     `json:"area"`
	Special     bool       `json:"special"`
	Level       string     `json:"level"`
	BorderType  string     `json:"borderType"`
	LabelAnchor []float64  `json:"labelAnchor"`
}

// Anchor returns the label anchor as a Point, or false when the feature has no
// anchor. The API encodes anchors as [lat, lng].
func (p Properties) Anchor() (Point, bool) {
	if len(p.LabelAnchor) < 2 {
		return Point{}, false
	}

	return Point{Lon: p.LabelAnchor[1], Lat: p.LabelAnchor[0]}, true
}

// Feature is a GeoJSON feature.
type Feature struct {
	Type       string     `json:"type"`
	Properties Properties `json:"properties"`
	Geometry   Geometry   `json:"geometry"`
}

// FeatureCollection is a GeoJSON feature collection.
type FeatureCollection struct {
	Type     string    `json:"type"`
	Features []Feature `json:"features"`
}

// ByName returns the first feature with the given name.
func (fc FeatureCollection) ByName(name string) (*Feature, bool) {
	for i := range fc.Features {
		if fc.Features[i].Properties.Name == name {
			return &fc.Features[i], true
		}
	}

	return nil, false
}

// LevelCollections is a high/low pair of feature collections.
type LevelCollections struct {
	High FeatureCollection `json:"high"`
	Low  FeatureCollection `json:"low"`
}

// Level returns the collection for a level name ("high" or "low").
func (lc LevelCollections) Level(level string) FeatureCollection {
	if level == LevelLow {
		return lc.Low
	}

	return lc.High
}

// GeojsonResponse is the payload of GET /split/geojson.
type GeojsonResponse struct {
	Borders map[string]FeatureCollection `json:"borders"`
	Sectors LevelCollections             `json:"sectors"`
	ZOB     LevelCollections             `json:"zob"`
	ZMP     LevelCollections             `json:"zmp"`
	ZID     LevelCollections             `json:"zid"`
	ZKC     LevelCollections             `json:"zkc"`
}

// OwnershipLevels is the sector-id to position-id map for one altitude level.
type OwnershipLevels struct {
	High map[string]string `json:"high"`
	Low  map[string]string `json:"low"`
}

// Ownership maps every facility's sector ids to the owning position id.
type Ownership struct {
	ZAU OwnershipLevels   `json:"zau"`
	ZMP map[string]string `json:"zmp"`
	ZOB map[string]string `json:"zob"`
	ZID map[string]string `json:"zid"`
	ZKC map[string]string `json:"zkc"`
}

// Center returns the ownership map for a neighbor center, or nil when the
// center has no active split.
func (o Ownership) Center(center string) map[string]string {
	switch center {
	case "zmp":
		return o.ZMP
	case "zob":
		return o.ZOB
	case "zid":
		return o.ZID
	case "zkc":
		return o.ZKC
	}

	return nil
}

// Position is a controllable position (sector) with its callsign id, name and
// radio frequency.
type Position struct {
	ID        Identifier `json:"id"`
	Name      string     `json:"name"`
	Frequency string     `json:"frequency"`
}

// Neighbor returns the sector collections for a neighbor center, or an empty
// collection pair when the center is unknown.
func (g GeojsonResponse) Neighbor(center string) LevelCollections {
	switch center {
	case "zmp":
		return g.ZMP
	case "zob":
		return g.ZOB
	case "zid":
		return g.ZID
	case "zkc":
		return g.ZKC
	}

	return LevelCollections{}
}

// Positions lists the controllable positions per facility.
type Positions struct {
	ZAU []Position `json:"zau"`
	ZMP []Position `json:"zmp"`
	ZOB []Position `json:"zob"`
	ZID []Position `json:"zid"`
	ZKC []Position `json:"zkc"`
}

// Center returns the positions for a center.
func (p Positions) Center(center string) []Position {
	switch center {
	case "zau":
		return p.ZAU
	case "zmp":
		return p.ZMP
	case "zob":
		return p.ZOB
	case "zid":
		return p.ZID
	case "zkc":
		return p.ZKC
	}

	return nil
}

// OwnershipResponse is the payload of GET /split/ownership.
type OwnershipResponse struct {
	Positions Positions `json:"positions"`
	Ownership Ownership `json:"ownership"`
}

// ParseGeojson decodes a GET /split/geojson response body.
func ParseGeojson(data []byte) (GeojsonResponse, error) {
	var resp GeojsonResponse

	err := json.Unmarshal(data, &resp)
	if err != nil {
		return GeojsonResponse{}, fmt.Errorf("parse geojson: %w", err)
	}

	return resp, nil
}

// ParseOwnership decodes a GET /split/ownership response body.
func ParseOwnership(data []byte) (OwnershipResponse, error) {
	var resp OwnershipResponse

	err := json.Unmarshal(data, &resp)
	if err != nil {
		return OwnershipResponse{}, fmt.Errorf("parse ownership: %w", err)
	}

	return resp, nil
}
