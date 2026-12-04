package zauapi

import (
	"context"
	"encoding/json"
	"time"

	"net/http"
	httpTest "net/http/httptest"
	"strings"
	"testing"

	"github.com/cristalhq/jwt/v5"
	"github.com/vzauartcc/dbot/internal/api/models"
	"github.com/vzauartcc/dbot/internal/config"
)

func initClient(t *testing.T, srvURL string) {
	t.Helper()

	err := Init(context.Background(), &config.Config{APIURL: srvURL, APIKey: "testkey"})
	if err != nil {
		t.Fatalf("Init() error = %v", err)
	}
}

// Test successful GetUsers call with correct headers and JSON decoding.
func TestGetUsersSuccess(t *testing.T) {
	t.Setenv("LOCAL_DEV_ENVIRONMENT", "true")

	var capturedReq *http.Request

	srv := httpTest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		capturedReq = req
		users := []models.User{{CID: 1, FirstName: "John", LastName: "Doe", DiscordID: "123"}}
		b, _ := json.Marshal(users)

		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write(b)
	}))
	defer srv.Close()

	initClient(t, srv.URL)

	client := GetClient()

	got, err := client.GetUsers(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v\n", err)
	}

	if len(got) == 0 || got[0].FirstName != "John" {
		t.Errorf("expected user John Doe, got %+v\n", got)
	}

	if capturedReq.Method != http.MethodGet {
		t.Fatalf("method %s not GET\n", capturedReq.Method)
	}

	expectedPath := "/discord/bot/users"
	if capturedReq.URL.Path != expectedPath {
		t.Errorf("expected path %s, got %s\n", expectedPath, capturedReq.URL.Path)
	}

	auth := strings.ReplaceAll(capturedReq.Header.Get("Authorization"), "Bearer ", "")

	validateJWT(t, "testkey", auth)
}

// Test that non-200 status returns ErrStatusCode error with code.
func TestGetUsersBadStatus(t *testing.T) {
	t.Setenv("LOCAL_DEV_ENVIRONMENT", "true")

	srv := httpTest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()

	initClient(t, srv.URL)

	_, err := GetClient().GetUsers(context.Background())
	if err == nil || !strings.Contains(err.Error(), "api returned bad status") {
		t.Fatalf("expected ErrStatusCode error, got %v\n", err)
	}
}

// Test that malformed JSON returns ErrDecoding.
func TestGetUsersBadJSON(t *testing.T) {
	t.Setenv("LOCAL_DEV_ENVIRONMENT", "true")

	srv := httpTest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, _ *http.Request) {
		writer.WriteHeader(http.StatusOK)
		_, _ = writer.Write([]byte("{invalid}"))
	}))
	defer srv.Close()

	initClient(t, srv.URL)

	_, err := GetClient().GetUsers(context.Background())
	if err == nil || !strings.Contains(err.Error(), "api returned invalid json") {
		t.Fatalf("expected ErrDecoding error, got %v\n", err)
	}
}

// Test GetUserByID success.
func TestGetUserByIDSuccess(t *testing.T) {
	t.Setenv("LOCAL_DEV_ENVIRONMENT", "true")

	var capturedReq *http.Request

	srv := httpTest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		capturedReq = req
		user := models.User{CID: 2, FirstName: "Alice", LastName: "Smith", DiscordID: "456"}
		b, _ := json.Marshal(user)

		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write(b)
	}))
	defer srv.Close()

	initClient(t, srv.URL)

	got, err := GetClient().GetUserByID(context.Background(), "2")
	if err != nil {
		t.Fatalf("unexpected error: %v\n", err)
	}

	if got.FirstName != "Alice" || got.DiscordID != "456" {
		t.Errorf("expected Alice Smith got %+v\n", got)
	}

	expectedPath := "/discord/bot/user/2"
	if capturedReq.URL.Path != expectedPath {
		t.Fatalf("path %s not expected %s\n", capturedReq.URL.Path, expectedPath)
	}
}

// Test GetUserByID non-200.
func TestGetUserByIDBadStatus(t *testing.T) {
	t.Setenv("LOCAL_DEV_ENVIRONMENT", "true")

	srv := httpTest.NewServer(
		http.HandlerFunc(
			func(writer http.ResponseWriter, _ *http.Request) { writer.WriteHeader(http.StatusNotFound) },
		),
	)
	defer srv.Close()

	initClient(t, srv.URL)

	_, err := GetClient().GetUserByID(context.Background(), "2")
	if err == nil || !strings.Contains(err.Error(), "api returned bad status") {
		t.Fatalf("expected ErrStatusCode, got %v\n", err)
	}
}

