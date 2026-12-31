// Package llm defines the LLMConnectorAPI view-scoped accessor. The
// concrete implementation is wired by the llm-connector mission.
package llm

import (
	"context"
	"errors"
	"time"
)

// Redacted is the display-safe credential view carried over the RPC
// boundary (credential-store-01KQ8TDD WP05). It mirrors
// core/credstore.Redacted but is declared here so this package does
// not take a hard dependency on credstore. Raw credential bytes never
// appear in this struct (DIRECTIVE_001 / FR-006).
type Redacted struct {
	// Display is the human-readable redacted form (e.g. "sk-a…d4f9").
	Display string `json:"display"`
	// Kind is the CredentialReference.Kind string ("keychain", "env", …).
	Kind string `json:"kind"`
	// Locator is the redaction-safe reference ID — NOT the raw locator.
	Locator string `json:"locator"`
}

// Provider is reference-only metadata about a configured LLM provider.
// Credentials live behind secrets-keychain — never returned here.
type Provider struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Tier  string `json:"tier"`
	Kind  string `json:"kind,omitempty"`
	Model string `json:"model"`
	// Models is the authorised set; chat surfaces use it to populate
	// the mid-conversation model switcher. Empty => single-model row
	// — UI falls back to [Model].
	Models []string `json:"models,omitempty"`
	// ModelInfos carries capability metadata (contextWindow, etc.) for
	// each entry in Models. Parallel by position; may be shorter than
	// Models when capability data is unavailable for a given model.
	ModelInfos []ModelInfo `json:"modelInfos,omitempty"`
	// Region is non-empty for kinds that require it (bedrock today).
	Region string `json:"region,omitempty"`
	// Cred surfaces the indirect-reference shape so the UI can render
	// edit forms without storing the original kind elsewhere. The
	// locator is intentionally NOT a credential value — it's the
	// keychain entry name or AWS profile name.
	Cred CredentialReference `json:"cred,omitempty"`
	// Redaction carries the display-safe credential view populated by
	// credstore.Peek (WP05). The wire payload never carries raw key
	// material — consumers read Redaction.Display for UI rendering.
	Redaction Redacted `json:"redaction,omitempty"`
	// Source is "bundle" or "personal" — the UI surfaces this so users
	// know whether a provider came from a signed bundle or their own
	// providers.json store.
	Source string `json:"source,omitempty"`
	// Validated mirrors the most-recent TestProvider outcome for
	// rendering the row's status pill. Reset to false on AddProvider.
	Validated bool `json:"validated,omitempty"`
}

// CredentialReference is the indirect reference shape carried over the
// frontend RPC boundary. Mirrors core/llm.CredentialReference but is
// duplicated here so the rpc surface does not depend on the connector
// package directly. The bindings layer translates between the two.
//
// CredentialReference values that the personal store accepts MUST have
// kind="keychain"; plaintext credentials never appear in this struct.
type CredentialReference struct {
	Kind    string `json:"kind"`
	Locator string `json:"locator"`
	// Source is local | user_sync | org | team; empty means local
	// (provider-credentials-client-01PCCLI01 B1).
	Source string `json:"source,omitempty"`
	// CredentialID is the Fleet credential id for a Fleet source. An
	// identifier, never key material.
	CredentialID string `json:"credentialId,omitempty"`
}

// CredentialKey is one key a provider profile can use, as the Providers
// view lists it (§7a H2: many keys per provider, each labelled by scope).
// Display metadata only: no key material and no keychain locator.
type CredentialKey struct {
	ID             string   `json:"id"`
	Provider       string   `json:"provider"`
	Source         string   `json:"source"`
	ScopeName      string   `json:"scopeName,omitempty"`
	ProfileIDs     []string `json:"profileIds"`
	OrgDefault     bool     `json:"orgDefault,omitempty"`
	TeamDefault    bool     `json:"teamDefault,omitempty"`
	Preselected    bool     `json:"preselected,omitempty"`
	UserSelectable bool     `json:"userSelectable"`
}

