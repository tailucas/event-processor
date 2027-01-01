package onepassword

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/1Password/connect-sdk-go/connect"
	"github.com/1Password/connect-sdk-go/onepassword"
)

// Provider wraps a 1Password Connect client.
type Provider struct {
	client connect.Client
	vault  string
}

func NewProvider(client connect.Client, vault string) *Provider {
	return &Provider{client: client, vault: vault}
}

func (p *Provider) Close() {}

func (p *Provider) GetVaultID() string { return p.vault }

func (p *Provider) ListVaults() ([]onepassword.Vault, error) {
	return p.client.GetVaults()
}

// ReadSecretOrEnv returns the value of an environment variable, falling back
// to /run/secrets/<lowercase-name> like the Java OnePassword provider.
func ReadSecretOrEnv(envVar string) string {
	if value, ok := os.LookupEnv(envVar); ok {
		return value
	}
	return ReadSecretFile(filepath.Join("/run/secrets", strings.ToLower(envVar)))
}

// ReadSecretFile returns the trimmed contents of a secret file, or "" when the
// file is absent or unreadable.
func ReadSecretFile(path string) string {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() || info.Mode().Perm()&0o400 == 0 {
		return ""
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// GetField returns a field value, optionally scoped to a section label.
// Fields without a section are ignored (Java OnePasswordTest.sectionlessFieldNeverMatches).
func (p *Provider) GetField(itemTitle, fieldName, sectionName string) (string, error) {
	if itemTitle == "" || fieldName == "" {
		return "", fmt.Errorf("credential title and field name are required")
	}
	item, err := p.client.GetItem(itemTitle, p.vault)
	if err != nil {
		return "", err
	}
	type matched struct {
		field   *onepassword.ItemField
		section string
	}
	var matches []matched
	sections := map[string]struct{}{}
	for _, f := range item.Fields {
		if f.Label != fieldName || f.Section == nil {
			continue
		}
		secLabel := f.Section.Label
		if secLabel == "" {
			secLabel = p.sectionLabel(item, f.Section.ID)
		}
		if sectionName != "" && secLabel != sectionName {
			continue
		}
		matches = append(matches, matched{field: f, section: secLabel})
		sections[secLabel] = struct{}{}
	}
	if len(matches) == 0 {
		return "", fmt.Errorf("Credential field %s/%s not found.", itemTitle, fieldName)
	}
	if len(matches) > 1 {
		if len(sections) > 0 {
			keys := make([]string, 0, len(sections))
			for k := range sections {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			return "", fmt.Errorf("Credential field %s/%s is ambiguous across sections: %s", itemTitle, fieldName, strings.Join(keys, ", "))
		}
		return "", fmt.Errorf("Credential field %s/%s is ambiguous across %d fields.", itemTitle, fieldName, len(matches))
	}
	return matches[0].field.Value, nil
}

func (p *Provider) GetFieldNoSection(itemTitle, fieldName string) (string, error) {
	return p.GetField(itemTitle, fieldName, "")
}

func (p *Provider) sectionLabel(item *onepassword.Item, sectionID string) string {
	for i := range item.Sections {
		if item.Sections[i].ID == sectionID {
			return item.Sections[i].Label
		}
	}
	return ""
}
