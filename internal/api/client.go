package api

import (
	"bytes"
	"context"
	"encoding/json"
	goer "errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-log/tflog"

	"github.com/couchbasecloud/terraform-provider-couchbase-capella/internal/errors"
	"github.com/couchbasecloud/terraform-provider-couchbase-capella/version"
)

const clientName = "terraform-provider-couchbase-capella"

var userAgent = fmt.Sprintf("%s/%s", clientName, version.ProviderVersion)

// Client is responsible for constructing and executing HTTP requests.
type Client struct {
	*http.Client
}

// NewClient instantiates a new Client with the provided timeout.
func NewClient(timeout time.Duration) *Client {
	return &Client{
		Client: &http.Client{
			Timeout: timeout,
		},
	}
}

// Response struct is used to encapsulate the response details.
type Response struct {
	Response *http.Response
	Body     []byte
}

// EndpointCfg is used to encapsulate request details to endpoints.
type EndpointCfg struct {
	// Url is url of the endpoint to be contacted
	Url string

	// Method is the HTTP method to be requested.
	Method string

	// SuccessStatus represents the HTTP status code associated
	// with a successful response from the endpoint.
	SuccessStatus int
}

// defaultWaitAttempt re-attempt http request after 2 seconds.
const defaultWaitAttempt = time.Second * 2

// maxRetryAttempts caps the number of retries for retryable errors
// (rate limit, service unavailable, gateway timeout) so that a
// persistently unavailable endpoint fails fast instead of hanging
// for the full context timeout (10 minutes).
const maxRetryAttempts = 5

// maxBackoff caps exponential backoff to prevent unbounded growth.
const maxBackoff = 30 * time.Second

// ExecuteWithRetry is used to construct and execute a HTTP request with retry.
// It then returns the response.
func (c *Client) ExecuteWithRetry(
	ctx context.Context,
	endpointCfg EndpointCfg,
	payload any,
	authToken string,
	headers map[string]string,
) (response *Response, err error) {
	var requestBody []byte
	var dur time.Duration
	if payload != nil {
		if content, ok := headers["Content-Type"]; ok && content == "application/javascript" {
			// json.Marshal will add escape characters to the string payload which makes it invalid javascript, this is a workaround
			js, ok := payload.(string)
			if !ok {
				return nil, fmt.Errorf("%s: %w", errors.ErrNotAString, fmt.Errorf("expected string payload for javascript content type"))
			}
			requestBody = []byte(js)
		} else {
			requestBody, err = json.Marshal(payload)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", errors.ErrMarshallingPayload, err)
			}
		}
	}

	var fn = func() (response *Response, backoff time.Duration, err error) {
		// The request is bound to ctx, so a deadline or a cancel from the caller also stops a request that is in flight.
		req, err := http.NewRequestWithContext(ctx, endpointCfg.Method, endpointCfg.Url, bytes.NewReader(requestBody))
		if err != nil {
			return nil, dur, fmt.Errorf("%s: %w", errors.ErrConstructingRequest, err)
		}

		req.Header.Set("Authorization", "Bearer "+authToken)
		req.Header.Set("User-Agent", userAgent)
		for header, value := range headers {
			req.Header.Set(header, value)
		}
		apiRes, err := c.Do(req)
		if err != nil {
			return nil, dur, fmt.Errorf("%s: %w", errors.ErrExecutingRequest, err)
		}
		defer apiRes.Body.Close()

		responseBody, err := io.ReadAll(apiRes.Body)
		if err != nil {
			return
		}

		switch apiRes.StatusCode {
		case endpointCfg.SuccessStatus:
			// success case
		case http.StatusTooManyRequests:
			retryAfter := parseRetryAfter(apiRes.Header.Get("Retry-After"), time.Now())
			tflog.Debug(ctx, "API rate limited", map[string]interface{}{
				"method":       endpointCfg.Method,
				"url":          endpointCfg.Url,
				"retry_after":  retryAfter.Seconds(),
				"header_value": apiRes.Header.Get("Retry-After"),
			})
			return nil, retryAfter, errors.ErrRatelimit
		case http.StatusServiceUnavailable:
			retryAfter := parseRetryAfter(apiRes.Header.Get("Retry-After"), time.Now())
			tflog.Debug(ctx, "API returned 503 Service Unavailable, retrying", map[string]interface{}{
				"method": endpointCfg.Method,
				"url":    endpointCfg.Url,
			})
			return nil, retryAfter, errors.ErrServiceUnavailable
		case http.StatusGatewayTimeout:
			var apiError Error
			if err := json.Unmarshal(responseBody, &apiError); err != nil {
				return nil, dur, fmt.Errorf(
					"unexpected code: %d, expected: %d, body: %s",
					apiRes.StatusCode, endpointCfg.SuccessStatus, responseBody)
			}

			if apiError.Code == 7001 {
				return nil, 0, errors.ErrGatewayTimeoutForIndexDDL
			}

			return nil, dur, errors.ErrGatewayTimeout
		default:
			var apiError Error
			if err := json.Unmarshal(responseBody, &apiError); err != nil {
				return nil, dur, fmt.Errorf(
					"unexpected code: %d, expected: %d, body: %s",
					apiRes.StatusCode, endpointCfg.SuccessStatus, responseBody)
			}
			if apiError.Code == 0 {
				return nil, dur, fmt.Errorf(
					"unexpected code: %d, expected: %d, body: %s",
					apiRes.StatusCode, endpointCfg.SuccessStatus, responseBody)

			}
			return nil, dur, &apiError
		}

		return &Response{
			Response: apiRes,
			Body:     responseBody,
		}, dur, nil
	}

	return exec(ctx, fn, defaultWaitAttempt)
}

