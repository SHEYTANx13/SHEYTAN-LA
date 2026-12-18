package updater

// testutil_counting_archive_test.go — shared hit-counting archive server
// for the idempotent-download contract tests.
import (
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

func newCountingArchiveServer(t *testing.T, archiveBytes []byte, hits *int, mu *sync.Mutex) *httptest.Server {
	t.Helper()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		*hits++
		mu.Unlock()

		w.Header().Set("Content-Length", itoa(len(archiveBytes)))
		_, _ = w.Write(archiveBytes)
	}))
	t.Cleanup(srv.Close)

	return srv
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}

	digits := ""
	for v > 0 {
		digits = string(rune('0'+v%10)) + digits
		v /= 10
	}

	return digits
}
