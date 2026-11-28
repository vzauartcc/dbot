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
	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
)

var (
	instance               *Client
	ErrCreateRequestFailed = errors.New("create request failed")
	ErrCallFailed          = errors.New("api call failed")
	ErrStatusCode          = errors.New("api returned bad status")
	ErrDecoding            = errors.New("api returned invalid json")
)

type Client struct {
	httpClient *http.Client
	baseURL    string
	apiKey     string
}

func Init() {
	cfg, err := config.ParseConfig()
	if err != nil {
		slog.Error("Failed to parse config", "error", err)
		panic(err)
	}

	u, err := url.Parse(cfg.APIURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		slog.Error("Invalid API URL", "error", err)
		panic(err)
	}

	instance = &Client{
		httpClient: &http.Client{
			Timeout:   10 * time.Second,
			Transport: otelhttp.NewTransport(http.DefaultTransport),
		},
		baseURL: cfg.APIURL,
		apiKey:  cfg.APIKey,
	}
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
		return result, fmt.Errorf("%w: %w", ErrCreateRequestFailed, err)
	}

	req.Header.Set("Authorization", "Bearer "+generateJWT())

	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "Dbot/1.0")
	req.Header.Set("Content-Type", "application/json")

	resp, err := instance.httpClient.Do(req)
	if err != nil {
		return result, fmt.Errorf("%w: %w", ErrCallFailed, err)
	}

	defer func() {
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
	}()

	if resp.StatusCode != http.StatusOK {
		return result, fmt.Errorf("%w: %d", ErrStatusCode, resp.StatusCode)
	}

	err = json.NewDecoder(resp.Body).Decode(&result)
	if err != nil {
		return result, fmt.Errorf("%w: %w", ErrDecoding, err)
	}

	return result, nil
}

func generateJWT() string {
	key := []byte(instance.apiKey)

	signer, err := jwt.NewSignerHS(jwt.HS256, key)
	if err != nil {
		slog.Error("Error generating JWT", "error", err)

		return ""
	}

	claims := &jwt.RegisteredClaims{
		ExpiresAt: jwt.NewNumericDate(time.Now().Add(30 * time.Second)),
		Subject:   "dbot",
	}

	builder := jwt.NewBuilder(signer)

	token, err := builder.Build(claims)
	if err != nil {
		slog.Error("Error signing JWT", "error", err)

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
