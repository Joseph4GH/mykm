// Package providers registers GitHub Copilot's subscription-backed model API.
//
// Facts (verified 2026-12-13 against https://api.githubcopilot.com with a
// GitHub OAuth token minted by GitHub Copilot CLI 1.0.103):
//   - one host speaks the OpenAI wire format directly: POST
//     /chat/completions, POST /embeddings and GET /models all answer with
//     `Authorization: Bearer <github token>`. There is no /v1 prefix and no
//     extra Copilot API token in the path — the GitHub token obtained by
//     `copilot login` is the whole credential
//     (https://docs.github.com/en/copilot/reference/copilot-cli-reference/cli-command-reference).
//     Only OAuth user tokens work here: the ones the Copilot CLI app stores
//     (`gho_`) and the ones `gh auth login` mints through the browser
//     (`ghu_`/`gho_`). Personal access tokens — classic `ghp_` and
//     fine-grained `github_pat_` alike, whatever scopes they carry — are
//     rejected by this host with
//     `400 checking third-party user token: bad request: Personal Access
//     Tokens are not supported for this endpoint`. That is why `gh auth token`
//     is only a valid source when gh itself signed in via the browser: if the
//     environment authenticated gh with a PAT, the printed token fails here;
//   - the backend identifies the calling editor through
//     `Copilot-Integration-Id: vscode-chat` plus `Editor-Version` and
//     `Editor-Plugin-Version`. Those headers are required by every third-party
//     client (opencode, Zed) and are sent on all requests here. The User-Agent
//     is not inspected: the shared transport stamps its own and requests still
//     succeed;
//   - tokens are plan-routed. Individual seats resolve to
//     api.individual.githubcopilot.com, Copilot Business to
//     api.business.githubcopilot.com, Copilot Enterprise to
//     api.enterprise.githubcopilot.com, and api.githubcopilot.com is the
//     generic host every client used before that split
//     (https://github.blog/changelog/2026-03-02-network-configuration-changes-for-copilot-coding-agent-now-in-effect).
//     The generic host answers for individual seats; an enterprise network
//     that only allows the plan host must point Base URL at it, which is why
//     the address stays operator-editable instead of being derived;
//   - GET /models reports per-model `capabilities.limits`,
//     `supports.reasoning_effort`, `supports.vision` and
//     `supported_endpoints`. The newest families (gpt-6*, gpt-5.6*,
//     gpt-5.4-nano, mai-code-*, hawk-*) are `/responses`-only, so their catalog
//     entries route through the Responses protocol rather than Chat
//     Completions. Entries that require the Responses protocol carry
//     `"api": "openai-responses"` in the catalog;
//   - `max_tokens` and `max_completion_tokens` are both accepted by GPT models
//     (verified on gpt-4o), while `reasoning_effort` is rejected by models
//     whose `supports.reasoning_effort` list is empty ("does not support
//     reasoning effort"). The vendor therefore keeps the classic
//     `max_tokens` field, which every family on this facade accepts, and the
//     non-reasoning entries pin `thinking_format: none` in overrides.json;
//   - a seat is metered by its request quota, not per token, so catalog entries
//     carry no price.
//
// Unverified: the catalog was generated from the /models response of a
// `free_limited_copilot` seat. Plan-gated families resolve and render, but
// answer `model_not_supported` until the seat is entitled to them; that is a
// seat fact, not a wire-shape error. The Claude, Gemini and Kimi entries use
// the Chat Completions facade because /models lists that endpoint for them,
// but their sampling and reasoning behaviour on this facade is untested.
package providers

import (
	_ "embed"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
)

//go:embed assets/github-copilot.svg
var githubCopilotIcon []byte

// GithubCopilotID is the provider identifier stored on model rows.
const GithubCopilotID = "github-copilot"

// GithubCopilotBaseURL is the generic Copilot API host. Plan hosts serve the
// same paths and exist because enterprise networks allowlist them.
const GithubCopilotBaseURL = "https://api.githubcopilot.com"

// Plan-specific hosts published by GitHub for subscription-based routing.
const (
	GithubCopilotIndividualBaseURL = "https://api.individual.githubcopilot.com"
	GithubCopilotBusinessBaseURL   = "https://api.business.githubcopilot.com"
	GithubCopilotEnterpriseBaseURL = "https://api.enterprise.githubcopilot.com"
)

// Editor identity sent with every request; see the package comment.
const (
	copilotIntegrationID = "vscode-chat"
	copilotEditorVersion = "vscode/1.107.0"
	copilotPluginVersion = "copilot-chat/0.35.0"
)

