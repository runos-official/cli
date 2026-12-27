package deploy

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"gopkg.in/yaml.v3"
)

// StringOrSlice handles YAML fields that can be either a single string or an array of strings
type StringOrSlice []string

// UnmarshalYAML implements the yaml.Unmarshaler interface, accepting either a single string or an array of strings.
func (s *StringOrSlice) UnmarshalYAML(value *yaml.Node) error {
	switch value.Kind {
	case yaml.ScalarNode:
		// Single string value
		*s = []string{value.Value}
		return nil
	case yaml.SequenceNode:
		// Array of strings
		var items []string
		if err := value.Decode(&items); err != nil {
			return err
		}
		*s = items
		return nil
	default:
		return fmt.Errorf("domain must be a string or array of strings")
	}
}

// MarshalYAML implements the yaml.Marshaler interface, encoding a single-element slice as a scalar string.
func (s StringOrSlice) MarshalYAML() (any, error) { //nolint:ireturn
	if len(s) == 1 {
		return s[0], nil
	}
	return []string(s), nil
}

// MarshalJSON implements the json.Marshaler interface, always encoding as a JSON array of strings.
func (s StringOrSlice) MarshalJSON() ([]byte, error) {
	return json.Marshal([]string(s))
}

// IsZero reports that the key is absent. An explicit empty list is not
// zero: it says "no domains" and reaches the wire and SaveConfig (FCR 3968).
func (s StringOrSlice) IsZero() bool { return s == nil }

// BuildArgCliEntry is one `--build-arg KEY=VALUE` flag entry, carried on
// the deploy request body as a structured list under `buildArgsCli`. The
// CLI parses + validates + dedup-checks the flag values before sending;
// conductor then merges this list with the yaml's BuildArgs map using
// `cli > yaml` precedence and forwards the result to the cluster agent.
type BuildArgCliEntry struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// MappingDomain mirrors the conductor's MappingDomain. One FQDN attached to
// a port mapping, with optional Cloudflare proxy ("orange cloud"). The object
// form is intentional so future per-domain knobs (path matching, requestCert
// overrides, etc.) can be added without another schema change.
type MappingDomain struct {
	Fqdn string `yaml:"fqdn" json:"fqdn"`
	// EnableCloudflareProxy routes traffic via Cloudflare's edge instead of
	// resolving directly to the cluster. Requires a Cloudflare DNS
	// integration covering the zone to take effect; without one, the flag is
	// stored but inert until the integration is added.
	EnableCloudflareProxy bool `yaml:"enableCloudflareProxy,omitempty" json:"enableCloudflareProxy,omitempty"`
}

// DomainList is the domain list of one port. nil means that runos.yaml
// says nothing about the domains of the port; an empty list means none.
type DomainList []MappingDomain

// IsZero reports that the key is absent, so that an explicit empty list
// reaches the wire and survives SaveConfig (FCR 3968).
func (l DomainList) IsZero() bool { return l == nil }

// TagList is the node tag list of an app. nil means that runos.yaml says
// nothing about node tags; an empty list means none.
type TagList []string

// IsZero reports that the key is absent, so that an explicit empty list
// reaches the wire and survives SaveConfig (FCR 4107).
func (l TagList) IsZero() bool { return l == nil }

// ServicePortMapping mirrors the conductor's canonical ServicePortMapping.
// Sent verbatim to the prepare-cli-deployment endpoint.
//
// Domains belong on the mapping they route to: each FQDN listed under
// `domains` is created as a standalone domain record whose target is this
// mapping's port. Multi-port apps can therefore say "this domain → port 3000,
// that domain → port 9090" unambiguously.
type ServicePortMapping struct {
	Port          int        `yaml:"port" json:"port"`
	StandardHttps *bool      `yaml:"standardHttps,omitempty" json:"standardHttps,omitempty"`
	Domains       DomainList `yaml:"domains,omitempty" json:"domains,omitzero"`
}

