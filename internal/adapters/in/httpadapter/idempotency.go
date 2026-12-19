package httpadapter

import (
	"bytes"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
)

const replayedHeader = "X-Idempotency-Replayed"

type savedResponse struct {
	done      bool
	status    int
	body      []byte
	expiresAt time.Time
}

// IdempotencyStore remembers the answers in memory, so it only covers a single instance. Several
// instances would need a shared store, such as a table or Redis.
type IdempotencyStore struct {
	mu          sync.Mutex
	entries     map[string]*savedResponse
	ttl         time.Duration
	now         func() time.Time
	nextCleanup time.Time
}

func NewIdempotencyStore(ttl time.Duration) *IdempotencyStore {
	return &IdempotencyStore{entries: make(map[string]*savedResponse), ttl: ttl, now: time.Now}
}

// begin reserves the key. When it is already taken, it returns the previous request, which may
// still be running.
func (s *IdempotencyStore) begin(key string) (previous savedResponse, taken bool) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	if now.After(s.nextCleanup) {
		for key, entry := range s.entries {
			if now.After(entry.expiresAt) {
				delete(s.entries, key)
			}
		}
		s.nextCleanup = now.Add(s.ttl / 24)
	}

	if entry, ok := s.entries[key]; ok && now.Before(entry.expiresAt) {
		return *entry, true
	}
	s.entries[key] = &savedResponse{expiresAt: now.Add(s.ttl)}
	return savedResponse{}, false
}

// finish keeps the answer, or frees the key when the server failed and the client should try again.
func (s *IdempotencyStore) finish(key string, status int, body []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if status >= http.StatusInternalServerError {
		delete(s.entries, key)
		return
	}
	s.entries[key] = &savedResponse{done: true, status: status, body: body, expiresAt: s.now().Add(s.ttl)}
}

// recorder copies the answer while it is written.
type recorder struct {
	gin.ResponseWriter
	body bytes.Buffer
}

func (r *recorder) Write(b []byte) (int, error) {
	r.body.Write(b)
	return r.ResponseWriter.Write(b)
}

// Idempotency answers a repeated X-Idempotency-Key with the first response, without running the
// operation again. The same key on another route is another request.
func Idempotency(store *IdempotencyStore) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("X-Idempotency-Key")
		if header == "" {
			c.Next()
			return
		}

		key := c.GetHeader("X-API-Key") + "|" + c.Request.URL.Path + "|" + header
		previous, taken := store.begin(key)
		if taken {
			if !previous.done {
				c.AbortWithStatusJSON(http.StatusConflict, ErrorResponse{Message: "a request with this idempotency key is still running"})
				return
			}
			c.Header(replayedHeader, "true")
			c.Data(previous.status, "application/json; charset=utf-8", previous.body)
			c.Abort()
			return
		}

		rec := &recorder{ResponseWriter: c.Writer}
		c.Writer = rec
		status := http.StatusInternalServerError // Stays so if the handler panics.
		defer func() { store.finish(key, status, rec.body.Bytes()) }()

		c.Next()
		status = rec.Status()
	}
}
