package handler

import (
	"net/http"
	"sort"
	"strings"

	"github.com/Tencent/WeKnora/internal/errors"
	"github.com/Tencent/WeKnora/internal/logger"
	"github.com/Tencent/WeKnora/internal/models/discovery"
	modelruntime "github.com/Tencent/WeKnora/internal/models/runtime"
	"github.com/Tencent/WeKnora/internal/types"
	secutils "github.com/Tencent/WeKnora/internal/utils"
	"github.com/gin-gonic/gin"
)

// DiscoverModelsRequest asks what the vendor currently serves.
//
// The credential is either typed fresh (create flow: APIKey) or already stored
// on a row (edit flow: ModelID, resolved server-side so the browser never has
// to hold a secret it cannot read).
type DiscoverModelsRequest struct {
	Provider  string `json:"provider" binding:"required"`
	BaseURL   string `json:"base_url"`
	ModelType string `json:"model_type"` // chat / vllm / embedding / rerank / asr
	APIKey    string `json:"api_key"`
	// ModelID reuses the stored credential of an existing row.
	ModelID string `json:"model_id"`
	// CustomHeaders are the operator's extra headers on the row, so listing
	// sees the same gateway as the chat call.
	CustomHeaders map[string]string `json:"custom_headers"`
}

// DiscoveredModelDTO is one live upstream model, normalized for the picker.
type DiscoveredModelDTO struct {
	ID              string         `json:"id"`
	Name            string         `json:"name,omitempty"`
	Type            string         `json:"type"`
	ContextWindow   int            `json:"context_window,omitempty"`
	MaxOutputTokens int            `json:"max_output_tokens,omitempty"`
	Dimension       int            `json:"dimension,omitempty"`
	Vision          bool           `json:"vision,omitempty"`
	Reasoning       bool           `json:"reasoning,omitempty"`
	ThinkingLevels  []string       `json:"thinking_levels,omitempty"`
	API             string         `json:"api,omitempty"`
	Compat          map[string]any `json:"compat,omitempty"`
	Vendor          string         `json:"vendor,omitempty"`
	Preview         bool           `json:"preview,omitempty"`
}

// DiscoverModelsResponse carries the live list plus what was left out.
type DiscoverModelsResponse struct {
	Provider string               `json:"provider"`
	BaseURL  string               `json:"base_url"`
	Models   []DiscoveredModelDTO `json:"models"`
	// Hidden counts entries the upstream listed but this account may not call
	// (Copilot policy.state = disabled), so the UI can say "N 个不可用"
	// instead of silently showing a shorter list than the vendor does.
	Hidden int `json:"hidden"`
}

// modelTypeFromFrontend is the inverse of modelTypeToFrontend.
func modelTypeFromFrontend(raw string) (types.ModelType, bool) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "chat":
		return types.ModelTypeKnowledgeQA, true
	case "vllm":
		return types.ModelTypeVLLM, true
	case "embedding":
		return types.ModelTypeEmbedding, true
	case "rerank":
		return types.ModelTypeRerank, true
	case "asr":
		return types.ModelTypeASR, true
	default:
		return "", false
	}
}

