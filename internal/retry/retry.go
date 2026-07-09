package retry

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"regexp"
	"strconv"
	"time"

	"github.com/jaylen/karsa/internal/llm"
)

// Default configuration constants
const (
	DefaultMaxRetries    = 10
	DefaultBaseDelayMs   = 500
	DefaultMaxDelayMs    = 30_000
	Default529MaxRetries = 10
)

// ─── Error Types ─────────────────────────────────────────────────────────────

// UnretryableError represents a permanent error that should not be retried
type UnretryableError struct {
	Err error
}

func (e *UnretryableError) Error() string {
	return fmt.Sprintf("unretryable error: %v", e.Err)
}

func (e *UnretryableError) Unwrap() error {
	return e.Err
}

// ─── Error Classification ───────────────────────────────────────────────────

// ErrorClass represents the class of an error for retry decisions
type ErrorClass int

const (
	ErrorRetryable ErrorClass = iota
	ErrorUnretryable
	ErrorRateLimited
	ErrorOverloaded // 529
)

// APIError wraps an API error with status code information
type APIError struct {
	StatusCode int
	Message    string
	Headers    map[string]string
	Err        error
}

func (e *APIError) Error() string {
	return fmt.Sprintf("API error (status %d): %s: %v", e.StatusCode, e.Message, e.Err)
}

func (e *APIError) Unwrap() error {
	return e.Err
}

// toAPIError converts an error to *APIError if possible
func toAPIError(err error) *APIError {
	if err == nil {
		return nil
	}

	// Check for our own APIError type
	var apiErr *APIError
	if errors.As(err, &apiErr) {
		return apiErr
	}

	// Check for StatusCodeCarrier interface (cross-package compatibility)
	if sc, ok := err.(StatusCodeCarrier); ok {
		return &APIError{
			StatusCode: sc.StatusCode(),
			Message:    err.Error(),
			Err:        errors.Unwrap(err),
		}
	}

	// Fallback: sidecar errors arrive as plain strings with an "HTTP <code>"
	// prefix (e.g. "HTTP 529: ..."). Parse the status code so the retry
	// classifier can recognize 5xx/429 errors from the sidecar.
	if code := parseHTTPStatus(err.Error()); code > 0 {
		return &APIError{
			StatusCode: code,
			Message:    err.Error(),
			Err:        err,
		}
	}

	return nil
}

var httpStatusRe = regexp.MustCompile(`^HTTP (\d{3})\b`)

// parseHTTPStatus extracts an HTTP status code from an error message that
// starts with "HTTP <code>" (as produced by the sidecar's formatErrorDetail).
func parseHTTPStatus(msg string) int {
	m := httpStatusRe.FindStringSubmatch(msg)
	if len(m) < 2 {
		return 0
	}
	code, err := strconv.Atoi(m[1])
	if err != nil {
		return 0
	}
	return code
}

// StatusCodeCarrier is an interface for errors that carry HTTP status codes.
// LLM clients/adapters should implement this for proper retry classification.
type StatusCodeCarrier interface {
	StatusCode() int
}

// isNetworkError checks if the error is a network-level or provider-overload error.
// The overload patterns catch sidecar errors that arrive as plain strings (without
// HTTP status codes) when the sidecar SDK wraps them in RetryError.
func isNetworkError(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	networkErrors := []string{
		"connection refused",
		"connection reset",
		"connection timed out",
		"no such host",
		"network is unreachable",
		"broken pipe",
		"econnreset",
		"epipe",
		"io timeout",
		"context deadline exceeded",
		"system is busy",
		"overloaded",
		"rate limit",
		"service temporarily unavailable",
	}
	for _, ne := range networkErrors {
		if containsIgnoreCase(msg, ne) {
			return true
		}
	}
	return false
}

func containsIgnoreCase(s, substr string) bool {
	return len(s) >= len(substr) && (s == substr || containsLower(s, substr))
}

