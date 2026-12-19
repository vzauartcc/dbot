package splitmap

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
)

// MapBounds is the Leaflet fitBounds viewport used by the web map, in
// [southWest, northEast] lat/lng order.
var MapBounds = [2][2]float64{
	{39.610179882405795, -96.31045234346043},
	{44.07851537556797, -82.25578162931266},
}

// CorridorLabelCoords are the fixed map positions of the co-owned corridor
// labels, as [lat, lng].
var CorridorLabelCoords = map[string][2]float64{
	"iow": {42.182026, -90.919368},
	"bdf": {40.9, -90.4},
	"bvt": {41.375229, -88.163288},
	"eon": {41.120992, -88.302134},
	"pmm": {42.77505, -86.045098},
}

// StyledRegion is a polygon ready to be drawn with its computed fill color.
type StyledRegion struct {
	Name     string
	ID       string
	Polygons []Polygon
	Fill     string
}

// StyledLine is a border line ready to be drawn. BorderType selects the stroke
// style the same way the web UI does: "ZAU", "Neighbor" or "InteriorBoundary".
type StyledLine struct {
	Points     []Point
	BorderType string
}

// LegendItem is one legend row: a colored swatch and its callsign label.
type LegendItem struct {
	Label string
	Color string
}

// LegendSpecialRow is one row of a co-owned corridor legend section. Color is
// empty for rows that only carry text, such as an altitude band.
type LegendSpecialRow struct {
	Text  string
	Color string
}

// LegendSpecialItem is a corridor legend section with its rows.
type LegendSpecialItem struct {
	Key   string
	Title string
	Rows  []LegendSpecialRow
}

// LegendGroup is a legend section for one facility.
type LegendGroup struct {
	Title   string
	Items   []LegendItem
	Special []LegendSpecialItem
}

// MapLabel is a text label drawn directly on the map at a fixed coordinate.
type MapLabel struct {
	Key   string
	At    Point
	Lines []string
}

// Owner is the controlling position of a sector.
type Owner struct {
	ID   string
	Name string
}

// UnassignedOwner is the owner reported for sectors nobody controls.
var UnassignedOwner = Owner{ID: "0", Name: "N/A"}

const unassignedName = "N/A"

// StyledMap is the fully derived rendering description of one altitude level.
type StyledMap struct {
	Level string

	Sectors   []StyledRegion
	Borders   []StyledLine
	Labels    []MapLabel
	Legend    []LegendGroup
	Neighbors []StyledRegion

	// ShowPMMKubbsBorder reports whether the PMM/KUBBS split border is drawn.
	ShowPMMKubbsBorder bool
	PMMBorder          []StyledLine
}

// Styler derives map styling from the split API payloads. It mirrors the
// computed properties of SplitMap.vue, including the UI's habit of reading the
// other altitude level when deciding corridor ownership (the PMM/KUBBS split
// compares a high sector against a low sector), so both levels must be built
// from the same Styler.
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

// coloredFeatures pairs each feature of a collection with its computed fill.
type coloredFeatures struct {
	features []Feature
	fill     []string
}

// coloredFeature is one feature with its computed fill color.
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

// NewStyler builds a Styler from the two split API responses.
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

// Build derives the styling for one altitude level.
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

// indexPositions maps position ids to positions for every facility.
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

// indexSectorOwners inverts the ZAU ownership maps into sector id to owning
// position, per altitude level. Ownership assigned to an unknown position is
// ignored, matching the UI.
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

// colorZAU computes the sector fill colors for both levels. The color map is
// built from both levels together so a position keeps its color in the high
// and low images.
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

	// Corridor sectors inherit the blend of their two parent sectors' colors.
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

// owner returns the controlling position of a ZAU sector feature.
func (s *Styler) owner(feature Feature) Owner {
	level := feature.Properties.Level

	position, ok := s.sectorOwner[level][string(feature.Properties.ID)]
	if !ok {
		return UnassignedOwner
	}

	return Owner{ID: string(position.ID), Name: position.Name}
}

// corridorSectors returns both sectors of a co-owned corridor together with
// their owners and colors, reporting false when the corridor is not split:
// a sector is missing, a sector is unowned, or both sectors have the same
// color.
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

// corridor is a co-owned corridor the UI labels on the map and in the legend.
type corridor struct {
	key    string
	title  string
	level  string
	first  string
	second string

	// rows builds the legend rows from the two owners.
	rows func(a, b Owner, colorA, colorB string) []LegendSpecialRow
	// labelLines selects which legend row texts are repeated on the map.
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

// pmmsKubbsRows builds the PMM/KUBBS legend rows. The map label only repeats
// one side of the split: the high image shows the PMM owner and altitude, the
// low image the KUBBS owner and altitude.
func pmmKubbsRows(ownerPMM, ownerKUBBS Owner, colorPMM, colorKUBBS string) []LegendSpecialRow {
	return []LegendSpecialRow{
		{Text: fmt.Sprintf("%s %s FL200+", ownerPMM.Name, ownerPMM.ID), Color: colorPMM},
		{Text: fmt.Sprintf("%s %s", ownerKUBBS.Name, ownerKUBBS.ID), Color: colorKUBBS},
		{Text: "SFC - FL190"},
	}
}

// pmmKubbsSplit describes the PMM/KUBBS split corridor: the high PULLMAN
// sector and the low KUBBS sector. It reports false unless both sectors exist,
// both are owned, and their owners differ, matching the UI.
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

// legend builds the legend sections for a level, in the same order and with
// the same labels the web UI shows.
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

// specialLegend lists the co-owned corridor sections the UI shows under the
// ZAU legend group.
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

// labels lists the corridor text labels drawn directly on the map.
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