// DeployConfig represents the runos.yaml configuration file.
//
// Field order intentionally mirrors apps.PulledApp's marshal order for
// the fields they share, so a yaml written by deploy round-trips
// byte-clean against a yaml rendered by `apps pull` / the diff engine.
// The two structs are not identical (DeployConfig has CLI-only fields
// like Dockerfile/Domain/Requires that PulledApp doesn't track) but
// the AppSpec block in the middle aligns one-for-one.
//
// Three logical groups:
//
//  1. AppSpec block (matches PulledApp): App, DeployType, ID, CID, AID,
//     Env, Replicas, ClusterDomainID, ResourceRequirementClassID,
//     CPU/Memory overrides, ServicePortMappings, Metrics*, HealthCheck*.
//     The conductor accepts these verbatim on prepare-cli-deployment
//     and PATCH /apps/:id.
//
//  2. CLI-only block: Domain, Dockerfile, Requires, CustomEnvVars,
//     StorageMb. Used by the CLI (and the upload path) but not part of
//     PulledApp's projection of server state.
//
//  3. Legacy shorthand: Port, StandardHttps, sugar for a single
//     ServicePortMappings entry. Normalized server-side. Kept for
//     backwards compatibility with older runos.yaml files.
//
// All fields use omitempty so minimal configs and pulled yamls both
// round-trip cleanly.
type DeployConfig struct {
	withoutValue listsWithoutValue // set by LoadConfig

	// --- AppSpec block (PulledApp-aligned) ---
	App        string `yaml:"app" json:"app"`
	DeployType string `yaml:"deployType,omitempty" json:"deployType,omitempty"`
	ID         string `yaml:"id,omitempty" json:"id,omitempty"`
	CID        string `yaml:"cid,omitempty" json:"cid,omitempty"`
	AID        string `yaml:"aid,omitempty" json:"aid,omitempty"`
	// SecretEnv points at the local file holding sensitive (Secret-backed)
	// env vars. Default `.runos.{cid}.{id}.env`. The leading dot keeps it
	// gitignored by default; the file must NEVER be committed to VCS.
	SecretEnv string `yaml:"secretEnv,omitempty" json:"secretEnv,omitempty"`
	// Env points at the local file holding plain (ConfigMap-backed) env vars.
	// Default `runos.{cid}.{id}.config.env`. No leading dot — this file IS
	// committed to VCS.
	Env string `yaml:"env,omitempty" json:"env,omitempty"`
	// SourceDir is the build-context path (relative to this yaml's
	// directory) that `runos deploy` tarballs and uploads. Empty defaults
	// to "." (the yaml's own directory). Set to ".." when the yaml lives
	// in a per-app subdirectory and the source code lives at the parent
	// (project root). For VCS apps the cluster agent now reads this from
	// the committed yaml at deploy time too, so monorepo VCS apps in a
	// subdirectory work with the same `sourceDir: ..` shape.
	SourceDir string `yaml:"sourceDir,omitempty" json:"-"`
	// ConfigPath is the repo-relative path of THIS yaml file. Optional —
	// when omitted, `runos deploy` for VCS apps auto-derives it from the
	// yaml's location relative to the git repo root, so the user normally
	// doesn't have to set it. Set explicitly only when auto-derivation is
	// wrong (e.g. running outside the repo, deploying a vendored copy).
	// Sent to conductor on every VCS deploy and persisted to the
	// AppDocument so subsequent CI deploys (without a checkout) reuse it.
	ConfigPath                 string               `yaml:"configPath,omitempty" json:"-"`
	Replicas                   *int                 `yaml:"replicas,omitempty" json:"replicas,omitempty"`
	ClusterDomainID            string               `yaml:"clusterDomainId,omitempty" json:"clusterDomainId,omitempty"`
	ResourceRequirementClassID string               `yaml:"resourceRequirementClassId,omitempty" json:"resourceRequirementClassId,omitempty"`
	CPURequestMc               int                  `yaml:"cpuRequestMc,omitempty" json:"cpuRequestMc,omitempty"`
	CPULimitMc                 int                  `yaml:"cpuLimitMc,omitempty" json:"cpuLimitMc,omitempty"`
	MemoryRequestMb            int                  `yaml:"memoryRequestMb,omitempty" json:"memoryRequestMb,omitempty"`
	MemoryLimitMb              int                  `yaml:"memoryLimitMb,omitempty" json:"memoryLimitMb,omitempty"`
	ServicePortMappings        []ServicePortMapping `yaml:"servicePortMappings,omitempty" json:"servicePortMappings,omitempty"`
	HealthCheck                string               `yaml:"healthCheck,omitempty" json:"healthCheck,omitempty"`
	HealthCheckPort            *int                 `yaml:"healthCheckPort,omitempty" json:"healthCheckPort,omitempty"`
	HealthCheckPath            string               `yaml:"healthCheckPath,omitempty" json:"healthCheckPath,omitempty"`
	MetricsPort                *int                 `yaml:"metricsPort,omitempty" json:"metricsPort,omitempty"`
	MetricsPath                string               `yaml:"metricsPath,omitempty" json:"metricsPath,omitempty"`
	// DeploymentStrategy is the pod rollout preset: rolling (default),
	// zero-downtime, resource-constrained, recreate, fast. Pick `recreate`
	// when the next pod can't schedule until the old one releases its
	// resource (single GPU, RWO PVC, exclusive port). Enum values aren't
	// enforced client-side; the conductor is the source of truth and
	// rejects unknown presets with a 400. Empty round-trips as "use
	// server-side default", matching healthCheck's shape.
	DeploymentStrategy string `yaml:"deploymentStrategy,omitempty" json:"deploymentStrategy,omitempty"`

	// NodeAffinityTags pins the app's pods to nodes carrying the same
	// RunOS tags (rendered as a required nodeAffinity on the Deployment).
	// Entries are tag NAMES: "key" for value-less tags, "key:value" for
	// composite tags (see `runos tags list`); the conductor resolves them
	// to existing tags by exact match and 400s on unknown names (tags are
	// never auto-created from a deploy). The list is the whole set: a tag of
	// the server that is not in it goes. Omitting the field clears the pin
	// too on the next sync, and on the next deploy unless the server reports
	// DeployCapabilities.NodeTagsPreserved.
	NodeAffinityTags TagList `yaml:"nodeAffinityTags,omitempty" json:"nodeAffinityTags,omitzero"`

	// BuildArgs is the declarative, committed Docker build-args map sourced
	// from `runos.yaml`. Conductor parses this server-side on CLI deploys
	// (the yaml ships in the prepare-cli-deployment body) and on VCS
	// deploys (read from the committed yaml at <sha>), then merges with
	// the CLI --build-arg list using CLI > yaml precedence. Forwarded to
	// the cluster agent as one `--opt build-arg:KEY=VALUE` per entry on
	// the buildctl invocation. Keys must match Docker ARG name rules
	// (^[A-Za-z_][A-Za-z0-9_]*$); BuildKit ignores ARGs not declared in
	// the Dockerfile (no-op, safe). Values are plaintext (no secret
	// handling in this iteration; see objective 40 deferred scope).
	BuildArgs map[string]string `yaml:"buildArgs,omitempty" json:"buildArgs,omitempty"`

	// --- CLI-only / not-in-PulledApp ---
	// Domain is the legacy top-level domain field. New yamls put FQDNs
	// under `servicePortMappings[].domains` so each domain binds to a
	// specific port. The conductor still accepts top-level `domain` and
	// folds it into the first mapping's `domains` for backwards compat.
	Domain     StringOrSlice                 `yaml:"domain,omitempty" json:"domain,omitzero"`
	Dockerfile string                        `yaml:"dockerfile,omitempty" json:"dockerfile,omitempty"`
	StorageMb  *int                          `yaml:"storageMb,omitempty" json:"storageMb,omitempty"`
	Requires   map[string]ServiceRequirement `yaml:"requires,omitempty" json:"requires,omitempty"`
	// SecretFiles is the round-tripped declaration block from a pulled
	// yaml AND the wire-side payload sent to prepare-cli-deployment.
	// Each entry is `{filename, mountPath, local, md5?}` on disk; the
	// actual file bytes live at `local`. Before marshalling for the
	// wire, `LoadSecretFileContents` reads each `local` path, base64-
	// encodes the bytes, and writes them into the entry's `Content`
	// field. The wire shape is `{filename, mountPath, content}`; the
	// `local` / `md5` fields stay on the yaml side only (json:"-").
	//
	// A pointer, so the three states stay apart (FCR 792): nil means the
	// key is absent (keep the app's secret files), a pointer to an empty
	// slice means an explicit `secretFiles: []` (remove them all), and a
	// non-empty slice is the declared set. omitempty drops only nil, so
	// the explicit empty list reaches the wire and survives SaveConfig.
	SecretFiles *[]SecretFile `yaml:"secretFiles,omitempty" json:"secretFiles,omitempty"`
	// CustomSecretEnvVars holds the parsed contents of SecretEnv (sensitive,
	// Secret-backed). Sent in the prepare-cli-deployment body and lands in
	// the {osid}-user-secret-env-vars Secret on the cluster.
	CustomSecretEnvVars map[string]string `yaml:"-" json:"customSecretEnvVars,omitempty"`
	// CustomEnvVars holds the parsed contents of Env (plain, ConfigMap-backed,
	// VCS-committed). Lands in the {osid}-user-env-vars ConfigMap.
	CustomEnvVars map[string]string `yaml:"-" json:"customEnvVars,omitempty"`
	// BuildArgsCli carries the `--build-arg KEY=VALUE` entries from the
	// command line as a structured list. Conductor merges these with the
	// yaml-sourced BuildArgs map (CLI > yaml precedence) before forwarding
	// to the cluster agent. Wire-only: never written to the local yaml;
	// `omitempty` keeps argless deploys byte-equivalent to the pre-feature
	// request body so the conductor's back-compat path is exercised.
	BuildArgsCli []BuildArgCliEntry `yaml:"-" json:"buildArgsCli,omitempty"`

	// --- Legacy shorthand (normalized server-side into ServicePortMappings) ---
	Port          int   `yaml:"port,omitempty" json:"port,omitempty"`
	StandardHttps *bool `yaml:"standardHttps,omitempty" json:"standardHttps,omitempty"`

	// --- PulledApp pass-through (parsed-and-ignored by deploy) ---
	// A yaml produced by `runos apps pull` carries an `integration:` block
	// for VCS apps and an `overrides:` list when kubectl manifest
	// overrides are configured. `runos deploy` itself doesn't act on
	// either — the linked integration is resolved server-side at
	// deploy time, and overrides are managed via `apps sync`. They're
	// declared here only so KnownFields(true) yaml decoding (issue 50)
	// doesn't reject a freshly pulled yaml. Both are suppressed from
	// the wire body (`json:"-"`); the values stay client-side.
	Integration *PulledIntegration `yaml:"integration,omitempty" json:"-"`
	Overrides   []PulledOverride   `yaml:"overrides,omitempty" json:"-"`
}

