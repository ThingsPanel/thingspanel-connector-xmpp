package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	xmpp "github.com/xmppo/go-xmpp"
	"net"
	"regexp"
	"strings"
	"time"
)

var bareJID = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}@[a-z0-9][a-z0-9.-]{0,253}$`)

func Schema() map[string]any {
	return map[string]any{"type": "object", "required": []string{"source_id", "host", "jid", "password", "sender_jids"}, "properties": map[string]any{
		"host":        map[string]any{"type": "string", "title": "Server host:port (e.g. xmpp.example.org:5222)"},
		"jid":         map[string]any{"type": "string", "title": "Connector's dedicated bare XMPP JID"},
		"password":    map[string]any{"type": "string", "format": "password", "title": "XMPP account password"},
		"ca_pem":      map[string]any{"type": "string", "title": "Optional additional trusted X.509 root PEM"},
		"tls_mode":    map[string]any{"type": "string", "enum": []string{"starttls", "direct"}, "default": "starttls", "title": "TLS mode; encryption required"},
		"sender_jids": map[string]any{"type": "string", "title": "Comma-separated authorized device bare JIDs max 32"},
	}}
}

type xConfig struct {
	host, jid, pass string
	senders         []string
	direct          bool
	tls             *tls.Config
}

func config(cfg map[string]any) (xConfig, error) {
	var c xConfig
	c.host = value(cfg, "host")
	host, port, e := net.SplitHostPort(c.host)
	if e != nil || host == "" || port == "" {
		return c, errors.New("explicit host:port required")
	}
	c.jid = value(cfg, "jid")
	c.pass = value(cfg, "password")
	if !bareJID.MatchString(c.jid) || c.pass == "" {
		return c, errors.New("valid connector JID and password required")
	}
	c.senders, e = normalizeIDList(value(cfg, "sender_jids"), bareJID.MatchString)
	if e != nil {
		return c, e
	}
	mode := value(cfg, "tls_mode")
	switch mode {
	case "", "starttls":
	case "direct":
		c.direct = true
	default:
		return c, errors.New("invalid tls_mode")
	}
	roots, e := x509.SystemCertPool()
	if roots == nil || e != nil {
		roots = x509.NewCertPool()
	}
	if pem := value(cfg, "ca_pem"); pem != "" && !roots.AppendCertsFromPEM([]byte(pem)) {
		return c, errors.New("invalid extra CA PEM")
	}
	c.tls = &tls.Config{MinVersion: tls.VersionTLS12, ServerName: strings.SplitN(c.jid, "@", 2)[1], RootCAs: roots}
	return c, nil
}
func configuredRemote(cfg map[string]any, id string) bool {
	xs, e := normalizeIDList(value(cfg, "sender_jids"), bareJID.MatchString)
	return e == nil && contains(xs, id)
}
func Discover(_ context.Context, cfg map[string]any) ([]Device, error) {
	c, e := config(cfg)
	if e != nil {
		return nil, e
	}
	return devices(c.senders, "Configured authorized XMPP sender; not roster discovery"), nil
}
func parseChat(c xConfig, ch xmpp.Chat) (string, map[string]any, error) {
	if ch.Type != "" && ch.Type != "normal" && ch.Type != "chat" {
		return "", nil, errors.New("unsupported stanza type")
	}
	id := strings.SplitN(ch.Remote, "/", 2)[0]
	if !contains(c.senders, id) {
		return "", nil, errors.New("unapproved XMPP sender")
	}
	m, e := readFlatJSON([]byte(ch.Text))
	if e != nil {
		return "", nil, e
	}
	addReceipt(m)
	return id, m, nil
}
func options(c xConfig) xmpp.Options {
	return xmpp.Options{Host: c.host, User: c.jid, Password: c.pass, Resource: "thingspanel", TLSConfig: c.tls, NoTLS: !c.direct, StartTLS: !c.direct, InsecureAllowUnencryptedAuth: false, DialTimeout: 10 * time.Second, PeriodicServerPings: true}
}
func runSource(ctx context.Context, cfg map[string]any, emit func(string, map[string]any)) error {
	c, e := config(cfg)
	if e != nil {
		return e
	}
	cl, e := options(c).NewClient()
	if e != nil {
		return errors.New("XMPP TLS/login failed")
	}
	if !cl.IsEncrypted() {
		cl.Close()
		return errors.New("XMPP encryption required")
	}
	defer cl.Close()
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = cl.Close()
		case <-done:
		}
	}()
	for ctx.Err() == nil {
		st, e := cl.Recv()
		if e != nil {
			return errors.New("XMPP receive failed")
		}
		if ch, ok := st.(xmpp.Chat); ok {
			id, m, e := parseChat(c, ch)
			if e == nil && ctx.Err() == nil {
				emit(id, m)
			}
		}
	}
	return ctx.Err()
}
