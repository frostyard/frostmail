package vcardx

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/frostyard/frostmail/internal/contentline"
)

type listValue struct {
	label   string
	value   string
	address Address
}

type listField struct {
	name   string
	values []listValue
}

type listPatcher struct {
	card      *contentline.Component
	labels    map[string]string
	v4        bool
	eol       string
	nextGroup int
	edits     []contentline.Edit
	removed   map[int]bool
}

// listEdits returns the edits that make card's EMAIL, TEL, ADR and URL
// lines say f's lists, in a source whose lines end in eol; v4 is a vCard
// 4.0. It returns no edits when f sets no list.
func listEdits(src []byte, card *contentline.Component, f Fields, v4 bool, eol string) ([]contentline.Edit, error) {
	p := listPatcher{
		card: card, labels: groupLabels(card.Props), v4: v4, eol: eol,
		nextGroup: nextListGroup(card), removed: make(map[int]bool),
	}
	for _, field := range patchLists(f) {
		p.patchList(field, patchEndStart(src, card.End))
	}
	p.removeUnusedGroupLabels()
	// Insertions must precede replacements/removals at the same offset.
	slices.SortStableFunc(p.edits, func(a, b contentline.Edit) int {
		if order := cmp.Compare(a.Start, b.Start); order != 0 {
			return order
		}
		return cmp.Compare(a.End, b.End)
	})
	return p.edits, nil
}

func patchLists(f Fields) []listField {
	var fields []listField
	for _, list := range []struct {
		name   string
		values *[]Labeled
	}{{"EMAIL", f.Emails}, {"TEL", f.Phones}} {
		if list.values != nil {
			fields = append(fields, labeledList(list.name, *list.values))
		}
	}
	if f.Addresses != nil {
		field := listField{name: "ADR"}
		for _, address := range *f.Addresses {
			field.values = append(field.values, listValue{label: address.Label, address: address})
		}
		fields = append(fields, field)
	}
	if f.URLs != nil {
		fields = append(fields, labeledList("URL", *f.URLs))
	}
	return fields
}

func labeledList(name string, values []Labeled) listField {
	field := listField{name: name}
	for _, value := range values {
		field.values = append(field.values, listValue{label: value.Label, value: value.Value})
	}
	return field
}

func nextListGroup(card *contentline.Component) int {
	next := 1
	for _, prop := range card.Props {
		group := strings.ToLower(prop.Group)
		if suffix, ok := strings.CutPrefix(group, "item"); ok {
			if number, err := strconv.Atoi(suffix); err == nil && number >= next {
				next = number + 1
			}
		}
	}
	return next
}

func (p *listPatcher) patchList(field listField, at int) {
	old := p.card.PropsNamed(field.name)
	if len(field.values) >= len(old) {
		p.patchListByPosition(old, field, at)
		return
	}
	rows, count := p.listRows(old, field)
	// Duplicate EMAIL lines do not count as separate rows in the editor.
	if len(field.values) >= count {
		p.patchListByPosition(old, field, at)
		return
	}
	matched := matchList(rows, field.values, field.name)
	// Rewriting lines in place cannot apply a reorder. Keep the original
	// positional behavior if the matches would leave rows out of order.
	last := -1
	for _, index := range matched {
		if index < 0 {
			continue
		}
		if index < last {
			p.patchListByPosition(old, field, at)
			return
		}
		last = index
	}
	for i, oldIndex := range matched {
		if oldIndex >= 0 {
			p.rewrite(old[oldIndex], field.values[i])
		}
	}
	for i, prop := range old {
		if !slices.Contains(matched, i) {
			p.remove(prop)
		}
	}

	for i := 0; i < len(field.values); {
		if matched[i] >= 0 {
			i++
			continue
		}
		start := i
		for i < len(field.values) && matched[i] < 0 {
			i++
		}
		insert := at
		if i < len(matched) {
			insert = old[matched[i]].Start
		} else if start > 0 {
			insert = p.afterListProp(old[matched[start-1]])
		}
		p.insertList(field.name, field.values[start:i], insert)
	}
}

