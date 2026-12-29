package plugin

import (
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
)

// Env contains the whitelisted runtime environment injected by the host.
type Env struct {
	PluginID      string
	PluginVersion string
	DataDir       string
	PluginToken   string
	HostAPIURL    string
	HostAPIToken  string
	HostVersion   string
}

// LoadEnv reads LETING_* environment variables. LETING_DATA_DIR and
// LETING_PLUGIN_TOKEN are required; defaultID/defaultVersion are used when the
// corresponding environment variables are missing.
func LoadEnv(defaultID, defaultVersion string) (Env, error) {
	env := Env{
		PluginID:      envOr(EnvPluginID, defaultID),
		PluginVersion: envOr(EnvPluginVersion, defaultVersion),
		DataDir:       strings.TrimSpace(os.Getenv(EnvDataDir)),
		PluginToken:   strings.TrimSpace(os.Getenv(EnvPluginToken)),
		HostAPIURL:    strings.TrimSpace(os.Getenv(EnvHostAPIURL)),
		HostAPIToken:  strings.TrimSpace(os.Getenv(EnvHostAPIToken)),
		HostVersion:   strings.TrimSpace(os.Getenv(EnvHostVersion)),
	}
	if env.DataDir == "" {
		return env, errors.New("LETING_DATA_DIR is required")
	}
	if env.PluginToken == "" {
		return env, errors.New("LETING_PLUGIN_TOKEN is required")
	}
	return env, nil
}

func envOr(key, fallback string) string {
	if value := strings.TrimSpace(os.Getenv(key)); value != "" {
		return value
	}
	return fallback
}

// IsLoopbackHost reports whether host is an explicit loopback address.
func IsLoopbackHost(host string) bool {
	host = strings.ToLower(strings.TrimSpace(host))
	if host == "" {
		return false
	}
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

// ValidateListenAddr validates a --listen address; an empty host such as
// ":18080" is rejected because it would bind all interfaces.
func ValidateListenAddr(addr string) error {
	host, _, err := net.SplitHostPort(strings.TrimSpace(addr))
	if err != nil {
		return fmt.Errorf("invalid listen address: %w", err)
	}
	if !IsLoopbackHost(host) {
		return fmt.Errorf("listen address must bind to loopback, got %q", host)
	}
	return nil
}

// WriteReadyLine writes the single-line stdout handshake JSON.
func WriteReadyLine(w io.Writer, id, version string, port int) error {
	line, err := json.Marshal(ReadyLine{
		Type:     "ready",
		Protocol: ProtocolVersion,
		ID:       id,
		Version:  version,
		Port:     port,
	})
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(w, string(line))
	return err
}

// BearerToken extracts the token from an Authorization: Bearer header.
func BearerToken(r *http.Request) string {
	if r == nil {
		return ""
	}
	raw := strings.TrimSpace(r.Header.Get("Authorization"))
	if !strings.HasPrefix(raw, "Bearer ") {
		return ""
	}
	return strings.TrimSpace(strings.TrimPrefix(raw, "Bearer "))
}

// TokenEqual compares two tokens in constant time.
func TokenEqual(got, want string) bool {
	if got == "" || want == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}

// RequireBearer validates the incoming request's plugin bearer token and
// writes a 401 JSON error when it does not match.
func RequireBearer(w http.ResponseWriter, r *http.Request, token string) bool {
	if TokenEqual(BearerToken(r), token) {
		return true
	}
	WriteError(w, http.StatusUnauthorized, "unauthorized", "unauthorized")
	return false
}

// WriteJSON writes a JSON response with the given HTTP status.
func WriteJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// WriteError writes the unified error body.
func WriteError(w http.ResponseWriter, status int, code, message string) {
	WriteJSON(w, status, ErrorBody{Code: code, Error: message})
}

// WriteRPCError writes an HTTP 200 RPC failure response.
func WriteRPCError(w http.ResponseWriter, code, message string) {
	WriteJSON(w, http.StatusOK, RPCResponse{
		OK:    false,
		Error: &RPCError{Code: code, Message: message},
	})
}
