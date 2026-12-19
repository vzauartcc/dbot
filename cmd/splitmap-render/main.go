// Command splitmap-render renders the ZAU high/low sector split to PNG files
// without running dbot or talking to Discord. It reads the split API payloads
// either from local JSON files or straight from a ZAU API instance, so the
// renderer can be verified on real data.
//
// Usage:
//
//	go run ./cmd/splitmap-render -geojson testdata/geojson.json -ownership testdata/ownership.json -out out
//	go run ./cmd/splitmap-render -api https://api.zauartcc.org -api-key "$ZAU_API_KEY" -out out
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/vzauartcc/dbot/internal/splitmap"
)

var (
	errUnknownLevel             = errors.New("unknown level")
	errBothPayloadPathsRequired = errors.New("-geojson and -ownership must be given together")
	errPayloadSourceRequired    = errors.New("either -geojson/-ownership or -api is required")
	errUnexpectedStatus         = errors.New("unexpected status")
)

func main() {
	err := run()
	if err != nil {
		fmt.Fprintln(os.Stderr, "splitmap-render:", err)
		os.Exit(1)
	}
}

func run() error {
	var (
		geojsonPath   = flag.String("geojson", "", "path to a saved GET /split/geojson response")
		ownershipPath = flag.String("ownership", "", "path to a saved GET /split/ownership response")
		apiBase       = flag.String("api", "", "base URL of the ZAU API, used when the JSON files are not given")
		apiKey        = flag.String("api-key", "", "API key for -api (optional, the split endpoints are unauthenticated)")
		outDir        = flag.String("out", "out", "directory to write the rendered PNGs into")
		width         = flag.Int("width", splitmap.DefaultWidth, "base image width in pixels")
		height        = flag.Int("height", splitmap.DefaultHeight, "base image height in pixels")
		noLabels      = flag.Bool("no-corridor-labels", false, "skip the corridor text labels drawn on the map")
		levels        = flag.String("levels", "high,low", "comma separated levels to render")
	)

	flag.Parse()

	geojsonData, ownershipData, err := loadPayloads(*apiBase, *apiKey, *geojsonPath, *ownershipPath)
	if err != nil {
		return err
	}

	geojson, err := splitmap.ParseGeojson(geojsonData)
	if err != nil {
		return err
	}

	ownership, err := splitmap.ParseOwnership(ownershipData)
	if err != nil {
		return err
	}

	styler := splitmap.NewStyler(geojson, ownership)

	err = os.MkdirAll(*outDir, 0o755)
	if err != nil {
		return fmt.Errorf("create output directory: %w", err)
	}

	opts := splitmap.DefaultOptions()
	opts.Width = *width
	opts.Height = *height
	opts.ShowCorridorLabels = !*noLabels

	for level := range strings.SplitSeq(*levels, ",") {
		level = strings.TrimSpace(level)
		if level == "" {
			continue
		}

		if level != splitmap.LevelHigh && level != splitmap.LevelLow {
			return fmt.Errorf("%w: %q", errUnknownLevel, level)
		}

		data, err := splitmap.RenderBytes(styler.Build(level), opts)
		if err != nil {
			return fmt.Errorf("render %s: %w", level, err)
		}

		path := filepath.Join(*outDir, "sectors-"+level+".png")

		err = os.WriteFile(path, data, 0o600)
		if err != nil {
			return fmt.Errorf("write %s: %w", path, err)
		}

		_, err = fmt.Fprintf(os.Stdout, "wrote %s (%d bytes)\n", path, len(data))
		if err != nil {
			return fmt.Errorf("report %s: %w", path, err)
		}
	}

	return nil
}

func loadPayloads(
	apiBase, apiKey, geojsonPath, ownershipPath string,
) ([]byte, []byte, error) {
	if geojsonPath != "" || ownershipPath != "" {
		if geojsonPath == "" || ownershipPath == "" {
			return nil, nil, errBothPayloadPathsRequired
		}

		geojson, err := os.ReadFile(geojsonPath)
		if err != nil {
			return nil, nil, fmt.Errorf("read geojson: %w", err)
		}

		ownership, err := os.ReadFile(ownershipPath)
		if err != nil {
			return nil, nil, fmt.Errorf("read ownership: %w", err)
		}

		return geojson, ownership, nil
	}

	if apiBase == "" {
		return nil, nil, errPayloadSourceRequired
	}

	geojson, err := fetch(apiBase, apiKey, "/split/geojson")
	if err != nil {
		return nil, nil, err
	}

	ownership, err := fetch(apiBase, apiKey, "/split/ownership")
	if err != nil {
		return nil, nil, err
	}

	return geojson, ownership, nil
}

func fetch(apiBase, apiKey, path string) ([]byte, error) {
	base, err := url.Parse(apiBase)
	if err != nil {
		return nil, fmt.Errorf("parse api url: %w", err)
	}

	client := &http.Client{Timeout: 15 * time.Second}

	req, err := http.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		base.JoinPath(path).String(),
		nil,
	)
	if err != nil {
		return nil, fmt.Errorf("create request: %w", err)
	}

	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Dbot-splitmap-render/1.0")

	if apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+apiKey)
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetch %s: %w", path, err)
	}

	defer func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%w: %s returned %d", errUnexpectedStatus, path, resp.StatusCode)
	}

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, fmt.Errorf("read %s: %w", path, err)
	}

	return body, nil
}