// patchListByPosition keeps the original update path for edits and adds.
func (p *listPatcher) patchListByPosition(old []contentline.Prop, field listField, at int) {
	for i, prop := range old {
		if i < len(field.values) {
			p.rewrite(prop, field.values[i])
		} else {
			p.remove(prop)
			p.removeGroup(prop.Group, false)
		}
	}
	if len(field.values) <= len(old) {
		return
	}
	if len(old) > 0 {
		at = p.afterListProp(old[len(old)-1])
	}
	p.insertList(field.name, field.values[len(old):], at)
}

func (p *listPatcher) insertList(name string, values []listValue, at int) {
	var added strings.Builder
	for _, value := range values {
		added.WriteString(p.newLine(name, value))
	}
	p.edits = append(p.edits, contentline.Edit{Start: at, End: at, Text: added.String()})
}

type listRow struct {
	index int // index of the source property, before coalescing emails
	value listValue
}

func emailListKey(value string) string { return strings.ToLower(strings.TrimSpace(value)) }

func (p *listPatcher) listRows(old []contentline.Prop, field listField) ([]listRow, int) {
	var rows []listRow
	// Mirror people.uniqueEmails for keys the request doesn't explicitly
	// repeat: keep the first line, borrowing a later label only if needed.
	counts, first := map[string]int{}, map[string]int{}
	if field.name == "EMAIL" {
		for _, value := range field.values {
			counts[emailListKey(value.value)]++
		}
	}
	for i, prop := range old {
		var value listValue
		if field.name == "ADR" {
			value.address = readAddress(prop, p.labels)
			value.label = value.address.Label
		} else {
			read := readLabeled(prop, p.labels, listPrefix(prop.Name))
			value = listValue{label: read.Label, value: read.Value}
		}
		if field.name == "EMAIL" {
			key := emailListKey(value.value)
			if j, ok := first[key]; ok && counts[key] < 2 {
				if rows[j].value.label == "" {
					rows[j].value.label = value.label
				}
				continue
			}
			first[key] = len(rows)
		}
		rows = append(rows, listRow{index: i, value: value})
	}
	if field.name == "EMAIL" {
		return rows, len(first)
	}
	return rows, len(rows)
}

func sameListValue(name string, a, b listValue) bool {
	switch name {
	case "ADR":
		a.address.Label, b.address.Label = "", ""
		return a.address == b.address
	case "EMAIL":
		return emailListKey(a.value) == emailListKey(b.value)
	default:
		return a.value == b.value
	}
}

// Match in separate passes so a label or position cannot outbid an exact
// value. Without row IDs, equal labels and positions are only guesses. Don't
// use either across an exact match: a removal on one side and an addition
// on the other are not an in-place edit.
func matchList(old []listRow, values []listValue, name string) []int {
	matches := make([]int, len(values))
	for i := range matches {
		matches[i] = -1
	}
	used := make([]bool, len(old))
	pick := func(i, start, end int, equal func(listValue, listValue) bool) {
		for j := start; j < end; j++ {
			if !used[j] && equal(old[j].value, values[i]) {
				matches[i], used[j] = j, true
				return
			}
		}
	}
	for _, withLabel := range []bool{true, false} {
		for i := range values {
			if matches[i] < 0 {
				pick(i, 0, len(old), func(a, b listValue) bool {
					return sameListValue(name, a, b) && (!withLabel || a.label == b.label)
				})
			}
		}
	}
	for _, withLabel := range []bool{true, false} {
		start := 0
		for i := 0; i < len(matches); {
			if matches[i] >= 0 {
				start = max(start, matches[i]+1)
				i++
				continue
			}
			j := i
			for j < len(matches) && matches[j] < 0 {
				j++
			}
			end := len(old)
			if j < len(matches) {
				end = matches[j]
			}
			for ; i < j; i++ {
				pick(i, start, end, func(a, b listValue) bool {
					return !withLabel || (a.label != "" && a.label == b.label)
				})
			}
		}
	}
	for i, j := range matches {
		if j >= 0 {
			matches[i] = old[j].index
		}
	}
	return matches
}

