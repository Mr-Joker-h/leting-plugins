// Package plugin contains the Leting host plugin contract v1 constants, wire
// types and small helpers shared by plugin authors.
package plugin

import "encoding/json"

const (
	// ProtocolVersion is the only host <-> plugin protocol version supported.
	ProtocolVersion = 1
	// SchemaVersion is the manifest schema version.
	SchemaVersion = 1
	// ManifestFilename is the plugin manifest file at the archive root.
	ManifestFilename = "manifest.json"
	// MarketIndexFilename is the market index file at a source repository root.
	MarketIndexFilename = "leting-market.json"
)

// Environment variable names injected by the Leting host.
const (
	EnvPluginID      = "LETING_PLUGIN_ID"
	EnvPluginVersion = "LETING_PLUGIN_VERSION"
	EnvDataDir       = "LETING_DATA_DIR"
	EnvPluginToken   = "LETING_PLUGIN_TOKEN"
	EnvHostAPIURL    = "LETING_HOST_API_URL"
	EnvHostAPIToken  = "LETING_HOST_API_TOKEN"
	EnvHostVersion   = "LETING_HOST_VERSION"
)

// Host request headers injected on proxied /api/plugins/<id>/proxy/* requests.
const (
	HeaderPluginID  = "X-Leting-Plugin-Id"
	HeaderUserID    = "X-Leting-User-Id"
	HeaderUserRole  = "X-Leting-User-Role"
	HeaderUserPerms = "X-Leting-User-Perms"
	HeaderRequestID = "X-Leting-Request-Id"
	// HeaderActingUserID is sent by plugins to the host internal bridge API
	// for user-triggered calls. Never set it for system/background calls.
	HeaderActingUserID = "X-Leting-Acting-User-Id"
)

// Supported manifest permissions.
const (
	PermissionBooksRead           = "books.read"
	PermissionBooksWrite          = "books.write"
	PermissionNovelsRead          = "novels.read"
	PermissionNovelsWrite         = "novels.write"
	PermissionAuthorsRead         = "authors.read"
	PermissionAuthorsWrite        = "authors.write"
	PermissionNarratorsRead       = "narrators.read"
	PermissionNarratorsWrite      = "narrators.write"
	PermissionCoversWrite         = "covers.write"
	PermissionClassificationsRead = "classifications.read"
	PermissionConfigOwn           = "config.own"
	PermissionUIServe             = "ui.serve"
)

// Supported manifest capabilities.
const (
	CapabilityScraper = "scraper"
	CapabilityAI      = "ai"
)

// Cross-plugin capability contract names.
const (
	CapabilityAIAssist          = "ai.assist"
	CapabilityScraperMetadata   = "scraper.metadata"
	CapabilityScraperAutoscrape = "scraper.autoscrape"
)

// Standard host event names.
const (
	EventBookIngested  = "book.ingested"
	EventNovelIngested = "novel.ingested"
)

// Supported UI slot names.
const (
	SlotAdminSettingsTab        = "admin.settings.tab"
	SlotAdminSettingsUsage      = "admin.settings.usage"
	SlotAdminNavExtra           = "admin.nav.extra"
	SlotBookDetailScrape        = "book.detail.scrape"
	SlotBookEditScrape          = "book.edit.scrape"
	SlotBookEditClassification  = "book.edit.classification"
	SlotNovelDetailScrape       = "novel.detail.scrape"
	SlotNovelEditScrape         = "novel.edit.scrape"
	SlotNovelEditClassification = "novel.edit.classification"
	SlotAuthorDetailPanel       = "author.detail.panel"
	SlotNarratorDetailPanel     = "narrator.detail.panel"
)

// ReadyLine is printed as a single JSON line on stdout once the plugin HTTP
// server is listening.
type ReadyLine struct {
	Type     string `json:"type"`
	Protocol int    `json:"protocol"`
	ID       string `json:"id"`
	Version  string `json:"version"`
	Port     int    `json:"port"`
}

