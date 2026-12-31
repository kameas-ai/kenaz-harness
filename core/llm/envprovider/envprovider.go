// Package envprovider is the SINGLE source of truth for resolving an LLM
// provider from process environment variables.
//
// Two callers need exactly this logic and used to carry private copies:
//
//   - cmd/harness-vm (Spec 058 agent-exec) — resolves the model the in-VM
//     task dispatcher runs against.
//   - the served harness (--serve, :7880) — seeds a read-only "host"
//     provider profile so a workbench that the Kenaz control plane
//     configured (Spec 078 EnvGrant delivery) boots with a usable provider
//     instead of an empty Providers screen.
//
// Both paths read the SAME conventional credential env vars, in the SAME
// priority order, and fall back to the SAME per-provider default models.
// Keeping one table here is what makes "kenaz delivered a key" and "the
// harness found a key" the same predicate.
//
// # Env contract
//
// Callers supply the NAMES of their own override variables via Options, so
// the two callers keep their historical, distinct namespaces
// (KENAZ_AGENT_* vs KENAZ_HARNESS_*) while sharing the resolution rules:
//
//	<ProviderVar>  optional adapter kind override (anthropic, openrouter,
//	               openai, gemini, ...). Unset → auto-detect.
//	<CredVar>      optional name of the env var holding the API key.
//	               Defaults to the kind's conventional variable.
//	<ModelVar>     optional model id override. Unset → the first entry of
//	               <ModelsVar>, else DefaultModels[kind].
//	<ModelsVar>    optional comma-separated list of model ids the credential
//	               may use; becomes ProviderProfile.Models (the model picker).
//	               The default model is always included, first.
//
// # Privacy
//
// This package reads credential VALUES only to test them for emptiness. It
// never stores, returns, or logs them. A Resolution carries the credential
// env var NAME (which is not secret — it is the same name the operator typed
// into the Kenaz grant editor), never its bytes.
package envprovider

import (
	"errors"
	"fmt"
	"strings"

	llm "github.com/kameas-ai/kenaz-harness/core/llm"
)

// Getenv is the environment-lookup seam. Production callers pass os.Getenv;
// tests pass a map-backed closure. Taking it as a parameter is what makes
// this package testable without mutating process state.
type Getenv func(string) string

// Detection maps a conventional credential env var to an adapter kind.
type Detection struct {
	// Kind is the core/llm adapter kind (registry key).
	Kind string
	// CredEnv is the conventional env var name holding that kind's API key.
	CredEnv string
}

// Detections is the auto-detection table, in priority order. The first entry
// whose CredEnv is non-empty in the environment wins.
//
// Order is a product decision, not an implementation detail: Anthropic first
// because it is the provider the Kenaz control plane grants by default
// (KENAZ_ENVGRANT_ANTHROPIC_API_KEY), then the aggregator, then the other
// first-party APIs.
var Detections = []Detection{
	{Kind: "anthropic", CredEnv: "ANTHROPIC_API_KEY"},
	{Kind: "openrouter", CredEnv: "OPENROUTER_API_KEY"},
	{Kind: "openai", CredEnv: "OPENAI_API_KEY"},
	{Kind: "gemini", CredEnv: "GEMINI_API_KEY"},
}

