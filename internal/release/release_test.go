package release

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ribotic/plugin-sdk/manifest"
)

func TestRead(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/plain":
			http.Redirect(w, r, "http://example.com/manifest.json", http.StatusFound)
		case "/loop":
			http.Redirect(w, r, "/loop", http.StatusFound)
		case "/large":
			_, _ = w.Write(make([]byte, manifest.MaxSize+1))
		case "/down":
			w.WriteHeader(http.StatusBadGateway)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	s, err := At(server.URL, "test")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"plain": "want https", "loop": "redirects", "large": "larger than", "down": "502", "none": "not found"} {
		if _, err := s.Read(t.Context(), name); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: error %v, want %q", name, err, want)
		}
	}
}
