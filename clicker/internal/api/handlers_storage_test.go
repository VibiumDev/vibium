package api

import "testing"

// A cookie path matches only at a path-segment boundary: /foo covers /foo
// and /foo/bar, but not /foobar (RFC 6265 path-match) (#899).
func TestPathMatchesBoundary(t *testing.T) {
	cases := []struct {
		cookiePath, urlPath string
		want                bool
	}{
		{"/", "/anything", true},
		{"", "/anything", true},
		{"/foo", "/foo", true},
		{"/foo", "/foo/bar", true},
		{"/foo", "/foobar", false},
		{"/foo/", "/foo/bar", true},
		{"/foo", "/", false},
	}
	for _, c := range cases {
		if got := pathMatches(c.cookiePath, c.urlPath); got != c.want {
			t.Errorf("pathMatches(%q, %q) = %v, want %v", c.cookiePath, c.urlPath, got, c.want)
		}
	}
}

// A Secure cookie applies to a secure-scheme URL only, so filtering by an
// http URL must drop it while keeping a plain cookie (#899).
func TestFilterCookiesByURLsRespectsSecureScheme(t *testing.T) {
	cookies := []map[string]interface{}{
		{"name": "s", "domain": "example.com", "path": "/", "secure": true},
		{"name": "p", "domain": "example.com", "path": "/", "secure": false},
	}
	names := func(cs []map[string]interface{}) []string {
		out := make([]string, 0, len(cs))
		for _, c := range cs {
			out = append(out, c["name"].(string))
		}
		return out
	}

	if got := names(filterCookiesByURLs(cookies, []string{"http://example.com/"})); len(got) != 1 || got[0] != "p" {
		t.Errorf("http filter = %v, want [p] only (Secure cookie excluded)", got)
	}
	if got := names(filterCookiesByURLs(cookies, []string{"https://example.com/"})); len(got) != 2 {
		t.Errorf("https filter = %v, want both cookies", got)
	}
}
