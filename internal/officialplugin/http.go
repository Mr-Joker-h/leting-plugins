package officialplugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// MaxResponseBytes bounds every official API response body.
const MaxResponseBytes int64 = 4 << 20

// HTTPError reports a non-200 HTTP status without exposing the request URL.
type HTTPError struct {
	StatusCode int
}

func (e *HTTPError) Error() string {
	return fmt.Sprintf("平台返回状态码 %d", e.StatusCode)
}

// Request describes one outbound official API request.
type Request struct {
	Method    string
	URL       string
	Body      []byte
	Headers   map[string]string
	UserAgent string
	Accept    string
	MaxBytes  int64
}

// Fetch performs one HTTP request and returns at most MaxBytes bytes. Non-200
// responses are returned as *HTTPError; network errors never include the URL
// (which may contain an API key in the query string).
func Fetch(ctx context.Context, client *http.Client, req Request) ([]byte, error) {
	if client == nil {
		return nil, errors.New("HTTP client unavailable")
	}
	method := req.Method
	if method == "" {
		method = http.MethodGet
	}
	var body io.Reader
	if len(req.Body) > 0 {
		body = strings.NewReader(string(req.Body))
	}
	httpReq, err := http.NewRequestWithContext(ctx, method, req.URL, body)
	if err != nil {
		return nil, errors.New("构造请求失败")
	}
	if req.UserAgent != "" {
		httpReq.Header.Set("User-Agent", req.UserAgent)
	}
	accept := req.Accept
	if accept == "" {
		accept = "application/json"
	}
	httpReq.Header.Set("Accept", accept)
	for k, v := range req.Headers {
		if strings.TrimSpace(k) != "" && v != "" {
			httpReq.Header.Set(k, v)
		}
	}
	resp, err := client.Do(httpReq)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			return nil, err
		}
		return nil, errors.New("网络请求失败")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, &HTTPError{StatusCode: resp.StatusCode}
	}
	maxBytes := req.MaxBytes
	if maxBytes <= 0 {
		maxBytes = MaxResponseBytes
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes+1))
	if err != nil {
		return nil, errors.New("读取平台响应失败")
	}
	if int64(len(data)) > maxBytes {
		return nil, errors.New("平台响应过大")
	}
	return data, nil
}

// FetchJSON performs one request and decodes JSON into out.
func FetchJSON(ctx context.Context, client *http.Client, req Request, out any) error {
	data, err := Fetch(ctx, client, req)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, out); err != nil {
		return errors.New("平台返回的数据无法解析")
	}
	return nil
}

// StatusCode extracts an HTTP status code from err, if present.
func StatusCode(err error) (int, bool) {
	var he *HTTPError
	if errors.As(err, &he) {
		return he.StatusCode, true
	}
	return 0, false
}

// NetworkFailureMessage maps context errors and generic failures to a safe
// user-facing message that never includes request URLs or credentials.
func NetworkFailureMessage(ctx context.Context, err error) string {
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) || ctx.Err() != nil {
		return "请求超时，请检查网络或代理设置"
	}
	return "网络请求失败，请检查网络或代理设置"
}
