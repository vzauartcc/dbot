package splitmap

import (
	"bytes"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"
	"strings"

	"golang.org/x/image/font"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goregular"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/font/sfnt"
	"golang.org/x/image/math/fixed"
	"golang.org/x/image/vector"
)

const (
	DefaultWidth  = 1280
	DefaultHeight = 720
)

type Options struct {
	Width              int
	Height             int
	ShowCorridorLabels bool
	ShowCorridorLegend bool
}

func DefaultOptions() Options {
	return Options{
		Width:              DefaultWidth,
		Height:             DefaultHeight,
		ShowCorridorLabels: true,
	}
}

const (
	borderZAUWeight      = 3
	borderNeighborWeight = 2
	borderInteriorWeight = 1
	borderDashLength     = 8
)

var (
	landFill     = color.RGBA{R: 0xf8, G: 0xf8, B: 0xf8, A: 0xff}
	sectorStroke = color.RGBA{R: 0x3f, G: 0x3f, B: 0x3f, A: 0xff}
	borderColor  = color.RGBA{R: 0x00, G: 0x00, B: 0x00, A: 0xff}
)

func Render(styled StyledMap, opts Options) image.Image {
	width := opts.Width
	if width <= 0 {
		width = DefaultWidth
	}

	height := opts.Height
	if height <= 0 {
		height = DefaultHeight
	}

	legend := layoutLegend(styled.Legend, opts.ShowCorridorLegend)
	if needed := int(math.Ceil(legend.height)) + 2*legendMargin; needed > height {
		height = needed
	}

	img := image.NewRGBA(image.Rect(0, 0, width, height))
	draw.Draw(img, img.Bounds(), image.NewUniform(landFill), image.Point{}, draw.Src)

	projection := NewProjection(float64(width), float64(height), [4]float64{8, 8, 8, 8})
	canvas := newCanvas(img)

	canvas.regions(projection, styled.Sectors)

	if opts.ShowCorridorLabels {
		canvas.mapLabels(projection, styled.Labels)
	}

	canvas.borders(projection, styled.Borders)

	if styled.ShowPMMKubbsBorder {
		canvas.borders(projection, styled.PMMBorder)
	}

	canvas.regions(projection, styled.Neighbors)
	canvas.legend(legend, legendMargin, legendMargin)
	canvas.levelTitleText(levelTitle(styled.Level), height)

	return img
}

const (
	HighLevelTitle = "FL240+"
	LowLevelTitle  = "SFC - FL230"
)

func levelTitle(level string) string {
	if level == LevelLow {
		return LowLevelTitle
	}

	return HighLevelTitle
}

func (c *canvas) levelTitleText(title string, height int) {
	face := newFace(boldFont, levelTitleTextSize)

	left := float64(levelTitleMargin)
	baseline := float64(height - levelTitleMargin)

	halo := color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	ink := color.RGBA{R: 0x1f, G: 0x1f, B: 0x1f, A: 0xff}

	for _, offset := range [][2]float64{
		{-2, 0}, {2, 0}, {0, -2}, {0, 2},
		{-1.5, -1.5}, {1.5, -1.5}, {-1.5, 1.5}, {1.5, 1.5},
	} {
		drawText(c.img, face, title, left+offset[0], baseline+offset[1], halo)
	}

	drawText(c.img, face, title, left, baseline, ink)
}

func RenderBytes(styled StyledMap, opts Options) ([]byte, error) {
	buf := new(bytes.Buffer)

	err := png.Encode(buf, Render(styled, opts))
	if err != nil {
		return nil, fmt.Errorf("encode png: %w", err)
	}

	return buf.Bytes(), nil
}

type canvas struct {
	img *image.RGBA
	pen pen

	regular12 font.Face
	bold11    font.Face
	labelFace font.Face
}

func newCanvas(img *image.RGBA) *canvas {
	bounds := img.Bounds()

	return &canvas{
		img:       img,
		pen:       pen{img: img, path: vector.NewRasterizer(bounds.Dx(), bounds.Dy())},
		regular12: newFace(regularFont, legendTextSize),
		bold11:    newFace(boldFont, legendTitleSize),
		labelFace: newFace(boldFont, mapLabelTextSize),
	}
}

