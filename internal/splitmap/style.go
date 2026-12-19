package splitmap

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// MapBounds is the Leaflet fitBounds viewport, [southWest, northEast] lat/lng.
var MapBounds = [2][2]float64{
	{39.610179882405795, -96.31045234346043},
	{44.07851537556797, -82.25578162931266},
}

// CorridorLabelCoords are [lat, lng].
var CorridorLabelCoords = map[string][2]float64{
	"iow": {42.048326, -90.126042},
	"bdf": {40.9, -90.4},
	"bvt": {41.232735, -87.907818},
	"eon": {41.120992, -88.302134},
	"pmm": {42.866587, -85.600864},
}

type StyledRegion struct {
	Name     string
	ID       string
	Polygons []Polygon
	Fill     string
}

type StyledLine struct {
	Points     []Point
	BorderType string
}

type LegendItem struct {
	Label string
	Color string
}

type LegendSpecialRow struct {
	Text  string
	Color string
}

type LegendSpecialItem struct {
	Key   string
	Title string
	Rows  []LegendSpecialRow
}

type LegendGroup struct {
	Title   string
	Items   []LegendItem
	Special []LegendSpecialItem
}

type MapLabel struct {
	Key   string
	At    Point
	Lines []string
}

type Owner struct {
	ID   string
	Name string
}

var UnassignedOwner = Owner{ID: "0", Name: "N/A"}

const unassignedName = "N/A"

// StyledMap is the derived rendering description of one altitude level. Both
// levels must be built from the same Styler: the PMM/KUBBS split compares a high
// sector against a low sector, as SplitMap.vue does.
type StyledMap struct {
	Level string

	Sectors   []StyledRegion
	Borders   []StyledLine
	Labels    []MapLabel
	Legend    []LegendGroup
	Neighbors []StyledRegion

	ShowPMMKubbsBorder bool
	PMMBorder          []StyledLine
}

type Styler struct {
	geojson   GeojsonResponse
	ownership Ownership
	positions Positions

	positionByCenter map[string]map[string]Position
	sectorOwner      map[string]map[string]Position
	zauColorMap      map[string]string
	zauColored       map[string]coloredFeatures
	neighborColorMap map[string]map[string]string
	neighborColored  map[string]map[string]coloredFeatures
}

// coloredFeatures pairs each feature with its computed fill.
type coloredFeatures struct {
	features []Feature
	fill     []string
}

type coloredFeature struct {
	feature Feature
	fill    string
}

func (c coloredFeatures) byName(name string) (coloredFeature, bool) {
	for i, feature := range c.features {
		if feature.Properties.Name == name {
			return coloredFeature{feature: feature, fill: c.fill[i]}, true
		}
	}

	return coloredFeature{}, false
}

func NewStyler(geojson GeojsonResponse, ownership OwnershipResponse) *Styler {
	s := &Styler{
		geojson:   geojson,
		ownership: ownership.Ownership,
		positions: ownership.Positions,
	}

	s.indexPositions()
	s.indexSectorOwners()
	s.colorZAU()
	s.colorNeighbors()

	return s
}

func (s *Styler) Build(level string) StyledMap {
	out := StyledMap{
		Level:   level,
		Sectors: regionsOf(s.zauColored[level]),
		Labels:  s.labels(level),
		Legend:  s.legend(level),
	}

	if borders, ok := s.geojson.Borders[level]; ok {
		out.Borders = lineFeatures(borders)
	}

	if pmm, ok := s.geojson.Borders["PMM"]; ok {
		out.PMMBorder = lineFeatures(pmm)
	}

	_, split := s.pmmKubbs()
	out.ShowPMMKubbsBorder = len(out.PMMBorder) > 0 && split

	for _, center := range NeighborCenters {
		out.Neighbors = append(out.Neighbors, regionsOf(s.neighborColored[center][level])...)
	}

	return out
}

func (s *Styler) indexPositions() {
	s.positionByCenter = make(map[string]map[string]Position, 5)

	for _, center := range append([]string{"zau"}, NeighborCenters...) {
		byID := make(map[string]Position)
		for _, position := range s.positions.Center(center) {
			byID[string(position.ID)] = position
		}

		s.positionByCenter[center] = byID
	}
}

func (s *Styler) indexSectorOwners() {
	s.sectorOwner = map[string]map[string]Position{LevelHigh: {}, LevelLow: {}}
	zauPositions := s.positionByCenter["zau"]

	record := func(level string, ownership map[string]string) {
		for sectorID, ownerID := range ownership {
			position, ok := zauPositions[ownerID]
			if !ok {
				continue
			}

			s.sectorOwner[level][sectorID] = position
		}
	}

	record(LevelHigh, s.ownership.ZAU.High)
	record(LevelLow, s.ownership.ZAU.Low)
}

