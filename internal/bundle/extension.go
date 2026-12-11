package bundle

import (
	"os"
	"path/filepath"

	browserextension "github.com/topazoo/deckd/integrations/browser-extension"
)

// ExtensionDir is the folder in deckd's state folder that deckd install writes the calls browser extension to.
const ExtensionDir = "browser-extension"

// Extension writes the deckd calls browser extension into dir. Each browser that loads it pairs with deckd on the
// deck; it makes no key file. A key file an older install wrote (pairing.KeyFile) is left where it is, so a copy
// loaded before this one keeps working until its browser reloads it.
func Extension(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	if err := os.Chmod(dir, 0o700); err != nil { // #nosec G302 -- a folder: 0700 is its owner only, x lets them in
		return err
	}
	for _, name := range browserextension.Names {
		b, err := browserextension.Files.ReadFile(name)
		if err != nil {
			return err
		}
		if err := writeWhole(dir, name, b); err != nil {
			return err
		}
	}
	return nil
}

// writeWhole writes name in dir through a new file renamed into place, readable by its owner only: a reader never
// sees half a file, and a link standing at name is replaced, never followed.
func writeWhole(dir, name string, b []byte) error {
	f, err := os.CreateTemp(dir, "."+name+".*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name()) // nothing once renamed
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, name))
}
