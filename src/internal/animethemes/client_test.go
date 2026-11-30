package animethemes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

// newTestClient returns a client that does not pace or back off, so tests
// run instantly.
func newTestClient(url string) *Client {
	return &Client{
		Endpoint:    url,
		UserAgent:   "anusic-test",
		MinInterval: -1,
		RetryBase:   time.Millisecond,
		MaxAttempts: 3,
	}
}

func writePage(t *testing.T, w http.ResponseWriter, ids []int, next string) {
	t.Helper()

	nodes := make([]map[string]any, 0, len(ids))
	for _, id := range ids {
		nodes = append(nodes, map[string]any{"id": id, "slug": fmt.Sprintf("anime_%d", id), "title": map[string]any{"romaji": fmt.Sprintf("Anime %d", id)}})
	}

	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]any{
		"data": map[string]any{
			"animeConnection": map[string]any{
				"pageInfo": map[string]any{"hasNextPage": next != "", "endCursor": next},
				"nodes":    nodes,
			},
		},
	}); err != nil {
		t.Error(err)
	}
}

func TestFetchAllWalksEveryPage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); got != "anusic-test" {
			t.Errorf("User-Agent = %q, want %q", got, "anusic-test")
		}
		if got := r.Header.Get("Content-Type"); got != "application/json" {
			t.Errorf("Content-Type = %q, want application/json", got)
		}

		var req request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if req.Variables["first"] != float64(maxPageSize) {
			t.Errorf("first = %v, want %d", req.Variables["first"], maxPageSize)
		}

		switch req.Variables["after"] {
		case nil:
			writePage(t, w, []int{1, 2}, "cursor-1")
		case "cursor-1":
			writePage(t, w, []int{3}, "")
		default:
			t.Errorf("unexpected cursor %v", req.Variables["after"])
		}
	}))
	defer srv.Close()

	anime, err := newTestClient(srv.URL).FetchAll(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if len(anime) != 3 || anime[0].ID != 1 || anime[2].ID != 3 {
		t.Fatalf("got %+v, want anime 1 to 3", anime)
	}
	if anime[1].Title.Romaji != "Anime 2" {
		t.Errorf("title = %q, want %q", anime[1].Title.Romaji, "Anime 2")
	}
}

func TestFetchAllHonorsRateLimiting(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		writePage(t, w, []int{1}, "")
	}))
	defer srv.Close()

	anime, err := newTestClient(srv.URL).FetchAll(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if len(anime) != 1 || calls.Load() != 2 {
		t.Fatalf("got %d anime in %d calls, want 1 anime in 2 calls", len(anime), calls.Load())
	}
}

func TestFetchAllRetriesServerErrors(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
		writePage(t, w, []int{1}, "")
	}))
	defer srv.Close()

	if _, err := newTestClient(srv.URL).FetchAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 3 {
		t.Fatalf("calls = %d, want 3", calls.Load())
	}
}

func TestFetchAllGivesUpAfterMaxAttempts(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer srv.Close()

	if _, err := newTestClient(srv.URL).FetchAll(t.Context()); err == nil {
		t.Fatal("expected an error")
	}
	if calls.Load() != 3 {
		t.Fatalf("calls = %d, want 3", calls.Load())
	}
}

func TestFetchAllDoesNotRetryClientErrors(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer srv.Close()

	_, err := newTestClient(srv.URL).FetchAll(t.Context())

	var statusErr *StatusError
	if !errors.As(err, &statusErr) || statusErr.StatusCode != http.StatusForbidden {
		t.Fatalf("err = %v, want a 403 StatusError", err)
	}
	if calls.Load() != 1 {
		t.Fatalf("calls = %d, want 1", calls.Load())
	}
}

func TestFetchAllReportsGraphQLErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"errors":[{"message":"Query is too complex."}]}`))
	}))
	defer srv.Close()

	_, err := newTestClient(srv.URL).FetchAll(t.Context())

	var gqlErr *Error
	if !errors.As(err, &gqlErr) || gqlErr.Messages[0] != "Query is too complex." {
		t.Fatalf("err = %v, want a GraphQL error", err)
	}
}

func TestFetchAllRejectsStuckCursor(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		writePage(t, w, []int{1}, "same")
	}))
	defer srv.Close()

	if _, err := newTestClient(srv.URL).FetchAll(t.Context()); err == nil {
		t.Fatal("expected an error for a cursor that never advances")
	}
}

func TestFetchAllStopsWhenCanceled(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "3600")
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer srv.Close()

	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()

	if _, err := newTestClient(srv.URL).FetchAll(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want context.DeadlineExceeded", err)
	}
}
