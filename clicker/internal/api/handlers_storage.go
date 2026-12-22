package api

import (
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
)

// --- BiDi cookie types ---

// bidiCookieValue represents a BiDi BytesValue: {type: "string", value: "..."}.
type bidiCookieValue struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

// bidiCookie represents a cookie from storage.getCookies response.
type bidiCookie struct {
	Name     string           `json:"name"`
	Value    bidiCookieValue  `json:"value"`
	Domain   string           `json:"domain"`
	Path     string           `json:"path"`
	Size     int              `json:"size"`
	HTTPOnly bool             `json:"httpOnly"`
	Secure   bool             `json:"secure"`
	SameSite string           `json:"sameSite"`
	Expiry   *json.RawMessage `json:"expiry,omitempty"`
}

// --- Handlers ---

// handleContextCookies handles vibium:context.cookies — returns cookies for the user context.
// Optional URL filtering via the "urls" param.
func (r *Router) handleContextCookies(session *BrowserSession, cmd bidiCommand) {
	userContext, _ := cmd.Params["userContext"].(string)
	if userContext == "" {
		r.sendError(session, cmd.ID, fmt.Errorf("userContext is required"))
		return
	}

	cookies, err := r.getCookiesForContext(session, userContext)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	// Filter by URLs if provided
	if urlsRaw, ok := cmd.Params["urls"]; ok {
		if urlSlice, ok := urlsRaw.([]interface{}); ok && len(urlSlice) > 0 {
			urls := make([]string, 0, len(urlSlice))
			for _, u := range urlSlice {
				if s, ok := u.(string); ok {
					urls = append(urls, s)
				}
			}
			cookies = filterCookiesByURLs(cookies, urls)
		}
	}

	r.sendSuccess(session, cmd.ID, map[string]interface{}{"cookies": cookies})
}

// handleContextSetCookies handles vibium:context.setCookies — sets cookies via storage.setCookie (one at a time).
func (r *Router) handleContextSetCookies(session *BrowserSession, cmd bidiCommand) {
	userContext, _ := cmd.Params["userContext"].(string)
	if userContext == "" {
		r.sendError(session, cmd.ID, fmt.Errorf("userContext is required"))
		return
	}

	cookiesRaw, ok := cmd.Params["cookies"].([]interface{})
	if !ok || len(cookiesRaw) == 0 {
		r.sendError(session, cmd.ID, fmt.Errorf("cookies array is required"))
		return
	}

	partition := map[string]interface{}{
		"type":        "storageKey",
		"userContext": userContext,
	}

	for _, cRaw := range cookiesRaw {
		c, ok := cRaw.(map[string]interface{})
		if !ok {
			continue
		}

		name, _ := c["name"].(string)
		value, _ := c["value"].(string)
		domain, _ := c["domain"].(string)

		// If domain is empty but url is provided, extract hostname from url
		if domain == "" {
			if urlStr, ok := c["url"].(string); ok && urlStr != "" {
				if parsed, err := url.Parse(urlStr); err == nil {
					domain = parsed.Hostname()
				}
			}
		}

		if name == "" || domain == "" {
			r.sendError(session, cmd.ID, fmt.Errorf("cookie name and domain (or url) are required"))
			return
		}

		bidiCookie := map[string]interface{}{
			"name":   name,
			"value":  map[string]interface{}{"type": "string", "value": value},
			"domain": domain,
			"path":   "/",
		}

		if path, ok := c["path"].(string); ok && path != "" {
			bidiCookie["path"] = path
		}
		if httpOnly, ok := c["httpOnly"].(bool); ok {
			bidiCookie["httpOnly"] = httpOnly
		}
		if secure, ok := c["secure"].(bool); ok {
			bidiCookie["secure"] = secure
		}
		if sameSite, ok := c["sameSite"].(string); ok && sameSite != "" {
			bidiCookie["sameSite"] = sameSite
		}
		if expiry, ok := c["expiry"].(float64); ok {
			bidiCookie["expiry"] = int(expiry)
		}

		params := map[string]interface{}{
			"cookie":    bidiCookie,
			"partition": partition,
		}

		_, err := r.sendInternalCommand(session, "storage.setCookie", params)
		if err != nil {
			r.sendError(session, cmd.ID, err)
			return
		}
	}

	r.sendSuccess(session, cmd.ID, map[string]interface{}{})
}