// Shared groups can label more than one row, even across property names.
// Remove their X-AB lines only after the last owner has been deleted.
func (p *listPatcher) removeUnusedGroupLabels() {
	removed, kept := map[string]bool{}, map[string]bool{}
	for _, prop := range p.card.Props {
		if prop.Group == "" || strings.HasPrefix(prop.Name, "X-AB") {
			continue
		}
		group := strings.ToLower(prop.Group)
		if p.removed[prop.Start] {
			removed[group] = true
		} else {
			kept[group] = true
		}
	}
	for _, prop := range p.card.Props {
		group := strings.ToLower(prop.Group)
		if removed[group] && !kept[group] && strings.HasPrefix(prop.Name, "X-AB") {
			p.remove(prop)
		}
	}
}

func (p *listPatcher) afterListProp(prop contentline.Prop) int {
	at := prop.End
	for _, other := range p.card.Props {
		if prop.Group != "" && strings.EqualFold(other.Group, prop.Group) && strings.HasPrefix(other.Name, "X-AB") {
			at = max(at, other.End)
		}
	}
	return at
}

func (p *listPatcher) rewrite(old contentline.Prop, value listValue) {
	prop := old
	prop.Value = listPropertyValue(old, value, p.v4)
	if propertyLabel(old, p.labels) != value.label {
		prop.Params = withoutListLabels(prop.Params)
		label := p.labelLine(&prop, value.label)
		if label != "" {
			p.edits = append(p.edits, contentline.Edit{Start: old.End, End: old.End, Text: label})
		}
		p.removeGroup(old.Group, true)
	}
	sameParams := slices.EqualFunc(old.Params, prop.Params, func(a, b contentline.Param) bool {
		return a.Name == b.Name && slices.Equal(a.Values, b.Values)
	})
	if old.Group != prop.Group || old.Value != prop.Value || !sameParams {
		p.edits = append(p.edits, contentline.Edit{Start: old.Start, End: old.End, Text: prop.Encode(p.eol)})
	}
}

func (p *listPatcher) remove(prop contentline.Prop) {
	if !p.removed[prop.Start] {
		p.removed[prop.Start] = true
		p.edits = append(p.edits, contentline.Edit{Start: prop.Start, End: prop.End})
	}
}

func (p *listPatcher) removeGroup(group string, labelsOnly bool) {
	if group == "" {
		return
	}
	for _, prop := range p.card.Props {
		if labelsOnly && prop.Name != "X-ABLABEL" {
			continue
		}
		if strings.EqualFold(prop.Group, group) && strings.HasPrefix(prop.Name, "X-AB") {
			p.remove(prop)
		}
	}
}

func listPrefix(name string) string {
	switch name {
	case "EMAIL":
		return "mailto:"
	case "TEL":
		return "tel:"
	default:
		return ""
	}
}

func listPropertyValue(prop contentline.Prop, value listValue, v4 bool) string {
	if prop.Name == "ADR" {
		return listAddressValue(prop, value.address)
	}
	prefix := listPrefix(prop.Name)
	if readLabeled(prop, nil, prefix).Value == value.value {
		return prop.Value
	}
	text := strings.NewReplacer("\r", "", "\n", "").Replace(value.value)
	old := strings.TrimSpace(prop.Text())
	if v4 && prefix != "" && len(old) >= len(prefix) && strings.EqualFold(old[:len(prefix)], prefix) {
		text = old[:len(prefix)] + text
	}
	return text
}

func listAddressValue(prop contentline.Prop, address Address) string {
	old := readAddress(prop, nil)
	old.Label, address.Label = "", ""
	if old == address {
		return prop.Value
	}
	fields := [7]string{"", "", address.Street, address.Locality, address.Region, address.Postcode, address.Country}
	if old.Street == address.Street {
		copy(fields[:3], prop.Fields())
	}
	return contentline.JoinFields(fields[:]...)
}

func withoutListLabels(params []contentline.Param) []contentline.Param {
	var kept []contentline.Param
	for _, param := range params {
		if param.Name != "TYPE" {
			kept = append(kept, param)
			continue
		}
		var values []string
		for _, value := range (contentline.Prop{Params: []contentline.Param{param}}).ParamValues("TYPE") {
			switch strings.ToLower(value) {
			case "home", "work", "other", "cell", "mobile", "iphone", "fax", "pager", "main":
			default:
				values = append(values, value)
			}
		}
		if len(values) > 0 {
			param.Values = []string{strings.Join(values, ",")}
			kept = append(kept, param)
		}
	}
	return kept
}

