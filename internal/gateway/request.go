package gateway

import (
	"bufio"
	"bytes"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
)

const placeholder = "{{boxmyagent:"

// ReadRequest gives the absolute request target precedence over the raw Host
// header. Check both so a mismatched Host cannot be silently normalized.
func readRequest(conn net.Conn) (*http.Request, error) {
	const maxHeader = 64 << 10
	br := bufio.NewReaderSize(conn, maxHeader)
	var raw bytes.Buffer
	var host string
	for {
		line, err := br.ReadSlice('\n')
		if err != nil || raw.Len()+len(line) > maxHeader || !bytes.HasSuffix(line, []byte("\r\n")) {
			return nil, errDenied
		}
		if raw.Len() > 0 {
			if line[0] == ' ' || line[0] == '\t' {
				return nil, errDenied
			}
			k, v, _ := strings.Cut(string(line), ":")
			if strings.EqualFold(k, "Host") {
				if host != "" {
					return nil, errDenied
				}
				host = strings.TrimSpace(v)
				if host == "" {
					return nil, errDenied
				}
			}
		}
		raw.Write(line)
		if len(line) == 2 {
			break
		}
	}
	req, err := http.ReadRequest(bufio.NewReader(io.MultiReader(&raw, br)))
	if err != nil {
		return nil, errDenied
	}
	// Older Python clients omit Host on HTTP/1.0 CONNECT. The authority,
	// SNI and Host of the inspected request must still match.
	if req.Method == "CONNECT" && req.Proto == "HTTP/1.0" && host == "" {
		host = req.RequestURI
	}
	if !strings.EqualFold(req.Host, host) || host == "" ||
		req.ProtoMajor != 1 || req.ProtoMinor > 1 || req.URL.User != nil || req.URL.Opaque != "" ||
		req.Header.Values("Upgrade") != nil || req.Header.Values("Proxy-Authorization") != nil ||
		len(req.Trailer) != 0 || req.Header.Values("Te") != nil {
		return nil, errDenied
	}
	if expect := req.Header.Values("Expect"); expect != nil && (len(expect) != 1 || expect[0] != "100-continue") {
		return nil, errDenied
	}
	for _, k := range []string{"Connection", "Proxy-Connection"} {
		for _, v := range req.Header.Values(k) {
			if !strings.EqualFold(v, "close") && !strings.EqualFold(v, "keep-alive") {
				return nil, errDenied
			}
		}
		req.Header.Del(k)
	}
	return req, nil
}

func hostname(authority, port string) string {
	h := strings.ToLower(strings.TrimSuffix(authority, ":"+port))
	if !validHost(h) {
		return ""
	}
	return h
}

func connectOK(req *http.Request) bool {
	if req.RequestURI != req.Host || !strings.HasSuffix(req.Host, ":443") ||
		req.ContentLength != 0 || len(req.TransferEncoding) > 0 {
		return false
	}
	for _, vv := range req.Header {
		for _, v := range vv {
			if strings.Contains(v, placeholder) {
				return false
			}
		}
	}
	return true
}

func downloadHeader(k string) bool {
	switch k {
	case "Accept", "Accept-Encoding", "Accept-Language", "Cache-Control", "Pragma",
		"If-Modified-Since", "If-None-Match", "Range", "If-Range", "User-Agent":
		return true
	}
	return false
}

func downloadOK(req *http.Request) bool {
	if req.URL.Scheme != "http" || req.URL.Host == "" ||
		(req.Method != "GET" && req.Method != "HEAD") ||
		req.ContentLength != 0 || len(req.TransferEncoding) != 0 {
		return false
	}
	for k := range req.Header {
		if !downloadHeader(k) {
			return false
		}
	}
	return true
}

func safeURL(u *url.URL) bool {
	query, err := url.QueryUnescape(u.RawQuery)
	return err == nil && u.User == nil && u.Opaque == "" && !strings.Contains(u.Path, placeholder) &&
		!strings.Contains(query, placeholder) && !strings.Contains(u.String(), "#") &&
		!strings.ContainsAny(u.Path, "\\\x00\r\n") && !strings.HasPrefix(u.Path, "//")
}