// DefaultModels is the per-kind model used when no model override is set.
// Each id matches its provider's capabilities-catalog entry.
//
// "anthropic" and "openrouter" carry DIFFERENT strings for the identical
// underlying model on purpose: Anthropic's own direct API takes a bare id
// with no vendor prefix and hyphens throughout ("claude-sonnet-4-5" — see
// core/llm/anthropic/anthropic_test.go's fixture), while OpenRouter's live
// catalog namespaces by vendor and uses a dot for the point release
// ("anthropic/claude-sonnet-4.5", confirmed against openrouter.ai's live
// /api/v1/models on 2026-09-09 — the hyphen form appears nowhere in it).
// This table previously carried the hyphen form for BOTH kinds
// (bundled-profile-model-preflight, WP18 /
// model-settings-reach-the-model-01PMZ101 UNIT-12): the doc comment above
// calls this the single source of truth for cmd/harness-vm and served-mode
// default-model resolution, so the same typo that shipped in
// core/agents/bundled/*.yaml was live here too, on a path the bundled-
// profile audit doesn't reach.
//
// Anthropic moved from claude-sonnet-4-5 to claude-sonnet-4-6 (audit finding
// HR-6, 2026-10-21): the served model picker offered only the older model.
// claude-sonnet-4-6 is the id the workflow templates and the template
// editor already use, and the pricing/tier catalogs cover it via their
// claude-sonnet-4* rows.
//
// OpenRouter moved from anthropic/claude-sonnet-4.5 to
// anthropic/claude-sonnet-4.6 on 2026-12-01: Anthropic retired Sonnet 4.5
// on 2026-11-30, and the 4.6 id was confirmed on openrouter.ai's model page
// that day. Both kinds stay on Sonnet 4.6, which Anthropic may retire from
// 2027-02-17. The Anthropic adapter can now send the request Claude 5 models
// accept (core/llm/anthropic/adaptive.go); moving the default waits for a
// live run against one.
//
// OpenAI moved from gpt-4o to gpt-6-luna on 2026-12-05 (HARNESSBE-005):
// OpenAI's deprecations page lists every gpt-4o snapshot for shutdown on
// 2027-01-14 with gpt-6-luna as the replacement. Its Chat Completions
// tool rule is handled in openaiwire.ApplyOpenAIChatCompletionsRules.
var DefaultModels = map[string]string{
	"anthropic":  "claude-sonnet-4-6",
	"openrouter": "anthropic/claude-sonnet-4.6",
	"openai":     "gpt-6-luna",
	"gemini":     "gemini-2.5-flash",
}

// CredEnvFor returns the conventional credential env var for kind, or "" when
// the kind has no convention (the caller must then supply an explicit
// cred-env override).
func CredEnvFor(kind string) string {
	for _, d := range Detections {
		if d.Kind == kind {
			return d.CredEnv
		}
	}
	return ""
}

// DefaultModelFor returns the default model id for kind, or "" when unknown.
func DefaultModelFor(kind string) string { return DefaultModels[kind] }

// ErrNoCredential is the named sentinel returned when nothing in Detections
// resolves. The leading token ("no_model_credential") is a stable wire name —
// the harness-vm task surface truncates error messages to 64 runes and relies
// on the name coming first.
//
// Callers match with errors.Is; the returned error additionally carries the
// caller's Options.NoCredentialHint so each surface gives advice its own user
// can act on.
var ErrNoCredential = errors.New(
	"no_model_credential: no provider API key in this process's environment")

// Options names the caller's override env vars. Any field left empty is
// simply not consulted, so a caller with no override namespace can pass the
// zero Options and get pure auto-detection.
type Options struct {
	// ProviderVar is the env var naming an explicit adapter kind.
	ProviderVar string
	// CredVar is the env var naming the credential env var to read.
	CredVar string
	// ModelVar is the env var naming an explicit model id.
	ModelVar string
	// ModelsVar is the env var holding a comma-separated list of model ids
	// to offer (Resolution.Models). Optional.
	ModelsVar string
	// BaseURLVar names the env var carrying the endpoint base URL. Only
	// consulted when ProviderVar resolves to CustomOpenAIKind; ignored
	// (and never required) for the conventional kinds.
	BaseURLVar string
	// AuthSchemeVar names the env var carrying the custom-openai auth
	// scheme (none|bearer|api-key-header). Optional: defaults to
	// "none" when no credential var is granted, "bearer" when one is.
	AuthSchemeVar string
	// NoCredentialHint is appended to ErrNoCredential so each caller can
	// tell ITS user how to fix the problem. The in-VM agent executor points
	// at KENAZ_AGENT_EXEC=stub; the served harness points at the Kenaz
	// profile editor. Empty → a generic "grant one" hint.
	NoCredentialHint string
}

// noCredentialError wraps ErrNoCredential with a caller-supplied hint while
// keeping errors.Is(err, ErrNoCredential) true.
type noCredentialError struct{ hint string }

func (e *noCredentialError) Error() string {
	return ErrNoCredential.Error() + "; " + e.hint
}
func (e *noCredentialError) Unwrap() error { return ErrNoCredential }