// AddProviderInput is the payload accepted by AddProvider. Mirrors the
// minimal subset of llm.ProviderProfile needed to drive the personal
// store from the UI.
type AddProviderInput struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Kind  string `json:"kind"`
	Model string `json:"model"`
	// Models is the full set of models the user authorised on this
	// provider. The first entry is the default; the chat-surface
	// model-switcher picks the rest at call time. When empty the
	// backend falls back to [Model] for legacy single-model rows.
	Models []string            `json:"models,omitempty"`
	Region string              `json:"region,omitempty"`
	Cred   CredentialReference `json:"cred"`
	// PlaintextAPIKey is consumed by the bindings layer: it is written
	// to the OS keychain under Cred.Locator and then zeroed before any
	// further processing. The personal store never sees this field.
	PlaintextAPIKey string `json:"plaintextApiKey,omitempty"`
}

// TestResult is the structured outcome of TestProvider. The frontend
// renders Success as a pill and Message inline.
type TestResult struct { // privacy-allow: domain type, not a test fixture
	Success   bool   `json:"success"`
	LatencyMS int    `json:"latency_ms"`
	Message   string `json:"message"`
}

// ModelInfo is the user-pickable model entry returned by ListModels.
// Mirrors core/llm.ModelInfo for the rpc-frontend boundary.
type ModelInfo struct {
	ID            string `json:"id"`
	DisplayName   string `json:"displayName"`
	Description   string `json:"description,omitempty"`
	ContextWindow int    `json:"contextWindow,omitempty"` // max tokens; 0 = unknown
	// MaxOutputTokens is the provider's hard cap on tokens in a single
	// response. 0 / missing means unknown — the UI should not render an
	// explicit cap in that case (backend-context-window-length-01KQ8TD3 WP01).
	MaxOutputTokens int `json:"maxOutputTokens,omitempty"`
	// SupportsPromptCache is true when requests for this model carry
	// explicit cache_control markers (tool-context-budget-01TCBUD01 WP05):
	// the model picker's and session MODEL row's "caches prompts" badge.
	// See modelCachesPrompts for how it is derived.
	SupportsPromptCache bool `json:"supportsPromptCache,omitempty"`
}

// AttachmentLimitsView is the wire-safe view of capabilities.AttachmentDescriptor
// returned by GetAttachmentLimits. Zero values mean "unknown/unbounded".
// All byte caps are in bytes; pixel caps are in pixels (W×H).
// (multimodal-io-01KQ8TDF WP04 / FR-007)
type AttachmentLimitsView struct {
	ImageInput              bool     `json:"imageInput"`
	DocumentInput           bool     `json:"documentInput"`
	MaxImageBytes           int64    `json:"maxImageBytes,omitempty"`
	MaxDocumentBytes        int64    `json:"maxDocumentBytes,omitempty"`
	MaxImageCountPerMessage int      `json:"maxImageCountPerMessage,omitempty"`
	MaxImagePixels          int64    `json:"maxImagePixels,omitempty"`
	MaxDocumentPages        int      `json:"maxDocumentPages,omitempty"`
	ImageInputMimeTypes     []string `json:"imageInputMimeTypes,omitempty"`
	DocumentInputMimeTypes  []string `json:"documentInputMimeTypes,omitempty"`
}

// RotationResult is the structured outcome of TestAndRotateKey.
// (provider-keychain-rotation-01KQ8TD9 WP04)
type RotationResult struct {
	Success         bool      `json:"success"`
	Message         string    `json:"message,omitempty"`
	LatencyMS       int       `json:"latency_ms"`
	TestedAt        time.Time `json:"tested_at"`
	// AutoResumeToken is the sub_id of the paused chat turn, populated
	// when the test passed AND a paused turn exists for this profile.
	// Empty when no paused turn exists or when auto-resume is disabled.
	AutoResumeToken string `json:"auto_resume_token,omitempty"`
}