func project(projection Projection, points []Point) [][2]float64 {
	out := make([][2]float64, 0, len(points))
	for _, point := range points {
		x, y := projection.Pixel(point)

		out = append(out, [2]float64{x, y})
	}

	return out
}

// Rings keep their winding so the non-zero fill rule punches holes.
func (c *canvas) addPolygon(projection Projection, polygon Polygon) bool {
	rings := 0

	for _, ring := range polygon {
		if len(ring) < 3 {
			continue
		}

		for i, point := range ring {
			pixelX, pixelY := projection.Pixel(point)
			if i == 0 {
				c.pen.path.MoveTo(float32(pixelX), float32(pixelY))

				continue
			}

			c.pen.path.LineTo(float32(pixelX), float32(pixelY))
		}

		c.pen.path.ClosePath()

		rings++
	}

	return rings > 0
}

func (c *canvas) regions(projection Projection, regions []StyledRegion) {
	byFill := make(map[color.RGBA][]StyledRegion, len(regions))
	order := make([]color.RGBA, 0, len(regions))

	for _, region := range regions {
		fill, ok := parseColor(region.Fill)
		if !ok {
			fill = mustParseColor(UnassignedColor)
		}

		if _, seen := byFill[fill]; !seen {
			order = append(order, fill)
		}

		byFill[fill] = append(byFill[fill], region)
	}

	for _, fill := range order {
		c.pen.reset()

		added := false

		for _, region := range byFill[fill] {
			for _, polygon := range region.Polygons {
				if c.addPolygon(projection, polygon) {
					added = true
				}
			}
		}

		if added {
			c.pen.draw(fill)
		}
	}

	c.pen.reset()

	stroked := false

	for _, region := range regions {
		for _, polygon := range region.Polygons {
			for _, ring := range polygon {
				if len(ring) < 2 {
					continue
				}

				c.pen.addPolyline(project(projection, ring), 1)

				stroked = true
			}
		}
	}

	if stroked {
		c.pen.draw(sectorStroke)
	}
}

// borders batches every edge that shares a stroke colour and weight into one
// Draw call, since each Draw scans the whole image.
func (c *canvas) borders(projection Projection, borders []StyledLine) {
	zau := make([][][2]float64, 0, len(borders))
	neighbor := make([][][2]float64, 0, len(borders))
	interior := make([][][2]float64, 0, len(borders))

	for _, border := range borders {
		pixels := project(projection, border.Points)

		switch border.BorderType {
		case "ZAU":
			zau = append(zau, pixels)
		case "Neighbor":
			neighbor = append(neighbor, pixels)
		case "InteriorBoundary":
			interior = append(interior, pixels)
		default:
			neighbor = append(neighbor, pixels)
		}
	}

	drawBorders := func(lines [][][2]float64, weight float64, stroke color.RGBA) {
		if len(lines) == 0 {
			return
		}

		c.pen.reset()

		for _, pixels := range lines {
			c.pen.addPolyline(pixels, weight)
		}

		c.pen.draw(stroke)
	}

	drawBorders(zau, borderZAUWeight, borderColor)
	drawBorders(neighbor, borderNeighborWeight, borderColor)
	c.dashedBorders(interior, borderInteriorWeight, sectorStroke)
}

func (c *canvas) dashedBorders(lines [][][2]float64, weight float64, stroke color.RGBA) {
	if len(lines) == 0 {
		return
	}

	c.pen.reset()

	half := weight / 2
	drawing := true
	remaining := float64(borderDashLength)

	for _, pixels := range lines {
		for i := 0; i+1 < len(pixels); i++ {
			start := pixels[i]
			end := pixels[i+1]

			deltaX := end[0] - start[0]

			deltaY := end[1] - start[1]
			length := math.Hypot(deltaX, deltaY)

			if length == 0 {
				continue
			}

			unitX, unitY := deltaX/length, deltaY/length

			for length > 0 {
				step := math.Min(length, remaining)
				next := [2]float64{start[0] + unitX*step, start[1] + unitY*step}

				if drawing {
					c.pen.addSegment(start, next, half)
				}

				start = next
				length -= step
				remaining -= step

				if remaining <= 1e-6 {
					drawing = !drawing

					remaining = float64(borderDashLength)
				}
			}
		}
	}

	c.pen.draw(stroke)
}

