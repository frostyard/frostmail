package vcardx

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"

	"github.com/frostyard/frostmail/internal/contentline"
)

// readUnshown fills Unshown: for each property that Patch replaces, a digest
// of what Card does not tell of it. Most cards have nothing of the kind.
func (c *Card) readUnshown(component *contentline.Component) {
	for _, name := range []string{"N", "NICKNAME", "ORG", "TITLE", "BDAY", "NOTE", "PHOTO", "EMAIL"} {
		props := component.PropsNamed(name)
		var hidden []string
		switch name {
		case "EMAIL":
			// An address given twice is one address with two lines.
			seen := map[string]bool{}
			for _, e := range c.Emails {
				seen[strings.ToLower(strings.TrimSpace(e.Value))] = true
			}
			if len(seen) < len(props) {
				hidden = encodeProps(props)
			}
		default:
			unread := name == "BDAY" && c.Birthday == "" ||
				name == "PHOTO" && c.Photo.URI == "" && len(c.Photo.Data) == 0
			if len(props) > 1 || unread && len(props) == 1 && strings.TrimSpace(props[0].Value) != "" {
				hidden = encodeProps(props)
			}
		}
		if len(hidden) == 0 {
			continue
		}
		if c.Unshown == nil {
			c.Unshown = map[string]string{}
		}
		sum := sha256.Sum256([]byte(strings.Join(hidden, "\n")))
		c.Unshown[name] = hex.EncodeToString(sum[:8])
	}
}

func encodeProps(props []contentline.Prop) []string {
	out := make([]string, 0, len(props))
	for _, p := range props {
		out = append(out, p.Encode("\n"))
	}
	return out
}
