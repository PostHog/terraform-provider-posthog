package httpclient

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/hashicorp/terraform-plugin-log/tflog"
	"github.com/posthog/terraform-provider/pkg/httpclient/middleware"
)

type HTTPStatusCode int

type PosthogClient struct {
	host       string
	apiKey     string
	version    string
	httpClient *http.Client
	// orgCache memoizes organization slug -> UUID resolutions. It is a
	// pointer so that all value copies of PosthogClient (the client is passed by
	// value through ProviderData and resource operations) share one cache.
	orgCache *organizationCache
}

// organizationCache memoizes organization identifier resolutions across the
// (value-copied) clients derived from a single constructed client.
type organizationCache struct {
	mu    sync.Mutex
	byKey map[string]string
}

func newOrganizationCache() *organizationCache {
	return &organizationCache{byKey: make(map[string]string)}
}

// PaginatedResponse is the standard envelope for paginated PostHog API list endpoints.
type PaginatedResponse[T any] struct {
	Results []T     `json:"results"`
	Next    *string `json:"next,omitempty"`
}

func NewDefaultClient(host, apiKey, version string, opts ...ClientOption) PosthogClient {
	// No Timeout here: it would bound the whole retry loop, including the backoff
	// sleeps, so a request that failed by timing out could never be retried. The
	// retry transport gives each attempt its own deadline instead.
	httpClient := &http.Client{
		Transport: &http.Transport{
			MaxIdleConns:        100,
			MaxIdleConnsPerHost: 10,
			IdleConnTimeout:     90 * time.Second,
			TLSHandshakeTimeout: 10 * time.Second,
		},
	}

	httpClient.Transport = middleware.NewRetryTransport(httpClient.Transport, middleware.DefaultRetryConfig())

	for _, opt := range opts {
		opt(httpClient)
	}

	return PosthogClient{
		host:       host,
		apiKey:     apiKey,
		version:    version,
		httpClient: httpClient,
		orgCache:   newOrganizationCache(),
	}
}

func NewClient(client *http.Client, host, apiKey, version string, opts ...ClientOption) PosthogClient {
	for _, opt := range opts {
		opt(client)
	}

	return PosthogClient{
		host:       host,
		apiKey:     apiKey,
		version:    version,
		httpClient: client,
		orgCache:   newOrganizationCache(),
	}
}

func (c *PosthogClient) doRequest(ctx context.Context, method, path string, body any) ([]byte, HTTPStatusCode, error) {
	url := fmt.Sprintf("%s%s", c.host, path)

	var reqBody io.Reader
	var bodyBytes []byte
	if body != nil {
		var err error
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return nil, 0, fmt.Errorf("failed to marshal request: %w", err)
		}
		reqBody = bytes.NewReader(bodyBytes)
	}

	req, err := http.NewRequestWithContext(ctx, method, url, reqBody)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to create request: %w", err)
	}

	// Set GetBody for retry support
	if bodyBytes != nil {
		req.GetBody = func() (io.ReadCloser, error) {
			return io.NopCloser(bytes.NewReader(bodyBytes)), nil
		}
	}

	req.Header.Set("Authorization", fmt.Sprintf("Bearer %s", c.apiKey))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", fmt.Sprintf("posthog/terraform-provider; version: %s", c.version))
	if method == http.MethodGet && managedReadSkip(ctx) {
		req.Header.Set(ManagedReadHeader, ManagedReadSkip)
	}

	tflog.Debug(ctx, "sending http request", map[string]any{"method": method, "url": url})

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("failed to send request: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	respBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, HTTPStatusCode(resp.StatusCode), fmt.Errorf("failed to read response: %w", err)
	}

	tflog.Debug(ctx, "received response", map[string]any{"status": resp.StatusCode})

	if resp.StatusCode == http.StatusTooManyRequests {
		return respBody, HTTPStatusCode(resp.StatusCode), rateLimitError(resp, respBody)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return respBody, HTTPStatusCode(resp.StatusCode), fmt.Errorf("API error (status %d): %s", resp.StatusCode, string(respBody))
	}

	return respBody, HTTPStatusCode(resp.StatusCode), nil
}