const (
	mapLabelTextSize   = 11
	mapLabelLineHeight = 13
	legendTextSize     = 12
	legendTitleSize    = 11
)

var (
	regularFont = mustParseFont(goregular.TTF)
	boldFont    = mustParseFont(gobold.TTF)
)

func mustParseFont(data []byte) *sfnt.Font {
	f, err := sfnt.Parse(data)
	if err != nil {
		panic(fmt.Sprintf("parse embedded font: %v", err))
	}

	return f
}

func newFace(f *sfnt.Font, size float64) font.Face {
	face, err := opentype.NewFace(f, &opentype.FaceOptions{
		Size:    size,
		DPI:     72,
		Hinting: font.HintingFull,
	})
	if err != nil {
		panic(fmt.Sprintf("create font face: %v", err))
	}

	return face
}

func textWidth(face font.Face, text string) float64 {
	return float64(font.MeasureString(face, text)) / 64
}

func drawText(
	img *image.RGBA,
	face font.Face,
	text string,
	left, baselineY float64,
	fill color.RGBA,
) {
	drawer := font.Drawer{
		Dst:  img,
		Src:  image.NewUniform(fill),
		Face: face,
		Dot: fixed.Point26_6{
			X: fixed.Int26_6(left * 64),
			Y: fixed.Int26_6(baselineY * 64),
		},
	}
	drawer.DrawString(text)
}

func (c *canvas) mapLabels(projection Projection, labels []MapLabel) {
	halo := color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xff}
	ink := color.RGBA{A: 0xff}

	for _, label := range labels {
		lines := make([]string, 0, len(label.Lines))
		for _, line := range label.Lines {
			if trimmed := strings.TrimSpace(line); trimmed != "" {
				lines = append(lines, trimmed)
			}
		}

		if len(lines) == 0 {
			continue
		}

		centerX, centerY := projection.Pixel(label.At)
		total := mapLabelLineHeight * float64(len(lines))
		top := centerY - total/2

		for i, line := range lines {
			width := textWidth(c.labelFace, line)
			baseline := top + mapLabelLineHeight*float64(i) + float64(mapLabelTextSize)
			left := centerX - width/2

			drawText(c.img, c.labelFace, line, left+1, baseline+1, halo)
			drawText(c.img, c.labelFace, line, left-1, baseline+1, halo)
			drawText(c.img, c.labelFace, line, left+1, baseline-1, halo)
			drawText(c.img, c.labelFace, line, left-1, baseline-1, halo)
			drawText(c.img, c.labelFace, line, left, baseline, ink)
		}
	}
}

const (
	legendMargin      = 12
	legendPadding     = 12
	legendRowHeight   = 18
	legendTitleHeight = 18
	legendDividerGap  = 10
	legendSwatch      = 13

	levelTitleTextSize = 44
	levelTitleMargin   = 16
)

type legendKind int

const (
	legendKindTitle legendKind = iota
	legendKindItem
	legendKindDivider
	legendKindSection
	legendKindSpecialRow
)

type legendRow struct {
	kind   legendKind
	text   string
	color  string
	height float64
}

type legendLayout struct {
	rows   []legendRow
	width  float64
	height float64
}