// PulledIntegration mirrors apps.Integration as a yaml-only pass-through
// inside the deploy package (deploy can't import apps without a cycle).
// Used solely to let `runos deploy` parse a pulled yaml without
// rejecting the `integration:` block under KnownFields(true). The fields
// match apps.Integration so a pulled yaml round-trips byte-clean.
type PulledIntegration struct {
	ID         string `yaml:"id,omitempty"`
	RepoID     int64  `yaml:"repoId,omitempty"`
	RepoName   string `yaml:"repoName,omitempty"`
	BranchName string `yaml:"branchName,omitempty"`
}

// PulledOverride mirrors apps.Override for the same yaml-only
// pass-through reason as PulledIntegration. Kept local to deploy
// because the deploy verb never inspects the contents — overrides are
// managed through `runos apps sync` instead.
type PulledOverride struct {
	ID      string `yaml:"id"`
	Name    string `yaml:"name,omitempty"`
	Enabled bool   `yaml:"enabled"`
	Local   string `yaml:"local"`
	MD5     string `yaml:"md5,omitempty"`
}

// SecretFile is the on-disk declaration of one secret file mounted into
// the app container. Lives in the local yaml's `secretFiles:` list,
// alongside the actual file bytes referenced by `local`.
//
// Two shapes share the same struct:
//   - **yaml** (on disk): `filename`, `mountPath`, `local`, `md5?`.
//     `Content` stays empty; `Local` points at the bytes.
//   - **wire** (sent to prepare-cli-deployment): `filename`, `mountPath`,
//     `content` (base64). `Local` + `md5` are suppressed from JSON.
//     `LoadSecretFileContents` populates `Content` from `Local` right
//     before PrepareDeployment marshals.
//
// Conductor R2 ships an orchestration step "Apply user secret files"
// (update-only, slot 2.5) that consumes the wire shape and creates K8s
// Secrets via `createSecretFile`; the existing buildSecretVolumes step
// picks them up on the next rollout. Regression target: I10-K CLI half.
//
// Field shape mirrors apps.SecretFile on the yaml side; duplicated
// rather than imported to avoid an apps → deploy import cycle.
type SecretFile struct {
	Filename  string `yaml:"filename" json:"filename"`
	MountPath string `yaml:"mountPath" json:"mountPath"`
	Local     string `yaml:"local" json:"-"`
	MD5       string `yaml:"md5,omitempty" json:"-"`
	// Content holds the base64-encoded file bytes for the wire body.
	// Empty on disk (`yaml:"-"`) so it never round-trips through the
	// local yaml; populated by LoadSecretFileContents at deploy time.
	Content string `yaml:"-" json:"content,omitempty"`
}