func newGithubCopilotProvider() *Definition {
	return &Definition{
		ID:   GithubCopilotID,
		Name: "GitHub Copilot",
		Names: map[string]string{
			"zh-CN": "GitHub Copilot",
		},
		Description: "GitHub Copilot subscription models: gpt-4o, gpt-4.1, " +
			"claude-sonnet-5.5, gemini-4-argon, kimi-k3, text-embedding-3-small, etc.",
		Descriptions: map[string]string{
			"zh-CN": "GitHub Copilot 订阅模型：gpt-4o、gpt-4.1、claude-sonnet-5.5、" +
				"gemini-4-argon、kimi-k3、text-embedding-3-small 等",
		},
		Website:      "https://github.com/features/copilot",
		Icon:         githubCopilotIcon,
		API:          api.APIOpenAICompletions,
		Order:        43,
		RequiresAuth: true,
		Auth:         AuthBearer,
		// Which models a seat may call is decided by the plan, so the editor
		// asks /models instead of shipping a snapshot: the live answer also
		// carries the protocol each family speaks and its token limits.
		DiscoverModels: true,
		URLPatterns: []string{
			"api.githubcopilot.com",
			"api.individual.githubcopilot.com",
			"api.business.githubcopilot.com",
			"api.enterprise.githubcopilot.com",
		},
		DefaultBaseURLs: map[types.ModelType]string{
			types.ModelTypeKnowledgeQA: GithubCopilotBaseURL,
			types.ModelTypeVLLM:        GithubCopilotBaseURL,
			types.ModelTypeEmbedding:   GithubCopilotBaseURL,
		},
		// No rerank and no speech-to-text: neither appears in the /models
		// capability set or in the Copilot API surface.
		ModelTypes: []types.ModelType{
			types.ModelTypeKnowledgeQA,
			types.ModelTypeVLLM,
			types.ModelTypeEmbedding,
		},
		Headers: map[string]string{
			"Copilot-Integration-Id": copilotIntegrationID,
			"Editor-Version":         copilotEditorVersion,
			"Editor-Plugin-Version":  copilotPluginVersion,
		},
		CredentialLabels: []CredentialLabel{{
			Label:       "GitHub token",
			Labels:      map[string]string{"zh-CN": "GitHub Token（Copilot 订阅凭证）"},
			Placeholder: "gho_… / ghu_…",
			Hint: "Paste the OAuth token that `copilot login` stored — on macOS " +
				"`security find-generic-password -s github-copilot-app -w` prints it. " +
				"`gh auth token` works only when gh itself signed in through the browser " +
				"(the token starts with gho_ or ghu_). Personal access tokens — ghp_ and " +
				"github_pat_ alike — are refused by this endpoint with 400 " +
				"「Personal Access Tokens are not supported for this endpoint」. " +
				"Run `copilot login` first when no login exists. " +
				"Copilot Business / Enterprise seats behind a host-restricted network must " +
				"set Base URL to https://api.business.githubcopilot.com or " +
				"https://api.enterprise.githubcopilot.com.",
			Hints: map[string]string{
				"zh-CN": "填 `copilot login` 保存的 OAuth token —— macOS 可直接用 " +
					"`security find-generic-password -s github-copilot-app -w` 读取。" +
					"`gh auth token` 仅在 gh 本身通过浏览器登录时可用（token 以 gho_ 或 ghu_ 开头）；" +
					"个人访问令牌（ghp_ 与 github_pat_ 都算）会被该接口直接拒绝：" +
					"400「Personal Access Tokens are not supported for this endpoint」。" +
					"本机还没有登录态时，先执行一次 `copilot login`。" +
					"若订阅为 Business / Enterprise 且网络只放行专用主机，请把 Base URL 改成 " +
					"https://api.business.githubcopilot.com 或 https://api.enterprise.githubcopilot.com。",
			},
			Required: true,
		}},
		Compat: VendorCompat{
			OpenAICompletions: api.OpenAICompletionsCompat{
				// max_tokens is the field the whole mixed family accepts; the
				// Responses-only entries carry their own budget field through
				// the Responses protocol.
				MaxTokensField: api.Ptr("max_tokens"),
				// Thinking is opt-in per model: the vendor default is "none"
				// and the reasoning entries turn on the OpenAI effort dialect
				// in overrides.json, because gpt-4o and friends reject
				// reasoning_effort outright.
				ThinkingFormat: api.Ptr(api.ThinkingFormatNone),
				// Copilot keeps no prompts server-side and does not document
				// prompt-cache counters; nothing is sent for either.
				SupportsStore:         api.Ptr(false),
				PromptCacheAccounting: api.Ptr(false),
			},
			Embeddings: api.EmbeddingsCompat{
				// text-embedding-3-small / ada-002 are served through the same
				// facade; the dimension is declared per catalog entry.
				RequestTimeout: api.Ptr(60),
			},
		},
	}
}