// LocalRuntimeInfo is the wire-safe view of a detected local runtime.
// (local-model-runtimes-01KQ8VMZ WP04)
type LocalRuntimeInfo struct {
	Kind           string             `json:"kind"`
	Name           string             `json:"name"`
	Running        bool               `json:"running"`
	Installed      bool               `json:"installed"`
	DefaultBaseURL string             `json:"defaultBaseURL"`
	Port           int                `json:"port"`
	Models         []LocalRuntimeModel `json:"models,omitempty"`
}

// LocalRuntimeModel is a model offered by a local runtime.
// (local-model-runtimes-01KQ8VMZ WP04)
type LocalRuntimeModel struct {
	ID          string  `json:"id"`
	DisplayName string  `json:"displayName"`
	SizeBytes   int64   `json:"sizeBytes,omitempty"`
	QuantLevel  string  `json:"quantLevel,omitempty"`
	ParamCount  float64 `json:"paramCount,omitempty"`
}

// LocalRuntimeConfigResult is returned by AutoConfigureLocalRuntime on
// success. It carries the newly-created provider profile ID and the
// resolved model list.
// (local-model-runtimes-01KQ8VMZ WP04)
type LocalRuntimeConfigResult struct {
	ProviderID string             `json:"providerId"`
	Name       string             `json:"name"`
	Models     []LocalRuntimeModel `json:"models"`
}

