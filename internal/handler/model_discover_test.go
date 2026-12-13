package handler

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Tencent/WeKnora/internal/middleware"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// stubDiscoverModelService serves only the credential lookup the discover
// handler performs on an existing row.
type stubDiscoverModelService struct {
	interfaces.ModelService
	model *types.Model
}

func (s *stubDiscoverModelService) GetModelByID(_ context.Context, id string) (*types.Model, error) {
	if s.model == nil || s.model.ID != id {
		return nil, assert.AnError
	}
	return s.model, nil
}

// copilotModelsPayload mirrors the shape GitHub Copilot answers on GET /models:
// capability metadata, per-family endpoints, and a policy state per entry.
const copilotModelsPayload = `{
  "data": [
    {
      "id": "gpt-4o",
      "name": "gpt-4o",
      "capabilities": {
        "type": "chat",
        "limits": {"max_context_window_tokens": 128000, "max_output_tokens": 4096},
        "supports": {"vision": true}
      },
      "supported_endpoints": ["/chat/completions"]
    },
    {
      "id": "gpt-5.6-luna",
      "name": "GPT-5.6 Luna",
      "capabilities": {
        "type": "chat",
        "limits": {"max_context_window_tokens": 328000, "max_output_tokens": 128000},
        "supports": {"vision": true, "reasoning_effort": ["low", "medium", "high"]}
      },
      "supported_endpoints": ["/responses"],
      "preview": true
    },
    {
      "id": "kimi-k3",
      "capabilities": {
        "type": "chat",
        "supports": {"reasoning_effort": ["low", "medium"]}
      },
      "supported_endpoints": ["/chat/completions", "/v1/messages"]
    },
    {
      "id": "text-embedding-3-small",
      "name": "Embedding V3 small",
      "capabilities": {"type": "embeddings"}
    },
    {
      "id": "gpt-6-luna-decisions",
      "capabilities": {"type": "decisions"}
    },
    {
      "id": "gpt-4o-retired",
      "capabilities": {"type": "chat"},
      "policy": {"state": "disabled"}
    }
  ]
}`

// newDiscoverTestRouter spins up a fake upstream with the given answer and a
// router that calls DiscoverModels with a tenant in context. The returned URL
// is the base URL the request body must carry.
func newDiscoverTestRouter(
	t *testing.T,
	upstreamStatus int,
	payload string,
	svc interfaces.ModelService,
) (*gin.Engine, string) {
	t.Helper()
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The listing call must carry the provider's editor identity headers,
		// the same ones the chat call sends, and the row's credential.
		assert.Equal(t, "vscode-chat", r.Header.Get("Copilot-Integration-Id"))
		assert.Equal(t, "Bearer gho_test", r.Header.Get("Authorization"))
		assert.Equal(t, "/models", r.URL.Path)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(upstreamStatus)
		_, _ = w.Write([]byte(payload))
	}))
	t.Cleanup(upstream.Close)

	// The discovery call goes through the SSRF-safe dialer, which rejects
	// loopback unless the test whitelists it.
	secutils.SetSSRFWhitelistFromRaw("127.0.0.1")
	t.Cleanup(func() { secutils.SetSSRFWhitelistFromRaw("") })

	gin.SetMode(gin.TestMode)
	router := gin.New()
	// Mirrors the production stack: handlers report failures through c.Error and
	// this middleware turns them into the JSON body + status the client sees.
	router.Use(middleware.ErrorHandler())
	h := NewModelHandler(svc)
	router.POST("/models/catalog/discover", func(c *gin.Context) {
		c.Set(types.TenantIDContextKey.String(), uint64(1))
		h.DiscoverModels(c)
	})
	return router, upstream.URL
}

func discoverRequest(
	t *testing.T,
	router *gin.Engine,
	body map[string]any,
) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	raw, err := json.Marshal(body)
	require.NoError(t, err)
	req := httptest.NewRequest(http.MethodPost, "/models/catalog/discover", bytes.NewReader(raw))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	var envelope map[string]any
	if rec.Body.Len() > 0 {
		_ = json.Unmarshal(rec.Body.Bytes(), &envelope)
	}
	return rec, envelope
}