func (s *Styler) colorZAU() {
	combined := make(map[string]string, len(s.ownership.ZAU.High)+len(s.ownership.ZAU.Low))
	maps.Copy(combined, s.ownership.ZAU.Low)
	maps.Copy(combined, s.ownership.ZAU.High)

	s.zauColorMap = AssignColors(combined, ZAUColors)
	s.zauColored = map[string]coloredFeatures{
		LevelHigh: s.colorZAUSectors(s.geojson.Sectors.High, LevelHigh),
		LevelLow:  s.colorZAUSectors(s.geojson.Sectors.Low, LevelLow),
	}
}

func (s *Styler) colorZAUSectors(raw FeatureCollection, level string) coloredFeatures {
	colored := coloredFeatures{
		features: slices.Clone(raw.Features),
		fill:     make([]string, len(raw.Features)),
	}
	ownership := s.zauOwnership(level)

	fillByName := make(map[string]string, len(colored.features))
	for i, feature := range colored.features {
		color := UnassignedColor

		if ownerID, ok := ownership[string(feature.Properties.ID)]; ok {
			if mapped := s.zauColorMap[ownerID]; mapped != "" {
				color = mapped
			}
		}

		colored.fill[i] = color
		fillByName[feature.Properties.Name] = color
	}

	blend := func(target, a, b string) {
		colorA, okA := fillByName[a]

		colorB, okB := fillByName[b]
		if !okA || !okB {
			return
		}

		if _, ok := fillByName[target]; !ok {
			return
		}

		blended := AverageColors(colorA, colorB)
		fillByName[target] = blended

		for i, feature := range colored.features {
			if feature.Properties.Name == target {
				colored.fill[i] = blended
			}
		}
	}

	if level == LevelLow {
		blend("LOW EON", "PEOTONE", "PLANO")

		return colored
	}

	blend("IOW Corridor", "IOWA CITY", "COTON")
	blend("BOILER CLIMB CORRIDOR", "BOILER", "GIPPER")
	blend("BRADFORD", "BRADFORD", "IOWA CITY")

	return colored
}

func (s *Styler) zauOwnership(level string) map[string]string {
	if level == LevelLow {
		return s.ownership.ZAU.Low
	}

	return s.ownership.ZAU.High
}

func (s *Styler) colorNeighbors() {
	s.neighborColorMap = make(map[string]map[string]string, len(NeighborCenters))
	s.neighborColored = make(map[string]map[string]coloredFeatures, len(NeighborCenters))

	palettes := map[string][]string{
		"zob": ZOBColors,
		"zmp": ZMPColors,
		"zid": ZIDColors,
		"zkc": ZKCColors,
	}

	for _, center := range NeighborCenters {
		ownership := s.ownership.Center(center)
		colorMap := AssignColors(ownership, palettes[center])
		s.neighborColorMap[center] = colorMap
		s.neighborColored[center] = map[string]coloredFeatures{}

		for _, level := range []string{LevelHigh, LevelLow} {
			s.neighborColored[center][level] = colorNeighbor(
				s.geojson.Neighbor(center).Level(level),
				ownership,
				colorMap,
			)
		}
	}
}

func colorNeighbor(
	raw FeatureCollection,
	ownership map[string]string,
	colorMap map[string]string,
) coloredFeatures {
	colored := coloredFeatures{
		features: slices.Clone(raw.Features),
		fill:     make([]string, len(raw.Features)),
	}

	for i, feature := range colored.features {
		color := UnassignedColor

		if ownerID, ok := ownership[string(feature.Properties.ID)]; ok {
			if mapped := colorMap[ownerID]; mapped != "" {
				color = mapped
			}
		}

		colored.fill[i] = color
	}

	return colored
}

func (s *Styler) owner(feature Feature) Owner {
	level := feature.Properties.Level

	position, ok := s.sectorOwner[level][string(feature.Properties.ID)]
	if !ok {
		return UnassignedOwner
	}

	return Owner{ID: string(position.ID), Name: position.Name}
}

func (s *Styler) corridorSectors(
	level string, first, second string,
) (coloredFeature, coloredFeature, Owner, Owner, bool) {
	colored := s.zauColored[level]

	featureA, okA := colored.byName(first)
	if !okA {
		return coloredFeature{}, coloredFeature{}, Owner{}, Owner{}, false
	}

	featureB, okB := colored.byName(second)
	if !okB {
		return coloredFeature{}, coloredFeature{}, Owner{}, Owner{}, false
	}

	ownerA := s.owner(featureA.feature)
	ownerB := s.owner(featureB.feature)

	if featureA.fill == featureB.fill ||
		ownerA.Name == unassignedName || ownerB.Name == unassignedName {
		return coloredFeature{}, coloredFeature{}, Owner{}, Owner{}, false
	}

	return featureA, featureB, ownerA, ownerB, true
}

