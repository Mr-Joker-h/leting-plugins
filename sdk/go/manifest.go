package plugin

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"unicode/utf8"
)

var (
	pluginIDPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{2,63}$`)
	semverPattern     = regexp.MustCompile(`^\d{1,6}\.\d{1,6}\.\d{1,6}$`)
	binaryNamePattern = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)
	tokenNamePattern  = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,99}$`)
	eventNamePattern  = regexp.MustCompile(`^[a-z][a-z0-9._-]{0,99}$`)

	allowedPermissions = map[string]bool{
		PermissionBooksRead: true, PermissionBooksWrite: true,
		PermissionNovelsRead: true, PermissionNovelsWrite: true,
		PermissionAuthorsRead: true, PermissionAuthorsWrite: true,
		PermissionNarratorsRead: true, PermissionNarratorsWrite: true,
		PermissionCoversWrite: true, PermissionClassificationsRead: true,
		PermissionConfigOwn: true, PermissionUIServe: true,
	}
	allowedCapabilities = map[string]bool{
		CapabilityScraper: true, CapabilityAI: true,
	}
	allowedAuthz = map[string]bool{
		"admin": true, "bookEditor": true, "contentEditor": true, "authenticated": true,
	}
	knownSlots = map[string]bool{
		SlotAdminSettingsTab: true, SlotAdminSettingsUsage: true, SlotAdminNavExtra: true,
		SlotBookDetailScrape: true, SlotBookEditScrape: true, SlotBookEditClassification: true,
		SlotNovelDetailScrape: true, SlotNovelEditScrape: true, SlotNovelEditClassification: true,
		SlotAuthorDetailPanel: true, SlotNarratorDetailPanel: true,
	}
	knownManifestKeys = map[string]bool{
		"schemaVersion": true, "id": true, "name": true, "version": true,
		"apiVersion": true, "description": true, "author": true, "homepage": true,
		"license": true, "minHostVersion": true, "binaryName": true,
		"capabilities": true, "provides": true, "consumes": true, "events": true,
		"permissions": true, "configSchema": true, "ui": true,
	}
)

// IsValidPluginID validates a plugin ID against the contract regex.
func IsValidPluginID(id string) bool { return pluginIDPattern.MatchString(id) }

// IsValidSemver validates an x.y.z version string.
func IsValidSemver(version string) bool { return semverPattern.MatchString(version) }

// ParseManifest decodes and validates a manifest.json document.
func ParseManifest(data []byte) (*Manifest, error) {
	if len(data) == 0 || len(data) > 64<<10 {
		return nil, errors.New("manifest is empty or exceeds 64KB")
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		return nil, errors.New("manifest is not a valid JSON object")
	}
	filtered := make(map[string]json.RawMessage, len(top))
	for key, raw := range top {
		if knownManifestKeys[key] {
			filtered[key] = raw
			continue
		}
		if strings.HasPrefix(key, "x-") {
			continue
		}
		return nil, fmt.Errorf("unknown manifest field: %s", key)
	}
	clean, err := json.Marshal(filtered)
	if err != nil {
		return nil, errors.New("manifest is invalid")
	}
	var m Manifest
	dec := json.NewDecoder(bytes.NewReader(clean))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return nil, fmt.Errorf("manifest fields are invalid: %w", err)
	}
	if err := ValidateManifest(&m); err != nil {
		return nil, err
	}
	return &m, nil
}

// ValidateManifest validates a Manifest against the v1 contract.
func ValidateManifest(m *Manifest) error {
	if m == nil {
		return errors.New("manifest is nil")
	}
	if m.SchemaVersion != SchemaVersion {
		return errors.New("unsupported schemaVersion")
	}
	if !IsValidPluginID(m.ID) {
		return errors.New("invalid plugin id")
	}
	if strings.TrimSpace(m.Name) == "" || utf8.RuneCountInString(m.Name) > 100 {
		return errors.New("invalid plugin name")
	}
	if !IsValidSemver(m.Version) {
		return errors.New("version must be x.y.z")
	}
	if m.APIVersion != ProtocolVersion {
		return errors.New("unsupported apiVersion")
	}
	if m.MinHostVersion != "" && !IsValidSemver(m.MinHostVersion) {
		return errors.New("minHostVersion must be x.y.z")
	}
	if !binaryNamePattern.MatchString(m.BinaryName) {
		return errors.New("invalid binaryName")
	}
	if utf8.RuneCountInString(m.Description) > 4000 || utf8.RuneCountInString(m.Author) > 120 ||
		utf8.RuneCountInString(m.License) > 120 || utf8.RuneCountInString(m.Homepage) > 500 {
		return errors.New("manifest text field exceeds limit")
	}
	if m.Homepage != "" {
		u, err := url.Parse(m.Homepage)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
			return errors.New("invalid homepage URL")
		}
	}
	for _, c := range m.Capabilities {
		if !allowedCapabilities[c] {
			return fmt.Errorf("unknown capability: %s", c)
		}
	}
	if len(m.Provides) > 64 || len(m.Consumes) > 64 {
		return errors.New("too many capability declarations")
	}
	for _, name := range append(append([]string(nil), m.Provides...), m.Consumes...) {
		if !tokenNamePattern.MatchString(name) {
			return fmt.Errorf("invalid capability name: %s", name)
		}
	}
	if m.Events != nil {
		if len(m.Events.Subscribe) > 100 {
			return errors.New("too many event subscriptions")
		}
		for _, ev := range m.Events.Subscribe {
			if !eventNamePattern.MatchString(ev) {
				return fmt.Errorf("invalid event name: %s", ev)
			}
		}
	}
	seenPerm := map[string]bool{}
	for _, p := range m.Permissions {
		if !allowedPermissions[p] {
			return fmt.Errorf("unknown permission: %s", p)
		}
		if seenPerm[p] {
			return fmt.Errorf("duplicate permission: %s", p)
		}
		seenPerm[p] = true
	}
	if len(m.ConfigSchema) > 0 && !json.Valid(m.ConfigSchema) {
		return errors.New("configSchema is not valid JSON")
	}
	if m.UI != nil {
		if len(m.UI.Slots) > 50 {
			return errors.New("too many ui slots")
		}
		for _, s := range m.UI.Slots {
			if !knownSlots[s.Slot] {
				continue
			}
			if !allowedAuthz[s.Authz] {
				return fmt.Errorf("invalid slot authz: %s", s.Authz)
			}
			switch s.Type {
			case "schema":
				if s.Schema == "" {
					return errors.New("schema slot requires schema field")
				}
			case "iframe":
				if s.Page == "" || strings.HasPrefix(s.Page, "/") || strings.Contains(s.Page, "..") || !strings.HasSuffix(s.Page, ".html") {
					return fmt.Errorf("invalid iframe page for slot %s", s.ID)
				}
				if !seenPerm[PermissionUIServe] {
					return errors.New("ui.serve permission is required for iframe slots")
				}
			default:
				return fmt.Errorf("invalid slot type: %s", s.Type)
			}
		}
		for _, p := range m.UI.Pages {
			if p.ID == "" || p.Title == "" || !strings.HasPrefix(p.Entry, "web/") ||
				!strings.HasSuffix(p.Entry, ".html") || strings.Contains(p.Entry, "..") {
				return fmt.Errorf("invalid ui page: %s", p.ID)
			}
		}
	}
	return nil
}
