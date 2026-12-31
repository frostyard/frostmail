package vcardx

import (
	"fmt"
	"strings"
	"testing"
)

func listMetadataFields(name string, values []int) Fields {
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
					got := patched(t, src, listMetadataFields(name, keep))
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

func TestPatchListExactValueOutranksLabel(t *testing.T) {
	src := cardLines("BEGIN:VCARD", "VERSION:3.0", "FN:Ann",
		"item1.EMAIL;TYPE=HOME;TYPE=PREF;X-ROW=removed:old@example.test",
		"item2.EMAIL;TYPE=WORK;PREF=2;X-ROW=kept:new@example.test",
		"END:VCARD")
	values := []Labeled{{Label: "home", Value: "new@example.test"}}
	want := cardLines("BEGIN:VCARD", "VERSION:3.0", "FN:Ann",
		"item2.EMAIL;PREF=2;X-ROW=kept;TYPE=HOME:new@example.test", "END:VCARD")
	expect(t, patched(t, src, Fields{Emails: &values}), want)
}

func TestPatchListCoalescedEmailKeepsFirstRow(t *testing.T) {
	src := cardLines("BEGIN:VCARD", "VERSION:3.0", "FN:Ann",
		"EMAIL;TYPE=INTERNET;TYPE=PREF:ann@example.test",
		"EMAIL;TYPE=HOME:ANN@example.test",
		"EMAIL;TYPE=WORK:work@example.test",
		"END:VCARD")
	values := []Labeled{{Label: "home", Value: "ANN@example.test"}}
	want := cardLines("BEGIN:VCARD", "VERSION:3.0", "FN:Ann",
		"EMAIL;TYPE=INTERNET;TYPE=PREF;TYPE=HOME:ANN@example.test", "END:VCARD")
	expect(t, patched(t, src, Fields{Emails: &values}), want)
}

func TestPatchListChangedValueAndLabelKeepsMetadata(t *testing.T) {
	for _, test := range []struct {
		name string
		src  string
		f    Fields
		want string
	}{
		{
			name: "phone",
			src: cardLines("BEGIN:VCARD", "VERSION:3.0", "FN:Ann",
				"item1.TEL;TYPE=PREF;X-ROW=one:+1", "item1.X-ABLabel:Cabin", "END:VCARD"),
			f: Fields{Phones: &[]Labeled{{Label: "Boat", Value: "+2"}, {Label: "work", Value: "+3"}}},
			want: cardLines("BEGIN:VCARD", "VERSION:3.0", "FN:Ann",
				"item1.TEL;TYPE=PREF;X-ROW=one:+2", "item1.X-ABLabel:Boat", "TEL;TYPE=WORK:+3", "END:VCARD"),
		},
		{
			name: "url",
			src: cardLines("BEGIN:VCARD", "VERSION:3.0", "FN:Ann",
				"item1.URL;X-ROW=one:https://old.example", "item1.X-ABLabel:_$!<HomePage>!$_", "END:VCARD"),
			f: Fields{URLs: &[]Labeled{{Label: "custom", Value: "https://new.example"}}},
			want: cardLines("BEGIN:VCARD", "VERSION:3.0", "FN:Ann",
				"item1.URL;X-ROW=one:https://new.example", "item1.X-ABLabel:custom", "END:VCARD"),
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			expect(t, patched(t, test.src, test.f), test.want)
		})
	}
}

func TestPatchListRemovalKeepsLaterChangedRowMetadata(t *testing.T) {
	src := cardLines("BEGIN:VCARD", "VERSION:3.0", "FN:Ann",
		"item1.TEL;TYPE=PREF;X-ROW=remove:+1", "item1.X-ABLabel:First",
		"TEL;TYPE=MAIN:+100",
		"item2.TEL;TYPE=WORK;PREF=2;X-ROW=keep:+2", "item2.X-ABLabel:Cabin",
		"item3.TEL;TYPE=HOME;X-ROW=anchor:+3", "END:VCARD")
	values := []Labeled{{Label: "main", Value: "+100"}, {Label: "Boat", Value: "+20"}, {Label: "home", Value: "+3"}}
	want := cardLines("BEGIN:VCARD", "VERSION:3.0", "FN:Ann",
		"TEL;TYPE=MAIN:+100",
		"item2.TEL;PREF=2;X-ROW=keep:+20", "item2.X-ABLabel:Boat",
		"item3.TEL;TYPE=HOME;X-ROW=anchor:+3", "END:VCARD")
	expect(t, patched(t, src, Fields{Phones: &values}), want)
}