func TestDiscoverModelsFiltersAndNormalizesUpstreamList(t *testing.T) {
	router, upstreamURL := newDiscoverTestRouter(t, http.StatusOK, copilotModelsPayload, &stubDiscoverModelService{})

	rec, envelope := discoverRequest(t, router, map[string]any{
		"provider":   "github-copilot",
		"model_type": "chat",
		"base_url":   upstreamURL,
		"api_key":    "gho_test",
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())

	data := envelope["data"].(map[string]any)
	models := data["models"].([]any)
	require.Len(t, models, 3, "chat entries only: decisions and disabled rows are dropped")

	ids := make([]string, 0, len(models))
	for _, raw := range models {
		ids = append(ids, raw.(map[string]any)["id"].(string))
	}
	assert.ElementsMatch(t, []string{"gpt-4o", "gpt-5.6-luna", "kimi-k3"}, ids)

	// Preview families sort last so stable models come first in the picker.
	assert.Equal(t, "gpt-5.6-luna", ids[len(ids)-1])

	byID := map[string]map[string]any{}
	for _, raw := range models {
		m := raw.(map[string]any)
		byID[m["id"].(string)] = m
	}

	responsesOnly := byID["gpt-5.6-luna"]
	assert.Equal(t, "openai-responses", responsesOnly["api"])
	assert.Equal(t, float64(328000), responsesOnly["context_window"])
	assert.Equal(t, float64(128000), responsesOnly["max_output_tokens"])
	assert.Equal(t, true, responsesOnly["vision"])
	assert.Equal(t, true, responsesOnly["reasoning"])

	// Chat Completions models keep the vendor default protocol but carry the
	// effort overlay the upstream advertised.
	completions := byID["kimi-k3"]
	assert.Nil(t, completions["api"])
	compat := completions["compat"].(map[string]any)
	assert.Equal(t, "openai", compat["thinking_format"])
	assert.Equal(t, true, compat["supports_reasoning_effort"])

	// gpt-4o advertises no effort levels, so it must not get an overlay that
	// would make the backend send a field it rejects.
	assert.Nil(t, byID["gpt-4o"]["compat"])

	assert.Equal(t, float64(1), data["hidden"], "policy.state=disabled is counted, not listed")
}

func TestDiscoverModelsFiltersEmbeddings(t *testing.T) {
	router, upstreamURL := newDiscoverTestRouter(t, http.StatusOK, copilotModelsPayload, &stubDiscoverModelService{})

	rec, envelope := discoverRequest(t, router, map[string]any{
		"provider":   "github-copilot",
		"model_type": "embedding",
		"base_url":   upstreamURL,
		"api_key":    "gho_test",
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	models := envelope["data"].(map[string]any)["models"].([]any)
	require.Len(t, models, 1)
	entry := models[0].(map[string]any)
	assert.Equal(t, "text-embedding-3-small", entry["id"])
	assert.Equal(t, "embedding", entry["type"])
}

func TestDiscoverModelsReusesStoredCredential(t *testing.T) {
	svc := &stubDiscoverModelService{model: &types.Model{
		ID:   "model-1",
		Name: "gpt-4o",
		Type: types.ModelTypeKnowledgeQA,
		Parameters: types.ModelParameters{
			Provider: "github-copilot",
			BaseURL:  "https://api.githubcopilot.com",
			APIKey:   "gho_test",
		},
	}}
	router, upstreamURL := newDiscoverTestRouter(t, http.StatusOK, copilotModelsPayload, svc)

	// Edit mode: the browser sends no key, only the row id.
	rec, _ := discoverRequest(t, router, map[string]any{
		"provider":   "github-copilot",
		"model_type": "chat",
		"base_url":   upstreamURL,
		"model_id":   "model-1",
	})
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
}

func TestDiscoverModelsSurfacesUpstreamRejection(t *testing.T) {
	router, upstreamURL := newDiscoverTestRouter(t, http.StatusUnauthorized,
		`{"message":"Bad credentials"}`, &stubDiscoverModelService{})

	rec, _ := discoverRequest(t, router, map[string]any{
		"provider":   "github-copilot",
		"model_type": "chat",
		"base_url":   upstreamURL,
		"api_key":    "gho_test",
	})
	require.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "401")
	assert.Contains(t, rec.Body.String(), "Bad credentials")
}

func TestDiscoverModelsRejectsProviderWithoutDiscovery(t *testing.T) {
	router, upstreamURL := newDiscoverTestRouter(t, http.StatusOK, copilotModelsPayload, &stubDiscoverModelService{})

	rec, _ := discoverRequest(t, router, map[string]any{
		"provider":   "anthropic",
		"model_type": "chat",
		"base_url":   upstreamURL,
		"api_key":    "sk-test",
	})
	require.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, rec.Body.String(), "does not expose a model list")
}
