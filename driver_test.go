package main

import (
	"encoding/json"
	xmpp "github.com/xmppo/go-xmpp"
	"testing"
)

func TestXMPPAuthorizedBareJID(t *testing.T) {
	cfg := map[string]any{"host": "xmpp.example.org:5222", "jid": "connector@example.org", "password": "synthetic", "sender_jids": "meter-a@example.org"}
	c, e := config(cfg)
	if e != nil {
		t.Fatal(e)
	}
	opts := options(c)
	if !opts.StartTLS || !opts.NoTLS || opts.InsecureAllowUnencryptedAuth || opts.TLSConfig.ServerName != "example.org" {
		t.Fatal("bad TLS settings")
	}
	ch := xmpp.Chat{Remote: "meter-a@example.org/sensor", Type: "chat", Text: `{"temperature":20.2,"ok":true}`}
	id, m, e := parseChat(c, ch)
	if e != nil || id != "meter-a@example.org" || m["temperature"] != json.Number("20.2") {
		t.Fatal(id, m, e)
	}
	ch.Remote = "evil@example.org/device"
	if _, _, e = parseChat(c, ch); e == nil {
		t.Fatal("unapproved sender accepted")
	}
	ch.Remote = "meter-a@example.org"
	ch.Type = "groupchat"
	if _, _, e = parseChat(c, ch); e == nil {
		t.Fatal("group chat accepted")
	}
	ch.Type = "chat"
	ch.Text = "not JSON"
	if _, _, e = parseChat(c, ch); e == nil {
		t.Fatal("non-JSON accepted")
	}
}
