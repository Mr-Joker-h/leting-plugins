package officialplugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	plugin "github.com/Mr-Joker-h/leting-plugins/sdk/go"
)

const (
	defaultTimeoutSeconds = 10
	minTimeoutSeconds     = 1
	maxTimeoutSeconds     = 120
	maxSecretRunes        = 1024
	maxContactRunes       = 200
	maxProxyRunes         = 500
)

type runtimeConfig struct {
	Secret         string
	ContactEmail   string
	Proxy          string
	TimeoutSeconds int
}

func defaultConfig() runtimeConfig {
	return runtimeConfig{TimeoutSeconds: defaultTimeoutSeconds}
}

func validateToken(label, raw string) (string, error) {
	for _, r := range raw {
		if r == '\r' || r == '\n' || r == 0 || unicode.IsControl(r) {
			return "", fmt.Errorf("%s不能包含控制字符或换行", label)
		}
	}
	v := strings.TrimSpace(raw)
	if !utf8.ValidString(v) {
		return "", fmt.Errorf("%s不是有效的文本", label)
	}
	if utf8.RuneCountInString(v) > maxSecretRunes {
		return "", fmt.Errorf("%s长度超过上限（最多 %d 字符）", label, maxSecretRunes)
	}
	for _, r := range v {
		if unicode.IsSpace(r) {
			return "", fmt.Errorf("%s不能包含空白字符", label)
		}
	}
	return v, nil
}

func validateContact(raw string) (string, error) {
	for _, r := range raw {
		if r == '\r' || r == '\n' || r == 0 || unicode.IsControl(r) {
			return "", errors.New("联系信息不能包含控制字符或换行")
		}
	}
	v := strings.TrimSpace(raw)
	if utf8.RuneCountInString(v) > maxContactRunes {
		return "", fmt.Errorf("联系信息长度超过上限（最多 %d 字符）", maxContactRunes)
	}
	return v, nil
}

func validateProxy(raw string) (string, error) {
	if !utf8.ValidString(raw) {
		return "", errors.New("代理地址格式不正确")
	}
	for _, r := range raw {
		if unicode.IsControl(r) {
			return "", errors.New("代理地址格式不正确")
		}
	}
	v := strings.TrimSpace(raw)
	if v == "" {
		return "", nil
	}
	if utf8.RuneCountInString(v) > maxProxyRunes {
		return "", fmt.Errorf("代理地址过长（最多 %d 字符）", maxProxyRunes)
	}
	for _, r := range v {
		if unicode.IsSpace(r) {
			return "", errors.New("代理地址格式不正确")
		}
	}
	u, err := url.Parse(v)
	if err != nil || u.Host == "" {
		return "", errors.New("代理地址格式不正确")
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https", "socks5", "socks5h":
	default:
		return "", errors.New("代理协议仅支持 http/https/socks5")
	}
	return v, nil
}

func last4(secret string) string {
	runes := []rune(strings.TrimSpace(secret))
	if len(runes) == 0 {
		return ""
	}
	if len(runes) <= 4 {
		return "****"
	}
	return string(runes[len(runes)-4:])
}

// applyConfigValues merges PUT /v1/config values onto the current config. The
// host always pushes the complete effective config (including the timeout
// default); such full pushes replace the snapshot so omitted secrets are
// cleared. Partial payloads (direct API calls/tests) merge onto current values.
func (s *Server) applyConfigValues(values map[string]json.RawMessage) map[string]string {
	if values == nil {
		return map[string]string{"values": "缺少 values 配置对象"}
	}
	fields := map[string]string{}
	_, fullPush := values["timeoutSeconds"]
	next := s.config()
	if fullPush {
		next = defaultConfig()
	}
	allowed := map[string]bool{
		"proxy":          true,
		"timeoutSeconds": true,
	}
	if s.opts.SecretField != "" {
		allowed[s.opts.SecretField] = true
	}
	if s.opts.HasContact {
		allowed["contactEmail"] = true
	}
	for key := range values {
		if !allowed[key] {
			fields[key] = "不支持的配置项"
		}
	}
	if len(fields) > 0 {
		return fields
	}
	for key, raw := range values {
		trimmed := strings.TrimSpace(string(raw))
		switch key {
		case s.opts.SecretField:
			if s.opts.SecretField == "" {
				continue
			}
			if trimmed == "null" {
				next.Secret = ""
				continue
			}
			var v string
			if err := json.Unmarshal(raw, &v); err != nil {
				fields[key] = "必须是字符串"
				continue
			}
			if strings.TrimSpace(v) == "" {
				// Empty input keeps the current value (cleared via full push
				// omission or explicit null).
				continue
			}
			label := s.opts.SecretLabel
			if label == "" {
				label = s.opts.SecretField
			}
			val, err := validateToken(label, v)
			if err != nil {
				fields[key] = err.Error()
				continue
			}
			next.Secret = val
		case "contactEmail":
			if trimmed == "null" {
				next.ContactEmail = ""
				continue
			}
			var v string
			if err := json.Unmarshal(raw, &v); err != nil {
				fields[key] = "必须是字符串"
				continue
			}
			val, err := validateContact(v)
			if err != nil {
				fields[key] = err.Error()
				continue
			}
			next.ContactEmail = val
		case "proxy":
			if trimmed == "null" {
				next.Proxy = ""
				continue
			}
			var v string
			if err := json.Unmarshal(raw, &v); err != nil {
				fields[key] = "必须是字符串"
				continue
			}
			val, err := validateProxy(v)
			if err != nil {
				fields[key] = err.Error()
				continue
			}
			next.Proxy = val
		case "timeoutSeconds":
			if trimmed == "null" {
				next.TimeoutSeconds = defaultTimeoutSeconds
				continue
			}
			var n int
			if err := json.Unmarshal(raw, &n); err != nil {
				fields[key] = "必须是整数"
				continue
			}
			if n < minTimeoutSeconds || n > maxTimeoutSeconds {
				fields[key] = fmt.Sprintf("超时时间需为 %d 到 %d 秒", minTimeoutSeconds, maxTimeoutSeconds)
				continue
			}
			next.TimeoutSeconds = n
		}
	}
	if len(fields) > 0 {
		return fields
	}
	s.mu.Lock()
	s.cfg = next
	s.mu.Unlock()
	return nil
}

func (s *Server) configView() plugin.ConfigView {
	cfg := s.config()
	values := map[string]any{
		"proxy":          cfg.Proxy,
		"timeoutSeconds": cfg.TimeoutSeconds,
	}
	if s.opts.HasContact {
		values["contactEmail"] = cfg.ContactEmail
	}
	secrets := map[string]plugin.SecretStatus{}
	if s.opts.SecretField != "" {
		secrets[s.opts.SecretField] = plugin.SecretStatus{
			Set:   strings.TrimSpace(cfg.Secret) != "",
			Last4: last4(cfg.Secret),
		}
	}
	return plugin.ConfigView{
		Values:     values,
		Secrets:    secrets,
		Configured: true,
	}
}
