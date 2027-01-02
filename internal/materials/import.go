// Package materials reads untrusted course documents without persisting originals.
package materials

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/net/html"
)

const maxBytes = 4 << 20

var invalid = errors.New("Could not extract readable text. Paste the relevant sections instead.")

func bounded(r io.Reader) ([]byte, error) {
	b, e := io.ReadAll(io.LimitReader(r, maxBytes+1))
	if e != nil || len(b) > maxBytes {
		return nil, invalid
	}
	return b, nil
}

func docx(data []byte) (string, error) {
	z, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if e != nil || len(z.File) > 2048 {
		return "", invalid
	}
	f, e := z.Open("word/document.xml")
	if e != nil {
		return "", invalid
	}
	defer f.Close()
	raw, e := bounded(f)
	if e != nil {
		return "", invalid
	}
	dec := xml.NewDecoder(bytes.NewReader(raw))
	var b strings.Builder
	for {
		t, e := dec.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return "", invalid
		}
		switch v := t.(type) {
		case xml.StartElement:
			if v.Name.Local == "t" {
				var s string
				if dec.DecodeElement(&s, &v) != nil {
					return "", invalid
				}
				b.WriteString(s)
			}
		case xml.EndElement:
			if v.Name.Local == "p" || v.Name.Local == "tr" {
				b.WriteByte('\n')
			}
		}
	}
	return b.String(), nil
}

var blocked = []netip.Prefix{
	netip.MustParsePrefix("100.64.0.0/10"), netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"), netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"), netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("240.0.0.0/4"), netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("2001::/23"), netip.MustParsePrefix("2001:db8::/32"), netip.MustParsePrefix("2002::/16"),
}

func public(ip netip.Addr) bool {
	ip = ip.Unmap()
	if !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.Zone() != "" || ip.Is6() && ip.As16()[0]&0xe0 != 0x20 {
		return false
	}
	for _, p := range blocked {
		if p.Contains(ip) {
			return false
		}
	}
	return true
}
func safeURL(u *url.URL) bool {
	return u != nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && (u.Port() == "" || u.Port() == "443") && u.RawQuery == "" && u.Fragment == ""
}

// Resolve each connection once and dial the checked address. Never forward session headers.
func dial(ctx context.Context, network, address string) (net.Conn, error) {
	host, port, e := net.SplitHostPort(address)
	if e != nil || port != "443" {
		return nil, invalid
	}
	ips, e := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	if e != nil {
		return nil, invalid
	}
	for _, ip := range ips {
		if !public(ip) {
			return nil, invalid
		}
	}
	for _, ip := range ips {
		conn, e := (&net.Dialer{Timeout: 3 * time.Second}).DialContext(ctx, network, net.JoinHostPort(ip.String(), port))
		if e == nil {
			return conn, nil
		}
	}
	return nil, invalid
}
func website(ctx context.Context, link string) (string, error) {
	u, e := url.Parse(link)
	if e != nil || !safeURL(u) {
		return "", invalid
	}
	client := http.Client{Timeout: 12 * time.Second, Transport: &http.Transport{DialContext: dial, DisableKeepAlives: true, MaxResponseHeaderBytes: 65536}, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 3 || !safeURL(r.URL) {
			return invalid
		}
		return nil
	}}
	req, e := http.NewRequestWithContext(ctx, "GET", link, nil)
	if e != nil {
		return "", invalid
	}
	resp, e := client.Do(req)
	if e != nil {
		return "", invalid
	}
	defer resp.Body.Close()
	if resp.StatusCode != 200 {
		return "", invalid
	}
	data, e := bounded(resp.Body)
	if e != nil || !utf8.Valid(data) {
		return "", invalid
	}
	typ, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if typ == "text/plain" || typ == "text/markdown" {
		return string(data), nil
	}
	if typ != "text/html" {
		return "", invalid
	}
	return pageText(data)
}

func pageText(data []byte) (string, error) {
	tokenizer := html.NewTokenizer(bytes.NewReader(data))
	var out strings.Builder
	skip := ""
	for {
		t := tokenizer.Next()
		if t == html.ErrorToken {
			if tokenizer.Err() != io.EOF {
				return "", invalid
			}
			break
		}
		if t == html.TextToken && skip == "" {
			out.Write(tokenizer.Text())
			out.WriteByte(' ')
			continue
		}
		if t != html.StartTagToken && t != html.EndTagToken {
			continue
		}
		raw, _ := tokenizer.TagName()
		name := string(raw)
		if skip != "" {
			if t == html.EndTagToken && name == skip {
				skip = ""
			}
			continue
		}
		if t == html.StartTagToken {
			switch name {
			case "script", "style", "nav", "noscript", "footer", "svg", "form", "template":
				skip = name
			}
		}
		switch name {
		case "p", "li", "br", "div", "tr", "h1", "h2", "h3", "h4":
			out.WriteByte('\n')
		}
	}
	return out.String(), nil
}
func Import(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	if r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	var text string
	var err error
	switch r.Header.Get("Content-Type") {
	case "application/vnd.openxmlformats-officedocument.wordprocessingml.document":
		var b []byte
		b, err = bounded(r.Body)
		if err == nil {
			text, err = docx(b)
		}
	case "application/json":
		var req struct {
			URL string `json:"url"`
		}
		err = json.NewDecoder(io.LimitReader(r.Body, 4096)).Decode(&req)
		if err == nil {
			text, err = website(r.Context(), req.URL)
		}
	default:
		err = invalid
	}
	if err != nil || strings.TrimSpace(text) == "" || len(text) > 240000 {
		w.WriteHeader(422)
		json.NewEncoder(w).Encode(map[string]string{"error": invalid.Error()})
		return
	}
	json.NewEncoder(w).Encode(map[string]string{"text": text})
}

// ReadPublicPage shares the isolated public HTTPS importer with the OAuth service.
func ReadPublicPage(ctx context.Context, link string) (string, error) {
	return website(ctx, link)
}