// handleContextClearCookies handles vibium:context.clearCookies — deletes all cookies for the user context.
func (r *Router) handleContextClearCookies(session *BrowserSession, cmd bidiCommand) {
	userContext, _ := cmd.Params["userContext"].(string)
	if userContext == "" {
		r.sendError(session, cmd.ID, fmt.Errorf("userContext is required"))
		return
	}

	params := map[string]interface{}{
		"partition": map[string]interface{}{
			"type":        "storageKey",
			"userContext": userContext,
		},
	}

	// Optional filter for selective deletion
	if filter, ok := cmd.Params["filter"].(map[string]interface{}); ok {
		params["filter"] = filter
	}

	_, err := r.sendInternalCommand(session, "storage.deleteCookies", params)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	r.sendSuccess(session, cmd.ID, map[string]interface{}{})
}

// handleContextStorage handles vibium:context.storage — returns cookies + localStorage + sessionStorage.
func (r *Router) handleContextStorage(session *BrowserSession, cmd bidiCommand) {
	userContext, _ := cmd.Params["userContext"].(string)
	if userContext == "" {
		r.sendError(session, cmd.ID, fmt.Errorf("userContext is required"))
		return
	}

	// 1. Get cookies
	cookies, err := r.getCookiesForContext(session, userContext)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	// 2. Find a browsing context in this user context
	context, err := r.findContextForUserContext(session, userContext)
	if err != nil {
		// No page open — return cookies only with empty origins
		r.sendSuccess(session, cmd.ID, map[string]interface{}{
			"cookies": cookies,
			"origins": []interface{}{},
		})
		return
	}

	// 3. Evaluate JS to read localStorage + sessionStorage
	storageScript := `() => {
		const ls = {};
		for (let i = 0; i < localStorage.length; i++) {
			const key = localStorage.key(i);
			ls[key] = localStorage.getItem(key);
		}
		const ss = {};
		for (let i = 0; i < sessionStorage.length; i++) {
			const key = sessionStorage.key(i);
			ss[key] = sessionStorage.getItem(key);
		}
		return JSON.stringify({ origin: location.origin, localStorage: ls, sessionStorage: ss });
	}`

	storageJSON, err := r.evalSimpleScript(session, context, storageScript)
	if err != nil {
		// Script eval failed (e.g. about:blank) — return cookies with empty origins
		r.sendSuccess(session, cmd.ID, map[string]interface{}{
			"cookies": cookies,
			"origins": []interface{}{},
		})
		return
	}

	var storageData struct {
		Origin         string            `json:"origin"`
		LocalStorage   map[string]string `json:"localStorage"`
		SessionStorage map[string]string `json:"sessionStorage"`
	}
	if err := json.Unmarshal([]byte(storageJSON), &storageData); err != nil {
		r.sendError(session, cmd.ID, fmt.Errorf("failed to parse storage data: %w", err))
		return
	}

	// Convert maps to {name, value} arrays
	lsItems := make([]map[string]string, 0)
	for k, v := range storageData.LocalStorage {
		lsItems = append(lsItems, map[string]string{"name": k, "value": v})
	}
	ssItems := make([]map[string]string, 0)
	for k, v := range storageData.SessionStorage {
		ssItems = append(ssItems, map[string]string{"name": k, "value": v})
	}

	origins := []map[string]interface{}{
		{
			"origin":         storageData.Origin,
			"localStorage":   lsItems,
			"sessionStorage": ssItems,
		},
	}

	r.sendSuccess(session, cmd.ID, map[string]interface{}{
		"cookies": cookies,
		"origins": origins,
	})
}

