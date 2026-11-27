package synthesis

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/xspeen/m-gear/intercept"
)

// ErrOutOfScope is returned when the worker-level scope gate refuses a target.
// Every refusal is logged by the gate as a decided row, and again by the caller.
var ErrOutOfScope = errors.New("synthesis: target refused by scope gate")

// maxBody bounds how much of a response the oracle reads: the score only needs
// enough of the body to detect a signature or a reflection.
const maxBody = 1 << 20 // 1 MiB

// HTTPSender performs real exchanges. Every send passes the task's target gate
// first (3D.2): a host that is not in the declared scope is refused before a
// single byte leaves the process.
type HTTPSender struct {
	Client   *http.Client
	ToolName string
}

// NewHTTPSender returns a sender with the given per-request timeout.
func NewHTTPSender(timeout time.Duration) *HTTPSender {
	if timeout <= 0 {
		timeout = 15 * time.Second
	}
	return &HTTPSender{
		Client:   &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }},
		ToolName: "synthesis",
	}
}

// buildURL places payload in the target: a {payload} placeholder wins, else the
// named parameter's value is swapped in the query, else the parameter is
// appended.
func buildURL(target, param, payload string) (string, error) {
	if strings.Contains(target, "{payload}") {
		return strings.ReplaceAll(target, "{payload}", url.QueryEscape(payload)), nil
	}
	u, err := url.Parse(target)
	if err != nil {
		return "", fmt.Errorf("synthesis: bad target %q: %w", target, err)
	}
	q := u.Query()
	// Set replaces an existing value and appends a missing one — the payload
	// always lands on the named parameter.
	q.Set(param, payload)
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// Send runs one exchange and renders it as an oracle Response.
func (h *HTTPSender) Send(ctx context.Context, req Request, payload string) (Response, error) {
	// Worker-level scope enforcement (3D.2): refuse anything outside the
	// declared scope BEFORE the request is built. The gate writes the denial
	// row itself.
	if res := intercept.GateRenderedURL(ctx, h.ToolName, req.Target); res.Code != "" {
		return Response{}, fmt.Errorf("%w: %s — %s", ErrOutOfScope, req.Target, res.Reason)
	}

	method := strings.ToUpper(strings.TrimSpace(req.Method))
	if method == "" {
		method = http.MethodGet
	}

	target := req.Target
	var body io.Reader
	if method == http.MethodGet || method == http.MethodHead {
		u, err := buildURL(target, req.Param, payload)
		if err != nil {
			return Response{}, err
		}
		target = u
	} else {
		// Body-carrying methods keep the target URL intact and put the payload
		// in the parameter, unless the URL carries the placeholder.
		if strings.Contains(target, "{payload}") {
			target = strings.ReplaceAll(target, "{payload}", url.QueryEscape(payload))
		}
		form := url.Values{}
		form.Set(req.Param, payload)
		body = strings.NewReader(form.Encode())
	}

	httpReq, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return Response{}, fmt.Errorf("synthesis: build request: %w", err)
	}
	if body != nil {
		httpReq.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	for k, v := range req.Headers {
		if k != "" {
			httpReq.Header.Set(k, v)
		}
	}
	if httpReq.Header.Get("User-Agent") == "" {
		httpReq.Header.Set("User-Agent", "m-gear-synthesis/1.0")
	}

	start := time.Now()
	resp, err := h.Client.Do(httpReq)
	elapsed := time.Since(start)
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxBody))
	return Response{
		Status: resp.StatusCode,
		Length: len(raw),
		Timing: elapsed,
		Body:   string(raw),
	}, nil
}