// ServiceRequirement defines a dependent service (e.g., PostgreSQL, Valkey)
type ServiceRequirement struct {
	ID     string            `yaml:"id,omitempty" json:"id,omitempty"`
	Type   string            `yaml:"type" json:"type"`
	Class  string            `yaml:"class,omitempty" json:"class,omitempty"`
	Config map[string]any    `yaml:"config,omitempty" json:"config,omitempty"`
	Env    map[string]string `yaml:"env,omitempty" json:"env,omitempty"`
}

// LoadConfig reads and parses a runos.yaml config file
func LoadConfig(path string) (*DeployConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("runos.yaml not found at %s", path)
		}
		return nil, fmt.Errorf("failed to read config: %w", err)
	}

	// Issue 91: yaml.v3 silently truncates float literals to int when
	// the target field is int-typed (e.g. `cpuRequestMc: 0.5` decodes
	// to int(0)), and k8s treats limit=0 as UNLIMITED — the user
	// thinks they capped at 0.5mc/0.5MB; the pod actually has no
	// limits. Pre-decode the yaml as a generic map and refuse the
	// fractional case before the typed decode silently rounds it.
	if err := refuseFractionalResourceFields(data); err != nil {
		return nil, err
	}

	var config DeployConfig
	// KnownFields(true) makes the decoder fail with a typed error when
	// the yaml carries a key that isn't on DeployConfig. Pre-fix
	// (yaml.Unmarshal) silently dropped typos like `replica` (vs
	// `replicas`), `healtCheck`, `envVars`, so the user saw a deploy
	// exit 0 and a server that ignored half their config. The strict
	// decoder names the offending field in the error so the user can
	// fix the typo immediately. Issue 50.
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(&config); err != nil {
		if err == io.EOF {
			return nil, fmt.Errorf("runos.yaml at %s is empty", path)
		}
		// Issue 104: yaml.v3's strict-decoder error names the Go target
		// type ("not found in type deploy.DeployConfig"), which leaks an
		// internal implementation detail into a user-facing message and
		// confuses users whose mental model is the on-disk yaml. Replace
		// the Go-type tail with "in runos.yaml" so the message stays
		// schema-oriented.
		// Issue 117: when the unknown field is `envVars` / `secretEnvVars`
		// (valid in the apps/add body but not in runos.yaml), append a
		// hint pointing at the correct yaml field + management command.
		msg := sanitizeYAMLTypeName(err.Error())
		if hint := envFieldHint(msg); hint != "" {
			msg += "\n  " + hint
		}
		return nil, fmt.Errorf("failed to parse config: %s", msg)
	}

	if err := config.Validate(); err != nil {
		return nil, err
	}
	config.findListsWithoutValue(data)

	return &config, nil
}