func listLabelType(name, label string) string {
	switch label {
	case "home", "work", "other":
		return strings.ToUpper(label)
	}
	if name == "TEL" {
		switch label {
		case "mobile":
			return "CELL"
		case "main", "fax", "pager":
			return strings.ToUpper(label)
		}
	}
	return ""
}

func (p *listPatcher) labelLine(prop *contentline.Prop, label string) string {
	if label == "" {
		return ""
	}
	if kind := listLabelType(prop.Name, label); kind != "" {
		if p.v4 {
			kind = strings.ToLower(kind)
		}
		prop.Params = append(prop.Params, contentline.Param{Name: "TYPE", Values: []string{kind}})
		return ""
	}
	if prop.Group == "" {
		prop.Group = "item" + strconv.Itoa(p.nextGroup)
		p.nextGroup++
	}
	if label == "homepage" {
		label = "_$!<HomePage>!$_"
	}
	return (contentline.Prop{Group: prop.Group, Name: "X-ABLabel", Value: contentline.EscapeText(label)}).Encode(p.eol)
}

func (p *listPatcher) newLine(name string, value listValue) string {
	prop := contentline.Prop{Name: name}
	prop.Value = listPropertyValue(prop, value, false)
	if name == "ADR" {
		a := value.address
		prop.Value = contentline.JoinFields("", "", a.Street, a.Locality, a.Region, a.Postcode, a.Country)
	}
	if name == "EMAIL" && !p.v4 {
		prop.Params = []contentline.Param{{Name: "TYPE", Values: []string{"INTERNET"}}}
	}
	label := p.labelLine(&prop, value.label)
	return prop.Encode(p.eol) + label
}

// NewCard writes the vCard 3.0 people.create stores: a new contact with
// f's fields. It refuses what Patch refuses.
func NewCard(uid string, f Fields, now time.Time) ([]byte, error) {
	props, err := patchProperties(&contentline.Component{}, f, false)
	if err != nil {
		return nil, err
	}
	var out strings.Builder
	for _, prop := range newCardHeader(uid, f) {
		out.WriteString(prop.Encode("\r\n"))
	}
	for _, prop := range props {
		if prop.Value != "" && (prop.Name == "NICKNAME" || prop.Name == "ORG" || prop.Name == "TITLE") {
			out.WriteString(prop.Encode("\r\n"))
		}
	}
	p := listPatcher{eol: "\r\n", nextGroup: 1}
	for _, field := range patchLists(f) {
		for _, value := range field.values {
			out.WriteString(p.newLine(field.name, value))
		}
	}
	for _, prop := range props {
		if prop.Value != "" && (prop.Name == "BDAY" || prop.Name == "NOTE" || prop.Name == "PHOTO") {
			out.WriteString(prop.Encode("\r\n"))
		}
	}
	out.WriteString((contentline.Prop{Name: "REV", Value: now.UTC().Format("2006-01-02T15:04:05Z")}).Encode("\r\n"))
	out.WriteString((contentline.Prop{Name: "END", Value: "VCARD"}).Encode("\r\n"))
	return []byte(out.String()), nil
}

func newCardHeader(uid string, f Fields) []contentline.Prop {
	var given, family, org string
	if f.GivenName != nil {
		given = *f.GivenName
	}
	if f.FamilyName != nil {
		family = *f.FamilyName
	}
	if f.Organization != nil {
		org = *f.Organization
	}
	name := patchDerivedName(given, family, org)
	if name == "" && f.Emails != nil && len(*f.Emails) > 0 {
		name = (*f.Emails)[0].Value
	}
	return []contentline.Prop{
		{Name: "BEGIN", Value: "VCARD"},
		{Name: "VERSION", Value: "3.0"},
		{Name: "PRODID", Value: "-//Frostyard//Frostmail//EN"},
		{Name: "UID", Value: contentline.EscapeText(uid)},
		{Name: "FN", Value: contentline.EscapeText(name)},
		{Name: "N", Value: contentline.JoinFields(family, given, "", "", "")},
	}
}