type corridor struct {
	key    string
	title  string
	level  string
	first  string
	second string

	rows       func(a, b Owner, colorA, colorB string) []LegendSpecialRow
	labelLines func(rows []LegendSpecialRow) []string
}

var highCorridors = []corridor{
	{
		key:    "iow",
		title:  "IOW Corridor",
		level:  LevelHigh,
		first:  "COTON",
		second: "IOWA CITY",
		rows: func(a, b Owner, colorA, colorB string) []LegendSpecialRow {
			return []LegendSpecialRow{
				{Text: fmt.Sprintf("%s %s FL240 - FL329", b.Name, b.ID), Color: colorB},
				{Text: fmt.Sprintf("%s %s FL330+", a.Name, a.ID), Color: colorA},
			}
		},
		labelLines: allRowTexts,
	},
	{
		key:    "bdf",
		title:  "BDF Split",
		level:  LevelHigh,
		first:  "BRADFORD",
		second: "IOWA CITY",
		rows: func(a, b Owner, colorA, colorB string) []LegendSpecialRow {
			return []LegendSpecialRow{
				{Text: fmt.Sprintf("%s %s FL240 - FL330", a.Name, a.ID), Color: colorA},
				{Text: fmt.Sprintf("%s %s FL340+", b.Name, b.ID), Color: colorB},
			}
		},
		labelLines: allRowTexts,
	},
	{
		key:    "bvt",
		title:  "BVT Corridor",
		level:  LevelHigh,
		first:  "BOILER",
		second: "GIPPER",
		rows: func(a, _ Owner, colorA, _ string) []LegendSpecialRow {
			return []LegendSpecialRow{
				{Text: fmt.Sprintf("%s %s", a.Name, a.ID), Color: colorA},
				{Text: "FL240 - FL290"},
			}
		},
		labelLines: allRowTexts,
	},
}

var lowCorridors = []corridor{
	{
		key:    "eon",
		title:  "EON Low",
		level:  LevelLow,
		first:  "PEOTONE",
		second: "PLANO",
		rows: func(a, b Owner, colorA, colorB string) []LegendSpecialRow {
			return []LegendSpecialRow{
				{Text: fmt.Sprintf("%s %s 110 - FL230", a.Name, a.ID), Color: colorA},
				{Text: fmt.Sprintf("%s %s SFC - 100", b.Name, b.ID), Color: colorB},
			}
		},
		labelLines: allRowTexts,
	},
}

func allRowTexts(rows []LegendSpecialRow) []string {
	lines := make([]string, 0, len(rows))
	for _, row := range rows {
		lines = append(lines, row.Text)
	}

	return lines
}

// The map label repeats only one side of the split: high shows the PMM owner
// and altitude, low the KUBBS owner and altitude.
func pmmKubbsRows(ownerPMM, ownerKUBBS Owner, colorPMM, colorKUBBS string) []LegendSpecialRow {
	return []LegendSpecialRow{
		{Text: fmt.Sprintf("%s %s FL200+", ownerPMM.Name, ownerPMM.ID), Color: colorPMM},
		{Text: fmt.Sprintf("%s %s", ownerKUBBS.Name, ownerKUBBS.ID), Color: colorKUBBS},
		{Text: "SFC - FL190"},
	}
}

type pmmKubbsSplit struct {
	pmm        Owner
	kubbs      Owner
	colorPMM   string
	colorKubbs string
}

func (s *Styler) pmmKubbs() (pmmKubbsSplit, bool) {
	pullman, found := s.zauColored[LevelHigh].byName("PULLMAN")
	if !found {
		return pmmKubbsSplit{}, false
	}

	kubbs, found := s.zauColored[LevelLow].byName("KUBBS")
	if !found {
		return pmmKubbsSplit{}, false
	}

	ownerPMM := s.owner(pullman.feature)

	ownerKubbs := s.owner(kubbs.feature)
	if pullman.fill == kubbs.fill ||
		ownerPMM.Name == unassignedName || ownerKubbs.Name == unassignedName {
		return pmmKubbsSplit{}, false
	}

	return pmmKubbsSplit{
		pmm:        ownerPMM,
		kubbs:      ownerKubbs,
		colorPMM:   pullman.fill,
		colorKubbs: kubbs.fill,
	}, true
}

func regionsOf(colored coloredFeatures) []StyledRegion {
	regions := make([]StyledRegion, 0, len(colored.features))
	for i, feature := range colored.features {
		regions = append(regions, StyledRegion{
			Name:     feature.Properties.Name,
			ID:       string(feature.Properties.ID),
			Polygons: feature.Geometry.Polygons,
			Fill:     colored.fill[i],
		})
	}

	return regions
}

