package main

// Direct Download (دانلود مستقیم): original implementation.
// Idea: Xray XHTTP downloadSettings splits upload/download legs.
// Upload goes to the Iran server (forwarded by tunnel to the foreign
// inbound on the same port); download comes straight from the foreign
// server. This file only rewrites VLESS XHTTP share links; nothing stored.

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

type ddResult struct {
	Name     string `json:"name"`
	Direct   string `json:"direct"`
	Fallback string `json:"fallback"`
	Warning  string `json:"warning,omitempty"`
}

func validHost(h string) bool {
	h = strings.TrimSpace(h)
	if h == "" || strings.ContainsAny(h, " /\\?#@:") {
		return false
	}
	if net.ParseIP(h) != nil {
		return true
	}
	for _, r := range h {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '.' || r == '_') {
			return false
		}
	}
	return strings.Contains(h, ".") || len(h) > 1
}

// buildDownloadSettings mirrors Xray-core StreamConfig shape:
// {address, port, network:"xhttp", security, tlsSettings|realitySettings, xhttpSettings}
func buildDownloadSettings(q url.Values, foreign string, port int) map[string]any {
	sec := strings.ToLower(q.Get("security"))
	if sec == "" {
		sec = "none"
	}
	ds := map[string]any{
		"address": foreign,
		"port":    port,
		"network": "xhttp",
		"security": sec,
	}
	sni := q.Get("sni")
	if sni == "" {
		sni = q.Get("host")
	}
	switch sec {
	case "tls":
		tls := map[string]any{}
		if sni != "" {
			tls["serverName"] = sni
		}
		if fp := q.Get("fp"); fp != "" {
			tls["fingerprint"] = fp
		}
		if alpn := q.Get("alpn"); alpn != "" {
			tls["alpn"] = strings.Split(alpn, ",")
		}
		if q.Get("allowInsecure") == "1" || q.Get("insecure") == "1" {
			tls["allowInsecure"] = true
		}
		ds["tlsSettings"] = tls
	case "reality":
		rl := map[string]any{}
		if sni != "" {
			rl["serverName"] = sni
		}
		if pbk := q.Get("pbk"); pbk != "" {
			rl["publicKey"] = pbk
		}
		if sid := q.Get("sid"); sid != "" {
			rl["shortId"] = sid
		}
		fp := q.Get("fp")
		if fp == "" {
			fp = "chrome"
		}
		rl["fingerprint"] = fp
		if spx := q.Get("spx"); spx != "" {
			rl["spiderX"] = spx
		}
		ds["realitySettings"] = rl
	}
	xh := map[string]any{}
	if p := q.Get("path"); p != "" {
		xh["path"] = p
	}
	if h := q.Get("host"); h != "" {
		xh["host"] = h
	}
	if m := strings.ToLower(q.Get("mode")); m == "packet-up" || m == "stream-up" {
		xh["mode"] = m
	}
	if len(xh) > 0 {
		ds["xhttpSettings"] = xh
	}
	return ds
}

