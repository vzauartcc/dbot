package models

import "github.com/vzauartcc/dbot/internal/splitmap"

// SplitGeojson is the payload of GET /split/geojson.
type SplitGeojson = splitmap.GeojsonResponse

// SplitOwnership is the payload of GET /split/ownership.
type SplitOwnership = splitmap.OwnershipResponse
