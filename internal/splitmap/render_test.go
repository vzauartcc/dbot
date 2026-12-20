package splitmap

import (
	"image"
	"image/color"
	"math"
	"slices"
	"testing"
)

var renderInsets = [4]float64{8, 8, 8, 8}

func TestRenderSize(t *testing.T) {
	t.Parallel()

	geojson, ownership := loadFixtures(t)
	styler := NewStyler(geojson, ownership)

	opts := DefaultOptions()
	opts.Width = 640
	opts.Height = 360

	img := Render(styler.Build(LevelHigh), opts)
	if got := img.Bounds(); got.Dx() != 640 || got.Dy() != 360 {
		t.Fatalf("image is %dx%d, want 640x360", got.Dx(), got.Dy())
	}
}

func TestRenderSizeGrowsForTallLegend(t *testing.T) {
	t.Parallel()

	styled := StyledMap{
		Level: LevelHigh,
		Legend: []LegendGroup{{
			Title: "ZAU",
			Items: make([]LegendItem, 80),
		}},
	}

	for i := range styled.Legend[0].Items {
		styled.Legend[0].Items[i] = LegendItem{Label: "CHI_35_CTR - 134.875", Color: "#4aa564"}
	}

	opts := DefaultOptions()
	opts.Width = 400
	opts.Height = 200

	img := Render(styled, opts)
	if img.Bounds().Dy() <= opts.Height {
		t.Fatalf("height = %d, expected the canvas to grow past %d for a tall legend",
			img.Bounds().Dy(), opts.Height)
	}
}

func TestRenderSectorFills(t *testing.T) {
	t.Parallel()

	geojson, ownership := loadFixtures(t)
	styler := NewStyler(geojson, ownership)

	opts := DefaultOptions()
	opts.Width = 800
	opts.Height = 450

	for _, level := range []string{LevelHigh, LevelLow} {
		t.Run(level, func(t *testing.T) {
			t.Parallel()

			styled := styler.Build(level)
			img := Render(styled, opts)

			projection := NewProjection(float64(opts.Width), float64(opts.Height), renderInsets)
			skip := skipAreas(styled, opts)

			checked := 0

			for _, region := range styled.Sectors {
				point, found := interiorPoint(region.Polygons, projection, skip)
				if !found {
					continue
				}

				want, ok := parseColor(region.Fill)
				if !ok {
					t.Fatalf("region %q has unparsable fill %q", region.Name, region.Fill)
				}

				assertPixel(t, img, point, want, "interior of "+region.Name)

				checked++
			}

			if checked < 5 {
				t.Fatalf("only probed %d sectors, expected most of them", checked)
			}
		})
	}
}

// PLANO is the only MultiPolygon ZAU sector: its second ring is a disjoint area
// to the east, not a hole, so both rings must be filled.
func TestRenderMultiPolygonRings(t *testing.T) {
	t.Parallel()

	geojson, ownership := loadFixtures(t)
	styler := NewStyler(geojson, ownership)

	opts := DefaultOptions()
	opts.Width = 800
	opts.Height = 450
	styled := styler.Build(LevelLow)
	img := Render(styled, opts)
	projection := NewProjection(float64(opts.Width), float64(opts.Height), renderInsets)
	skip := skipAreas(styled, opts)

	region, found := findRegion(styled, "PLANO")
	if !found {
		t.Fatal("PLANO sector missing from the low build")
	}

	if len(region.Polygons) == 0 || len(region.Polygons[0]) != 2 {
		t.Fatal("PLANO no longer has two rings; the fixture changed")
	}

	fill, valid := parseColor(region.Fill)
	if !valid {
		t.Fatalf("PLANO has unparsable fill %q", region.Fill)
	}

	for ringIndex, ring := range region.Polygons[0] {
		point, ok := ringInterior(ring, projection, skip)
		if !ok {
			t.Fatalf("could not find a point inside PLANO ring %d", ringIndex)
		}

		assertPixel(t, img, point, fill, "PLANO ring")
	}
}

// A ring wound the opposite way must punch a hole through its outer ring.
func TestRenderPunchesHoles(t *testing.T) {
	t.Parallel()

	outer := []Point{
		{Lon: -92, Lat: 41},
		{Lon: -92, Lat: 43},
		{Lon: -88, Lat: 43},
		{Lon: -88, Lat: 41},
		{Lon: -92, Lat: 41},
	}
	hole := []Point{
		{Lon: -91, Lat: 41.5},
		{Lon: -89, Lat: 41.5},
		{Lon: -89, Lat: 42.5},
		{Lon: -91, Lat: 42.5},
		{Lon: -91, Lat: 41.5},
	}

	styled := StyledMap{
		Level: LevelHigh,
		Sectors: []StyledRegion{{
			Name:     "TEST",
			Fill:     "#4aa564",
			Polygons: []Polygon{{outer, hole}},
		}},
	}

	opts := DefaultOptions()
	opts.Width = 400
	opts.Height = 225

	img := Render(styled, opts)
	projection := NewProjection(float64(opts.Width), float64(opts.Height), renderInsets)

	point, ok := ringInterior(hole, projection, nil)
	if !ok {
		t.Fatal("could not find a point inside the hole ring")
	}

	assertPixel(t, img, point, landFill, "interior of a hole ring")
}

