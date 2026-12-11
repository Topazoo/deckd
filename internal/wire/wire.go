package wire

import (
	"encoding/json"
	"fmt"
	"time"
)

// maxHold is the longest hold a key may ask for.
const maxHold = 5 * time.Second

var kindNames = map[Kind]string{Tile: "tile", Count: "count", Label: "label", Picture: "picture"}

// MarshalText writes a kind as its name: tile, count or label.
func (k Kind) MarshalText() ([]byte, error) {
	if n, ok := kindNames[k]; ok {
		return []byte(n), nil
	}
	return nil, fmt.Errorf("deck: no kind %d", int(k))
}

// UnmarshalText reads a kind's name.
func (k *Kind) UnmarshalText(b []byte) error {
	for kind, n := range kindNames {
		if n == string(b) {
			*k = kind
			return nil
		}
	}
	return fmt.Errorf("deck: %q is not a kind (tile, count, label or picture)", b)
}

// MarshalText writes an effect as go or do.
func (e Effect) MarshalText() ([]byte, error) {
	switch e {
	case Go:
		return []byte("go"), nil
	case Do:
		return []byte("do"), nil
	}
	return nil, fmt.Errorf("deck: no effect %d", int(e))
}

// UnmarshalText reads go or do.
func (e *Effect) UnmarshalText(b []byte) error {
	switch string(b) {
	case "go":
		*e = Go
	case "do":
		*e = Do
	default:
		return fmt.Errorf("deck: %q is not an effect (go or do)", b)
	}
	return nil
}

// MarshalJSON writes a key with its hold length as holdMs, in milliseconds.
func (k Key) MarshalJSON() ([]byte, error) {
	type plain Key
	return json.Marshal(struct {
		plain
		HoldMs int64 `json:"holdMs,omitempty"`
	}{plain(k), k.HoldFor.Milliseconds()})
}

// UnmarshalJSON reads a key with its hold length as holdMs, in milliseconds.
func (k *Key) UnmarshalJSON(b []byte) error {
	type plain Key
	var w struct {
		plain
		HoldMs int64 `json:"holdMs"`
	}
	if err := json.Unmarshal(b, &w); err != nil {
		return err
	}
	if w.HoldMs < 0 || w.HoldMs > maxHold.Milliseconds() {
		return fmt.Errorf("deck: holdMs %d is not between 0 and %d", w.HoldMs, maxHold.Milliseconds())
	}
	*k = Key(w.plain)
	k.HoldFor = time.Duration(w.HoldMs) * time.Millisecond
	return nil
}
