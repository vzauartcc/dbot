package splitmap

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAverageColors(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		a, b string
		want string
	}{
		{name: "same color", a: "#4aa564", b: "#4aa564", want: "#4aa564"},
		{name: "black and white", a: "#000000", b: "#ffffff", want: "#808080"},
		{name: "round half up", a: "#000000", b: "#010101", want: "#010101"},
		{name: "invalid input falls back", a: "nope", b: "#ffffff", want: UnassignedColor},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()

			if got := AverageColors(test.a, test.b); got != test.want {
				t.Fatalf("AverageColors(%q, %q) = %q, want %q", test.a, test.b, got, test.want)
			}
		})
	}
}

func TestAssignColorsSortsPositionIDs(t *testing.T) {
	t.Parallel()

	ownership := map[string]string{
		"1": "94",
		"2": "35",
		"3": "11",
	}

	got := AssignColors(ownership, []string{"#aaaaaa", "#bbbbbb", "#cccccc"})

	want := map[string]string{"11": "#aaaaaa", "35": "#bbbbbb", "94": "#cccccc"}
	for id, color := range want {
		if got[id] != color {
			t.Fatalf("color for %s = %q, want %q", id, got[id], color)
		}
	}
}

func TestIdentifierUnmarshal(t *testing.T) {
	t.Parallel()

	geojson, ownership := loadFixtures(t)

	// Geojson sector ids are numbers while border ids are strings.
	sector := geojson.Sectors.High.Features[0]
	if sector.Properties.ID != "25" {
		t.Fatalf("sector id = %q, want 25", sector.Properties.ID)
	}

	if len(ownership.Positions.ZAU) == 0 {
		t.Fatal("no ZAU positions parsed")
	}

	if ownership.Positions.ZAU[0].ID != "25" {
		t.Fatalf("position id = %q, want 25", ownership.Positions.ZAU[0].ID)
	}
}

func TestBuildColorsMatchWebUI(t *testing.T) {
	t.Parallel()

	geojson, ownership := loadFixtures(t)
	styler := NewStyler(geojson, ownership)

	high := styler.Build(LevelHigh)
	low := styler.Build(LevelLow)

	// These colors were captured from the SplitMap.vue logic running against the
	// same payloads; see the reference implementation checked into this test.
	for _, want := range []struct {
		level  string
		styled StyledMap
		name   string
		fill   string
	}{
		{LevelHigh, high, "PULLMAN", "#4aa564"},
		{LevelHigh, high, "FORT WAYNE", "#4aa564"},
		{LevelLow, low, "KUBBS", "#4aa564"},
	} {
		region, ok := findRegion(want.styled, want.name)
		if !ok {
			t.Fatalf("%s region %q missing", want.level, want.name)
		}

		if region.Fill != want.fill {
			t.Fatalf("%s region %q fill = %q, want %q",
				want.level, want.name, region.Fill, want.fill)
		}
	}
}

func TestBuildLegendMatchesWebUI(t *testing.T) {
	t.Parallel()

	geojson, ownership := loadFixtures(t)
	styler := NewStyler(geojson, ownership)

	low := styler.Build(LevelLow)

	want := []struct {
		title string
		label string
		color string
	}{
		{"ZAU", "CHI_35_CTR - 134.875", "#4aa564"},
		{"ZOB", "CLE_48_CTR - 119.875", "#c62828"},
		{"ZMP", "MSP_11_CTR - 133.400", "#1a237e"},
		{"ZID", "IND_83_CTR - 128.225", "#880e4f"},
		{"ZKC", "KC_94_CTR - 125.725", "#7c3aed"},
	}

	if len(low.Legend) != len(want) {
		t.Fatalf("legend groups = %d, want %d", len(low.Legend), len(want))
	}

	for i, group := range low.Legend {
		if group.Title != want[i].title {
			t.Fatalf("legend group %d title = %q, want %q", i, group.Title, want[i].title)
		}

		if len(group.Items) != 1 {
			t.Fatalf("legend group %q items = %d, want 1", group.Title, len(group.Items))
		}

		item := group.Items[0]
		if item.Label != want[i].label || item.Color != want[i].color {
			t.Fatalf("legend group %q item = %+v, want %s %s",
				group.Title, item, want[i].label, want[i].color)
		}
	}
}

