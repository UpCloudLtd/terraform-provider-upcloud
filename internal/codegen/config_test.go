package codegen //nolint:testpackage // Tests inspect compiler internals.

import (
	"strings"
	"testing"
)

func TestParseEntry(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, yaml, wantError string
	}{
		{"valid", "name: server\ncreate: createServer\nread: getServer\nattributes:\n  - {name: hostname, path: server.hostname}\n", ""},
		{"unknown resource key", "name: server\ncreat: createServer\n", "creat"},
		{"unknown attribute key", "attributes:\n  - {name: hostname, pah: server.hostname}\n", "pah"},
		{"multiple documents", "name: server\n---\nname: storage\n", "exactly one"},
		{"invalid trailing document", "name: server\n---\n[\n", "exactly one"},
		{"empty", "", "decode resource"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			config, err := parseEntry([]byte(test.yaml))
			if test.wantError != "" {
				if err == nil || !strings.Contains(err.Error(), test.wantError) {
					t.Fatalf("error = %v, want %q", err, test.wantError)
				}
				return
			}
			if err != nil || config.Name != "server" || len(config.Attributes) != 1 {
				t.Fatalf("config = %+v, error = %v", config, err)
			}
		})
	}
}

func TestCheckEntryOps(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name      string
		res       resourceEntry
		wantError string
	}{
		{"resource", resourceEntry{Name: "r", Create: "createR"}, ""},
		{"ephemeral", resourceEntry{Name: "r", Ephemeral: true, Read: "getR"}, ""},
		{"no name", resourceEntry{Create: "createR"}, "name is required"},
		{"no create", resourceEntry{Name: "r", Read: "getR"}, "create is required"},
		{"ephemeral without read", resourceEntry{Name: "r", Ephemeral: true}, "read is required"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			err := checkEntryOps(test.res)
			if test.wantError == "" && err != nil || test.wantError != "" && (err == nil || !strings.Contains(err.Error(), test.wantError)) {
				t.Errorf("error = %v, want %q", err, test.wantError)
			}
		})
	}
}

func TestValidateConfig(t *testing.T) {
	t.Parallel()
	base := func() ResourceConfig {
		return ResourceConfig{Name: "server", Create: "createServer", Read: "getServer", Attributes: []AttributeConfig{{Name: "hostname", Path: "server.hostname"}}}
	}
	for _, test := range []struct {
		name   string
		pkg    string
		change func(*ResourceConfig)
		want   string
	}{
		{"valid", "server", func(*ResourceConfig) {}, ""},
		{"package", "type", func(*ResourceConfig) {}, "package name"},
		{"blank package", "_", func(*ResourceConfig) {}, "package name"},
		{"resource", "server", func(c *ResourceConfig) { c.Name = "bad-name" }, "resource name"},
		{"operations", "server", func(c *ResourceConfig) { c.Read = "" }, "operations are required"},
		{"version", "server", func(c *ResourceConfig) { c.SchemaVersion = -1 }, "schema_version"},
		{"attribute", "server", func(c *ResourceConfig) { c.Attributes[0].Name = "Bad" }, "Terraform name"},
		{"duplicate", "server", func(c *ResourceConfig) { c.Attributes = append(c.Attributes, c.Attributes[0]) }, "duplicate name"},
		{"nested duplicate", "server", func(c *ResourceConfig) { c.Attributes[0].Attributes = []AttributeConfig{{Name: "x"}, {Name: "x"}} }, "hostname.x"},
		{"direction", "server", func(c *ResourceConfig) { c.Attributes[0].CreateOnly, c.Attributes[0].ResponseOnly = true, true }, "exclusive"},
		{"computed", "server", func(c *ResourceConfig) { c.Attributes[0].Computed, c.Attributes[0].NoComputed = true, true }, "exclusive"},
		{"sensitive codec", "server", func(c *ResourceConfig) { c.Attributes[0].Sensitive, c.Attributes[0].Codec = true, "simple_backup" }, "sensitive is for plain"},
		{"sensitive codec child", "server", func(c *ResourceConfig) {
			c.Attributes[0].Codec, c.Attributes[0].Attributes = "simple_backup", []AttributeConfig{{Name: "time", Sensitive: true}}
		}, "emits no Sensitive flag"},
		{"sensitive block", "server", func(c *ResourceConfig) { c.Attributes[0].Sensitive, c.Attributes[0].Block = true, "list" }, "sensitive is for plain"},
		{"provider mapping", "server", func(c *ResourceConfig) { c.Attributes[0].ProviderOnly = true }, "provider_only"},
		{"default helper", "server", func(c *ResourceConfig) { c.Attributes[0].CreateDefault = "Typo" }, "unsupported create_default"},
		{"default sibling", "server", func(c *ResourceConfig) {
			c.Attributes[0].CreateDefault = "SetManagedTitle"
			c.Attributes[0].CreateDefaultFrom = "missing"
		}, "does not name a sibling"},
		{"match sibling", "server", func(c *ResourceConfig) { c.Attributes[0].ReadMatch = "equal"; c.Attributes[0].ReadMatchOf = "missing" }, "must name a list block"},
		{"match id", "server", func(c *ResourceConfig) {
			c.Attributes[0].Block = "list"
			c.Attributes[0].ReadMatch = "equal"
			c.Attributes[0].ReadMatchOf = "hostname"
		}, "needs an id"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			config := base()
			test.change(&config)
			err := validateConfig(test.pkg, config)
			if test.want == "" {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Fatalf("error = %v, want %q", err, test.want)
			}
		})
	}
}
