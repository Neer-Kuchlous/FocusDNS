package main

import (
	"github.com/miekg/dns"
	"net"
	"testing"
)

func TestRules(t *testing.T) {
	r, err := parse("foo.*\nbar.example # site")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"FOO.COM.": true, "cdn.foo.co.uk": true, "foo.co.in": true, "foo.invalid": true, "foobar.org": false, "foo.example.org": false, "bar.example": true, "a.bar.example": true, "notbar.example": false, "bar.com": false} {
		if r.blocked(name) != want {
			t.Error(name)
		}
	}
	for _, bad := range []string{"", "*", "*.org", "http://test.com", "a.b.*"} {
		if _, e := parse(bad); e == nil {
			t.Error(bad)
		}
	}
	if _, e := parse(list); e != nil {
		t.Fatal(e)
	}
}
func serve(t *testing.T, h dns.Handler) string {
	conn, e := net.ListenPacket("udp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	ready := make(chan struct{})
	s := dns.Server{PacketConn: conn, Handler: h, NotifyStartedFunc: func() { close(ready) }}
	go s.ActivateAndServe()
	<-ready
	t.Cleanup(func() { s.Shutdown() })
	return conn.LocalAddr().String()
}
func TestForwarding(t *testing.T) {
	r, _ := parse("foo.*")
	upstream := serve(t, dns.HandlerFunc(func(w dns.ResponseWriter, q *dns.Msg) {
		if q.Question[0].Name != "allowed.example." {
			t.Error("unexpected upstream request")
		}
		w.WriteMsg(new(dns.Msg).SetReply(q))
	}))
	addr := serve(t, proxy{r, func() []string { return []string{upstream} }})
	for n, code := range map[string]int{"foo.com.": dns.RcodeNameError, "allowed.example.": dns.RcodeSuccess} {
		q := new(dns.Msg).SetQuestion(n, dns.TypeAAAA)
		a, _, e := new(dns.Client).Exchange(q, addr)
		if e != nil || a.Rcode != code || a.Id != q.Id {
			t.Fatal(n, e, a)
		}
	}
}
