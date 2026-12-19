package splitmap

import (
	"bytes"
	"encoding/json"
	"fmt"
)

// Identifier accepts an id encoded as a JSON string or as a JSON number: the
// split endpoints disagree, sectors use numbers and borders strings.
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

type Point struct {
	Lon float64
	Lat float64
}

type Polygon [][]Point

type Geometry struct {
	Type     string
	Polygons []Polygon
	Line     []Point
}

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

type Properties struct {
	ID          Identifier `json:"id"`
	Name        string     `json:"name"`
	Area        string     `json:"area"`
	Special     bool       `json:"special"`
	Level       string     `json:"level"`
	BorderType  string     `json:"borderType"`
	LabelAnchor []float64  `json:"labelAnchor"`
}

type Feature struct {
	Type       string     `json:"type"`
	Properties Properties `json:"properties"`
	Geometry   Geometry   `json:"geometry"`
}

type FeatureCollection struct {
	Type     string    `json:"type"`
	Features []Feature `json:"features"`
}

func (fc FeatureCollection) ByName(name string) (*Feature, bool) {
	for i := range fc.Features {
		if fc.Features[i].Properties.Name == name {
			return &fc.Features[i], true
		}
	}

	return nil, false
}

type LevelCollections struct {
	High FeatureCollection `json:"high"`
	Low  FeatureCollection `json:"low"`
}

func (lc LevelCollections) Level(level string) FeatureCollection {
	if level == LevelLow {
		return lc.Low
	}

	return lc.High
}

type GeojsonResponse struct {
	Borders map[string]FeatureCollection `json:"borders"`
	Sectors LevelCollections             `json:"sectors"`
	ZOB     LevelCollections             `json:"zob"`
	ZMP     LevelCollections             `json:"zmp"`
	ZID     LevelCollections             `json:"zid"`
	ZKC     LevelCollections             `json:"zkc"`
}

type OwnershipLevels struct {
	High map[string]string `json:"high"`
	Low  map[string]string `json:"low"`
}

type Ownership struct {
	ZAU OwnershipLevels   `json:"zau"`
	ZMP map[string]string `json:"zmp"`
	ZOB map[string]string `json:"zob"`
	ZID map[string]string `json:"zid"`
	ZKC map[string]string `json:"zkc"`
}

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

type Position struct {
	ID        Identifier `json:"id"`
	Name      string     `json:"name"`
	Frequency string     `json:"frequency"`
}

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

type Positions struct {
	ZAU []Position `json:"zau"`
	ZMP []Position `json:"zmp"`
	ZOB []Position `json:"zob"`
	ZID []Position `json:"zid"`
	ZKC []Position `json:"zkc"`
}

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

type OwnershipResponse struct {
	Positions Positions `json:"positions"`
	Ownership Ownership `json:"ownership"`
}

func ParseGeojson(data []byte) (GeojsonResponse, error) {
	var resp GeojsonResponse

	err := json.Unmarshal(data, &resp)
	if err != nil {
		return GeojsonResponse{}, fmt.Errorf("parse geojson: %w", err)
	}

	return resp, nil
}

func ParseOwnership(data []byte) (OwnershipResponse, error) {
	var resp OwnershipResponse

	err := json.Unmarshal(data, &resp)
	if err != nil {
		return OwnershipResponse{}, fmt.Errorf("parse ownership: %w", err)
	}

	return resp, nil
}
