package shortener

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"klyro/internal/store"
	"klyro/web"
)

func newTestServer(t *testing.T) (*Server, *httptest.Server) {
	t.Helper()
	st, err := store.Open(":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	s := New(st, "", slog.New(slog.NewTextHandler(io.Discard, nil)))
	ts := httptest.NewServer(s.Routes(web.FS))
	t.Cleanup(ts.Close)
	return s, ts
}

var noRedirect = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func create(t *testing.T, ts *httptest.Server, body map[string]any) (*http.Response, linkResponse) {
	t.Helper()
	b, _ := json.Marshal(body)
	res, err := http.Post(ts.URL+"/api/links", "application/json", bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	var l linkResponse
	_ = json.NewDecoder(res.Body).Decode(&l)
	return res, l
}

func TestCreateAndRedirect(t *testing.T) {
	_, ts := newTestServer(t)

	res, l := create(t, ts, map[string]any{"url": "example.com/path?q=1"})
	if res.StatusCode != http.StatusCreated {
		t.Fatalf("status = %d", res.StatusCode)
	}
	if len(l.Code) != 7 || l.URL != "https://example.com/path?q=1" || l.ShortURL != ts.URL+"/"+l.Code {
		t.Fatalf("unexpected response: %+v", l)
	}

	for i := 0; i < 2; i++ {
		r, err := noRedirect.Get(ts.URL + "/" + l.Code)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		if r.StatusCode != http.StatusFound || r.Header.Get("Location") != l.URL {
			t.Fatalf("redirect: status=%d location=%q", r.StatusCode, r.Header.Get("Location"))
		}
	}

	r, _ := http.Get(ts.URL + "/api/links/" + l.Code)
	var got linkResponse
	json.NewDecoder(r.Body).Decode(&got)
	r.Body.Close()
	if got.Clicks != 2 {
		t.Fatalf("clicks = %d, want 2", got.Clicks)
	}
}

func TestAlias(t *testing.T) {
	_, ts := newTestServer(t)
	if res, l := create(t, ts, map[string]any{"url": "https://go.dev", "alias": "golang"}); res.StatusCode != 201 || l.Code != "golang" {
		t.Fatalf("status=%d code=%q", res.StatusCode, l.Code)
	}
	if res, _ := create(t, ts, map[string]any{"url": "https://go.dev", "alias": "golang"}); res.StatusCode != http.StatusConflict {
		t.Fatalf("duplicate alias: status=%d", res.StatusCode)
	}
	for _, bad := range []string{"ab", "api", "has space", "x/y"} {
		if res, _ := create(t, ts, map[string]any{"url": "https://go.dev", "alias": bad}); res.StatusCode != http.StatusBadRequest {
			t.Errorf("alias %q: status=%d, want 400", bad, res.StatusCode)
		}
	}
}

func TestInvalidURL(t *testing.T) {
	_, ts := newTestServer(t)
	for _, u := range []string{"", "javascript:alert(1)", "ftp://x.com", "http://"} {
		if res, _ := create(t, ts, map[string]any{"url": u}); res.StatusCode != http.StatusBadRequest {
			t.Errorf("url %q: status=%d, want 400", u, res.StatusCode)
		}
	}
}

func TestExpiry(t *testing.T) {
	s, ts := newTestServer(t)
	_, l := create(t, ts, map[string]any{"url": "https://go.dev", "expires_in_hours": 1})

	s.now = func() time.Time { return time.Now().Add(2 * time.Hour) }
	r, _ := noRedirect.Get(ts.URL + "/" + l.Code)
	r.Body.Close()
	if r.StatusCode != http.StatusGone {
		t.Fatalf("status=%d, want 410", r.StatusCode)
	}
}

func TestListDeleteAndNotFound(t *testing.T) {
	_, ts := newTestServer(t)
	create(t, ts, map[string]any{"url": "https://a.com", "alias": "aaa"})
	create(t, ts, map[string]any{"url": "https://b.com", "alias": "bbb"})

	r, _ := http.Get(ts.URL + "/api/links")
	var list []linkResponse
	json.NewDecoder(r.Body).Decode(&list)
	r.Body.Close()
	if len(list) != 2 || list[0].Code != "bbb" {
		t.Fatalf("list = %+v", list)
	}

	req, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/links/aaa", nil)
	r, _ = http.DefaultClient.Do(req)
	r.Body.Close()
	if r.StatusCode != http.StatusNoContent {
		t.Fatalf("delete status=%d", r.StatusCode)
	}
	r, _ = noRedirect.Get(ts.URL + "/aaa")
	r.Body.Close()
	if r.StatusCode != http.StatusNotFound {
		t.Fatalf("after delete status=%d, want 404", r.StatusCode)
	}
}

func TestUIServed(t *testing.T) {
	_, ts := newTestServer(t)
	for _, p := range []string{"/", "/static/app.js", "/static/style.css", "/healthz"} {
		r, err := http.Get(ts.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		if r.StatusCode != http.StatusOK {
			t.Errorf("%s: status=%d", p, r.StatusCode)
		}
	}
}

func TestTokenReadyAndMetrics(t *testing.T) {
	s, ts := newTestServer(t)
	s.Token = "secret"

	for _, tc := range []struct {
		auth string
		want int
	}{{"", 401}, {"Bearer wrong", 401}, {"secret", 401}, {"Bearer secret", 200}} {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/links", nil)
		req.Header.Set("Authorization", tc.auth)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		r.Body.Close()
		if r.StatusCode != tc.want {
			t.Errorf("auth %q: status=%d, want %d", tc.auth, r.StatusCode, tc.want)
		}
	}

	// Redirects and probes stay public.
	r, _ := http.Get(ts.URL + "/readyz")
	r.Body.Close()
	if r.StatusCode != http.StatusOK {
		t.Fatalf("readyz status=%d", r.StatusCode)
	}

	rec := httptest.NewRecorder()
	s.Metrics.ServeHTTP(rec, nil)
	want := `klyro_http_requests_total{route="GET /api/links",code="401"} 3`
	if !strings.Contains(rec.Body.String(), want) {
		t.Fatalf("metrics missing %q:\n%s", want, rec.Body.String())
	}
}