// LLMConnectorAPI is the view-scoped accessor for provider metadata and
// streams. Implementations MUST be safe for concurrent use.
//
// StartStream takes a profile (provider) id and the session id the
// completion is attached to. The chat-ui mission added the second arg
// so per-token chunks can be correlated to the caller-side message
// without smuggling state through the subscription id.
type LLMConnectorAPI interface {
	ListProviders(ctx context.Context) ([]Provider, error)
	// StartStream opens a streaming generation for the given session.
	// modelOverride, when non-empty, must be in the profile's authorised
	// model set; the registry validates and substitutes prof.Model
	// before dispatch. Empty => use the profile default.
	StartStream(ctx context.Context, profileID, sessionID, modelOverride string) (subscriptionID string, err error)
	StopStream(ctx context.Context, subscriptionID string) error

	// AddProvider persists a personal provider profile. The supplied
	// PlaintextAPIKey (if any) MUST be written to the OS keychain by
	// the implementation and zeroed before returning. Only the
	// CredentialReference is persisted in providers.json.
	AddProvider(ctx context.Context, in AddProviderInput) error
	// UpdateProvider replaces an existing personal provider profile.
	// PlaintextAPIKey is OPTIONAL — when empty, the keychain entry is
	// left untouched so users can edit model/region without re-entering
	// the credential. The profile id must already exist; bundle-derived
	// profiles are not editable through this surface.
	UpdateProvider(ctx context.Context, in AddProviderInput) error
	// RemoveProvider deletes the personal provider with the given ID.
	// Bundle-derived profiles are not removable through this surface.
	RemoveProvider(ctx context.Context, id string) error
	// TestProvider performs a small probe call (ListModels-equivalent
	// or 1-token completion) to verify the credential resolves and the
	// provider API responds. Errors classified as transient retain
	// Success=false but populate Message.
	TestProvider(ctx context.Context, id string) (TestResult, error)

	// ListModels probes the provider for the set of models the supplied
	// credential can call. The plaintext key is consumed by the rpc
	// layer and zeroed before this method returns. Returns an empty
	// slice (not an error) when the kind has no ModelLister-capable
	// adapter — the UI then falls back to manual model entry.
	ListModels(ctx context.Context, kind, plaintextApiKey string) ([]ModelInfo, error)

	// ResolveConfirm was removed here. The confirm-each round trip now
	// lives on its own view (core/rpc/views/confirm) bound to the
	// toolloop.ConfirmBus the chat runner parks calls on; the LLM
	// connector has nothing to do with it.
	// (confirm-each-enforcement-01PMAG05 WP02)

	// UpdateProviderCredential writes a new plaintext API key for
	// profileID directly to the OS keychain and zeroes the in-memory
	// buffer before returning. The "leave blank to keep current"
	// frontend pattern is preserved — the UI ONLY calls this method
	// when the user has entered a new value (credential-store-01KQ8TDD
	// WP05 / FR-007).
	UpdateProviderCredential(ctx context.Context, profileID, plaintext string) error

	// GetAttachmentLimits returns the resolved per-provider attachment
	// capability descriptor for the given provider kind + model. The
	// frontend uses this to replace hard-coded byte caps with
	// descriptor-driven values (multimodal-io-01KQ8TDF WP04 / FR-007).
	// provider is the profile.Kind (e.g. "anthropic", "openai"); model is
	// the model ID string. Returns a zero-value descriptor (everything
	// disabled) when the provider or model is unknown.
	GetAttachmentLimits(ctx context.Context, provider, model string) (AttachmentLimitsView, error)

	// TestAndRotateKey validates plaintextApiKey against the provider's
	// /models endpoint and, on success, overwrites the stored keychain
	// entry and emits a KindProviderKeyRotated audit event.
	//
	// source should be "inline-toast" when invoked from the auth-failure
	// toast or "manual" when invoked from a future explicit rotate button.
	//
	// The plaintext key is consumed and zeroed before this method returns —
	// the caller must not retain a reference to it after the call.
	// (provider-keychain-rotation-01KQ8TD9 WP04)
	TestAndRotateKey(ctx context.Context, profileID, plaintextApiKey, source string) (RotationResult, error)

	// ResumeAfterKeyRotation drives a fresh kernel run for the paused
	// chat turn identified by resumeToken (the sub_id from the RotationResult).
	// It is a no-op when the token does not match an active paused turn.
	// (provider-keychain-rotation-01KQ8TD9 WP04)
	ResumeAfterKeyRotation(ctx context.Context, resumeToken string) error

	// TestProviderKey validates a plaintext API key against the given provider
	// kind and resource host. Unlike TestAndRotateKey, this does NOT write the
	// key to the keychain — it is intended as a read-only pre-submit probe.
	//
	// NOT the AddProvider form's actual pre-submit check (corrected
	// model-settings-reach-the-model-01PMZ101 UNIT-6 / WP11, spec C-1):
	// AddProviderForm.vue's connection-status probe calls
	// client.llm.listModels(kind, apiKey), not this method. No `.vue`
	// caller of TestProviderKey exists anywhere in the tree — see the
	// dated docs/unwired-ledger.md entry for this method's disposition
	// (register A-0: not deleted, per this mission's "delete nothing"
	// rule — the impl arm, binding and frontend declarations all stay).
	//
	// kind       — the provider kind string ("azure-openai" is the only
	//              real implementation; every other kind is a stub that
	//              always returns an error — see impl.go).
	// host       — the provider-specific resource host (Azure: resource hostname,
	//              e.g. "myresource.openai.azure.com"; other kinds: ignored).
	// plaintextKey — the API key to test. Zeroed before this method returns.
	//
	// (azure-openai-adapter-01KQ8VMZ WP03)
	TestProviderKey(ctx context.Context, kind, host, plaintextKey string) (ProviderKeyTestResult, error)

	// ListDetectedLocalRuntimes returns the current detection snapshot for
	// all supported local runtimes (Ollama, llama-server, LM Studio, Jan,
	// GPT4All). The result is cached for 5 minutes; use RescanLocalRuntimes
	// to invalidate.
	// Returns an empty slice when HARNESS_LOCAL_RUNTIMES=0.
	// (local-model-runtimes-01KQ8VMZ WP04)
	ListDetectedLocalRuntimes(ctx context.Context) ([]LocalRuntimeInfo, error)

	// AutoConfigureLocalRuntime detects models from the running runtime
	// identified by kind (e.g. "ollama") and persists a personal provider
	// profile with Kind="custom-openai". Returns ErrRuntimeNotRunning when
	// the port is unreachable and ErrFeatureDisabled when the flag is off.
	// (local-model-runtimes-01KQ8VMZ WP04)
	AutoConfigureLocalRuntime(ctx context.Context, kind string) (LocalRuntimeConfigResult, error)

	// RescanLocalRuntimes invalidates the detection cache and triggers a
	// fresh DetectAll scan. Returns the refreshed snapshot.
	// (local-model-runtimes-01KQ8VMZ WP04)
	RescanLocalRuntimes(ctx context.Context) ([]LocalRuntimeInfo, error)

	// ListCustomTemplates returns the built-in template summaries from the
	// custom-openai adapter's embedded registry. Returns an empty slice (not
	// an error) when the custom-openai adapter is not registered (feature-flag
	// off or env-gate skipped registration).
	// (custom-openai-compatible-endpoint-01KQ8VN0 WP06)
	ListCustomTemplates(ctx context.Context) ([]CustomTemplateSummary, error)

	// RecognizeTemplate looks up the best-matching template for the supplied
	// base URL. Uses the same resolution order as the adapter (explicit id →
	// glob → nil). Returns an empty result (no match) without error when the
	// URL does not match any template.
	// (custom-openai-compatible-endpoint-01KQ8VN0 WP06)
	RecognizeTemplate(ctx context.Context, rawURL string) (RecognizeTemplateResult, error)

	// ProbeCustomEndpoint runs the three-step capability probe against a custom
	// OpenAI-compatible endpoint and returns the resulting capability matrix.
	// The plaintext credential (if any) is consumed and zeroed before this
	// method returns — callers must not retain a reference to it.
	// Returns ErrFeatureDisabled when HARNESS_CUSTOM_OPENAI=0.
	// (custom-openai-compatible-endpoint-01KQ8VN0 WP06)
	ProbeCustomEndpoint(ctx context.Context, in ProbeCustomEndpointInput) (ProbeCustomEndpointResult, error)

	// ── Fallback chain CRUD (model-fallback-routing-01NDFSEX04 WP04) ───────

	// ListFallbackChains returns all persisted fallback chains. The response
	// includes both user-managed chains from FSStore and the bundled defaults
	// that have not been overridden. Bundled chains that have been overridden
	// by a user-saved chain with the same ID are only returned once (the
	// user-managed version wins).
	ListFallbackChains(ctx context.Context) ([]FallbackChainSummary, error)

	// LoadChain returns the full chain definition for the given id. Returns
	// ErrFallbackChainNotFound when no chain with that id exists.
	LoadChain(ctx context.Context, id string) (FallbackChainView, error)

	// SaveChain persists a chain. Creates a new YAML file when the id is new;
	// overwrites when the id already exists. Validates before writing;
	// returns a typed validation error on structural failures (e.g. MaxAttempts
	// exceeds the ceiling, unknown TriggerCondition, empty id/name).
	SaveChain(ctx context.Context, chain FallbackChainView) error

	// DeleteChain removes the chain with the given id from FSStore. Idempotent:
	// returns nil when the id does not exist. Bundled (read-only) chains cannot
	// be deleted; attempting to delete one returns ErrFallbackChainReadOnly.
	DeleteChain(ctx context.Context, id string) error
}