// Resolution is the structural outcome of a successful resolve. Every field
// is safe to log: a kind, a model id, and an env var NAME.
type Resolution struct {
	// Kind is the resolved adapter kind.
	Kind string
	// Model is the resolved model id.
	Model string
	// Models is the full list of model ids to offer, default first. Empty
	// when ModelsVar was unset or blank (the profile then offers [Model]).
	Models []string
	// CredEnv is the NAME of the env var holding the API key. Never its value.
	CredEnv string
	// Explicit is true when Kind came from the caller's ProviderVar override
	// rather than from auto-detection. Surfaced for logging only.
	Explicit bool
	// BaseURL is the OpenAI-compatible endpoint base URL. Set only for
	// CustomOpenAIKind.
	BaseURL string
	// AuthScheme is the custom-openai auth scheme. Set only for
	// CustomOpenAIKind.
	AuthScheme string
}

// CustomOpenAIKind is the provider kind for an OpenAI-compatible endpoint
// (llama-server, vLLM, LiteLLM, …). It mirrors core/llm/custom.Kind without
// importing it — envprovider must stay a leaf package.
//
// Unlike the conventional kinds it has no credential-detection entry and no
// default model: the endpoint (BaseURLVar) and the model (ModelVar) MUST be
// granted explicitly, and a credential is optional (local servers usually
// run with auth_scheme=none).
const CustomOpenAIKind = "custom-openai"

// Profile renders the Resolution as a ProviderProfile with an env-backed
// credential reference. id is the caller's structural profile id.
//
// The credential reference is indirect (kind "env", locator = the var NAME):
// the registry's credref resolver reads the bytes per-request and zeroizes
// them afterwards, so key material never lands on this struct or on disk.
func (r Resolution) Profile(id string) llm.ProviderProfile {
	p := llm.ProviderProfile{
		ID:    id,
		Kind:  r.Kind,
		Model: r.Model,
	}
	if len(r.Models) > 0 {
		p.Models = append([]string(nil), r.Models...)
	}
	// A credential-less custom endpoint (auth_scheme=none) carries NO
	// reference at all; the registry skips resolution for an empty
	// reference rather than failing on an unknown kind.
	if r.CredEnv != "" {
		p.Cred = llm.CredentialReference{Kind: "env", Locator: r.CredEnv}
	}
	if r.Kind == CustomOpenAIKind {
		p.Endpoint = r.BaseURL
		// The custom adapter reads auth_scheme from Defaults first, then
		// falls back to template glob-matching on the base URL; a granted
		// endpoint on the vmnet gateway matches no template, so pin it.
		p.Defaults = map[string]any{"auth_scheme": r.AuthScheme}
	}
	return p
}

// Resolve picks a provider kind, model, and credential env var from the
// environment.
//
// Precedence:
//  1. An explicit kind from opts.ProviderVar. Its credential var comes from
//     opts.CredVar when set, else the kind's convention. An explicit kind
//     whose credential var is EMPTY is an error, never a silent fallback to
//     auto-detection — the operator asked for that provider by name.
//  2. Auto-detection over Detections, first non-empty credential wins.
//
// A resolution failure is always a named error, never a zero Resolution with
// a nil error.
func Resolve(get Getenv, opts Options) (Resolution, error) {
	if get == nil {
		return Resolution{}, errors.New("envprovider: nil Getenv")
	}

	lookup := func(name string) string {
		if name == "" {
			return ""
		}
		return get(name)
	}

	kind := lookup(opts.ProviderVar)
	credEnv := lookup(opts.CredVar)
	explicit := kind != ""

	if explicit && kind == CustomOpenAIKind {
		return resolveCustom(get, lookup, opts, credEnv)
	}

	if explicit {
		if credEnv == "" {
			credEnv = CredEnvFor(kind)
		}
		if credEnv == "" {
			return Resolution{}, fmt.Errorf(
				"no_model_credential: provider %q has no conventional key var; set %s",
				kind, orPlaceholder(opts.CredVar, "an explicit credential env var"))
		}
		if get(credEnv) == "" {
			return Resolution{}, fmt.Errorf(
				"no_model_credential: %s is empty (provider %q); grant the credential or pick another provider",
				credEnv, kind)
		}
	} else {
		for _, d := range Detections {
			if get(d.CredEnv) != "" {
				kind, credEnv = d.Kind, d.CredEnv
				break
			}
		}
		if kind == "" {
			hint := opts.NoCredentialHint
			if hint == "" {
				hint = "grant one (e.g. ANTHROPIC_API_KEY)"
			}
			return Resolution{}, &noCredentialError{hint: hint}
		}
	}

	listed := ParseModelList(lookup(opts.ModelsVar))
	model := lookup(opts.ModelVar)
	if model == "" && len(listed) > 0 {
		model = listed[0]
	}
	if model == "" {
		model = DefaultModelFor(kind)
	}
	if model == "" {
		return Resolution{}, fmt.Errorf(
			"no_model_default: provider %q has no default model; set %s",
			kind, orPlaceholder(opts.ModelVar, "an explicit model env var"))
	}

	return Resolution{
		Kind:     kind,
		Model:    model,
		Models:   withDefaultFirst(model, listed),
		CredEnv:  credEnv,
		Explicit: explicit,
	}, nil
}

