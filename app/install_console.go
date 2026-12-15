package app

import (
	_ "embed"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/topazoo/deckd/internal/config"
)

//go:embed console.json
var starterConsole []byte

// Publish a complete preset in one step, without ever replacing an existing
// file, a symlink, or settings created by another installer in the meantime.
func installConsole(path string) error {
	if _, err := os.Lstat(path); err == nil {
		fmt.Println("kept existing settings:", path)
		fmt.Println("To change an existing layout, see https://github.com/Topazoo/deckd/blob/main/docs/console.md")
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".deckd-console-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.Write(starterConsole)
	if closeErr := tmp.Close(); err != nil || closeErr != nil {
		return errors.Join(err, closeErr)
	}
	// Check the same file and parent permissions the plugin enforces.
	if _, err := config.Load(tmp.Name()); err != nil {
		return err
	}
	if err := os.Link(tmp.Name(), path); err != nil {
		return err
	}
	fmt.Println("created Console settings:", path)
	return nil
}
