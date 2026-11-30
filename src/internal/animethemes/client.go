package animethemes

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// DefaultEndpoint is the documented AnimeThemes GraphQL endpoint.
const DefaultEndpoint = "https://rs.animethemes.moe/graphql"

// maxPageSize is the largest page the API accepts.
const maxPageSize = 100

// maxResponseBytes caps a single page response. A full page is a few hundred
// kilobytes, so this only guards against a misbehaving upstream.
const maxResponseBytes = 32 << 20

// syncQuery fetches one page of anime with everything the catalog needs.
const syncQuery = `query Sync($first: Int!, $after: String) {
  animeConnection(pagination: {first: $first, after: $after}, sort: [ID]) {
    pageInfo { hasNextPage endCursor }
    nodes {
      id slug year season format
      title { romaji english native }
      synonyms { text }
      resourcesV2 { site externalId link }
      imagesV2 { facet link }
      series {
        pageInfo { hasNextPage }
        nodes { id slug title { romaji } }
      }
      themes {
        id type sequence slug
        group { name slug }
        song {
          id
          title { romaji native }
          staff { role as alias artist { name { main native } slug } }
        }
        entries {
          version episodes nsfw spoiler notes
          videos {
            pageInfo { hasNextPage }
            nodes {
              basename link resolution nc subbed lyrics uncen source overlap tags
              audio { link }
            }
          }
        }
      }
    }
  }
}`

// Client fetches the AnimeThemes catalog while respecting the API's rate
// limit of 90 requests per minute.
type Client struct {
	// Endpoint is the GraphQL endpoint. Defaults to DefaultEndpoint.
	Endpoint string

	// UserAgent identifies the client, as required by the API.
	UserAgent string

	// HTTP is the underlying HTTP client. Defaults to a client with a timeout.
	HTTP *http.Client

	// PageSize is the number of anime per request, capped at 100.
	PageSize int

	// MinInterval is the minimum delay between two requests. A page of the
	// sync query costs about 1.6 of the 90 requests allowed per minute, so
	// the default of 1.5 seconds keeps a full sync under the rate limit. A
	// negative value disables pacing.
	MinInterval time.Duration

	// MaxAttempts is the number of attempts per page before giving up.
	MaxAttempts int

	// RetryBase is the initial backoff after a transient failure.
	RetryBase time.Duration

	// Logger receives progress and retry messages.
	Logger *slog.Logger
}

// Error is an error returned by the GraphQL API itself.
type Error struct {
	Messages []string
}

func (e *Error) Error() string {
	return "animethemes: " + strings.Join(e.Messages, "; ")
}

// StatusError is a non-successful HTTP response that is not worth retrying.
type StatusError struct {
	StatusCode int
}

func (e *StatusError) Error() string {
	return fmt.Sprintf("animethemes: unexpected HTTP status %d", e.StatusCode)
}

type request struct {
	Query     string         `json:"query"`
	Variables map[string]any `json:"variables"`
}

type response struct {
	Data struct {
		AnimeConnection struct {
			PageInfo PageInfo `json:"pageInfo"`
			Nodes    []Anime  `json:"nodes"`
		} `json:"animeConnection"`
	} `json:"data"`
	Errors []struct {
		Message string `json:"message"`
	} `json:"errors"`
}

// FetchAll walks every page of the catalog and returns all anime.
func (c *Client) FetchAll(ctx context.Context) ([]Anime, error) {
	var (
		all   []Anime
		after string
		last  time.Time
	)

	for page := 1; ; page++ {
		if !last.IsZero() {
			if err := sleep(ctx, c.minInterval()-time.Since(last)); err != nil {
				return nil, err
			}
		}
		last = time.Now()

		res, err := c.fetchPage(ctx, after)
		if err != nil {
			return nil, fmt.Errorf("page %d: %w", page, err)
		}

		conn := res.Data.AnimeConnection
		all = append(all, conn.Nodes...)
		c.logger().Debug("fetched page", "page", page, "anime", len(all))

		if !conn.PageInfo.HasNextPage {
			return all, nil
		}
		if conn.PageInfo.EndCursor == "" || conn.PageInfo.EndCursor == after {
			return nil, fmt.Errorf("page %d: upstream returned no usable cursor", page)
		}
		after = conn.PageInfo.EndCursor
	}
}

