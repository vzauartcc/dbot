package splitmap

import (
	"testing"
)

func BenchmarkRenderHigh(b *testing.B) {
	geojson, ownership := loadFixtures(b)
	styler := NewStyler(geojson, ownership)
	opts := DefaultOptions()

	styled := styler.Build(LevelHigh)

	b.ResetTimer()

	for range b.N {
		Render(styled, opts)
	}
}

func BenchmarkRenderBytes(b *testing.B) {
	geojson, ownership := loadFixtures(b)
	styler := NewStyler(geojson, ownership)
	opts := DefaultOptions()

	styled := styler.Build(LevelHigh)

	b.ResetTimer()

	for range b.N {
		_, err := RenderBytes(styled, opts)
		if err != nil {
			b.Fatal(err)
		}
	}
}
