package spamcheck

import (
	"testing"
	"time"
)

func TestParseMessage(t *testing.T) {
	p := NewPipeline(time.UTC)
	if id, ok := p.ParseMessage("Spam checked message: 12345"); !ok || id != "12345" {
		t.Fatalf("got %q %v", id, ok)
	}
	if _, ok := p.ParseMessage("New peer: 0x0123456789abcdef0123456789abcdef01234567, 10.0.0.1:8002"); ok {
		t.Fatal("parsed another message")
	}
}
