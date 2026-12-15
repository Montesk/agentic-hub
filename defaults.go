// Package agentichub bundles the public configuration files for installations without a checkout.
package agentichub

import (
	"embed"
	"fmt"
	"os"
)

// List the files explicitly so a local config never ends up in a binary.
//
//go:embed config.json config.schema.json config.example.json
var defaults embed.FS

// Init creates an empty hub. Refuse a populated folder before copying anything.
func Init(home string) error {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}

	entries, err := os.ReadDir(home)
	if err != nil {
		return err
	}

	if len(entries) != 0 {
		return fmt.Errorf("hub init needs an empty folder: %s", home)
	}

	return os.CopyFS(home, defaults)
}