// DiscoverModels godoc
// @Summary      拉取厂商当前可用的模型列表
// @Description  用给定（或已存的）凭证请求厂商的 GET /models，返回归一化后的模型条目，供「添加模型」下拉直接选择
// @Tags         模型管理
// @Accept       json
// @Produce      json
// @Param        request  body      DiscoverModelsRequest  true  "厂商与凭证"
// @Success      200      {object}  handler.DataResponse{data=DiscoverModelsResponse}  "可用模型列表"
// @Failure      400      {object}  errors.AppError  "参数错误 / 上游拒绝"
// @Security     Bearer
// @Security     ApiKeyAuth
// @Router       /models/catalog/discover [post]
func (h *ModelHandler) DiscoverModels(c *gin.Context) {
	ctx := c.Request.Context()

	var req DiscoverModelsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(errors.NewBadRequestError(err.Error()))
		return
	}

	provider, ok := modelruntime.Get(strings.TrimSpace(req.Provider))
	if !ok {
		_ = c.Error(errors.NewBadRequestError("unknown provider: " + req.Provider))
		return
	}
	if !provider.DiscoverModels {
		_ = c.Error(errors.NewBadRequestError(
			"provider does not expose a model list: " + provider.ID))
		return
	}

	modelType, ok := modelTypeFromFrontend(req.ModelType)
	if !ok {
		_ = c.Error(errors.NewBadRequestError("unsupported model type: " + req.ModelType))
		return
	}
	if !provider.SupportsType(modelType) {
		_ = c.Error(errors.NewBadRequestError(
			"provider " + provider.ID + " serves no " + req.ModelType + " models"))
		return
	}

	baseURL := strings.TrimSpace(req.BaseURL)
	if baseURL == "" {
		baseURL = provider.GetDefaultURL(modelType)
	}
	if baseURL == "" {
		_ = c.Error(errors.NewBadRequestError("Base URL is required to list models"))
		return
	}
	if err := secutils.ValidateURLForSSRF(baseURL); err != nil {
		logger.Warnf(ctx, "SSRF validation failed for model discovery BaseURL: %v", err)
		_ = c.Error(errors.NewBadRequestError(secutils.FormatSSRFError("Base URL", baseURL, err)))
		return
	}

	apiKey := strings.TrimSpace(req.APIKey)
	if apiKey == "" && req.ModelID != "" {
		model, err := h.service.GetModelByID(ctx, req.ModelID)
		if err != nil || model == nil {
			_ = c.Error(errors.NewBadRequestError("model not found: " + req.ModelID))
			return
		}
		apiKey = model.Parameters.APIKey
	}
	if apiKey == "" && provider.RequiresAuth {
		_ = c.Error(errors.NewBadRequestError("credential is required to list models"))
		return
	}

	headers := make(map[string]string, len(provider.Headers)+len(req.CustomHeaders))
	for k, v := range provider.Headers {
		headers[k] = v
	}
	for k, v := range req.CustomHeaders {
		headers[k] = v
	}

	models, err := discovery.List(ctx, discovery.Request{
		BaseURL: baseURL,
		APIKey:  apiKey,
		Auth:    provider.AuthStyleFor(provider.API),
		Headers: headers,
	})
	if err != nil {
		// The upstream's own answer (401 / 403 / 404 with its message) is the
		// useful part here: it names the real problem — wrong token, wrong
		// plan host, endpoint without /models — far better than "failed".
		logger.Warnf(ctx, "model discovery failed for %s at %s: %v",
			provider.ID, secutils.SanitizeForLog(baseURL), err)
		_ = c.Error(errors.NewBadRequestError(err.Error()))
		return
	}

	resp := DiscoverModelsResponse{Provider: provider.ID, BaseURL: baseURL}
	for _, m := range models {
		if m.Disabled {
			resp.Hidden++
			continue
		}
		if !discoveredModelFits(m, modelType) {
			continue
		}
		resp.Models = append(resp.Models, DiscoveredModelDTO{
			ID:              m.ID,
			Name:            m.Name,
			Type:            discoveredTypeName(m.Type, modelType),
			ContextWindow:   m.ContextWindow,
			MaxOutputTokens: m.MaxOutputTokens,
			Dimension:       m.Dimension,
			Vision:          m.Vision,
			Reasoning:       m.Reasoning,
			ThinkingLevels:  m.ThinkingLevels,
			API:             m.API,
			Compat:          m.Compat,
			Vendor:          m.Vendor,
			Preview:         m.Preview,
		})
	}
	// Preview families sorted last, then alphabetically: the list is stable
	// between refreshes and the stable families come first.
	sort.SliceStable(resp.Models, func(i, j int) bool {
		if resp.Models[i].Preview != resp.Models[j].Preview {
			return !resp.Models[i].Preview
		}
		return resp.Models[i].ID < resp.Models[j].ID
	})

	logger.Infof(ctx, "Model discovery for %s returned %d models (%d hidden)",
		provider.ID, len(resp.Models), resp.Hidden)

	c.JSON(http.StatusOK, gin.H{"success": true, "data": resp})
}

// discoveredModelFits decides whether an upstream entry belongs in the picker
// for the model type being edited.
//
// Embeddings are a separate capability upstream, so they are matched strictly.
// The chat and VLM pickers share one capability in this codebase (a VLM is a
// chat model that accepts images), and plain OpenAI-style listings report no
// capability at all — those are assigned the requested type, otherwise a
// gateway that omits `capabilities` would produce an empty picker.
func discoveredModelFits(m discovery.Model, wanted types.ModelType) bool {
	switch wanted {
	case types.ModelTypeEmbedding:
		return m.Type == "embedding"
	case types.ModelTypeKnowledgeQA, types.ModelTypeVLLM:
		return m.Type == "chat" || m.Type == ""
	default:
		return false
	}
}

// discoveredTypeName returns the frontend-facing type for a discovered entry,
// filling in the requested type when the upstream did not report one.
func discoveredTypeName(upstreamType string, wanted types.ModelType) string {
	if upstreamType != "" {
		return upstreamType
	}
	if wanted == types.ModelTypeEmbedding {
		return "embedding"
	}
	return "chat"
}