// handleContextSetStorage handles vibium:context.setStorage — restores cookies + localStorage + sessionStorage.
func (r *Router) handleContextSetStorage(session *BrowserSession, cmd bidiCommand) {
	userContext, _ := cmd.Params["userContext"].(string)
	if userContext == "" {
		r.sendError(session, cmd.ID, fmt.Errorf("userContext is required"))
		return
	}

	stateRaw, ok := cmd.Params["state"].(map[string]interface{})
	if !ok {
		r.sendError(session, cmd.ID, fmt.Errorf("state is required"))
		return
	}

	// 1. Set cookies (reuse setCookies logic)
	if cookiesRaw, ok := stateRaw["cookies"].([]interface{}); ok && len(cookiesRaw) > 0 {
		partition := map[string]interface{}{
			"type":        "storageKey",
			"userContext": userContext,
		}

		for _, cRaw := range cookiesRaw {
			c, ok := cRaw.(map[string]interface{})
			if !ok {
				continue
			}

			name, _ := c["name"].(string)
			value, _ := c["value"].(string)
			domain, _ := c["domain"].(string)

			if domain == "" {
				if urlStr, ok := c["url"].(string); ok && urlStr != "" {
					if parsed, err := url.Parse(urlStr); err == nil {
						domain = parsed.Hostname()
					}
				}
			}

			if name == "" || domain == "" {
				continue
			}

			bidiCookie := map[string]interface{}{
				"name":   name,
				"value":  map[string]interface{}{"type": "string", "value": value},
				"domain": domain,
				"path":   "/",
			}

			if path, ok := c["path"].(string); ok && path != "" {
				bidiCookie["path"] = path
			}
			if httpOnly, ok := c["httpOnly"].(bool); ok {
				bidiCookie["httpOnly"] = httpOnly
			}
			if secure, ok := c["secure"].(bool); ok {
				bidiCookie["secure"] = secure
			}
			if sameSite, ok := c["sameSite"].(string); ok && sameSite != "" {
				bidiCookie["sameSite"] = sameSite
			}
			if expiry, ok := c["expiry"].(float64); ok {
				bidiCookie["expiry"] = int(expiry)
			}

			params := map[string]interface{}{
				"cookie":    bidiCookie,
				"partition": partition,
			}

			_, err := r.sendInternalCommand(session, "storage.setCookie", params)
			if err != nil {
				r.sendError(session, cmd.ID, err)
				return
			}
		}
	}

	// 2. Set localStorage/sessionStorage per origin. Web storage is
	//    origin-scoped, so each origin must be the active document before its
	//    items can be written; writing against whatever page happens to be
	//    open lands the values on the wrong origin or discards them (#861).
	//    Cookies were set in step 1, so navigating to an origin stays
	//    authenticated instead of bouncing to a login page.
	if originsRaw, ok := stateRaw["origins"].([]interface{}); ok && len(originsRaw) > 0 {
		context, err := r.findContextForUserContext(session, userContext)
		if err == nil {
			// Return the page to where the caller had it once every origin is
			// seeded, instead of leaving it on the last restored origin.
			original, _ := r.evalSimpleScript(session, context, "() => location.href")
			navigated := false

			for _, oRaw := range originsRaw {
				o, ok := oRaw.(map[string]interface{})
				if !ok {
					continue
				}

				origin, _ := o["origin"].(string)
				lsItems, _ := o["localStorage"].([]interface{})
				ssItems, _ := o["sessionStorage"].([]interface{})

				if len(lsItems) == 0 && len(ssItems) == 0 {
					continue
				}

				// Visit the origin so setItem writes to its own storage. An
				// entry with no origin falls back to the current page.
				if origin != "" {
					if _, err := r.sendInternalCommand(session, "browsingContext.navigate", map[string]interface{}{
						"context": context,
						"url":     origin,
						"wait":    "complete",
					}); err != nil {
						r.sendError(session, cmd.ID, err)
						return
					}
					navigated = true
				}

				// Serialize items to JSON for safe embedding in JS
				lsJSON, _ := json.Marshal(lsItems)
				ssJSON, _ := json.Marshal(ssItems)

				script := fmt.Sprintf(`() => {
					var ls = %s;
					for (var i = 0; i < ls.length; i++) {
						localStorage.setItem(ls[i].name, ls[i].value);
					}
					var ss = %s;
					for (var i = 0; i < ss.length; i++) {
						sessionStorage.setItem(ss[i].name, ss[i].value);
					}
					return 'ok';
				}`, string(lsJSON), string(ssJSON))

				r.evalSimpleScript(session, context, script)
			}

			if navigated && original != "" && original != "about:blank" {
				r.sendInternalCommand(session, "browsingContext.navigate", map[string]interface{}{
					"context": context,
					"url":     original,
					"wait":    "complete",
				})
			}
		}
	}

	r.sendSuccess(session, cmd.ID, map[string]interface{}{})
}

// handleContextClearStorage handles vibium:context.clearStorage — clears cookies + localStorage + sessionStorage.
func (r *Router) handleContextClearStorage(session *BrowserSession, cmd bidiCommand) {
	userContext, _ := cmd.Params["userContext"].(string)
	if userContext == "" {
		r.sendError(session, cmd.ID, fmt.Errorf("userContext is required"))
		return
	}

	// 1. Clear cookies
	params := map[string]interface{}{
		"partition": map[string]interface{}{
			"type":        "storageKey",
			"userContext": userContext,
		},
	}

	_, err := r.sendInternalCommand(session, "storage.deleteCookies", params)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	// 2. Clear localStorage + sessionStorage (if a page is open)
	context, err := r.findContextForUserContext(session, userContext)
	if err == nil {
		r.evalSimpleScript(session, context, `() => {
			localStorage.clear();
			sessionStorage.clear();
			return 'ok';
		}`)
	}

	r.sendSuccess(session, cmd.ID, map[string]interface{}{})
}