func rewriteLink(raw, iran, foreign string, port int) (*ddResult, error) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "vless" {
		return nil, fmt.Errorf("فقط لینک VLESS قبول است")
	}
	if u.User == nil || u.User.Username() == "" {
		return nil, fmt.Errorf("لینک VLESS بدون UUID است")
	}
	q := u.Query()
	typ := strings.ToLower(q.Get("type"))
	if typ != "xhttp" && typ != "splithttp" {
		return nil, fmt.Errorf("این لینک XHTTP نیست (type=%s)؛ دانلود مستقیم فقط با XHTTP کار می‌کند", typ)
	}
	sec := strings.ToLower(q.Get("security"))
	if sec != "" && sec != "none" && sec != "tls" && sec != "reality" {
		return nil, fmt.Errorf("security نامعتبر: %s", sec)
	}
	if sec == "reality" && q.Get("pbk") == "" {
		return nil, fmt.Errorf("لینک Reality بدون pbk (کلید عمومی) است")
	}
	name := u.Fragment
	if name == "" {
		name = "zero"
	}
	warn := ""
	// stream-one cannot split download; switch to auto
	if strings.EqualFold(q.Get("mode"), "stream-one") {
		q.Set("mode", "auto")
		warn = "mode از stream-one به auto تغییر کرد چون stream-one دانلود جدا ندارد"
	}
	q.Set("type", "xhttp")

	// existing extra (preserve xmux/padding/etc.)
	extra := map[string]any{}
	if e := q.Get("extra"); e != "" {
		if json.Unmarshal([]byte(e), &extra) != nil {
			return nil, fmt.Errorf("پارامتر extra در لینک JSON معتبر نیست")
		}
	}

	mk := func(withDownload bool, suffix string) string {
		qq := url.Values{}
		for k, vs := range q {
			if k == "extra" {
				continue
			}
			qq[k] = append([]string{}, vs...)
		}
		ex := map[string]any{}
		for k, v := range extra {
			if k != "downloadSettings" {
				ex[k] = v
			}
		}
		if withDownload {
			ex["downloadSettings"] = buildDownloadSettings(q, foreign, port)
		}
		if len(ex) > 0 {
			b, _ := json.Marshal(ex)
			qq.Set("extra", string(b))
		}
		nu := &url.URL{
			Scheme:   "vless",
			User:     u.User,
			Host:     net.JoinHostPort(iran, strconv.Itoa(port)),
			RawQuery: qq.Encode(),
			Fragment: name + suffix,
		}
		return nu.String()
	}
	return &ddResult{
		Name:     name,
		Direct:   mk(true, " | دانلود مستقیم"),
		Fallback: mk(false, " | پشتیبان"),
		Warning:  warn,
	}, nil
}

func (s *Server) directDownload(w http.ResponseWriter, r *http.Request) {
	if r.Method != "POST" {
		writeJSON(w, 405, map[string]any{"error": "method"})
		return
	}
	var in struct {
		Links   string `json:"links"`
		Iran    string `json:"iran"`
		Foreign string `json:"foreign"`
		Port    int    `json:"port"`
	}
	if json.NewDecoder(r.Body).Decode(&in) != nil {
		writeJSON(w, 400, map[string]any{"error": "درخواست نامعتبر"})
		return
	}
	in.Iran = strings.TrimSpace(in.Iran)
	in.Foreign = strings.TrimSpace(in.Foreign)
	if !validHost(in.Iran) {
		writeJSON(w, 400, map[string]any{"error": "آدرس سرور ایران نامعتبر است (فقط IP یا دامنه، بدون پورت)"})
		return
	}
	if !validHost(in.Foreign) {
		writeJSON(w, 400, map[string]any{"error": "آدرس سرور خارج نامعتبر است (فقط IP یا دامنه، بدون پورت)"})
		return
	}
	if in.Port < 1 || in.Port > 65535 {
		writeJSON(w, 400, map[string]any{"error": "پورت تونل باید بین 1 تا 65535 باشد"})
		return
	}
	text := strings.TrimSpace(in.Links)
	if text == "" {
		writeJSON(w, 400, map[string]any{"error": "لینک VLESS XHTTP را وارد کن"})
		return
	}
	// subscription body may be base64
	if !strings.Contains(text, "vless://") {
		if dec, err := base64.StdEncoding.DecodeString(text); err == nil && strings.Contains(string(dec), "vless://") {
			text = string(dec)
		} else if dec, err := base64.RawStdEncoding.DecodeString(text); err == nil && strings.Contains(string(dec), "vless://") {
			text = string(dec)
		}
	}
	var results []ddResult
	var errs []string
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		res, err := rewriteLink(line, in.Iran, in.Foreign, in.Port)
		if err != nil {
			errs = append(errs, err.Error())
			continue
		}
		results = append(results, *res)
	}
	if len(results) == 0 {
		msg := "هیچ لینک معتبری پیدا نشد"
		if len(errs) > 0 {
			msg = errs[0]
		}
		writeJSON(w, 400, map[string]any{"error": msg})
		return
	}
	writeJSON(w, 200, map[string]any{"ok": true, "results": results, "errors": errs})
}