// ProviderKeyTestResult is the structured outcome of TestProviderKey.
// (azure-openai-adapter-01KQ8VMZ WP03)
type ProviderKeyTestResult struct {
	OK                 bool   `json:"ok"`
	ModelCount         int    `json:"model_count"`
	DeprecationWarning string `json:"deprecation_warning,omitempty"`
	Message            string `json:"message,omitempty"`
}

// CustomTemplateSummary is the abbreviated template shape returned by
// ListCustomTemplates. It omits internal-only fields (glob, notes).
// (custom-openai-compatible-endpoint-01KQ8VN0 WP06)
type CustomTemplateSummary struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	BaseURL    string `json:"base_url"`
	AuthScheme string `json:"auth_scheme"`
}

// RecognizeTemplateResult is the outcome of RecognizeTemplate.
// Matched is false when no template glob matches rawURL.
// (custom-openai-compatible-endpoint-01KQ8VN0 WP06)
type RecognizeTemplateResult struct {
	Matched  bool                  `json:"matched"`
	Template CustomTemplateSummary `json:"template,omitempty"`
}

// ProbeCustomEndpointInput is the payload accepted by ProbeCustomEndpoint.
// (custom-openai-compatible-endpoint-01KQ8VN0 WP06)
type ProbeCustomEndpointInput struct {
	// BaseURL is the endpoint root URL (e.g. "https://api.groq.com/openai/v1").
	BaseURL string `json:"base_url"`
	// Model is used for probe requests. When empty the probe uses the first
	// model the endpoint's /models lists, and fails with a "model required"
	// error when it lists none.
	Model string `json:"model,omitempty"`
	// AuthScheme is one of "bearer", "api-key-header", "custom", "none".
	AuthScheme string `json:"auth_scheme"`
	// AuthHeader is the header name for api-key-header/custom schemes.
	AuthHeader string `json:"auth_header,omitempty"`
	// PlaintextAPIKey is the raw credential. Consumed and zeroed server-side.
	PlaintextAPIKey string `json:"plaintextApiKey,omitempty"`
}