func (p *Proxy) prepare(req *http.Request, r rules, d *Decision) bool {
	if !validMethod(req.Method) || !safeURL(req.URL) ||
		(req.URL.Path != "" && !strings.HasPrefix(req.URL.Path, "/")) {
		return false
	}
	req.URL.Scheme, req.URL.Host, req.Host = d.Scheme, d.Host, d.Host
	req.RequestURI = ""
	req.Close = true
	var name string
	var grant Grant
	for k, vv := range req.Header {
		for _, v := range vv {
			if !strings.Contains(v, placeholder) {
				continue
			}
			if d.Scheme != "https" || name != "" || len(vv) != 1 ||
				!strings.HasPrefix(v, placeholder) || !strings.HasSuffix(v, "}}") {
				return false
			}
			name = strings.TrimSuffix(strings.TrimPrefix(v, placeholder), "}}")
			grant = r.Grants[name]
			if !r.permitsGrant(name, grant, r.secrets[name], p.generation) || grant.ID == "" ||
				k != grant.Header || req.Method != grant.Method || req.URL.EscapedPath() != grant.Route ||
				req.URL.RawQuery != "" || req.URL.ForceQuery || d.Host != grant.Host {
				return false
			}
		}
	}
	if name == "" {
		return true
	}
	// An untrusted client cannot attach path or method override fields to a
	// credential-bearing request, or combine the grant with another credential.
	for k := range req.Header {
		if k != grant.Header && !downloadHeader(k) && k != "Content-Type" && k != "Content-Length" && k != "Expect" {
			return false
		}
	}
	value, err := r.secrets[name].open(p.key, p.project)
	if err != nil {
		return false
	}
	req.Header.Set(grant.Header, value)
	d.GrantID, d.ExpiresAt = grant.ID, &grant.ExpiresAt
	return true
}

func checkBody(req *http.Request) bool {
	// Buffer a bounded upload before forwarding any bytes. Neither an explicit
	// placeholder nor a trailer can cross the gateway in an unexamined body.
	const maxUpload = 8 << 20
	if req.Body == nil || req.Body == http.NoBody {
		return true
	}
	if req.ContentLength > maxUpload {
		return false
	}
	data, err := io.ReadAll(io.LimitReader(req.Body, maxUpload+1))
	if err != nil || len(data) > maxUpload || bytes.Contains(data, []byte(placeholder)) || len(req.Trailer) > 0 {
		return false
	}
	req.Body.Close()
	req.TransferEncoding = nil
	req.ContentLength = int64(len(data))
	req.Body = io.NopCloser(bytes.NewReader(data))
	return true
}

func (p *Proxy) forward(req *http.Request, r rules, d Decision) (*http.Response, error) {
	for hop := 0; hop <= 5; hop++ {
		if req.Context().Err() != nil {
			return nil, errDenied
		}
		resp, err := p.upstream.RoundTrip(req)
		if err != nil {
			return nil, errDenied
		}
		if resp.StatusCode < 200 || resp.Header.Values("Upgrade") != nil {
			resp.Body.Close()
			return nil, errDenied
		}
		if resp.StatusCode < 300 || resp.StatusCode >= 400 || resp.StatusCode == http.StatusNotModified {
			resp.Close = true
			resp.Header.Del("Proxy-Authenticate")
			resp.Header.Del("Alt-Svc")
			return resp, nil
		}
		resp.Body.Close()
		// No credential redirect or replay. A non-credentialed HTTPS download
		// can follow an approved redirect with a new connection and NO original
		// headers (including any caller-supplied cookie or authorization).
		if d.Scheme != "https" || d.GrantID != "" || (req.Method != "GET" && req.Method != "HEAD") {
			return nil, errDenied
		}
		next, err := resp.Location()
		if err != nil || next.Scheme != "https" || !safeURL(next) {
			return nil, errDenied
		}
		host := hostname(next.Host, "443")
		d.Host = host
		if !r.httpsAllowed(host) {
			p.record(d)
			return nil, errDenied
		}
		if hop == 5 {
			return nil, errDenied
		}
		d.Result = "redirect"
		p.record(d)
		d.Result = "https_denied"
		next.Host = host
		req, err = http.NewRequestWithContext(req.Context(), req.Method, next.String(), nil)
		if err != nil {
			return nil, errDenied
		}
	}
	return nil, errDenied
}