func layoutLegend(groups []LegendGroup, includeSpecial bool) legendLayout {
	layout := legendLayout{height: 2 * legendPadding}
	rowFace := newFace(regularFont, legendTextSize)
	titleFace := newFace(boldFont, legendTitleSize)

	grow := func(width float64) {
		if width > layout.width {
			layout.width = width
		}
	}

	add := func(row legendRow, width float64) {
		layout.rows = append(layout.rows, row)
		layout.height += row.height

		grow(width)
	}

	for groupIndex, group := range groups {
		if groupIndex > 0 {
			add(legendRow{kind: legendKindDivider, height: legendDividerGap}, 0)
		}

		add(legendRow{kind: legendKindTitle, text: group.Title, height: legendTitleHeight},
			textWidth(titleFace, group.Title)+2*legendPadding)

		for _, item := range group.Items {
			add(legendRow{
				kind:   legendKindItem,
				text:   item.Label,
				color:  item.Color,
				height: legendRowHeight,
			}, legendSwatch+8+textWidth(rowFace, item.Label)+2*legendPadding)
		}

		if !includeSpecial {
			continue
		}

		for _, special := range group.Special {
			add(legendRow{
				kind:   legendKindSection,
				text:   special.Title,
				height: legendTitleHeight,
			}, textWidth(titleFace, special.Title)+2*legendPadding)

			for _, row := range special.Rows {
				add(legendRow{
					kind:   legendKindSpecialRow,
					text:   row.Text,
					color:  row.Color,
					height: legendRowHeight,
				}, legendSwatch+8+textWidth(rowFace, row.Text)+2*legendPadding)
			}
		}
	}

	if layout.width < 120 {
		layout.width = 120
	}

	return layout
}

func (c *canvas) legend(layout legendLayout, originX, originY int) {
	panel := image.Rect(
		originX,
		originY,
		originX+int(math.Ceil(layout.width)),
		originY+int(math.Ceil(layout.height)),
	)

	blendRect(c.img, panel, color.RGBA{R: 0xff, G: 0xff, B: 0xff, A: 0xeb})
	c.pen.rect(panel, color.RGBA{R: 0x00, G: 0x00, B: 0x00, A: 0x40})

	cursorY := float64(originY + legendPadding)

	for _, row := range layout.rows {
		switch row.kind {
		case legendKindDivider:
		case legendKindTitle, legendKindSection:
			drawText(c.img, c.bold11, row.text,
				float64(originX+legendPadding),
				cursorY+float64(legendTitleSize),
				color.RGBA{R: 0x3f, G: 0x3f, B: 0x3f, A: 0xff},
			)
		case legendKindItem, legendKindSpecialRow:
			rowX := originX + legendPadding

			if row.color != "" {
				swatch := image.Rect(rowX, int(cursorY)+3, rowX+legendSwatch, int(cursorY)+3+legendSwatch)

				fill, ok := parseColor(row.color)
				if !ok {
					fill = mustParseColor(UnassignedColor)
				}

				draw.Draw(c.img, swatch, image.NewUniform(fill), image.Point{}, draw.Src)
				c.pen.rect(swatch, color.RGBA{R: 0x00, G: 0x00, B: 0x00, A: 0x40})
			}

			drawText(c.img, c.regular12, row.text,
				float64(rowX+legendSwatch+8),
				cursorY+float64(legendTextSize),
				color.RGBA{R: 0x1f, G: 0x1f, B: 0x1f, A: 0xff},
			)
		}

		cursorY += row.height
	}
}

// blendRect blends per pixel: image/draw's Over operator does not premultiply a
// uniform source colour onto an RGBA destination.
func blendRect(img *image.RGBA, rect image.Rectangle, overlay color.RGBA) {
	rect = rect.Intersect(img.Bounds())
	alpha := float64(overlay.A) / 255
	inverse := 1 - alpha

	for y := rect.Min.Y; y < rect.Max.Y; y++ {
		for x := rect.Min.X; x < rect.Max.X; x++ {
			i := img.PixOffset(x, y)
			img.Pix[i] = uint8(float64(overlay.R)*alpha + float64(img.Pix[i])*inverse + 0.5)
			img.Pix[i+1] = uint8(float64(overlay.G)*alpha + float64(img.Pix[i+1])*inverse + 0.5)
			img.Pix[i+2] = uint8(float64(overlay.B)*alpha + float64(img.Pix[i+2])*inverse + 0.5)
			img.Pix[i+3] = 0xff
		}
	}
}

func parseColor(hex string) (color.RGBA, bool) {
	channels, ok := parseHexColor(hex)
	if !ok {
		return color.RGBA{}, false
	}

	return color.RGBA{R: channels[0], G: channels[1], B: channels[2], A: 0xff}, true
}

func mustParseColor(hex string) color.RGBA {
	parsed, ok := parseColor(hex)
	if !ok {
		return color.RGBA{R: 0x80, G: 0x80, B: 0x80, A: 0xff}
	}

	return parsed
}