// Validate checks that required fields are present.
//
// A port specification is required, supplied either via the legacy scalar
// `port` field or via the canonical `servicePortMappings` array. The two are
// mutually compatible: when both are set, the conductor prefers the canonical
// form. Each port must fall in 1-65535.
func (c *DeployConfig) Validate() error {
	if c.App == "" {
		return fmt.Errorf("`app:` field is required in runos.yaml")
	}

	// Issue 88: HTTP probe paths must be a single line beginning with /.
	// yaml block-scalar (`|`) and folded-scalar (`>`) forms otherwise let
	// a user stuff newlines into the value, which k8s probe semantics
	// don't define. Same shape applies to the prometheus metricsPath.
	// Checked before the port branching because both port styles share
	// these optional fields.
	if err := validateHTTPPath("healthCheckPath", c.HealthCheckPath); err != nil {
		return err
	}
	if err := validateHTTPPath("metricsPath", c.MetricsPath); err != nil {
		return err
	}

	hasMappings := len(c.ServicePortMappings) > 0
	if !hasMappings {
		if c.Port <= 0 || c.Port > 65535 {
			return fmt.Errorf("valid port (1-65535) is required in runos.yaml (or set servicePortMappings)")
		}
		return nil
	}

	// Canonical mappings supplied, validate each entry.
	for i, m := range c.ServicePortMappings {
		if m.Port <= 0 || m.Port > 65535 {
			return fmt.Errorf("servicePortMappings[%d].port must be 1-65535", i)
		}
	}
	return nil
}

// resourceIntegerFields lists the top-level yaml keys whose value must
// be a non-negative integer literal (no float syntax). yaml.v3 silently
// coerces `0.5` to int(0) when the target struct field is int-typed,
// which on k8s means "no limit" rather than "half a millicore". The
// validator below refuses the float-literal case before the typed
// decode runs.
var resourceIntegerFields = []string{
	"cpuRequestMc",
	"cpuLimitMc",
	"memoryRequestMb",
	"memoryLimitMb",
	"replicas",
	"storageMb",
	"healthCheckPort",
	"metricsPort",
	"port",
}

// sanitizeYAMLTypeName rewrites yaml.v3's strict-decoder "not found in
// type deploy.DeployConfig" tail to "not found in runos.yaml" so the
// surfaced error stays oriented around the schema the user actually
// edits, not the Go target type. Pure helper for test coverage. Issue
// 104. Idempotent and only touches the tail; other yaml.v3 errors that
// don't carry the type name pass through unchanged.
func sanitizeYAMLTypeName(msg string) string {
	return strings.ReplaceAll(msg, "in type deploy.DeployConfig", "in runos.yaml")
}

// envFieldHint returns a did-you-mean hint for known apps-add body
// fields that get pasted into runos.yaml by accident: `envVars` and
// `secretEnvVars`. Both are valid on the apps/add HTTP body but not on
// the runos.yaml schema (env vars live in side files + are managed via
// `apps env-vars set` / `apps secret-env-vars set`). Returns an empty
// string when the message doesn't carry one of those field names. Pure
// helper for test coverage. Issue 117.
func envFieldHint(strictMsg string) string {
	return EnvVarsBodyFieldHint(unknownYAMLFieldName(strictMsg))
}

// EnvVarsBodyFieldHint maps an apps-add HTTP body env field name
// (`envVars` / `secretEnvVars`) to the side-file/command hint shown when
// the field is pasted into runos.yaml by accident. Shared by this
// package's strict loader and by internal/apps' LoadLocalApp guard so
// the deploy / diff / sync surfaces emit one consistent message.
// Returns an empty string for any other field name.
func EnvVarsBodyFieldHint(field string) string {
	switch field {
	case "envVars":
		return "hint: plain env vars live in a side file (runos.<cid>.<id>.config.env, referenced by `env:` in runos.yaml), or push to the server with `runos apps env-vars set <appId> -f body.yaml`."
	case "secretEnvVars":
		return "hint: secret env vars live in a side file (.runos.<cid>.<id>.env, referenced by `secretEnv:` in runos.yaml; gitignored), or push to the server with `runos apps secret-env-vars set <appId> -f body.yaml`."
	}
	return ""
}