// parseRetryAfter converts a Retry-After header, in either delay-seconds or
// HTTP-date form (RFC 9110 10.2.3), to a wait duration. It returns 0 when the
// header is missing, malformed or in the past, so the caller falls back to its
// default back-off instead of failing the request.
func parseRetryAfter(header string, now time.Time) time.Duration {
	header = strings.TrimSpace(header)
	if header == "" {
		return 0
	}
	if secs, err := strconv.Atoi(header); err == nil {
		if secs < 0 {
			return 0
		}
		return time.Second * time.Duration(secs)
	}
	if at, err := http.ParseTime(header); err == nil {
		if d := at.Sub(now); d > 0 {
			return d
		}
	}
	return 0
}

func exec(
	ctx context.Context, fn func() (response *Response, dur time.Duration, err error), waitOnReattempt time.Duration,
) (*Response, error) {
	timer := time.NewTimer(time.Millisecond)
	defer timer.Stop()

	var (
		err      error
		backOff  time.Duration
		response *Response
		attempts int
	)

	const timeout = time.Minute * 10

	var cancel context.CancelFunc
	ctx, cancel = context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()

	for {
		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("timed out executing request against api: %w", ctx.Err())
		case <-timer.C:
			response, backOff, err = fn()
			if err == nil {
				return response, nil
			}

			if !isRetryable(err) {
				return response, err
			}

			if attempts >= maxRetryAttempts {
				return nil, &RetriesExhaustedError{
					Original: err,
					Attempts: attempts + 1,
					Elapsed:  time.Since(start),
				}
			}

			if backOff > 0 {
				timer.Reset(backOff)
			} else {
				timer.Reset(backoffWithJitter(attempts))
			}
			attempts++
		}
	}
}

// isRetryable reports whether err is a sentinel error that the exec loop should retry.
func isRetryable(err error) bool {
	return goer.Is(err, errors.ErrRatelimit) ||
		goer.Is(err, errors.ErrServiceUnavailable) ||
		goer.Is(err, errors.ErrGatewayTimeout)
}

// backoffWithJitter computes an exponential backoff duration with equal jitter.
// The base is defaultWaitAttempt (2s), doubling each attempt and capped at
// maxBackoff (30s). Jitter is applied as raw/2 + rand(0, raw/2) so the
// result is guaranteed to be between raw/2 and raw.
func backoffWithJitter(attempt int) time.Duration {
	raw := defaultWaitAttempt * (1 << attempt)
	if raw > maxBackoff {
		raw = maxBackoff
	}
	// Equal jitter: raw/2 + rand(0, raw/2)
	return raw/2 + time.Duration(rand.Int63n(int64(raw/2+1)))
}
