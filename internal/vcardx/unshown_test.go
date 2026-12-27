package vcardx

import (
	"maps"
	"slices"
	"testing"
)

// Unshown names the properties that say more than Card's fields do.
func TestUnshown(t *testing.T) {
	const photo = "PHOTO;ENCODING=b;TYPE=JPEG:b25l\r\n"
	for _, tt := range []struct {
		name, lines string
		want        []string
	}{
		{"nothing", "N:Smith;Ann;;;\r\nORG:Contoso;Sales\r\nNOTE:One\r\nBDAY:1970-01-02\r\n" + photo +
			"ADR:;;1 Main St;;;;\r\nADR:;;2 Main St;;;;\r\nEMAIL:a@x.test\r\nEMAIL:b@x.test\r\nTEL:1\r\nTEL:1\r\n", nil},
		{"empty entries", "BDAY:\r\nPHOTO:\r\nNOTE:\r\n", nil},
		{"repeated", "NOTE:One\r\nNOTE:Two\r\nTITLE:One\r\nTITLE:Two\r\n" + photo + photo, []string{"NOTE", "PHOTO", "TITLE"}},
		{"unreadable", "BDAY;VALUE=text:circa 1800\r\nPHOTO;ENCODING=b:!\r\n", []string{"BDAY", "PHOTO"}},
		{"one address twice", "EMAIL:a@x.test\r\nEMAIL;TYPE=HOME:A@x.test\r\n", []string{"EMAIL"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, err := Parse([]byte("BEGIN:VCARD\r\nVERSION:3.0\r\n" + tt.lines + "END:VCARD\r\n"))
			if err != nil {
				t.Fatal(err)
			}
			if got := slices.Sorted(maps.Keys(c.Unshown)); !slices.Equal(got, tt.want) {
				t.Errorf("Unshown = %v, want %v", got, tt.want)
			}
		})
	}
}