func containsLower(s, substr string) bool {
	sLower := make([]byte, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		sLower[i] = c
	}
	substrLower := make([]byte, len(substr))
	for i := 0; i < len(substr); i++ {
		c := substr[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		substrLower[i] = c
	}
	for i := 0; i <= len(sLower)-len(substrLower); i++ {
		found := true
		for j := 0; j < len(substrLower); j++ {
			if sLower[i+j] != substrLower[j] {
				found = false
				break
			}
		}
		if found {
			return true
		}
	}
	return false
}

func classifyAPIError(apiErr *APIError) ErrorClass {
	switch apiErr.StatusCode {
	case 400:
		return ErrorUnretryable
	case 401, 403:
		return ErrorRetryable
	case 408:
		return ErrorRetryable
	case 409:
		return ErrorRetryable
	case 429:
		return ErrorRateLimited
	case 500, 502, 503, 504:
		return ErrorRetryable
	case 529:
		return ErrorOverloaded
	default:
		if apiErr.StatusCode >= 500 {
			return ErrorRetryable
		}
		return ErrorUnretryable
	}
}

// shouldRetry decides if we should retry based on attempt number and error type
func shouldRetry(apiErr *APIError, attempt, maxRetries int) bool {
	if apiErr == nil {
		return attempt <= maxRetries
	}

	class := classifyAPIError(apiErr)
	switch class {
	case ErrorRetryable, ErrorRateLimited, ErrorOverloaded:
		return attempt <= maxRetries
	case ErrorUnretryable:
		return false
	}
	return false
}

// ─── Retry Delay Calculation ────────────────────────────────────────────────

// CalculateDelay computes the delay before the next retry attempt using exponential backoff with jitter
func CalculateDelay(attempt int, retryAfterMs int64, maxDelayMs int) time.Duration {
	if retryAfterMs > 0 {
		return time.Duration(retryAfterMs) * time.Millisecond
	}

	baseDelay := float64(DefaultBaseDelayMs) * pow2(float64(attempt-1))
	jitter := baseDelay * 0.25 * rand.Float64()

	delay := baseDelay + jitter
	if delay > float64(maxDelayMs) {
		delay = float64(maxDelayMs)
	}

	return time.Duration(delay) * time.Millisecond
}

func pow2(n float64) float64 {
	result := 1.0
	for i := 0; i < int(n); i++ {
		result *= 2
	}
	return result
}

// getRetryAfterMs extracts Retry-After header value in milliseconds
func getRetryAfterMs(apiErr *APIError) int64 {
	if apiErr.Headers == nil {
		return 0
	}
	if ra, ok := apiErr.Headers["retry-after"]; ok {
		var seconds int64
		if _, err := fmt.Sscanf(ra, "%d", &seconds); err == nil {
			return seconds * 1000
		}
	}
	return 0
}

// ─── StreamRetryOptions ────────────────────────────────────────────────────

// StreamRetryOptions contains configuration for streaming retry behavior
type StreamRetryOptions struct {
	// MaxRetries is the maximum number of retry attempts (default: 10)
	MaxRetries int

	// BaseDelayMs is the base delay in milliseconds for exponential backoff (default: 500)
	BaseDelayMs int

	// MaxDelayMs is the maximum delay in milliseconds (default: 30000)
	MaxDelayMs int

	// Max529Retries is the maximum consecutive 529 errors before giving up (default: 3)
	Max529Retries int

	// FallbackModel is an optional model to switch to after repeated 529 errors
	FallbackModel string

	// OnRetry is called before each retry with the attempt number, error, and
	// delay before the next attempt.
	// If it returns false, retry is aborted
	OnRetry func(attempt int, err error, delay time.Duration) bool
}

// DefaultStreamRetryOptions returns the default retry options
func DefaultStreamRetryOptions() StreamRetryOptions {
	return StreamRetryOptions{
		MaxRetries:    DefaultMaxRetries,
		BaseDelayMs:   DefaultBaseDelayMs,
		MaxDelayMs:    DefaultMaxDelayMs,
		Max529Retries: Default529MaxRetries,
	}
}

// ─── StreamRetryer ──────────────────────────────────────────────────────────

// StreamRetryer wraps an LLM client with streaming retry capability.
// It creates RetryableStream instances that automatically handle retryable errors
// during stream consumption.
type StreamRetryer struct {
	client      llm.Client
	defaultOpts StreamRetryOptions
}

// NewStreamRetryer creates a new StreamRetryer
func NewStreamRetryer(client llm.Client, opts StreamRetryOptions) *StreamRetryer {
	if opts.MaxRetries == 0 {
		opts.MaxRetries = DefaultMaxRetries
	}
	if opts.BaseDelayMs == 0 {
		opts.BaseDelayMs = DefaultBaseDelayMs
	}
	if opts.MaxDelayMs == 0 {
		opts.MaxDelayMs = DefaultMaxDelayMs
	}
	if opts.Max529Retries == 0 {
		opts.Max529Retries = Default529MaxRetries
	}
	return &StreamRetryer{
		client:      client,
		defaultOpts: opts,
	}
}

// Chat performs an LLM chat with streaming retry support.
// Returns a RetryableStream that handles retryable errors transparently.
func (r *StreamRetryer) Chat(ctx context.Context, messages []llm.Message, opts *llm.ChatOptions, retryOpts *StreamRetryOptions) (RetryableStream, error) {
	if retryOpts == nil {
		retryOpts = &r.defaultOpts
	}
	if opts == nil {
		opts = &llm.ChatOptions{}
	}

	currentModel := opts.Model
	if currentModel == "" {
		currentModel = r.defaultOpts.FallbackModel
	}

	stream := &retryableStream{
		retryer:      r,
		messages:     messages,
		opts:         opts,
		retryOpts:    retryOpts,
		currentModel: currentModel,
		attempt:      0,
	}

	// Create initial stream
	newStream, err := r.client.Chat(ctx, messages, opts)
	if err != nil {
		return nil, err
	}
	stream.current = newStream

	return stream, nil
}

// ─── RetryableStream ────────────────────────────────────────────────────────

// RetryableStream wraps a MessageStream with automatic retry on retryable errors.
// When Next() encounters a retryable error (e.g., 529, network errors), it automatically
// re-establishes the connection and continues from the new stream.
// Implements MessageStream interface for drop-in compatibility.
type RetryableStream interface {
	// Next returns the next content block. On retryable errors, automatically retries.
	// Returns io.EOF when the stream has ended normally.
	// Returns the final error after max retries exhausted.
	Next(ctx context.Context) (llm.ContentBlock, error)

	// Usage returns the current usage statistics
	Usage() *llm.Usage

	// Stop returns the reason the stream stopped
	Stop() llm.StopReason

	// ContentBlocks returns all accumulated content blocks across retries
	ContentBlocks() []llm.ContentBlock
}

// retryableStream implements RetryableStream
type retryableStream struct {
	retryer   *StreamRetryer
	messages  []llm.Message
	opts      *llm.ChatOptions
	retryOpts *StreamRetryOptions

	current llm.MessageStream
	blocks  []llm.ContentBlock
	usage   llm.Usage
	stop    llm.StopReason

	// Retry state
	consecutive529Errors int
	attempt              int
	lastError            error
	currentModel         string
}

// Next implements MessageStream. It delegates to the underlying stream,
// catching retryable errors and automatically retrying.
func (s *retryableStream) Next(ctx context.Context) (llm.ContentBlock, error) {
	for {
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		default:
		}

		if s.current == nil {
			stream, err := s.retryer.client.Chat(ctx, s.messages, s.opts)
			if err != nil {
				s.lastError = err
				if !s.isRetryableError(err) {
					return nil, err
				}
				if retryErr := s.handleError(ctx, err); retryErr != nil {
					return nil, retryErr
				}
				continue
			}
			s.current = stream
		}

		block, err := s.current.Next(ctx)
		if err == nil {
			s.accumulate(block)
			return block, nil
		}

		if err == io.EOF {
			if s.current.Usage() != nil {
				s.usage = *s.current.Usage()
			}
			s.stop = s.current.Stop()
			return nil, io.EOF
		}

		s.lastError = err
		if !s.isRetryableError(err) {
			return nil, err
		}

		if retryErr := s.handleError(ctx, err); retryErr != nil {
			return nil, retryErr
		}
	}
}