// unknownYAMLFieldRegex extracts the offending field name from yaml.v3's
// strict-decoder error after sanitizeYAMLTypeName rewrites the Go-type
// tail. Format: "field <name> not found in runos.yaml".
var unknownYAMLFieldRegex = regexp.MustCompile(`field (\w+) not found in runos\.yaml`)

func unknownYAMLFieldName(msg string) string {
	m := unknownYAMLFieldRegex.FindStringSubmatch(msg)
	if len(m) < 2 {
		return ""
	}
	return m[1]
}

// refuseFractionalResourceFields decodes the yaml into a generic
// map[string]any and inspects the resource-integer fields. If any are
// present with a non-integer literal (float), it refuses with a clear
// error naming the field. Issue 91.
func refuseFractionalResourceFields(data []byte) error {
	var raw map[string]any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		// Will be caught by the strict decode downstream; don't double-
		// report parse errors here.
		return nil
	}
	for _, field := range resourceIntegerFields {
		v, ok := raw[field]
		if !ok {
			continue
		}
		switch n := v.(type) {
		case int, int64, uint, uint64:
			// Already an integer literal, fine.
		case float32, float64:
			return fmt.Errorf("%s must be an integer, got fractional value %v (k8s resource limit of 0 means UNLIMITED; check that you wrote a whole number)", field, n)
		default:
			// String, bool, etc. — the typed decode will fail with a
			// better message than we can construct here.
		}
	}
	return nil
}

// validateHTTPPath refuses values that aren't a single-line HTTP path
// beginning with `/`. Empty values pass through (the field is optional).
// Pure helper so the regression test exercises each rejection mode
// without building a full DeployConfig.
func validateHTTPPath(field, value string) error {
	if value == "" {
		return nil
	}
	for i := 0; i < len(value); i++ {
		c := value[i]
		if c < 0x20 || c == 0x7f {
			return fmt.Errorf("%s contains control byte 0x%02x at position %d (must be a single-line HTTP path starting with /)", field, c, i)
		}
	}
	if value[0] != '/' {
		return fmt.Errorf("%s %q must begin with /", field, value)
	}
	for i := 0; i < len(value); i++ {
		if value[i] == ' ' || value[i] == '\t' {
			return fmt.Errorf("%s %q must not contain whitespace", field, value)
		}
	}
	return nil
}

// ValidateAID checks that the config AID matches the session AID
func ValidateAID(configAID, sessionAID string) error {
	if configAID == "" {
		return nil // No AID in config, allow
	}
	if configAID == sessionAID {
		return nil // AIDs match, allow
	}
	return fmt.Errorf("config file AID (%s) does not match session AID (%s). Ensure you're logged into the correct account", configAID, sessionAID)
}

// ReconcileCID resolves a single cluster id from the two possible sources
// during a deploy: the flag-or-config value the user supplied (callerCID)
// and the cid: field embedded in the loaded yaml (yamlCID). Both empty
// returns ("", nil) so the caller can decide whether the resulting absence
// is acceptable (e.g. apps_diff allows empty when neither is set; the
// deploy verbs require non-empty post-reconcile). Mismatch when both are
// set is the cross-cluster-push guard — pre-fix, runos deploy silently
// used the caller's cid and ignored the yaml, so a stale --cid plus a
// directory-per-app yaml could push to the wrong cluster. apps_diff
// (cmd/apps.go:bindToYAML) already has the equivalent check; this lifts
// it into a shared helper so the deploy verbs can adopt it without
// duplicating the message. Regression target: I18-B.
func ReconcileCID(callerCID, yamlCID string) (string, error) {
	switch {
	case yamlCID == "":
		return callerCID, nil
	case callerCID == "":
		return yamlCID, nil
	case callerCID != yamlCID:
		return "", fmt.Errorf("cluster mismatch: yaml is for cluster %q but --cid (or default) is %q, refusing to deploy to a different cluster than expected", yamlCID, callerCID)
	default:
		return callerCID, nil
	}
}

// LegacyEnvFilename returns the cluster-scoped, app-agnostic env filename
// (.runos.{CID}.env) that older CLI versions used as a fallback when the
// yaml didn't carry an explicit env path. Exposed so callers can detect
// stragglers and nudge users to migrate; never written to.
func LegacyEnvFilename(cid string) string {
	return fmt.Sprintf(".runos.%s.env", cid)
}

// ResolveArchiveRoot returns the absolute directory `runos deploy` should
// tarball, given the yaml's directory and the optional sourceDir field.
// sourceDir is interpreted relative to configDir so the value stays
// portable across machines (a yaml committed to git keeps working after
// clone). Empty sourceDir means configDir itself, the historic default.
//
// Rejects:
//   - absolute sourceDir (would lock the yaml to one user's filesystem).
//   - sourceDir resolving to a non-existent path or a non-directory.
//
// Does NOT reject `..` — escaping the yaml's directory is the whole
// point of the field for the directory-per-app shape (yaml in
// runos.<cid>.<id>/, source at the parent project root).
func ResolveArchiveRoot(configDir, sourceDir string) (string, error) {
	trimmed := strings.TrimSpace(sourceDir)
	if trimmed == "" {
		trimmed = "."
	}
	if filepath.IsAbs(trimmed) {
		return "", fmt.Errorf("sourceDir must be relative (got absolute path %q); relative paths keep the yaml portable across machines", trimmed)
	}
	resolved := filepath.Clean(filepath.Join(configDir, trimmed))
	info, err := os.Stat(resolved)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("sourceDir %q (resolved to %q) does not exist", trimmed, resolved)
		}
		return "", fmt.Errorf("stat sourceDir %q: %w", resolved, err)
	}
	if !info.IsDir() {
		return "", fmt.Errorf("sourceDir %q (resolved to %q) is not a directory", trimmed, resolved)
	}
	return resolved, nil
}