// handleContextAddInitScript handles vibium:context.addInitScript — adds a preload script scoped to the user context.
func (r *Router) handleContextAddInitScript(session *BrowserSession, cmd bidiCommand) {
	userContext, _ := cmd.Params["userContext"].(string)
	if userContext == "" {
		r.sendError(session, cmd.ID, fmt.Errorf("userContext is required"))
		return
	}

	script, _ := cmd.Params["script"].(string)
	if script == "" {
		r.sendError(session, cmd.ID, fmt.Errorf("script is required"))
		return
	}

	// Wrap user script as an IIFE
	wrappedScript := fmt.Sprintf("() => { %s }", script)

	params := map[string]interface{}{
		"functionDeclaration": wrappedScript,
		"userContexts":        []string{userContext},
	}

	resp, err := r.sendInternalCommand(session, "script.addPreloadScript", params)
	if err != nil {
		r.sendError(session, cmd.ID, err)
		return
	}

	var result struct {
		Result struct {
			Script string `json:"script"`
		} `json:"result"`
	}
	if err := json.Unmarshal(resp, &result); err != nil {
		r.sendError(session, cmd.ID, fmt.Errorf("failed to parse addPreloadScript response: %w", err))
		return
	}

	r.sendSuccess(session, cmd.ID, map[string]interface{}{"script": result.Result.Script})
}

// ---------------------------------------------------------------------------
// Exported standalone cookie functions — usable from both proxy and MCP.
// ---------------------------------------------------------------------------

// CookieInfo holds parsed cookie information.
type CookieInfo struct {
	Name     string `json:"name"`
	Value    string `json:"value"`
	Domain   string `json:"domain"`
	Path     string `json:"path"`
	Size     int    `json:"size"`
	HTTPOnly bool   `json:"httpOnly"`
	Secure   bool   `json:"secure"`
	SameSite string `json:"sameSite"`
}

// GetCookies returns cookies for the given browsing context.
func GetCookies(s Session, context string) ([]CookieInfo, error) {
	params := map[string]interface{}{
		"partition": map[string]interface{}{
			"type":    "context",
			"context": context,
		},
	}

	resp, err := s.SendBidiCommand("storage.getCookies", params)
	if err != nil {
		return nil, err
	}

	var result struct {
		Result struct {
			Cookies []bidiCookie `json:"cookies"`
		} `json:"result"`
	}
	if err := json.Unmarshal(resp, &result); err != nil {
		return nil, fmt.Errorf("failed to parse getCookies response: %w", err)
	}

	cookies := make([]CookieInfo, 0, len(result.Result.Cookies))
	for _, c := range result.Result.Cookies {
		cookies = append(cookies, CookieInfo{
			Name:     c.Name,
			Value:    c.Value.Value,
			Domain:   c.Domain,
			Path:     c.Path,
			Size:     c.Size,
			HTTPOnly: c.HTTPOnly,
			Secure:   c.Secure,
			SameSite: c.SameSite,
		})
	}
	return cookies, nil
}

// SetCookie sets a cookie in the given browsing context.
func SetCookie(s Session, context, name, value, domain, path string) error {
	// BiDi storage.setCookie requires a domain. When the caller omits it, fall
	// back to the current page's hostname so `set_cookie` works on the active
	// site without an explicit domain, like devtools/Playwright (issue #152).
	if domain == "" {
		if host, err := EvalSimpleScript(s, context, "() => location.hostname"); err == nil {
			domain = host
		}
	}

	cookieMap := map[string]interface{}{
		"name":  name,
		"value": map[string]interface{}{"type": "string", "value": value},
	}
	if domain != "" {
		cookieMap["domain"] = domain
	}
	if path != "" {
		cookieMap["path"] = path
	}

	params := map[string]interface{}{
		"cookie": cookieMap,
		"partition": map[string]interface{}{
			"type":    "context",
			"context": context,
		},
	}

	_, err := s.SendBidiCommand("storage.setCookie", params)
	return err
}

// DeleteCookies deletes cookies by name in the given browsing context.
// If name is empty, deletes all cookies.
func DeleteCookies(s Session, context, name string) error {
	params := map[string]interface{}{
		"partition": map[string]interface{}{
			"type":    "context",
			"context": context,
		},
	}
	if name != "" {
		params["filter"] = map[string]interface{}{
			"name": name,
		}
	}

	_, err := s.SendBidiCommand("storage.deleteCookies", params)
	return err
}

// --- Helper functions ---