// handleError processes a retryable error and returns the final error if retries exhausted
func (s *retryableStream) handleError(ctx context.Context, err error) error {
	apiErr := toAPIError(err)
	s.attempt++

	if !shouldRetry(apiErr, s.attempt, s.retryOpts.MaxRetries) {
		return &UnretryableError{Err: err}
	}

	// Handle 529 errors specifically
	if apiErr != nil && apiErr.StatusCode == 529 {
		s.consecutive529Errors++
		if s.consecutive529Errors >= s.retryOpts.Max529Retries {
			if s.retryOpts.FallbackModel != "" && s.retryOpts.FallbackModel != s.currentModel {
				s.currentModel = s.retryOpts.FallbackModel
				s.opts.Model = s.currentModel
				s.consecutive529Errors = 0
			} else {
				return &UnretryableError{Err: err}
			}
		}
	}

	var retryAfterMs int64
	if apiErr != nil {
		retryAfterMs = getRetryAfterMs(apiErr)
	}
	delay := CalculateDelay(s.attempt, retryAfterMs, s.retryOpts.MaxDelayMs)

	// Check retry callback
	if s.retryOpts.OnRetry != nil {
		if !s.retryOpts.OnRetry(s.attempt, err, delay) {
			return &UnretryableError{Err: err}
		}
	}

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(delay):
	}

	s.current = nil
	return nil
}

func (s *retryableStream) accumulate(block llm.ContentBlock) {
	if block == nil {
		return
	}
	s.blocks = append(s.blocks, block)

	if s.current != nil && s.current.Usage() != nil {
		s.usage = *s.current.Usage()
	}
	if s.current != nil {
		s.stop = s.current.Stop()
	}
}

func (s *retryableStream) isRetryableError(err error) bool {
	if err == nil {
		return false
	}

	apiErr := toAPIError(err)
	if apiErr != nil {
		class := classifyAPIError(apiErr)
		return class == ErrorRetryable || class == ErrorRateLimited || class == ErrorOverloaded
	}
	return isNetworkError(err)
}

func (s *retryableStream) Usage() *llm.Usage                 { return &s.usage }
func (s *retryableStream) Stop() llm.StopReason              { return s.stop }
func (s *retryableStream) ContentBlocks() []llm.ContentBlock { return s.blocks }