func TestPatchListDuplicateValuesUseTheirOwnRows(t *testing.T) {
	for _, version := range []string{"3.0", "4.0"} {
		t.Run("v"+version, func(t *testing.T) {
			value1, value2 := "+100", "+100"
			if version == "4.0" {
				value1, value2 = "tel:"+value1, "tel:"+value2
			}
			src := cardLines("BEGIN:VCARD", "VERSION:"+version, "FN:Ann",
				"item1.TEL;TYPE=pref;X-ROW=first:"+value1, "item1.X-ABLabel:First",
				"item2.TEL;TYPE=work;PREF=1;X-ROW=second:"+value2, "item2.X-ABLabel:Second",
				"END:VCARD")
			unchanged := []Labeled{{Label: "First", Value: "+100"}, {Label: "Second", Value: "+100"}}
			if got := patched(t, src, Fields{Phones: &unchanged}); got != src {
				t.Errorf("an unchanged duplicate list produced edits:\n%s", got)
			}
			removedFirst := []Labeled{{Label: "Second", Value: "+100"}}
			want := cardLines("BEGIN:VCARD", "VERSION:"+version, "FN:Ann",
				"item2.TEL;TYPE=work;PREF=1;X-ROW=second:"+value2, "item2.X-ABLabel:Second", "END:VCARD")
			expect(t, patched(t, src, Fields{Phones: &removedFirst}), want)
		})
	}
}

func TestPatchListCorrectsOneOfTwoEqualAddresses(t *testing.T) {
	src := cardLines("BEGIN:VCARD", "VERSION:4.0", "FN:Ann",
		"item1.ADR;PREF=1;X-ROW=one:;;Old St;Town;;;", "item2.ADR;TYPE=home:;;Old St;Town;;;", "END:VCARD")
	values := []Address{{Street: "New St", Locality: "Town"}, {Label: "home", Street: "Old St", Locality: "Town"}}
	expect(t, patched(t, src, Fields{Addresses: &values}), strings.Replace(src, "one:;;Old St", "one:;;New St", 1))

	// If both rows can't be identified by value or label, use position as
	// main did. The request can't distinguish this from editing the other row.
	values = []Address{{Label: "Cabin", Street: "New St", Locality: "Town"}}
	want := cardLines("BEGIN:VCARD", "VERSION:4.0", "FN:Ann",
		"item1.ADR;PREF=1;X-ROW=one:;;New St;Town;;;", "item1.X-ABLabel:Cabin", "END:VCARD")
	expect(t, patched(t, src, Fields{Addresses: &values}), want)
}

func TestPatchListRemovalAndInsertionDoNotSharePreference(t *testing.T) {
	src := cardLines("BEGIN:VCARD", "VERSION:3.0", "FN:Ann",
		"TEL;TYPE=HOME,PREF:+1", "TEL;TYPE=WORK;X-ROW=kept:+2", "END:VCARD")
	values := []Labeled{{Label: "home", Value: "+2"}, {Label: "work", Value: "+3"}}
	want := cardLines("BEGIN:VCARD", "VERSION:3.0", "FN:Ann",
		"TEL;X-ROW=kept;TYPE=HOME:+2", "TEL;TYPE=WORK:+3", "END:VCARD")
	expect(t, patched(t, src, Fields{Phones: &values}), want)
}

func TestPatchListRemovalKeepsSharedGroup(t *testing.T) {
	src := cardLines("BEGIN:VCARD", "VERSION:3.0", "FN:Ann",
		"item1.TEL:+1", "item1.URL:https://example.test/", "item1.X-ABLabel:Studio", "END:VCARD")
	expect(t, patched(t, src, Fields{Phones: &[]Labeled{}}), strings.Replace(src, "item1.TEL:+1\r\n", "", 1))
}

func TestPatchUnchangedCoalescedEmailList(t *testing.T) {
	src := cardLines("BEGIN:VCARD", "VERSION:4.0", "FN:Ann", "REV:20200101T000000Z",
		"item1.EMAIL;PREF=1;X-ROW=first:Ann@example.test", "item2.EMAIL;TYPE=home:ann@example.test", "END:VCARD")
	values := []Labeled{{Label: "home", Value: "Ann@example.test"}}
	expect(t, patched(t, src, Fields{Emails: &values}), src)
}
