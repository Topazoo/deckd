package bundle

import (
	"os"
	"path/filepath"

	browserextension "github.com/topazoo/deckd/integrations/browser-extension"
	"github.com/topazoo/deckd/internal/pairing"
)

// ExtensionDir is the folder in deckd's state folder that deckd install writes the calls browser extension to.
const ExtensionDir = "browser-extension"

// Extension writes the deckd calls browser extension into dir, with a pairing key beside it (pairing.KeyFile) that
// the extension and the deck's calls bridge both read. A good key already there is kept, so the extension a browser
// has loaded stays paired; a missing or bad one is made new. It reports whether it made a key.
func Extension(dir string) (bool, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, err
	}
	if err := os.Chmod(dir, 0o700); err != nil { // #nosec G302 -- a folder: 0700 is its owner only, x lets them in
		return false, err
	}
	for _, name := range browserextension.Names {
		b, err := browserextension.Files.ReadFile(name)
		if err != nil {
			return false, err
		}
		if err := writeWhole(dir, name, b); err != nil {
			return false, err
		}
	}
	if _, err := pairing.ReadKey(filepath.Join(dir, pairing.KeyFile)); err == nil {
		return false, nil
	}
	k, err := pairing.NewKey()
	if err != nil {
		return false, err
	}
	return true, writeWhole(dir, pairing.KeyFile, k)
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