// ResolveDockerfilePath returns the absolute path to the Dockerfile
// inside an already-resolved archive root, validating that the file
// exists before the upload starts. The yaml's `dockerfile:` field is
// relative to `sourceDir` (mirroring Docker's own convention: the
// Dockerfile path is relative to the build context). Empty defaults
// to "Dockerfile" at the archive root.
//
// Rejects:
//   - absolute dockerfile path (would lock the yaml to one machine).
//   - paths that escape the archive root (`../`, etc.) — the resolved
//     path must stay within archiveRoot or buildctl on the build
//     server can't find it in the uploaded tarball.
//   - dockerfile resolving to a non-existent path or a non-regular file.
//
// I27-Y pre-flight: pre-fix, a misconfigured `dockerfile:` field (typo,
// or wrong-relative path) silently uploaded the tarball, and the build
// server failed late with `failed to read dockerfile: open <name>: no
// such file or directory` after the user had already burned the
// archive-upload round-trip. Validating at this layer surfaces the
// mistake before any network call. Symmetric in shape with
// ResolveArchiveRoot.
func ResolveDockerfilePath(archiveRoot, dockerfile string) (string, error) {
	trimmed := strings.TrimSpace(dockerfile)
	if trimmed == "" {
		trimmed = "Dockerfile"
	}
	if filepath.IsAbs(trimmed) {
		return "", fmt.Errorf("dockerfile must be relative to sourceDir (got absolute path %q); relative paths keep the yaml portable across machines", trimmed)
	}
	resolved := filepath.Clean(filepath.Join(archiveRoot, trimmed))
	cleanRoot := filepath.Clean(archiveRoot)
	rel, err := filepath.Rel(cleanRoot, resolved)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("dockerfile %q escapes the build context (resolved to %q, outside %q); set sourceDir so the Dockerfile lives inside it", trimmed, resolved, cleanRoot)
	}
	info, err := os.Stat(resolved)
	if err != nil {
		if os.IsNotExist(err) {
			return "", fmt.Errorf("dockerfile %q (resolved to %q) does not exist; check the path is relative to sourceDir (=%q)", trimmed, resolved, cleanRoot)
		}
		return "", fmt.Errorf("stat dockerfile %q: %w", resolved, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("dockerfile %q (resolved to %q) is not a regular file", trimmed, resolved)
	}
	return resolved, nil
}

// WarnLegacyEnv prints a one-line stderr hint when configDir contains a
// pre-multi-yaml env file (.runos.{CID}.env, no app id) and the loaded
// yaml doesn't pin an explicit secret-env path. Non-blocking: deploy
// proceeds either way. The check is best-effort, stat errors are swallowed.
func WarnLegacyEnv(configDir string, config *DeployConfig, cid string) {
	if config.SecretEnv != "" {
		return
	}
	legacy := filepath.Join(configDir, LegacyEnvFilename(cid))
	if _, err := os.Stat(legacy); err != nil {
		return
	}
	target := ".runos." + cid + ".<id>.env"
	if config.ID != "" {
		target = fmt.Sprintf(".runos.%s.%s.env", cid, config.ID)
	}
	fmt.Fprintf(os.Stderr,
		"Warning: %s is the pre-multi-yaml env layout and is no longer auto-loaded. "+
			"Rename it to %s, or set 'secretEnv: <path>' in runos.yaml.\n",
		LegacyEnvFilename(cid), target,
	)
}

// DefaultSecretEnvFilename returns the default sensitive env filename for a
// given cluster and app ID. Leading dot keeps it gitignored by default.
func DefaultSecretEnvFilename(cid, appID string) string {
	return fmt.Sprintf(".runos.%s.%s.env", cid, appID)
}

// DefaultEnvFilename returns the default plain env filename for a given
// cluster and app ID. No leading dot — this file IS committed to VCS.
func DefaultEnvFilename(cid, appID string) string {
	return fmt.Sprintf("runos.%s.%s.config.env", cid, appID)
}

