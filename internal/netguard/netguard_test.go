package netguard

// netguard_test.go — the connect-time SSRF contract, including the exact
// bypass classes the task names: 127.0.0.1, 169.254.169.254, 10.0.0.5,
// 100.64.0.1, [::1], [::ffff:127.0.0.1], [::ffff:169.254.169.254], and
// unsafe redirects.
import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func TestGuardConnectBlocksEveryNonPublicClass(t *testing.T) {
	blocked := []string{
		"127.0.0.1:80",
		"169.254.169.254:80",
		"10.0.0.5:443",
		"100.64.0.1:443",
		"[::1]:8080",
		"[::ffff:127.0.0.1]:80",
		"[::ffff:169.254.169.254]:80",
		"[::ffff:10.0.0.5]:443",
		"[::ffff:100.64.0.1]:443",
		"192.168.1.5:80",
		"172.16.0.9:443",
		"0.0.0.0:80",
		"224.0.0.1:80",
		"255.255.255.255:80",
		"[fe80::1]:443",
		"[fc00::1]:443",
		"[::]:80",
		"[64:ff9b::7f00:1]:443", // NAT64 embedding 127.0.0.1
		"[64:ff9b::a9fe:afee]:80",
	}

	for _, addr := range blocked {
		err := GuardConnect(addr)
		if err == nil {
			t.Fatalf("GuardConnect(%q) must refuse", addr)
		}
		if !errors.Is(err, ErrBlockedDestination) {
			t.Fatalf("GuardConnect(%q) must carry the typed refusal, got %v", addr, err)
		}
	}
}

func TestGuardConnectAllowsPublicUnicast(t *testing.T) {
	allowed := []string{
		"93.184.216.34:443",
		"8.8.8.8:53",
		"[2606:4700::1111]:443",
		"[2001:4860:4860::8888]:443",
	}

	for _, addr := range allowed {
		if err := GuardConnect(addr); err != nil {
			t.Fatalf("GuardConnect(%q) must pass, got %v", addr, err)
		}
	}
}

func TestGuardConnectFailsClosedOnUnparseableAddress(t *testing.T) {
	if err := GuardConnect("not-an-ip:80"); err == nil {
		t.Fatal("an unparseable connect address must fail closed")
	}
}

// The end-to-end client refusal: a production-policy client pointed at a
// loopback httptest server is refused at CONNECT time, before any byte
// is sent; the same request through the test-relaxed policy succeeds.
func TestNewClientBlocksLoopbackAtConnectTime(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("secret"))
	}))
	defer srv.Close()

	prod := NewClient(Policy{})
	_, err := prod.Get(srv.URL)
	if err == nil {
		t.Fatal("the production client must refuse a loopback destination")
	}
	if !strings.Contains(err.Error(), "netguard") {
		t.Fatalf("the refusal must name the guard, got %v", err)
	}

	relaxed := NewClient(Policy{AllowPrivateHook: func() bool { return true }})
	resp, err := relaxed.Get(srv.URL)
	if err != nil {
		t.Fatalf("the test-relaxed client must reach the loopback server: %v", err)
	}
	_ = resp.Body.Close()
}

func TestRedirectPolicyBoundsAndHygiene(t *testing.T) {
	mkReq := func(raw string) *http.Request {
		u, err := url.Parse(raw)
		if err != nil {
			t.Fatal(err)
		}
		return (&http.Request{URL: u, Header: http.Header{}}).Clone(context.Background())
	}

	via := []*http.Request{mkReq("https://example.test/start")}

	policy := RedirectPolicy(nil)

	// >5 hops refused.
	hops := make([]*http.Request, 0, MaxRedirectHops+1)
	hops = append(hops, via...)
	req := mkReq("https://example.test/loop")
	for i := 0; i < MaxRedirectHops; i++ {
		hops = append(hops, req)
	}
	if err := policy(req, hops); err == nil {
		t.Fatal("the redirect policy must stop at MaxRedirectHops")
	}

	// https → http downgrade refused.
	if err := policy(mkReq("http://example.test/down"), []*http.Request{mkReq("https://example.test/up")}); err == nil {
		t.Fatal("an https → http downgrade must be refused")
	}

	// Embedded credentials refused.
	if err := policy(mkReq("https://user:pass@example.test/cred"), via); err == nil {
		t.Fatal("a redirect target with embedded credentials must be refused")
	}

	// Non-http(s) scheme refused.
	if err := policy(mkReq("ftp://example.test/file"), via); err == nil {
		t.Fatal("a non-http(s) redirect scheme must be refused")
	}

	// Redirect to a blocked literal IP refused (hostname targets stay for
	// the connect-time guard).
	if err := policy(mkReq("http://169.254.169.254/latest/meta-data/"), via); err == nil {
		t.Fatal("a redirect to a blocked IP literal must be refused")
	}

	// A plain same-scheme hostname redirect passes the POLICY (its
	// resolved address is still judged at connect time).
	if err := policy(mkReq("https://example.test/next"), via); err != nil {
		t.Fatalf("a same-scheme hostname redirect must pass the policy: %v", err)
	}
}
