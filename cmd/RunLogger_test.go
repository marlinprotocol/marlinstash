package cmd

import (
	"strings"
	"testing"

	"github.com/spf13/viper"
)

func TestStorageSettings(t *testing.T) {
	cases := []struct {
		name           string
		config         string
		store, archive bool
	}{
		{"not set keeps the earlier behaviour", "host: a\n", true, true},
		{"both false", "store_entry_lines: false\narchive_on_reset: false\n", false, false},
		{"only store_entry_lines false", "store_entry_lines: false\n", false, true},
		{"only archive_on_reset false", "archive_on_reset: false\n", true, false},
		{"both true", "store_entry_lines: true\narchive_on_reset: true\n", true, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v := viper.New()
			v.SetConfigType("yaml")
			if err := v.ReadConfig(strings.NewReader(c.config)); err != nil {
				t.Fatal(err)
			}
			store, archive := storageSettings(v)
			if store != c.store || archive != c.archive {
				t.Fatalf("got store_entry_lines=%v archive_on_reset=%v, want %v %v", store, archive, c.store, c.archive)
			}
		})
	}
}