// CustomCapabilityMatrix is the wire shape of the probed capability matrix.
// (custom-openai-compatible-endpoint-01KQ8VN0 WP06)
type CustomCapabilityMatrix struct {
	Endpoint       string `json:"endpoint"`
	ProbedAt       int64  `json:"probed_at"`
	Streaming      string `json:"streaming"`       // "true" | "false" | "unknown"
	ToolCalling    string `json:"tool_calling"`    // "true" | "false" | "unknown"
	StreamingUsage string `json:"streaming_usage"` // "true" | "false" | "unknown"
}

// ProbeCustomEndpointResult is the outcome of ProbeCustomEndpoint.
// (custom-openai-compatible-endpoint-01KQ8VN0 WP06)
type ProbeCustomEndpointResult struct {
	Matrix CustomCapabilityMatrix `json:"matrix"`
	// ErrMessage is non-empty when the probe failed entirely (e.g. auth failure).
	ErrMessage string `json:"err_message,omitempty"`
}

// ── Fallback chain view types (model-fallback-routing-01NDFSEX04 WP04) ────────

// ErrFallbackChainNotFound is returned by LoadChain when no chain with the
// given id exists in either the FSStore or the bundled defaults.
var ErrFallbackChainNotFound = errors.New("llm: fallback chain not found")

// ErrFallbackChainReadOnly is returned by DeleteChain when the caller
// attempts to delete a bundled (read-only) chain that has not been
// overridden by a user-managed copy in FSStore.
var ErrFallbackChainReadOnly = errors.New("llm: bundled fallback chains are read-only; save a copy first if you want to modify")

// FallbackChainSummary is the abbreviated chain shape returned by
// ListFallbackChains. It omits the full entries for list-view efficiency.
type FallbackChainSummary struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	EntryCount  int    `json:"entry_count"`
	// Bundled is true when this chain comes from the binary bundle and has
	// not been overridden by a user-managed copy.
	Bundled bool `json:"bundled"`
}

// FallbackChainEntryView is the wire shape for one ChainEntry.
type FallbackChainEntryView struct {
	ProviderID     string            `json:"provider_id"`
	Model          string            `json:"model,omitempty"`
	ParamOverrides map[string]any    `json:"param_overrides,omitempty"`
	Triggers       []string          `json:"triggers"`
	MaxAttempts    int               `json:"max_attempts,omitempty"`
}

// FallbackChainView is the full chain wire shape exchanged with the frontend.
type FallbackChainView struct {
	ID          string                   `json:"id"`
	Name        string                   `json:"name"`
	Description string                   `json:"description,omitempty"`
	Entries     []FallbackChainEntryView `json:"entries"`
}
