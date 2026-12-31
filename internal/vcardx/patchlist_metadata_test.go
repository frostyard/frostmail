package vcardx

import (
	"fmt"
	"strings"
	"testing"
)

func listMetadataFields(name, version string, values []int) Fields {
	labels := []string{"Alpha", "Beta", "Gamma"}
	switch name {
	case "ADR":
		out := make([]Address, 0, len(values))
		for _, i := range values {
			out = append(out, Address{Label: labels[i], Street: fmt.Sprintf("Street %c", 'A'+i), Locality: "Town", Country: "Example"})
		}
		return Fields{Addresses: &out}
	default:
		out := make([]Labeled, 0, len(values))
		for _, i := range values {
			value := fmt.Sprintf("value%d", i+1)
			switch name {
			case "TEL":
				value = fmt.Sprintf("+44 20 0000 000%d", i+1)
			case "EMAIL":
				value = fmt.Sprintf("person%d@example.test", i+1)
			case "URL":
				value = fmt.Sprintf("https://example.test/%d", i+1)
			}
			out = append(out, Labeled{Label: labels[i], Value: value})
		}
		switch name {
		case "TEL":
			return Fields{Phones: &out}
		case "EMAIL":
			return Fields{Emails: &out}
		case "URL":
			return Fields{URLs: &out}
		}
	}
	return Fields{}
}

func listMetadataCard(name, version string) string {
	rows := []string{"BEGIN:VCARD", "VERSION:" + version, "FN:Ann"}
	for i := 0; i < 3; i++ {
		line := ""
		label := []string{"Alpha", "Beta", "Gamma"}[i]
		params := []string{"TYPE=pref;X-ROW=one", "TYPE=work;PREF=1;X-ROW=two", "X-ROW=three;X-UNKNOWN-PARAM=" + fmt.Sprint(i+1)}[i]
		switch name {
		case "TEL":
			value := fmt.Sprintf("+44 20 0000 000%d", i+1)
			if version == "4.0" {
				value = "tel:" + value
			}
			line = fmt.Sprintf("item%d.%s;%s:%s", i+1, name, params, value)
		case "EMAIL":
			value := fmt.Sprintf("person%d@example.test", i+1)
			if version == "4.0" {
				value = "mailto:" + value
			}
			line = fmt.Sprintf("item%d.%s;%s:%s", i+1, name, params, value)
		case "ADR":
			value := fmt.Sprintf(";;Street %c;Town;;;Example", 'A'+i)
			line = fmt.Sprintf("item%d.%s;%s:%s", i+1, name, params, value)
		case "URL":
			line = fmt.Sprintf("item%d.%s;%s:https://example.test/%d", i+1, name, params, i+1)
		}
		rows = append(rows, line, fmt.Sprintf("item%d.X-ABLabel:%s", i+1, label))
	}
	return cardLines(append(rows, "X-UNKNOWN:keep me", "END:VCARD")...)
}

func withoutListRow(src, name string, index int) string {
	group := fmt.Sprintf("item%d.", index+1)
	var kept []string
	for _, line := range strings.Split(strings.TrimSuffix(src, "\r\n"), "\r\n") {
		if strings.HasPrefix(line, group) && (strings.Contains(line, "."+name+";") || strings.Contains(line, ".X-ABLabel:")) {
			continue
		}
		kept = append(kept, line)
	}
	return cardLines(kept...)
}

func TestPatchListRemovalKeepsEverySurvivingRowsMetadata(t *testing.T) {
	for _, version := range []string{"3.0", "4.0"} {
		for _, name := range []string{"TEL", "EMAIL", "ADR", "URL"} {
			for _, removed := range []int{0, 1, 2} {
				t.Run(fmt.Sprintf("v%s/%s/remove-%d", version, name, removed+1), func(t *testing.T) {
					src := listMetadataCard(name, version)
					keep := []int{}
					for i := 0; i < 3; i++ {
						if i != removed {
							keep = append(keep, i)
						}
					}
					got := patched(t, src, listMetadataFields(name, version, keep))
					expect(t, got, withoutListRow(src, name, removed))
				})
			}
		}
	}
}

func TestPatchListRemovalAndEditKeepsTheEditedRowMetadata(t *testing.T) {
	for _, version := range []string{"3.0", "4.0"} {
		t.Run("v"+version, func(t *testing.T) {
			src := listMetadataCard("EMAIL", version)
			values := []Labeled{{Label: "Beta", Value: "changed@example.test"}, {Label: "Gamma", Value: "person3@example.test"}}
			got := patched(t, src, Fields{Emails: &values})
			wantValue := "changed@example.test"
			if version == "4.0" {
				wantValue = "mailto:" + wantValue
			}
			want := withoutListRow(src, "EMAIL", 0)
			oldValue := "person2@example.test"
			if version == "4.0" {
				oldValue = "mailto:" + oldValue
			}
			want = strings.Replace(want, ":"+oldValue+"\r\n", ":"+wantValue+"\r\n", 1)
			expect(t, got, want)
		})
	}
}

func TestPatchUnchangedListDoesNotRewriteRevision(t *testing.T) {
	for _, version := range []string{"3.0", "4.0"} {
		t.Run("v"+version, func(t *testing.T) {
			value := "same@example.test"
			if version == "4.0" {
				value = "mailto:" + value
			}
			rev := "2020-01-01T00:00:00Z"
			if version == "4.0" {
				rev = "20200101T000000Z"
			}
			src := cardLines("BEGIN:VCARD", "VERSION:"+version, "FN:Ann",
				"EMAIL;TYPE=pref;X-ROW=one:"+value, "REV:"+rev, "END:VCARD")
			values := []Labeled{{Label: "", Value: "same@example.test"}}
			if got := patched(t, src, Fields{Emails: &values}); got != src {
				t.Errorf("an unchanged list rewrote the card:\n%s", got)
			}
		})
	}
}

func TestPatchListDuplicateValuesUseTheirOwnRows(t *testing.T) {
	for _, version := range []string{"3.0", "4.0"} {
		t.Run("v"+version, func(t *testing.T) {
			value1, value2 := "same@example.test", "same@example.test"
			if version == "4.0" {
				value1, value2 = "mailto:"+value1, "mailto:"+value2
			}
			src := cardLines("BEGIN:VCARD", "VERSION:"+version, "FN:Ann",
				"item1.EMAIL;TYPE=pref;X-ROW=first:"+value1, "item1.X-ABLabel:First",
				"item2.EMAIL;TYPE=work;PREF=1;X-ROW=second:"+value2, "item2.X-ABLabel:Second",
				"END:VCARD")
			unchanged := []Labeled{{Label: "First", Value: "same@example.test"}, {Label: "Second", Value: "same@example.test"}}
			if got := patched(t, src, Fields{Emails: &unchanged}); got != src {
				t.Errorf("an unchanged duplicate list produced edits:\n%s", got)
			}
			removedFirst := []Labeled{{Label: "Second", Value: "same@example.test"}}
			want := cardLines("BEGIN:VCARD", "VERSION:"+version, "FN:Ann",
				"item2.EMAIL;TYPE=work;PREF=1;X-ROW=second:"+value2, "item2.X-ABLabel:Second", "END:VCARD")
			expect(t, patched(t, src, Fields{Emails: &removedFirst}), want)
		})
	}
}
