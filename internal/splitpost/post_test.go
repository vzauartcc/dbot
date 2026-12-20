package splitpost

import (
	"testing"

	"github.com/vzauartcc/dbot/internal/splitmap"
)

func TestFingerprintIgnoresMapOrdering(t *testing.T) {
	t.Parallel()

	first := splitmap.OwnershipResponse{
		Ownership: splitmap.Ownership{
			ZAU: splitmap.OwnershipLevels{
				High: map[string]string{"25": "35", "36": "60"},
				Low:  map[string]string{"26": "44"},
			},
			ZMP: map[string]string{"2": "11"},
		},
	}

	second := splitmap.OwnershipResponse{
		Ownership: splitmap.Ownership{
			ZAU: splitmap.OwnershipLevels{
				High: map[string]string{"36": "60", "25": "35"},
				Low:  map[string]string{"26": "44"},
			},
			ZMP: map[string]string{"2": "11"},
		},
	}

	if fingerprintOf(first) != fingerprintOf(second) {
		t.Fatal("map iteration order changed the fingerprint")
	}
}

func TestFingerprintChangesWithOwnership(t *testing.T) {
	t.Parallel()

	base := splitmap.OwnershipResponse{
		Ownership: splitmap.Ownership{
			ZAU: splitmap.OwnershipLevels{
				High: map[string]string{"25": "35"},
				Low:  map[string]string{"26": "35"},
			},
		},
	}

	changed := splitmap.OwnershipResponse{
		Ownership: splitmap.Ownership{
			ZAU: splitmap.OwnershipLevels{
				High: map[string]string{"25": "60"},
				Low:  map[string]string{"26": "35"},
			},
		},
	}

	if fingerprintOf(base) == fingerprintOf(changed) {
		t.Fatal("ownership change did not change the fingerprint")
	}
}