// Test GetIronMic success.
func TestGetIronMicSuccess(t *testing.T) {
	t.Setenv("LOCAL_DEV_ENVIRONMENT", "true")

	var capturedReq *http.Request

	srv := httpTest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		capturedReq = req
		resp := models.IronMicResponse{
			Results: models.IronMicResult{},
			Period:  models.ActivityPeriod{},
		}
		b, _ := json.Marshal(resp)

		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write(b)
	}))
	defer srv.Close()

	initClient(t, srv.URL)

	_, err := GetClient().GetIronMic(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v\n", err)
	}

	expectedPath := "/discord/bot/ironmic"
	if capturedReq == nil || capturedReq.URL.Path != expectedPath {
		t.Errorf("path %s expected %s", capturedReq.URL.Path, expectedPath)
	}
}

// Test GetOnlineATC success.
func TestGetOnlineATCSuccess(t *testing.T) {
	t.Setenv("LOCAL_DEV_ENVIRONMENT", "true")

	var capturedReq *http.Request

	srv := httpTest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		capturedReq = req
		resp := models.OnlineData{Pilots: nil, Controllers: []models.OnlineController{{CID: 1}}}
		b, _ := json.Marshal(resp)

		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write(b)
	}))
	defer srv.Close()

	initClient(t, srv.URL)

	_, err := GetClient().GetOnlineATC(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v\n", err)
	}

	expectedPath := "/online"
	if capturedReq == nil || capturedReq.URL.Path != expectedPath {
		t.Errorf("path %s expected %s\n", capturedReq.URL.Path, expectedPath)
	}
}

// Test GetStaff success.
func TestGetStaffSuccess(t *testing.T) {
	t.Setenv("LOCAL_DEV_ENVIRONMENT", "true")

	var capturedReq *http.Request

	srv := httpTest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, req *http.Request) {
		capturedReq = req
		resp := models.Staff{ATM: models.StaffPosition{Title: "admin", Code: "A"}}
		b, _ := json.Marshal(resp)

		writer.Header().Set("Content-Type", "application/json")
		_, _ = writer.Write(b)
	}))
	defer srv.Close()

	initClient(t, srv.URL)

	_, err := GetClient().GetStaff(context.Background())
	if err != nil {
		t.Fatalf("unexpected error: %v\n", err)
	}

	expectedPath := "/controller/staff"
	if capturedReq == nil || capturedReq.URL.Path != expectedPath {
		t.Errorf("path %s expected %s\n", capturedReq.URL.Path, expectedPath)
	}
}

// Test JWT generation.
func TestGenerateJWT(t *testing.T) {
	testKey := "super-secret-test-key"

	err := Init(context.Background(), &config.Config{APIURL: "http://localhost", APIKey: testKey})
	if err != nil {
		t.Fatalf("Init() error = %v", err)
	}

	tokenStr := generateJWT(context.Background())

	if tokenStr == "" {
		t.Fatal("Expected token string, got empty string\n")
	}

	validateJWT(t, testKey, tokenStr)
}

func validateJWT(t *testing.T, key, tokenStr string) {
	verifier, err := jwt.NewSignerHS(jwt.HS256, []byte(key))
	if err != nil {
		t.Fatalf("Failed to create verifier: %v\n", err)
	}

	token, err := jwt.Parse([]byte(tokenStr), verifier)
	if err != nil {
		t.Fatalf("Failed to parse/verify token: %v\n", err)
	}

	var claims jwt.RegisteredClaims

	err = token.DecodeClaims(&claims)
	if err != nil {
		t.Fatalf("Failed to decode claims: %v\n", err)
	}

	if claims.Subject != "dbot" {
		t.Errorf("Expected subject 'dbot', got '%s'\n", claims.Subject)
	}

	if claims.IssuedAt == nil {
		t.Error("Expected iat claim, got nil\n")
	} else if claims.ExpiresAt == nil {
		t.Error("Expected exp claim, got nil\n")
	} else {
		lifespan := claims.ExpiresAt.Time.Sub(claims.IssuedAt.Time)
		if lifespan <= 0 || lifespan > 60*time.Second {
			t.Errorf("Expected lifespan in (0s, 60s], got %s\n", lifespan)
		}

		if age := time.Since(claims.IssuedAt.Time); age > 65*time.Second {
			t.Errorf("Expected token age <= 65s, got %s\n", age)
		}
	}

	if !claims.IsValidAt(time.Now()) {
		t.Error("Token is already expired or invalid\n")
	}
}
