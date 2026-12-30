// FocusDNS is a loopback-only DNS proxy for macOS.
package main

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/miekg/dns"
	"golang.org/x/net/publicsuffix"
)

//go:embed blocklist.txt
var list string

type rules struct{ domains, labels map[string]bool }

func parse(text string) (rules, error) {
	r := rules{map[string]bool{}, map[string]bool{}}
	valid := regexp.MustCompile("^[a-z0-9-]+([.][a-z0-9-]+)*$")
	for i, line := range strings.Split(text, "\n") {
		line, _, _ = strings.Cut(line, "#")
		line = strings.ToLower(strings.TrimSpace(line))
		if line == "" {
			continue
		}
		name, wild := strings.CutSuffix(line, ".*")
		if !valid.MatchString(name) || wild == strings.Contains(name, ".") {
			return r, fmt.Errorf("invalid rule on line %d", i+1)
		}
		if wild {
			r.labels[name] = true
		} else {
			r.domains[name] = true
		}
	}
	if len(r.domains)+len(r.labels) == 0 {
		return r, errors.New("empty rules")
	}
	return r, nil
}
func (r rules) blocked(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for n := host; n != ""; {
		if r.domains[n] {
			return true
		}
		_, n, _ = strings.Cut(n, ".")
	}
	domain, err := publicsuffix.EffectiveTLDPlusOne(host)
	label, _, _ := strings.Cut(domain, ".")
	return err == nil && r.labels[label]
}

// Read the network's dynamic DNS state, not the effective resolver (ourselves).
func state(ctx context.Context, key string) string {
	cmd := exec.CommandContext(ctx, "/usr/sbin/scutil")
	cmd.Stdin = strings.NewReader("show State:/Network/" + key + "\n")
	out, _ := cmd.Output()
	return string(out)
}

var service = regexp.MustCompile("PrimaryService : ([A-Fa-f0-9-]+)")

func discover() []string {
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for _, family := range []string{"IPv4", "IPv6"} {
		m := service.FindStringSubmatch(state(ctx, "Global/"+family))
		if m == nil {
			continue
		}
		var servers []string
		_, rest, ok := strings.Cut(state(ctx, "Service/"+m[1]+"/DNS"), "ServerAddresses : <array> {")
		if !ok {
			continue
		}
		rest, _, _ = strings.Cut(rest, "}")
		for _, line := range strings.Split(rest, "\n") {
			_, v, _ := strings.Cut(line, " : ")
			ip := net.ParseIP(strings.TrimSpace(v))
			if ip != nil && !ip.IsLoopback() && !ip.IsUnspecified() {
				servers = append(servers, net.JoinHostPort(ip.String(), "53"))
			}
		}
		if len(servers) > 0 {
			return servers
		}
	}
	return nil
}

type resolver struct {
	sync.Mutex
	servers []string
	until   time.Time
}

func (r *resolver) current() []string {
	r.Lock()
	defer r.Unlock()
	if time.Now().After(r.until) {
		r.servers = discover()
		r.until = time.Now().Add(10 * time.Second)
		if len(r.servers) == 0 {
			r.until = time.Now().Add(time.Second)
		}
	}
	return r.servers
}

type proxy struct {
	rules
	upstream func() []string
}

func (p proxy) ServeDNS(w dns.ResponseWriter, q *dns.Msg) {
	fail := func(code int) { _ = w.WriteMsg(new(dns.Msg).SetRcode(q, code)) }
	if len(q.Question) != 1 || q.Opcode != dns.OpcodeQuery {
		fail(dns.RcodeFormatError)
		return
	}
	question := q.Question[0]
	if p.blocked(question.Name) {
		fail(dns.RcodeNameError)
		return
	}
	if question.Qtype == dns.TypeAXFR || question.Qtype == dns.TypeIXFR {
		fail(dns.RcodeRefused)
		return
	}
	transport := "udp"
	if _, ok := w.RemoteAddr().(*net.TCPAddr); ok {
		transport = "tcp"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	for _, addr := range p.upstream() {
		c := dns.Client{Net: transport, Timeout: 1500 * time.Millisecond}
		req := q.Copy()
		req.Id = dns.Id()
		a, _, err := c.ExchangeContext(ctx, req, addr)
		if err != nil || len(a.Question) != 1 || a.Question[0] != question || a.Rcode == dns.RcodeServerFailure {
			continue
		}
		a.Id = q.Id
		_ = w.WriteMsg(a)
		return
	}
	fail(dns.RcodeServerFailure)
}
func main() {
	port := flag.Int("port", 53, "loopback port")
	show := flag.Bool("list", false, "print embedded rules")
	check := flag.Bool("check", false, "classify names supplied as arguments")
	flag.Parse()
	r, err := parse(list)
	if err != nil {
		log.Fatal(err)
	}
	if *show {
		fmt.Print(list)
		return
	}
	if *check {
		for _, n := range flag.Args() {
			fmt.Println(n, r.blocked(n))
		}
		return
	}
	if *port < 1 || *port > 65535 {
		os.Exit(2)
	}
	p := proxy{r, new(resolver).current}
	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	tcp, err := net.Listen("tcp4", addr)
	if err != nil {
		log.Fatal(err)
	}
	udp, err := net.ListenPacket("udp4", addr)
	if err != nil {
		log.Fatal(err)
	}
	// macOS reserves port 53. Drop process credentials before serving either socket.
	if os.Geteuid() == 0 {
		if runtime.GOOS != "darwin" {
			log.Fatal("root startup requires macOS")
		}
		const nobody = 4294967294
		if err := syscall.Setgroups([]int{nobody}); err != nil {
			log.Fatal(err)
		}
		if err := syscall.Setgid(nobody); err != nil {
			log.Fatal(err)
		}
		if err := syscall.Setuid(nobody); err != nil {
			log.Fatal(err)
		}
		if os.Geteuid() == 0 || os.Getuid() == 0 {
			log.Fatal("failed to drop privileges")
		}
	}
	stream := dns.Server{Listener: tcp, Handler: p}
	packet := dns.Server{PacketConn: udp, Handler: p, UDPSize: 4096}
	go func() { log.Fatal(stream.ActivateAndServe()) }()
	log.Fatal(packet.ActivateAndServe())
}
