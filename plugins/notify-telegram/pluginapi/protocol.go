// Package pluginapi defines the host/plugin process protocol shared types for
// the Leting Telegram notification plugin.
package pluginapi

import "encoding/json"

const (
	// ProtocolVersion is the host/plugin HTTP/JSON protocol version.
	ProtocolVersion = 1
	// PluginID is the stable plugin identifier.
	PluginID = "com.leting.notify.telegram"
	// PluginVersion is this plugin release version.
	PluginVersion = "1.0.0"
	// SchemaVersion is the manifest schema version.
	SchemaVersion = 1
	// BinaryName is the executable base name inside release packages.
	BinaryName = "leting-plugin-notify-telegram"
	// MinHostVersion is the minimum Leting host version required.
	MinHostVersion = "0.20.0"
	// PluginName is the human readable plugin name.
	PluginName = "Telegram 推送"
	// Capability is the notification plugin capability.
	Capability = "notify"
	// ChannelProvide is the channel contract advertised to the host. The host
	// lists installed notification plugins and lets admins select channels.
	ChannelProvide = "notify.channel.telegram"
	// EventNotificationCreated is emitted by the host after in-app notifications
	// are written to the notification center.
	EventNotificationCreated = "notification.created"
)

// ReadyLine is the single JSON line written to stdout once the plugin HTTP
// server is listening.
type ReadyLine struct {
	Type     string `json:"type"`
	Protocol int    `json:"protocol"`
	ID       string `json:"id"`
	Version  string `json:"version"`
	Port     int    `json:"port"`
}

// ErrorBody is the uniform error payload for both /v1 and /plugin routes.
type ErrorBody struct {
	Code   string            `json:"code"`
	Error  string            `json:"error"`
	Fields map[string]string `json:"fields,omitempty"`
}

// ConfigPutRequest is the body of PUT /v1/config.
type ConfigPutRequest struct {
	Values map[string]json.RawMessage `json:"values"`
}

// SecretStatus reports whether a secret is configured without exposing it.
type SecretStatus struct {
	Set   bool   `json:"set"`
	Last4 string `json:"last4"`
}

// ConfigResponse is returned by GET/PUT /v1/config.
type ConfigResponse struct {
	Values    map[string]any          `json:"values"`
	Secrets   map[string]SecretStatus `json:"secrets"`
	UpdatedAt string                  `json:"updatedAt,omitempty"`
}

// EventEnvelope is the body of POST /v1/events.
type EventEnvelope struct {
	EventID    string          `json:"eventId"`
	Event      string          `json:"event"`
	OccurredAt string          `json:"occurredAt"`
	Payload    json.RawMessage `json:"payload"`
}

// RPCRequest is the body of POST /v1/rpc.
type RPCRequest struct {
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	Context json.RawMessage `json:"context"`
}

// RPCError is the structured error inside an RPCResponse.
type RPCError struct {
	Code    string `json:"code"`
	Message string `json:"message"`
}

// RPCResponse is the body returned by POST /v1/rpc.
type RPCResponse struct {
	OK     bool      `json:"ok"`
	Result any       `json:"result,omitempty"`
	Error  *RPCError `json:"error,omitempty"`
}