func TestRenderLegendOnTop(t *testing.T) {
	t.Parallel()

	geojson, ownership := loadFixtures(t)
	styler := NewStyler(geojson, ownership)

	opts := DefaultOptions()
	opts.Width = 800
	opts.Height = 450
	styled := styler.Build(LevelHigh)
	layout := layoutLegend(styled.Legend, opts.ShowCorridorLegend)
	img := Render(styled, opts)

	panel := image.Rect(
		legendMargin,
		legendMargin,
		legendMargin+int(math.Ceil(layout.width)),
		legendMargin+int(math.Ceil(layout.height)),
	)

	if !panel.In(img.Bounds()) {
		t.Fatalf("legend panel %v escapes image bounds %v", panel, img.Bounds())
	}

	light, total := 0, 0

	for y := panel.Min.Y + 2; y < panel.Max.Y-2; y++ {
		for x := panel.Min.X + 2; x < panel.Max.X-2; x++ {
			total++

			if isLight(img.At(x, y)) {
				light++
			}
		}
	}

	if light*2 < total {
		t.Fatalf("legend interior has only %d/%d light pixels; the panel did not draw",
			light, total)
	}
}

func TestRenderLevelTitle(t *testing.T) {
	t.Parallel()

	geojson, ownership := loadFixtures(t)
	styler := NewStyler(geojson, ownership)

	opts := DefaultOptions()
	opts.Width = 800
	opts.Height = 450

	for level, wantInk := range map[string]bool{LevelHigh: true, LevelLow: true} {
		t.Run(level, func(t *testing.T) {
			t.Parallel()

			img := Render(styler.Build(level), opts)

			box := image.Rect(0, opts.Height-90, 320, opts.Height)
			dark := 0

			for y := box.Min.Y; y < box.Max.Y; y++ {
				for x := box.Min.X; x < box.Max.X; x++ {
					if isDark(img.At(x, y)) {
						dark++
					}
				}
			}

			if wantInk && dark < 200 {
				t.Fatalf("%s title not drawn: only %d dark pixels bottom left", level, dark)
			}
		})
	}
}

func TestRenderPMMKubbsBorder(t *testing.T) {
	t.Parallel()

	geojson, ownership := loadFixtures(t)
	ownership.Ownership.ZAU.Low["26"] = "44"

	styler := NewStyler(geojson, ownership)

	opts := DefaultOptions()
	opts.Width = 800
	opts.Height = 450
	styled := styler.Build(LevelHigh)

	if !styled.ShowPMMKubbsBorder || len(styled.PMMBorder) == 0 {
		t.Fatal("expected the PMM/KUBBS border when PULLMAN and KUBBS owners differ")
	}

	withBorder := Render(styled, opts)

	styled.ShowPMMKubbsBorder = false
	withoutBorder := Render(styled, opts)

	projection := NewProjection(float64(opts.Width), float64(opts.Height), renderInsets)
	changed := 0

	for _, point := range styled.PMMBorder[0].Points {
		x, y := projection.Pixel(point)
		if pixelDiffers(withBorder, withoutBorder, int(x), int(y)) {
			changed++
		}
	}

	if changed == 0 {
		t.Fatal("the PMM/KUBBS border did not change any pixels")
	}
}

func TestBusySplit(t *testing.T) {
	t.Parallel()

	geojson, ownership := loadFixtures(t)

	ownership.Ownership.ZAU.High["75"] = "44"
	ownership.Ownership.ZAU.High["94"] = "46"
	ownership.Ownership.ZAU.Low["26"] = "44"
	ownership.Ownership.ZAU.Low["55"] = "46"
	ownership.Ownership.ZAU.Low["51"] = "44"

	styler := NewStyler(geojson, ownership)

	for _, level := range []string{LevelHigh, LevelLow} {
		styled := styler.Build(level)
		if !styled.ShowPMMKubbsBorder {
			t.Fatalf("%s: expected PMM/KUBBS border when PULLMAN and KUBBS owners differ", level)
		}

		if len(styled.Labels) == 0 {
			t.Fatalf("%s: expected corridor labels", level)
		}

		sawSpecial := false

		for _, group := range styled.Legend {
			if len(group.Special) > 0 {
				sawSpecial = true
			}
		}

		if !sawSpecial {
			t.Fatalf("%s: expected corridor legend sections", level)
		}
	}
}

