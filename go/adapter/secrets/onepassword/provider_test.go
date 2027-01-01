package onepassword

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/1Password/connect-sdk-go/connect"
	"github.com/1Password/connect-sdk-go/onepassword"
)

type fakeClient struct {
	connect.Client
	item *onepassword.Item
	err  error
}

func (f *fakeClient) GetItem(itemQuery, vaultQuery string) (*onepassword.Item, error) {
	return f.item, f.err
}

func section(label string) *onepassword.ItemSection { return &onepassword.ItemSection{Label: label} }

func field(label string, s *onepassword.ItemSection, value string) *onepassword.ItemField {
	return &onepassword.ItemField{Label: label, Section: s, Value: value}
}

func TestGetFieldSectionMatching(t *testing.T) {
	item := &onepassword.Item{Fields: []*onepassword.ItemField{
		field("dsn", section("primary"), "secret-dsn"),
		field("other", section("primary"), "x"),
	}}
	p := NewProvider(&fakeClient{item: item}, "vault-1")
	if got, err := p.GetField("Sentry", "dsn", "primary"); err != nil || got != "secret-dsn" {
		t.Fatalf("got=%q err=%v", got, err)
	}
	if _, err := p.GetField("Sentry", "dsn", "python"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("expected not found, got %v", err)
	}
	if got, err := p.GetField("Sentry", "dsn", ""); err != nil || got != "secret-dsn" {
		t.Fatalf("null section name should match any section: got=%q err=%v", got, err)
	}
}

func TestGetFieldSectionlessIsIgnored(t *testing.T) {
	item := &onepassword.Item{Fields: []*onepassword.ItemField{
		field("dsn", nil, "secret-dsn"),
	}}
	p := NewProvider(&fakeClient{item: item}, "vault-1")
	if _, err := p.GetField("Sentry", "dsn", ""); err == nil {
		t.Fatal("expected error for sectionless field")
	}
}

func TestGetFieldAmbiguousAndMissing(t *testing.T) {
	item := &onepassword.Item{Fields: []*onepassword.ItemField{
		field("value", section("flags"), "a"),
		field("value", section("other"), "b"),
	}}
	p := NewProvider(&fakeClient{item: item}, "vault-1")
	if _, err := p.GetField("flags", "value", ""); err == nil || !strings.Contains(err.Error(), "ambiguous across sections") {
		t.Fatalf("expected ambiguity, got %v", err)
	}
	if _, err := p.GetField("flags", "missing", ""); err == nil || !strings.Contains(err.Error(), "Credential field flags/missing not found.") {
		t.Fatalf("expected missing message, got %v", err)
	}
}

func TestReadSecretOrEnv(t *testing.T) {
	t.Setenv("TEST_SECRET_VALUE", "from-env")
	if got := ReadSecretOrEnv("TEST_SECRET_VALUE"); got != "from-env" {
		t.Fatalf("got=%q", got)
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "secret")
	if err := os.WriteFile(path, []byte(" from-file \n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ReadSecretFile(path); got != "from-file" {
		t.Fatalf("got=%q", got)
	}
	if got := ReadSecretFile(filepath.Join(dir, "missing")); got != "" {
		t.Fatalf("got=%q", got)
	}
}