// HealthResponse is returned by GET /v1/health.
type HealthResponse struct {
	Status   string `json:"status"`
	Protocol int    `json:"protocol"`
	UptimeMs int64  `json:"uptimeMs"`
}

// Manifest is the strict manifest.json document validated by the host.
type Manifest struct {
	SchemaVersion  int             `json:"schemaVersion"`
	ID             string          `json:"id"`
	Name           string          `json:"name"`
	Version        string          `json:"version"`
	APIVersion     int             `json:"apiVersion"`
	Description    string          `json:"description,omitempty"`
	Author         string          `json:"author,omitempty"`
	Homepage       string          `json:"homepage,omitempty"`
	License        string          `json:"license,omitempty"`
	MinHostVersion string          `json:"minHostVersion,omitempty"`
	BinaryName     string          `json:"binaryName"`
	Capabilities   []string        `json:"capabilities,omitempty"`
	Provides       []string        `json:"provides,omitempty"`
	Consumes       []string        `json:"consumes,omitempty"`
	Events         *EventsSpec     `json:"events,omitempty"`
	Permissions    []string        `json:"permissions"`
	ConfigSchema   json.RawMessage `json:"configSchema,omitempty"`
	UI             *UISpec         `json:"ui,omitempty"`
}

// EventsSpec declares host events the plugin subscribes to.
type EventsSpec struct {
	Subscribe []string `json:"subscribe"`
}

// UISpec declares iframe pages and host-rendered slots.
type UISpec struct {
	Slots   []Slot                     `json:"slots"`
	Pages   []Page                     `json:"pages,omitempty"`
	Schemas map[string]json.RawMessage `json:"schemas,omitempty"`
}

// Slot is a single UI extension point contribution.
type Slot struct {
	Slot        string `json:"slot"`
	ID          string `json:"id"`
	Title       string `json:"title"`
	Type        string `json:"type"`
	Schema      string `json:"schema,omitempty"`
	Page        string `json:"page,omitempty"`
	Description string `json:"description,omitempty"`
	Order       int    `json:"order,omitempty"`
	Authz       string `json:"authz"`
}

// Page is a static page entry under web/ that can be opened in an iframe.
type Page struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	Entry string `json:"entry"`
}

// EventEnvelope is delivered by the host to POST /v1/events.
type EventEnvelope struct {
	EventID    string          `json:"eventId"`
	Event      string          `json:"event"`
	OccurredAt string          `json:"occurredAt,omitempty"`
	Payload    json.RawMessage `json:"payload,omitempty"`
}

// RPCRequest is sent by the host to POST /v1/rpc.
type RPCRequest struct {
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
	Context json.RawMessage `json:"context,omitempty"`
}

// RPCError is the structured error inside an RPC response.
type RPCError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// RPCResponse is returned by POST /v1/rpc.
type RPCResponse struct {
	OK     bool      `json:"ok"`
	Result any       `json:"result,omitempty"`
	Error  *RPCError `json:"error,omitempty"`
}

// ConfigEnvelope is the body of PUT /v1/config (host -> plugin).
type ConfigEnvelope struct {
	Values map[string]json.RawMessage `json:"values"`
}

// SecretStatus reports whether a secret is configured without exposing it.
type SecretStatus struct {
	Set   bool   `json:"set"`
	Last4 string `json:"last4"`
}

// ConfigView is returned by GET /v1/config. Secret values are never echoed.
type ConfigView struct {
	Values     map[string]any          `json:"values"`
	Secrets    map[string]SecretStatus `json:"secrets"`
	Configured bool                    `json:"configured"`
	UpdatedAt  string                  `json:"updatedAt,omitempty"`
}

// ErrorBody is the unified error response shape used by plugin routes.
type ErrorBody struct {
	Code   string            `json:"code"`
	Error  string            `json:"error"`
	Fields map[string]string `json:"fields,omitempty"`
}
