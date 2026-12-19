package splitmap

import (
	"bytes"
	"flag"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

var updateGolden = flag.Bool("update", false, "rewrite the golden PNG fixtures")

func TestRenderGolden(t *testing.T) {
	geojson, ownership := loadFixtures(t)
	styler := NewStyler(geojson, ownership)

	opts := DefaultOptions()
	opts.Width = 800
	opts.Height = 450

	for _, level := range []string{LevelHigh, LevelLow} {
		t.Run(level, func(t *testing.T) {
			img := Render(styler.Build(level), opts)
			if img.Bounds().Dx() != opts.Width || img.Bounds().Dy() != opts.Height {
				t.Fatalf("image is %v, want %dx%d", img.Bounds(), opts.Width, opts.Height)
			}

			path := filepath.Join("testdata", "golden", "sectors-"+level+".png")

			if *updateGolden {
				err := os.MkdirAll(filepath.Dir(path), 0o755)
				if err != nil {
					t.Fatalf("create golden directory: %v", err)
				}

				err = os.WriteFile(path, encode(t, img), 0o600)
				if err != nil {
					t.Fatalf("write golden: %v", err)
				}
			}

			want, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read golden (run with -update to create it): %v", err)
			}

			got := encode(t, img)
			if !bytes.Equal(got, want) {
				t.Fatalf("rendered %s differs from golden; run 'go test ./internal/splitmap -update'", level)
			}
		})
	}
}

// TestBusySplit exercises the co-owned corridor paths: with several positions
// holding sectors, the corridor legends and map labels must appear and the
// PMM/KUBBS border must be enabled.
func TestBusySplit(t *testing.T) {
	geojson, ownership := loadFixtures(t)

	// Spread ownership so COTON/IOWA CITY (high) and PEOTONE/PLANO (low) end up
	// with different owners; PULLMAN stays on the default position while KUBBS
	// moves, which triggers the PMM/KUBBS split.
	ownership.Ownership.ZAU.High["75"] = "44" // COTON -> EON
	ownership.Ownership.ZAU.High["94"] = "46" // IOWA CITY -> BVT
	ownership.Ownership.ZAU.Low["26"] = "44"  // KUBBS
	ownership.Ownership.ZAU.Low["55"] = "46"  // PEOTONE
	ownership.Ownership.ZAU.Low["51"] = "44"  // PLANO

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

func encode(t *testing.T, img image.Image) []byte {
	t.Helper()

	buf := new(bytes.Buffer)

	err := png.Encode(buf, img)
	if err != nil {
		t.Fatalf("encode png: %v", err)
	}

	return buf.Bytes()
}
