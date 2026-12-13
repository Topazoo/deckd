package device

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// DeviceProfile is the profile the Stream Deck app has set for one device, and whether its page holds the plugin's
// keys. The app announces the plugin's keys only while the device shows such a page, so a device set to another
// profile shows none of them, and the plugin cannot draw (seen 2026-12-08: after a relaunch the device stayed on
// another profile for hours, with nothing in the deck's log to say so).
type DeviceProfile struct {
	Device  string // the device's name in the app, e.g. "Stream Deck"
	Profile string // the profile's name; its id when its folder is missing
	Found   bool   // the profile's folder was found
	Keys    int    // the plugin's keys on the page the profile shows
	Missing []int  // the places (1 to 15, left to right, top to bottom) with no key of the plugin, when it has some
	Err     string // why this device's profile could not be read; the other devices are still read
}

// DeviceProfiles reads which profile the Stream Deck app has set for each device. devices is the "Devices" part of
// the app's settings as JSON (`defaults export com.elgato.StreamDeck - | plutil -extract Devices json -o - -`),
// profilesDir the app's ProfilesV3 folder, and plugin the plugin's id. The app does not document these files: a
// shape this does not know gives an error, never a guess; one profile it cannot read is that device's Err, so one bad
// file does not hide the others.
func DeviceProfiles(devices []byte, profilesDir, plugin string) ([]DeviceProfile, error) {
	var all map[string]json.RawMessage
	if err := json.Unmarshal(devices, &all); err != nil {
		return nil, fmt.Errorf("the app's device settings: %w", err)
	}
	ids := make([]string, 0, len(all))
	for id := range all {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	// Every read stays inside the profiles folder: os.Root refuses a path, a .. or a link that leaves it.
	root, err := os.OpenRoot(profilesDir)
	if err != nil {
		return nil, fmt.Errorf("the app's profiles: %w", err)
	}
	defer func() { _ = root.Close() }()
	var out []DeviceProfile
	for _, id := range ids {
		var d struct {
			DeviceName      string
			ESDProfilesInfo struct {
				ESDProfilesPreferred string
			}
		}
		if json.Unmarshal(all[id], &d) != nil || d.ESDProfilesInfo.ESDProfilesPreferred == "" {
			continue // not a device (PreferredDevice is a plain string)
		}
		if strings.HasSuffix(id, "[]") {
			continue // the app's entry for no device in particular
		}
		p := DeviceProfile{Device: d.DeviceName, Profile: d.ESDProfilesInfo.ESDProfilesPreferred}
		if p.Device == "" {
			p.Device = id
		}
		dir, err := findDir(root, ".", p.Profile+".sdProfile")
		if err != nil {
			return nil, err
		}
		if dir != "" {
			p.Found = true
			name, keys, err := profileKeys(root, dir, plugin)
			if name != "" {
				p.Profile = name
			}
			p.Keys = len(keys)
			if len(keys) > 0 {
				for place := 1; place <= 15; place++ {
					if !keys[place] {
						p.Missing = append(p.Missing, place)
					}
				}
			}
			if err != nil {
				p.Err = err.Error()
			}
		}
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil, errors.New("the app's settings name no device")
	}
	return out, nil
}

// DefaultProfile is a profile the app shows for every app: AppIdentifier "*", which the app writes for the profile you
// make the default (seen 2026-12-09). The app switches a device to it whenever the app in front has no profile of
// its own, so it must be deckd's: any other takes the device from deckd's keys at each change of app (seen 2026-12-08
// and 12-09: "Switchboard", from another plugin).
type DefaultProfile struct {
	Name string
	Keys int // the plugin's keys on the page it shows
}

// DefaultProfiles names the profiles in the app's profiles folder that the app shows for every app, each with the
// plugin's keys on the page it shows. A profile whose manifest does not read is skipped.
func DefaultProfiles(profilesDir, plugin string) ([]DefaultProfile, error) {
	root, err := os.OpenRoot(profilesDir)
	if err != nil {
		return nil, fmt.Errorf("the app's profiles: %w", err)
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(".")
	if err != nil {
		return nil, fmt.Errorf("the app's profiles: %w", err)
	}
	entries, err := f.ReadDir(-1)
	_ = f.Close()
	if err != nil {
		return nil, fmt.Errorf("the app's profiles: %w", err)
	}
	var out []DefaultProfile
	for _, e := range entries {
		if !e.IsDir() || !strings.HasSuffix(e.Name(), ".sdProfile") {
			continue
		}
		var m struct{ Name, AppIdentifier string }
		b, err := root.ReadFile(filepath.Join(e.Name(), "manifest.json"))
		if err != nil || json.Unmarshal(b, &m) != nil || m.AppIdentifier != "*" {
			continue
		}
		if m.Name == "" {
			m.Name = strings.TrimSuffix(e.Name(), ".sdProfile")
		}
		_, keys, _ := profileKeys(root, e.Name(), plugin) // a page that does not read holds none of deckd's keys
		out = append(out, DefaultProfile{Name: m.Name, Keys: len(keys)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

// findDir finds the folder in parent with this name, whatever its case: the app writes ids in lower case and names
// folders in upper case (a profile is <ID>.sdProfile, a page inside its Profiles folder is <ID>). "" when there is
// none. Only a name the folder lists can come back, so an id from the app's files cannot point anywhere else.
func findDir(root *os.Root, parent, name string) (string, error) {
	f, err := root.Open(parent)
	if err != nil {
		return "", fmt.Errorf("the app's profiles: %w", err)
	}
	entries, err := f.ReadDir(-1)
	_ = f.Close()
	if err != nil {
		return "", fmt.Errorf("the app's profiles: %w", err)
	}
	for _, e := range entries {
		if e.IsDir() && strings.EqualFold(e.Name(), name) {
			return filepath.Join(parent, e.Name()), nil // relative to root
		}
	}
	return "", nil
}

// profileKeys reads a profile's name and the plugin's keys on the page it shows (Pages.Current), by place: 1 to 15 for
// a key at "column,row" on a 5 x 3 page, else a place past 15, so each key still counts. dir is relative to root.
func profileKeys(root *os.Root, dir, plugin string) (string, map[int]bool, error) {
	var m struct {
		Name  string
		Pages struct {
			Current string
		}
	}
	b, err := root.ReadFile(filepath.Join(dir, "manifest.json"))
	if err == nil {
		err = json.Unmarshal(b, &m)
	}
	if err != nil {
		return "", nil, fmt.Errorf("profile %s: %w", filepath.Base(dir), err)
	}
	if m.Pages.Current == "" {
		return m.Name, nil, fmt.Errorf("profile %q names no current page", m.Name)
	}
	page, err := findDir(root, filepath.Join(dir, "Profiles"), m.Pages.Current)
	if err != nil {
		return m.Name, nil, err
	}
	if page == "" {
		return m.Name, nil, fmt.Errorf("profile %q: its current page %s has no folder", m.Name, m.Pages.Current)
	}
	var p struct {
		Controllers []struct {
			Actions map[string]struct {
				UUID string
			}
		}
	}
	b, err = root.ReadFile(filepath.Join(page, "manifest.json"))
	if err == nil {
		err = json.Unmarshal(b, &p)
	}
	if err != nil {
		return m.Name, nil, fmt.Errorf("profile %q, its current page: %w", m.Name, err)
	}
	keys, other := map[int]bool{}, 16
	for _, c := range p.Controllers {
		for at, a := range c.Actions {
			if a.UUID != plugin && !strings.HasPrefix(a.UUID, plugin+".") {
				continue
			}
			var col, row int
			if n, err := fmt.Sscanf(at, "%d,%d", &col, &row); n == 2 && err == nil && col >= 0 && col < 5 && row >= 0 && row < 3 {
				keys[row*5+col+1] = true
			} else {
				keys[other] = true
				other++
			}
		}
	}
	return m.Name, keys, nil
}

// SmartProfile is a profile the app shows while one app is in front (its AppIdentifier, a bundle id): while that app
// is in front, it takes the device from deckd's keys, and they come back with the next app.
type SmartProfile struct {
	Name, App string
}

// SmartProfiles names the profiles in the app's profiles folder that belong to one app. Only each profile's name and
// app are read.
func SmartProfiles(profilesDir string) ([]SmartProfile, error) {
	root, err := os.OpenRoot(profilesDir)
	if err != nil {
		return nil, fmt.Errorf("the app's profiles: %w", err)
	}
	defer func() { _ = root.Close() }()
	f, err := root.Open(".")
	if err != nil {
		return nil, fmt.Errorf("the app's profiles: %w", err)
	}
	entries, err := f.ReadDir(-1)
	_ = f.Close()
	if err != nil {
		return nil, fmt.Errorf("the app's profiles: %w", err)
	}
	var out []SmartProfile
	for _, e := range entries {
		if !e.IsDir() || !strings.HasSuffix(e.Name(), ".sdProfile") {
			continue
		}
		var m struct{ Name, AppIdentifier string }
		b, err := root.ReadFile(filepath.Join(e.Name(), "manifest.json"))
		if err != nil || json.Unmarshal(b, &m) != nil || m.AppIdentifier == "" || m.AppIdentifier == "*" {
			continue
		}
		if m.Name == "" {
			m.Name = strings.TrimSuffix(e.Name(), ".sdProfile")
		}
		out = append(out, SmartProfile{Name: m.Name, App: m.AppIdentifier})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