func doPost[T any](c *PosthogClient, ctx context.Context, path string, body any) (T, HTTPStatusCode, error) {
	var result T
	respBody, status, err := c.doRequest(ctx, http.MethodPost, path, body)
	if err != nil {
		return result, status, fmt.Errorf("failed to send POST request: %w", err)
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return result, status, fmt.Errorf("failed to unmarshal response: %w", err)
	}
	return result, status, nil
}

func doPostNoContent(c *PosthogClient, ctx context.Context, path string, body any) (HTTPStatusCode, error) {
	_, status, err := c.doRequest(ctx, http.MethodPost, path, body)
	if err != nil {
		return status, fmt.Errorf("failed to send POST request: %w", err)
	}
	return status, nil
}

func doGet[T any](c *PosthogClient, ctx context.Context, path string) (T, HTTPStatusCode, error) {
	var result T
	respBody, status, err := c.doRequest(ctx, http.MethodGet, path, nil)
	if err != nil {
		return result, status, fmt.Errorf("failed to send GET request: %w", err)
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return result, status, fmt.Errorf("failed to unmarshal response: %w", err)
	}
	return result, status, nil
}

func doPatch[T any](c *PosthogClient, ctx context.Context, path string, body any) (T, HTTPStatusCode, error) {
	var result T
	respBody, status, err := c.doRequest(ctx, http.MethodPatch, path, body)
	if err != nil {
		return result, status, fmt.Errorf("failed to send PATCH request: %w", err)
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return result, status, fmt.Errorf("failed to unmarshal response: %w", err)
	}
	return result, status, nil
}

func doPut[T any](c *PosthogClient, ctx context.Context, path string, body any) (T, HTTPStatusCode, error) {
	var result T
	respBody, status, err := c.doRequest(ctx, http.MethodPut, path, body)
	if err != nil {
		return result, status, fmt.Errorf("failed to send PUT request: %w", err)
	}
	if err := json.Unmarshal(respBody, &result); err != nil {
		return result, status, fmt.Errorf("failed to unmarshal response: %w", err)
	}
	return result, status, nil
}

func doPutNoContent(c *PosthogClient, ctx context.Context, path string, body any) (HTTPStatusCode, error) {
	_, status, err := c.doRequest(ctx, http.MethodPut, path, body)
	if err != nil {
		return status, fmt.Errorf("failed to send PUT request: %w", err)
	}
	return status, nil
}

func doDelete(c *PosthogClient, ctx context.Context, path string) (HTTPStatusCode, error) {
	_, status, err := c.doRequest(ctx, http.MethodDelete, path, nil)
	if err != nil {
		return status, fmt.Errorf("failed to send DELETE request: %w", err)
	}
	return status, nil
}

// rateLimitError explains a 429 the retry transport stopped waiting on. PostHog's
// body only says when the key frees up, which on its own reads as though the
// provider never waited.
func rateLimitError(resp *http.Response, body []byte) error {
	waited, reason, ok := middleware.RateLimitStop(resp)
	if !ok {
		return fmt.Errorf("API error (status %d): %s", resp.StatusCode, string(body))
	}
	after := ""
	if waited > 0 {
		after = " after waiting " + waited.String()
	}
	return fmt.Errorf("API error (status %d): rate limited by PostHog%s; stopped because %s. "+
		"PostHog limits each personal API key per minute and per hour: lower Terraform's -parallelism, "+
		"use a separate API key per configuration, or run again later. PostHog said: %s",
		resp.StatusCode, after, reason, string(body))
}

// listAll fetches all pages from a paginated endpoint, following Next links until exhausted.
func listAll[T any](c *PosthogClient, ctx context.Context, initialPath string) ([]T, error) {
	var all []T
	path := initialPath

	for path != "" {
		page, _, err := doGet[PaginatedResponse[T]](c, ctx, path)
		if err != nil {
			return nil, err
		}

		all = append(all, page.Results...)

		if page.Next == nil || *page.Next == "" {
			break
		}

		// Parse the next URL - handles both absolute and relative URLs. A link
		// that cannot be followed is an error rather than the end of the list:
		// callers such as the feature flag data source treat the result as
		// complete, and a missing entry would look like one that does not exist.
		parsed, err := url.Parse(*page.Next)
		if err != nil {
			return nil, fmt.Errorf("invalid pagination URL %q: %w", *page.Next, err)
		}
		path = parsed.Path
		if parsed.RawQuery != "" {
			path += "?" + parsed.RawQuery
		}
	}

	return all, nil
}