// getCookiesForContext fetches and normalizes cookies for a user context.
func (r *Router) getCookiesForContext(session *BrowserSession, userContext string) ([]map[string]interface{}, error) {
	params := map[string]interface{}{
		"partition": map[string]interface{}{
			"type":        "storageKey",
			"userContext": userContext,
		},
	}

	resp, err := r.sendInternalCommand(session, "storage.getCookies", params)
	if err != nil {
		return nil, err
	}

	var result struct {
		Result struct {
			Cookies []bidiCookie `json:"cookies"`
		} `json:"result"`
	}
	if err := json.Unmarshal(resp, &result); err != nil {
		return nil, fmt.Errorf("failed to parse getCookies response: %w", err)
	}

	return normalizeCookies(result.Result.Cookies), nil
}

// normalizeCookies converts BiDi cookie objects to plain maps with string values.
func normalizeCookies(bidiCookies []bidiCookie) []map[string]interface{} {
	cookies := make([]map[string]interface{}, 0, len(bidiCookies))
	for _, c := range bidiCookies {
		cookie := map[string]interface{}{
			"name":     c.Name,
			"value":    c.Value.Value,
			"domain":   c.Domain,
			"path":     c.Path,
			"size":     c.Size,
			"httpOnly": c.HTTPOnly,
			"secure":   c.Secure,
			"sameSite": c.SameSite,
		}
		if c.Expiry != nil {
			cookie["expiry"] = c.Expiry
		}
		cookies = append(cookies, cookie)
	}
	return cookies
}

// filterCookiesByURLs filters cookies to only those matching the given URLs.
func filterCookiesByURLs(cookies []map[string]interface{}, urls []string) []map[string]interface{} {
	parsed := make([]*url.URL, 0, len(urls))
	for _, u := range urls {
		if p, err := url.Parse(u); err == nil {
			parsed = append(parsed, p)
		}
	}

	filtered := make([]map[string]interface{}, 0)
	for _, cookie := range cookies {
		domain, _ := cookie["domain"].(string)
		path, _ := cookie["path"].(string)
		secure, _ := cookie["secure"].(bool)
		for _, u := range parsed {
			// A Secure cookie is only ever sent to a secure-scheme URL, so it
			// does not apply to an http(s)-filtered plain URL.
			if secure && u.Scheme != "https" && u.Scheme != "wss" {
				continue
			}
			if domainMatches(domain, u.Hostname()) && pathMatches(path, u.Path) {
				filtered = append(filtered, cookie)
				break
			}
		}
	}
	return filtered
}

// domainMatches checks if a cookie domain matches a hostname.
// A cookie domain ".example.com" matches "example.com" and "sub.example.com".
func domainMatches(cookieDomain, hostname string) bool {
	if cookieDomain == "" || hostname == "" {
		return false
	}
	// Exact match
	if cookieDomain == hostname {
		return true
	}
	// Leading dot means subdomain match
	if strings.HasPrefix(cookieDomain, ".") {
		bare := cookieDomain[1:]
		return hostname == bare || strings.HasSuffix(hostname, cookieDomain)
	}
	// Cookie domain without dot — also match with dot prefix
	return hostname == cookieDomain || strings.HasSuffix(hostname, "."+cookieDomain)
}

// pathMatches checks if a cookie path matches a URL path.
func pathMatches(cookiePath, urlPath string) bool {
	if cookiePath == "" || cookiePath == "/" {
		return true
	}
	if urlPath == "" {
		urlPath = "/"
	}
	if urlPath == cookiePath {
		return true
	}
	// A prefix only matches at a path-segment boundary: /foo matches
	// /foo/bar, not /foobar (RFC 6265 path-match).
	if strings.HasPrefix(urlPath, cookiePath) {
		return strings.HasSuffix(cookiePath, "/") || urlPath[len(cookiePath)] == '/'
	}
	return false
}

// findContextForUserContext finds a browsing context (page) in the given user context.
func (r *Router) findContextForUserContext(session *BrowserSession, userContext string) (string, error) {
	resp, err := r.sendInternalCommand(session, "browsingContext.getTree", map[string]interface{}{})
	if err != nil {
		return "", err
	}

	var result struct {
		Result struct {
			Contexts []struct {
				Context     string `json:"context"`
				UserContext string `json:"userContext"`
			} `json:"contexts"`
		} `json:"result"`
	}
	if err := json.Unmarshal(resp, &result); err != nil {
		return "", fmt.Errorf("failed to parse getTree response: %w", err)
	}

	for _, ctx := range result.Result.Contexts {
		if ctx.UserContext == userContext {
			return ctx.Context, nil
		}
	}

	return "", fmt.Errorf("no browsing context found for user context %s", userContext)
}
