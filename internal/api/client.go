package zauapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"time"

	"github.com/cristalhq/jwt/v5"
	"github.com/vzauartcc/dbot/internal/api/models"
	"github.com/vzauartcc/dbot/internal/config"
	"github.com/vzauartcc/dbot/internal/telemetry"
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

var (
	instance               *Client
	ErrCreateRequestFailed = errors.New("create request failed")
	ErrCallFailed          = errors.New("api call failed")
	ErrStatusCode          = errors.New("api returned bad status")
	ErrDecoding            = errors.New("api returned invalid json")
	ErrInvalidAPIURL       = errors.New("invalid API URL")
)

type Client struct {
	httpClient *http.Client
	baseURL    string
	apiKey     string
}

func Init(ctx context.Context, cfg *config.Config) error {
	parsedURL, err := url.Parse(cfg.APIURL)
	if err != nil {
		slog.ErrorContext(ctx, "Invalid API URL", "url", cfg.APIURL, "error", err)

		return fmt.Errorf("%w %q: %w", ErrInvalidAPIURL, cfg.APIURL, err)
	}

	if parsedURL.Scheme != "http" && parsedURL.Scheme != "https" {
		slog.ErrorContext(ctx, "Invalid API URL", "url", cfg.APIURL, "scheme", parsedURL.Scheme)

		return fmt.Errorf("%w %q: scheme must be http or https", ErrInvalidAPIURL, cfg.APIURL)
	}

	instance = &Client{
		httpClient: &http.Client{
			Timeout:   10 * time.Second,
			Transport: otelhttp.NewTransport(http.DefaultTransport),
		},
		baseURL: cfg.APIURL,
		apiKey:  cfg.APIKey,
	}

	return nil
}

func GetClient() *Client {
	return instance
}

func generateRequest[T any](
	ctx context.Context,
	method string,
	url string,
	body io.Reader,
) (T, error) {
	var result T

	req, err := http.NewRequestWithContext(
		ctx,
		method,
		instance.baseURL+url,
		body,
	)
	if err != nil {
		requestErr := fmt.Errorf("%w: %w", ErrCreateRequestFailed, err)
		telemetry.RecordError(ctx, requestErr, "create request failed")

		return result, requestErr
	}

	req.Header.Set("Authorization", "Bearer "+generateJWT(ctx))

	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Dbot/1.0")
	req.Header.Set("Content-Type", "application/json")

	resp, err := instance.httpClient.Do(req)
	if err != nil {
		callErr := fmt.Errorf("%w: %w", ErrCallFailed, err)
		telemetry.RecordError(ctx, callErr, "api call failed")

		return result, callErr
	}

	defer func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		statusErr := fmt.Errorf("%w: %d", ErrStatusCode, resp.StatusCode)
		telemetry.RecordError(ctx, statusErr, "api status")

		return result, statusErr
	}

	err = json.NewDecoder(resp.Body).Decode(&result)
	if err != nil {
		decodeErr := fmt.Errorf("%w: %w", ErrDecoding, err)
		telemetry.RecordError(ctx, decodeErr, "decode response failed")

		return result, decodeErr
	}

	return result, nil
}

func generateJWT(ctx context.Context) string {
	key := []byte(instance.apiKey)

	signer, err := jwt.NewSignerHS(jwt.HS256, key)
	if err != nil {
		slog.ErrorContext(ctx, "Error generating JWT", "error", err)
		telemetry.RecordError(ctx, err, "generate jwt failed")

		return ""
	}

	now := time.Now()
	claims := &jwt.RegisteredClaims{
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(30 * time.Second)),
		Subject:   "dbot",
	}

	builder := jwt.NewBuilder(signer)

	token, err := builder.Build(claims)
	if err != nil {
		slog.ErrorContext(ctx, "Error signing JWT", "error", err)
		telemetry.RecordError(ctx, err, "sign jwt failed")

		return ""
	}

	return token.String()
}

func (c *Client) GetUsers(ctx context.Context) ([]models.User, error) {
	return generateRequest[[]models.User](ctx, "GET", "/discord/bot/users", nil)
}

func (c *Client) GetUserByID(ctx context.Context, id string) (models.User, error) {
	return generateRequest[models.User](ctx, "GET", "/discord/bot/user/"+id, nil)
}

func (c *Client) GetIronMic(ctx context.Context) (models.IronMicResponse, error) {
	return generateRequest[models.IronMicResponse](ctx, "GET", "/discord/bot/ironmic", nil)
}

func (c *Client) GetOnlineATC(ctx context.Context) (models.OnlineData, error) {
	return generateRequest[models.OnlineData](ctx, "GET", "/online", nil)
}

func (c *Client) GetStaff(ctx context.Context) (models.Staff, error) {
	return generateRequest[models.Staff](ctx, "GET", "/controller/staff", nil)
}

func (c *Client) GetSplitGeojson(ctx context.Context) (models.SplitGeojson, error) {
	return generateRequest[models.SplitGeojson](ctx, "GET", "/split/geojson", nil)
}

func (c *Client) GetSplitOwnership(ctx context.Context) (models.SplitOwnership, error) {
	return generateRequest[models.SplitOwnership](ctx, "GET", "/split/ownership", nil)
}

func (c *Client) GetConfig(ctx context.Context, guildID string) (models.Config, error) {
	return generateRequest[models.Config](ctx, "GET", "/discord/bot/config/"+guildID, nil)
}

func (c *Client) GetConfigs(ctx context.Context) ([]models.Config, error) {
	return generateRequest[[]models.Config](ctx, "GET", "/discord/bot/configs", nil)
}

func (c *Client) UpdateConfig(ctx context.Context, guildID string, config *models.Config) (*models.Config, error) {
	buf := new(bytes.Buffer)

	err := json.NewEncoder(buf).Encode(&models.ConfigUpdate{
		IronMicMessageID:           config.IronMicConfig.MessageID,
		OnlineControllersMessageID: config.OnlineControllers.MessageID,
	})
	if err != nil {
		return config, err
	}

	return generateRequest[*models.Config](ctx, "PATCH", "/discord/bot/config/"+guildID, buf)
}