// ParseModelList splits a comma-separated model list, trimming blanks and
// dropping empty and duplicate entries while keeping first-seen order.
func ParseModelList(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	for _, part := range strings.Split(raw, ",") {
		id := strings.TrimSpace(part)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// withDefaultFirst returns listed with model moved (or added) to the front,
// matching ProviderProfile.Models' "first entry is the default" contract.
// A nil listed stays nil so a profile with no list keeps Models empty.
func withDefaultFirst(model string, listed []string) []string {
	if len(listed) == 0 {
		return nil
	}
	out := []string{model}
	for _, id := range listed {
		if id != model {
			out = append(out, id)
		}
	}
	return out
}

// resolveCustom handles ProviderVar=custom-openai: endpoint + model are
// mandatory grants, the credential is optional, and the auth scheme
// defaults from whether a credential was granted.
func resolveCustom(get Getenv, lookup func(string) string, opts Options, credEnv string) (Resolution, error) {
	baseURL := lookup(opts.BaseURLVar)
	if baseURL == "" {
		return Resolution{}, fmt.Errorf(
			"no_model_endpoint: provider %q needs an endpoint; set %s",
			CustomOpenAIKind, orPlaceholder(opts.BaseURLVar, "the base-URL env var"))
	}
	model := lookup(opts.ModelVar)
	if model == "" {
		return Resolution{}, fmt.Errorf(
			"no_model_default: provider %q has no default model; set %s",
			CustomOpenAIKind, orPlaceholder(opts.ModelVar, "an explicit model env var"))
	}
	if credEnv != "" && get(credEnv) == "" {
		return Resolution{}, fmt.Errorf(
			"no_model_credential: %s is empty (provider %q); grant the credential or drop the credential var for auth_scheme=none",
			credEnv, CustomOpenAIKind)
	}
	scheme := lookup(opts.AuthSchemeVar)
	if scheme == "" {
		if credEnv == "" {
			scheme = "none"
		} else {
			scheme = "bearer"
		}
	}
	switch scheme {
	case "none":
		// A key against a none scheme is an operator mistake; drop the
		// reference so no credential bytes are ever read for it.
		credEnv = ""
	case "custom":
		// The custom scheme needs an auth_header name, and there is no
		// grant var for one: the adapter would fail every request with
		// "custom auth requires auth_header to be set". Refuse it at boot.
		return Resolution{}, fmt.Errorf(
			"no_model_endpoint: provider %q: auth scheme \"custom\" needs an auth header name, which a host grant cannot carry (want none|bearer|api-key-header)",
			CustomOpenAIKind)
	case "bearer", "api-key-header":
		// A credential-sending scheme with no credential would load a
		// profile llm.ValidateProfile rejects (only auth_scheme=none may
		// carry no reference) and take the whole host-profile load down
		// with it. Fail here, naming the var, instead.
		if credEnv == "" {
			return Resolution{}, fmt.Errorf(
				"no_model_credential: provider %q auth scheme %q needs a credential; set %s",
				CustomOpenAIKind, scheme, orPlaceholder(opts.CredVar, "the credential env var"))
		}
	default:
		return Resolution{}, fmt.Errorf(
			"no_model_endpoint: provider %q: unknown auth scheme %q (want none|bearer|api-key-header)",
			CustomOpenAIKind, scheme)
	}
	return Resolution{
		Kind:       CustomOpenAIKind,
		Model:      model,
		Models:     withDefaultFirst(model, ParseModelList(lookup(opts.ModelsVar))),
		CredEnv:    credEnv,
		Explicit:   true,
		BaseURL:    baseURL,
		AuthScheme: scheme,
	}, nil
}

func orPlaceholder(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}