// LocalDomainFqdns returns the deduplicated set of fqdns the local
// yaml declares, drawing from both the legacy top-level `domain:` slice
// AND each `servicePortMappings[].domains[].fqdn`. Used by the pre-
// deploy domain-removal gate (I2-4e) to compare against the server's
// per-app custom-domain list and surface any fqdn that the next deploy
// would silently remove.
//
// Returned slice is in declaration order with duplicates collapsed:
// a user who lists the same fqdn at top-level AND under a port mapping
// gets a single entry. Empty input → empty output.
func LocalDomainFqdns(c *DeployConfig) []string {
	if c == nil {
		return nil
	}
	seen := make(map[string]struct{})
	var out []string
	add := func(s string) {
		if s == "" {
			return
		}
		if _, ok := seen[s]; ok {
			return
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	for _, fqdn := range c.Domain {
		add(fqdn)
	}
	for _, mapping := range c.ServicePortMappings {
		for _, d := range mapping.Domains {
			add(d.Fqdn)
		}
	}
	return out
}

// SaysNothingAboutDomain reports whether the yaml leaves the domains of
// port unsaid: it has no list for that port, and no top-level `domain:`,
// which is the list of the whole app. A port that the yaml does not have is
// unsaid only when the yaml has no domain list at all. This is how the
// server reads runos.yaml (FCR 3963, for an upload since FCR 3972).
func (c *DeployConfig) SaysNothingAboutDomain(port int) bool {
	if c.Domain != nil {
		return false
	}
	stated, unsaid := false, false
	for _, m := range c.ServicePortMappings {
		if m.Domains != nil {
			stated = true
		} else if m.Port == port {
			unsaid = true
		}
	}
	return unsaid || !stated
}

// StatesDomains reports whether the yaml has a domain list, also an empty one,
// for the whole app or for at least one port.
func (c *DeployConfig) StatesDomains() bool {
	for _, m := range c.ServicePortMappings {
		if m.Domains != nil {
			return true
		}
	}
	return c.Domain != nil
}

// NoDomainsAt reports how the yaml leaves a port that it has without a
// domain: it says nothing about them (unsaid), or it gives an empty list, at
// the port or for the whole app (empty). Both are false for a port with a list
// of names, and for a port that the yaml does not have.
func (c *DeployConfig) NoDomainsAt(port int) (unsaid, empty bool) {
	for _, m := range c.ServicePortMappings {
		switch {
		case m.Port != port:
			continue
		case m.Domains != nil:
			return false, len(m.Domains) == 0
		case c.Domain != nil:
			return false, len(c.Domain) == 0
		}
		return true, false
	}
	return false, false
}

// NamesDomainAt reports whether the yaml names a domain for port. A top-level
// `domain:` belongs to the first port. Port 0 is a port that the server did not
// say, and stands for the whole app.
func (c *DeployConfig) NamesDomainAt(port int) bool {
	first := c.Port
	if len(c.ServicePortMappings) > 0 {
		first = c.ServicePortMappings[0].Port
	}
	named := func(name string) bool { return strings.TrimSpace(name) != "" }
	if (port == 0 || port == first) && slices.ContainsFunc(c.Domain, named) {
		return true
	}
	return slices.ContainsFunc(c.ServicePortMappings, func(m ServicePortMapping) bool {
		return (port == 0 || port == m.Port) && slices.ContainsFunc(m.Domains, func(d MappingDomain) bool { return named(d.Fqdn) })
	})
}

// NodeTagsThatGo returns the node tags of the server that the yaml does not
// list. A deploy removes them; without a nodeAffinityTags line that is all of
// them, unless the server keeps them then (DeployCapabilities.NodeTagsPreserved).
func (c *DeployConfig) NodeTagsThatGo(serverTags []string) []string {
	var gone []string
	for _, tag := range serverTags {
		if !slices.ContainsFunc(c.NodeAffinityTags, func(t string) bool { return comparableTag(t) == comparableTag(tag) }) {
			gone = append(gone, tag)
		}
	}
	return gone
}

// comparableTag is a tag name ("key" or "key:value") as the server compares
// it. Only for a comparison.
func comparableTag(name string) string {
	key, value, _ := strings.Cut(name, ":")
	return strings.TrimSpace(key) + ":" + strings.TrimSpace(value)
}

// HasLegacyFields reports whether the loaded config uses any of the
// top-level shorthand fields that conflict with servicePortMappings on
// the server side:
//   - port            (duplicates servicePortMappings[].port)
//   - standardHttps   (duplicates servicePortMappings[].standardHttps)
//
// Top-level `domain:` is intentionally NOT flagged here: it remains the
// documented form in the `domain` topic and the conductor folds it into
// the first mapping's `domains` cleanly. Calling it deprecated when
// every doc example uses it is a signal-quality regression for the LLM
// driving the deploy (and a UX papercut for humans).
//
// Used by the pre-deploy gate to surface a tailored "migrate via
// `runos apps pull --force`" message instead of the generic drift
// refusal, but only for the truly conflicting shorthands.
func HasLegacyFields(c *DeployConfig) bool {
	if c == nil {
		return false
	}
	if c.Port > 0 {
		return true
	}
	if c.StandardHttps != nil {
		return true
	}
	return false
}
