package crawler

import (
	"testing"
	"time"
)

func TestParseMessage(t *testing.T) {
	p := NewPipeline(time.UTC)
	cases := []struct {
		name    string
		msg     string
		kind    Kind
		address string
		ip      string
	}{
		{"new cluster", "New cluster: 0x0123456789abcdef0123456789abcdef01234567, 10.0.0.1:8002",
			NewCluster, "0x0123456789abcdef0123456789abcdef01234567", "10.0.0.1:8002"},
		{"new peer", "New peer: 0x89abcdef0123456789abcdef0123456789abcdef, 192.168.1.20:15003",
			NewPeer, "0x89abcdef0123456789abcdef0123456789abcdef", "192.168.1.20:15003"},
		{"cluster address is lowercased", "New cluster: 0xABCDEF0123456789ABCDEF0123456789ABCDEF01, 10.0.0.1:8002",
			NewCluster, "0xabcdef0123456789abcdef0123456789abcdef01", "10.0.0.1:8002"},
		{"peer address is lowercased", "New peer: 0xAbCdEf0123456789aBcDeF0123456789AbCdEf01, 10.0.0.2:8002",
			NewPeer, "0xabcdef0123456789abcdef0123456789abcdef01", "10.0.0.2:8002"},
		{"short address", "New peer: 0x0123, 10.0.0.1:8002", Unknown, "", ""},
		{"no port", "New peer: 0x0123456789abcdef0123456789abcdef01234567, 10.0.0.1", Unknown, "", ""},
		{"other message", "Msg log: 1, cluster: 0xabc, relay: 127.0.0.1:1", Unknown, "", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			kind, address, ip := p.ParseMessage(c.msg)
			if kind != c.kind || address != c.address || ip != c.ip {
				t.Fatalf("got %v %q %q, want %v %q %q", kind, address, ip, c.kind, c.address, c.ip)
			}
		})
	}
}

func TestParseLine(t *testing.T) {
	p := NewPipeline(time.UTC)
	ts, level, location, msg, err := p.spdlog.Parse("[2026-12-06 07:34:01.250] [info] [crawler.cpp:120] New peer: 0x0123456789ABCDEF0123456789abcdef01234567, 10.0.0.1:8002")
	if err != nil {
		t.Fatal(err)
	}
	if !ts.Equal(time.Date(2026, 12, 6, 7, 34, 1, 250e6, time.UTC)) || level != "info" || location != "crawler.cpp:120" {
		t.Fatalf("got %v %q %q", ts, level, location)
	}
	kind, address, ip := p.ParseMessage(msg)
	if kind != NewPeer || address != "0x0123456789abcdef0123456789abcdef01234567" || ip != "10.0.0.1:8002" {
		t.Fatalf("got %v %q %q", kind, address, ip)
	}
}