func skipAreas(styled StyledMap, opts Options) []image.Rectangle {
	layout := layoutLegend(styled.Legend, opts.ShowCorridorLegend)

	return []image.Rectangle{
		image.Rect(legendMargin, legendMargin,
			legendMargin+int(math.Ceil(layout.width))+2,
			legendMargin+int(math.Ceil(layout.height))+2),
		image.Rect(0, opts.Height-100, 340, opts.Height),
	}
}

func interiorPoint(
	polygons []Polygon,
	projection Projection,
	skip []image.Rectangle,
) ([2]float64, bool) {
	for _, polygon := range polygons {
		if len(polygon) == 0 {
			continue
		}

		point, ok := ringInterior(polygon[0], projection, skip)
		if ok {
			return point, true
		}
	}

	return [2]float64{}, false
}

func ringInterior(
	ring []Point,
	projection Projection,
	skip []image.Rectangle,
) ([2]float64, bool) {
	if len(ring) < 3 {
		return [2]float64{}, false
	}

	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)

	pixels := make([][2]float64, 0, len(ring))
	for _, point := range ring {
		x, y := projection.Pixel(point)
		pixels = append(pixels, [2]float64{x, y})
		minX, minY = math.Min(minX, x), math.Min(minY, y)
		maxX, maxY = math.Max(maxX, x), math.Max(maxY, y)
	}

	const samples = 8

	const margin = 6.0

	for row := 1; row < samples; row++ {
		for col := 1; col < samples; col++ {
			probeX := minX + (maxX-minX)*float64(col)/samples
			probeY := minY + (maxY-minY)*float64(row)/samples

			if !withinRing(pixels, probeX, probeY) {
				continue
			}

			if distanceToRing(pixels, probeX, probeY) < margin {
				continue
			}

			if blocked(skip, probeX, probeY) {
				continue
			}

			return [2]float64{probeX, probeY}, true
		}
	}

	return [2]float64{}, false
}

func blocked(skip []image.Rectangle, x, y float64) bool {
	point := image.Pt(int(x), int(y))

	return slices.ContainsFunc(skip, point.In)
}

func withinRing(pixels [][2]float64, probeX, probeY float64) bool {
	inside := false

	previous := pixels[len(pixels)-1]

	for _, point := range pixels {
		if (point[1] > probeY) != (previous[1] > probeY) &&
			probeX < (previous[0]-point[0])*(probeY-point[1])/(previous[1]-point[1])+point[0] {
			inside = !inside
		}

		previous = point
	}

	return inside
}

func distanceToRing(pixels [][2]float64, probeX, probeY float64) float64 {
	best := math.Inf(1)

	previous := pixels[len(pixels)-1]
	for _, point := range pixels {
		best = math.Min(best, distanceToSegment(probeX, probeY, previous, point))
		previous = point
	}

	return best
}

func distanceToSegment(probeX, probeY float64, from, to [2]float64) float64 {
	deltaX, deltaY := to[0]-from[0], to[1]-from[1]
	lengthSquared := deltaX*deltaX + deltaY*deltaY

	if lengthSquared == 0 {
		return math.Hypot(probeX-from[0], probeY-from[1])
	}

	t := ((probeX-from[0])*deltaX + (probeY-from[1])*deltaY) / lengthSquared
	t = math.Max(0, math.Min(1, t))

	return math.Hypot(probeX-(from[0]+t*deltaX), probeY-(from[1]+t*deltaY))
}

func isLight(c color.Color) bool {
	r, g, b, _ := c.RGBA()

	return r > 0xd000 && g > 0xd000 && b > 0xd000
}

func isDark(c color.Color) bool {
	r, g, b, _ := c.RGBA()

	return r < 0x9000 && g < 0x9000 && b < 0x9000
}

func pixelDiffers(a, b image.Image, x, y int) bool {
	point := image.Pt(x, y)

	return point.In(a.Bounds()) && point.In(b.Bounds()) && a.At(x, y) != b.At(x, y)
}

func assertPixel(t *testing.T, img image.Image, point [2]float64, want color.RGBA, label string) {
	t.Helper()

	pixelX, pixelY := int(point[0]), int(point[1])
	if !image.Pt(pixelX, pixelY).In(img.Bounds()) {
		t.Fatalf("%s: probe (%d,%d) outside image", label, pixelX, pixelY)
	}

	got, ok := color.RGBAModel.Convert(img.At(pixelX, pixelY)).(color.RGBA)
	if !ok {
		t.Fatalf("%s: pixel (%d,%d) is not RGBA", label, pixelX, pixelY)
	}

	if got != want {
		t.Fatalf("%s: pixel (%d,%d) = %v, want %v", label, pixelX, pixelY, got, want)
	}
}