// fetchPage requests a single page, retrying on rate limiting and transient
// failures.
func (c *Client) fetchPage(ctx context.Context, after string) (*response, error) {
	variables := map[string]any{"first": c.pageSize()}
	if after != "" {
		variables["after"] = after
	}

	body, err := json.Marshal(request{Query: syncQuery, Variables: variables})
	if err != nil {
		return nil, err
	}

	attempts := c.maxAttempts()
	backoff := c.retryBase()

	for attempt := 1; ; attempt++ {
		res, wait, err := c.post(ctx, body)
		if err == nil {
			return res, nil
		}

		var gqlErr *Error
		var statusErr *StatusError
		if errors.As(err, &gqlErr) || errors.As(err, &statusErr) || ctx.Err() != nil || attempt >= attempts {
			return nil, err
		}

		if wait <= 0 {
			wait = backoff
			backoff *= 2
		}

		c.logger().Warn("retrying request", "attempt", attempt, "wait", wait.String(), "error", err)
		if err := sleep(ctx, wait); err != nil {
			return nil, err
		}
	}
}

// post sends a single request. On a retryable failure it returns the delay
// requested by the server, if any.
func (c *Client) post(ctx context.Context, body []byte) (*response, time.Duration, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.endpoint(), bytes.NewReader(body))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", c.UserAgent)

	resp, err := c.httpClient().Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()

	switch {
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, retryAfter(resp.Header), fmt.Errorf("animethemes: rate limited (HTTP %d)", resp.StatusCode)
	case resp.StatusCode >= 500:
		return nil, retryAfter(resp.Header), fmt.Errorf("animethemes: server error (HTTP %d)", resp.StatusCode)
	case resp.StatusCode != http.StatusOK:
		return nil, 0, &StatusError{StatusCode: resp.StatusCode}
	}

	var res response
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxResponseBytes)).Decode(&res); err != nil {
		return nil, 0, fmt.Errorf("animethemes: decoding response: %w", err)
	}

	if len(res.Errors) > 0 {
		gqlErr := &Error{}
		for _, e := range res.Errors {
			gqlErr.Messages = append(gqlErr.Messages, e.Message)
		}
		return nil, 0, gqlErr
	}

	return &res, 0, nil
}

// retryAfter parses the Retry-After header, expressed in seconds.
func retryAfter(h http.Header) time.Duration {
	seconds, err := strconv.Atoi(strings.TrimSpace(h.Get("Retry-After")))
	if err != nil || seconds < 0 {
		return 0
	}
	return time.Duration(seconds) * time.Second
}

// sleep waits for d or until ctx is done.
func sleep(ctx context.Context, d time.Duration) error {
	if d <= 0 {
		return ctx.Err()
	}

	t := time.NewTimer(d)
	defer t.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

func (c *Client) endpoint() string {
	if c.Endpoint == "" {
		return DefaultEndpoint
	}
	return c.Endpoint
}

func (c *Client) httpClient() *http.Client {
	if c.HTTP == nil {
		return &http.Client{Timeout: 60 * time.Second}
	}
	return c.HTTP
}

func (c *Client) pageSize() int {
	if c.PageSize <= 0 || c.PageSize > maxPageSize {
		return maxPageSize
	}
	return c.PageSize
}

func (c *Client) minInterval() time.Duration {
	if c.MinInterval < 0 {
		return 0
	}
	if c.MinInterval == 0 {
		return 1500 * time.Millisecond
	}
	return c.MinInterval
}

func (c *Client) maxAttempts() int {
	if c.MaxAttempts <= 0 {
		return 5
	}
	return c.MaxAttempts
}

func (c *Client) retryBase() time.Duration {
	if c.RetryBase <= 0 {
		return 2 * time.Second
	}
	return c.RetryBase
}

func (c *Client) logger() *slog.Logger {
	if c.Logger == nil {
		return slog.New(slog.DiscardHandler)
	}
	return c.Logger
}