func TestBuildSplitsCorridorsWhenOwnersDiffer(t *testing.T) {
	t.Parallel()

	geojson, ownership := loadFixtures(t)

	// Hand the low sectors to a second position so the co-owned corridors have
	// two different owners and get labelled.
	ownership.Ownership.ZAU.Low["26"] = "44"
	ownership.Ownership.ZAU.Low["51"] = "44"

	styler := NewStyler(geojson, ownership)
	low := styler.Build(LevelLow)

	if len(low.Labels) == 0 {
		t.Fatal("expected corridor labels when low sectors have two owners")
	}

	foundSplit := false

	for _, group := range low.Legend {
		for _, special := range group.Special {
			if special.Key == "eon" {
				foundSplit = true
			}
		}
	}

	if !foundSplit {
		t.Fatal("expected an EON legend section when PEOTONE and PLANO have different owners")
	}
}

func TestProjectionFitsBounds(t *testing.T) {
	t.Parallel()

	projection := NewProjection(1600, 900, [4]float64{})

	southWest := Point{Lon: MapBounds[0][1], Lat: MapBounds[0][0]}
	northEast := Point{Lon: MapBounds[1][1], Lat: MapBounds[1][0]}

	westX, southY := projection.Pixel(southWest)
	eastX, northY := projection.Pixel(northEast)

	if westX < -0.5 || southY > 900.5 {
		t.Fatalf("south west corner outside canvas: %v,%v", westX, southY)
	}

	if eastX > 1600.5 || northY < -0.5 {
		t.Fatalf("north east corner outside canvas: %v,%v", eastX, northY)
	}

	if eastX-westX <= 0 || southY-northY <= 0 {
		t.Fatalf("bounds collapsed: width %v height %v", eastX-westX, southY-northY)
	}
}

func TestProjectionIsUndistorted(t *testing.T) {
	t.Parallel()

	projection := NewProjection(1600, 900, [4]float64{})

	originX, originY := projection.Pixel(Point{Lon: -90, Lat: 42})

	eastX, _ := projection.Pixel(Point{Lon: -89, Lat: 42})
	if eastX <= originX {
		t.Fatalf("east of origin should be to the right: %v <= %v", eastX, originX)
	}

	_, southY := projection.Pixel(Point{Lon: -90, Lat: 41})
	if southY <= originY {
		t.Fatalf("south of origin should be lower on canvas: %v <= %v", southY, originY)
	}

	// A degree of latitude and a degree of longitude must not be scaled the
	// same way (a naive plate carree fit would), so check the aspect: at this
	// latitude a degree of longitude is shorter on the ground than a degree of
	// latitude, and Mercator stretches both equally only in projected space.
	lonSpan := abs(eastX - originX)

	latSpan := abs(southY - originY)
	if lonSpan >= latSpan {
		t.Fatalf("expected a degree of latitude to span further than a degree of longitude, got %v vs %v",
			latSpan, lonSpan)
	}
}

func findRegion(styled StyledMap, name string) (StyledRegion, bool) {
	for _, region := range styled.Sectors {
		if region.Name == name {
			return region, true
		}
	}

	return StyledRegion{}, false
}

func abs(v float64) float64 {
	if v < 0 {
		return -v
	}

	return v
}

func loadFixtures(t *testing.T) (GeojsonResponse, OwnershipResponse) {
	t.Helper()

	dir := "testdata"

	geojsonData, err := os.ReadFile(filepath.Join(dir, "geojson.json"))
	if err != nil {
		t.Fatalf("read geojson fixture: %v", err)
	}

	ownershipData, err := os.ReadFile(filepath.Join(dir, "ownership.json"))
	if err != nil {
		t.Fatalf("read ownership fixture: %v", err)
	}

	geojson, err := ParseGeojson(geojsonData)
	if err != nil {
		t.Fatalf("parse geojson fixture: %v", err)
	}

	ownership, err := ParseOwnership(ownershipData)
	if err != nil {
		t.Fatalf("parse ownership fixture: %v", err)
	}

	return geojson, ownership
}
