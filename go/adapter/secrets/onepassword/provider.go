package onepassword

import (
	"fmt"
	"strings"

	"github.com/1Password/connect-sdk-go/connect"
	"github.com/1Password/connect-sdk-go/onepassword"
)

// Provider wraps a 1Password Connect client.
type Provider struct {
	client connect.Client
	vault  string
	cache  map[string]string // item title -> id (not used, kept for parity)
}

func NewProvider(client connect.Client, vault string) *Provider {
	return &Provider{client: client, vault: vault, cache: make(map[string]string)}
}

func (p *Provider) Close() {}

func (p *Provider) GetVaultID() string { return p.vault }

func (p *Provider) ListVaults() ([]onepassword.Vault, error) {
	return p.client.GetVaults()
}

// GetField returns a field value, optionally scoped to a section label.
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
		if f.Label != fieldName {
			continue
		}
		secLabel := ""
		if f.Section != nil {
			secLabel = p.sectionLabel(item, f.Section.ID)
		}
		if sectionName != "" {
			if secLabel != sectionName {
				continue
			}
		}
		matches = append(matches, matched{field: f, section: secLabel})
		if f.Section != nil {
			sections[secLabel] = struct{}{}
		}
	}
	if len(matches) == 0 {
		return "", fmt.Errorf("credential field %s/%s not found", itemTitle, fieldName)
	}
	if len(matches) > 1 {
		if len(sections) > 0 {
			keys := make([]string, 0, len(sections))
			for k := range sections {
				keys = append(keys, k)
			}
			return "", fmt.Errorf("credential field %s/%s is ambiguous across sections: %s", itemTitle, fieldName, strings.Join(keys, ", "))
		}
		return "", fmt.Errorf("credential field %s/%s is ambiguous across %d fields", itemTitle, fieldName, len(matches))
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