func lineFeatures(fc FeatureCollection) []StyledLine {
	lines := make([]StyledLine, 0, len(fc.Features))
	for _, feature := range fc.Features {
		lines = append(lines, StyledLine{
			Points:     feature.Geometry.Line,
			BorderType: feature.Properties.BorderType,
		})
	}

	return lines
}

func (s *Styler) legend(level string) []LegendGroup {
	groups := make([]LegendGroup, 0, len(NeighborCenters)+1)

	zau := s.legendGroup("zau", s.zauOwnership(level), s.zauColorMap,
		s.geojson.Sectors.Level(level).Features)
	if len(zau.Items) > 0 {
		zau.Special = s.specialLegend(level)
		groups = append(groups, zau)
	}

	for _, center := range NeighborCenters {
		group := s.legendGroup(center, s.ownership.Center(center), s.neighborColorMap[center],
			s.geojson.Neighbor(center).Level(level).Features)
		if len(group.Items) > 0 {
			groups = append(groups, group)
		}
	}

	return groups
}

func (s *Styler) legendGroup(
	center string,
	ownership map[string]string,
	colorMap map[string]string,
	features []Feature,
) LegendGroup {
	present := make(map[string]struct{}, len(features))
	for _, feature := range features {
		present[string(feature.Properties.ID)] = struct{}{}
	}

	active := make([]string, 0)

	seen := make(map[string]struct{})

	for sectorID, ownerID := range ownership {
		if _, ok := present[sectorID]; !ok {
			continue
		}

		if _, ok := seen[ownerID]; ok {
			continue
		}

		seen[ownerID] = struct{}{}
		active = append(active, ownerID)
	}

	sortIDs(active)

	prefix := CenterPrefixes[center]
	positionByID := s.positionByCenter[center]

	items := make([]LegendItem, 0, len(active))
	for _, positionID := range active {
		color := colorMap[positionID]
		if color == "" {
			color = UnassignedColor
		}

		items = append(items, LegendItem{
			Label: fmt.Sprintf("%s_%s_CTR - %s", prefix, positionID, positionByID[positionID].Frequency),
			Color: color,
		})
	}

	return LegendGroup{Title: strings.ToUpper(center), Items: items}
}

func (s *Styler) specialLegend(level string) []LegendSpecialItem {
	items := make([]LegendSpecialItem, 0, 4)

	for _, spec := range corridorsFor(level) {
		featureA, featureB, ownerA, ownerB, ok := s.corridorSectors(
			spec.level, spec.first, spec.second)
		if !ok {
			continue
		}

		items = append(items, LegendSpecialItem{
			Key:   spec.key,
			Title: spec.title,
			Rows:  spec.rows(ownerA, ownerB, featureA.fill, featureB.fill),
		})
	}

	if split, found := s.pmmKubbs(); found {
		items = append(items, LegendSpecialItem{
			Key:   "pmm",
			Title: "PMM / KUBBS",
			Rows:  pmmKubbsRows(split.pmm, split.kubbs, split.colorPMM, split.colorKubbs),
		})
	}

	return items
}

func corridorsFor(level string) []corridor {
	if level == LevelLow {
		return lowCorridors
	}

	return highCorridors
}

func (s *Styler) labels(level string) []MapLabel {
	labels := make([]MapLabel, 0, 4)

	push := func(key string, lines []string) {
		coords, ok := CorridorLabelCoords[key]
		if !ok || len(lines) == 0 {
			return
		}

		labels = append(labels, MapLabel{
			Key:   key,
			At:    Point{Lon: coords[1], Lat: coords[0]},
			Lines: lines,
		})
	}

	for _, spec := range corridorsFor(level) {
		featureA, featureB, ownerA, ownerB, ok := s.corridorSectors(
			spec.level, spec.first, spec.second)
		if !ok {
			continue
		}

		rows := spec.rows(ownerA, ownerB, featureA.fill, featureB.fill)
		push(spec.key, spec.labelLines(rows))
	}

	if split, ok := s.pmmKubbs(); ok {
		rows := pmmKubbsRows(split.pmm, split.kubbs, split.colorPMM, split.colorKubbs)
		if level == LevelLow {
			push("pmm", []string{rows[1].Text, rows[2].Text})
		} else {
			push("pmm", []string{rows[0].Text})
		}
	}

	return labels
}

func sortIDs(ids []string) {
	slices.SortFunc(ids, func(left, right string) int {
		leftValue, leftErr := strconv.Atoi(left)
		rightValue, rightErr := strconv.Atoi(right)

		if leftErr == nil && rightErr == nil {
			switch {
			case leftValue < rightValue:
				return -1
			case leftValue > rightValue:
				return 1
			default:
				return 0
			}
		}

		return strings.Compare(left, right)
	})
}
