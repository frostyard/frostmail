package main

import (
	"context"
	"reflect"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/frostyard/frostmail/api"
)

func TestMailtoDraft(t *testing.T) {
	for _, tc := range []struct {
		name, link    string
		to, cc, bcc   []api.Address
		subject, body *string
	}{
		{name: "one", link: "mailto:a@x.test", to: []api.Address{{Address: "a@x.test"}}},
		{
			name: "allowed fields, order and decoding",
			link: "MAILTO:a+tag@x.test,b@x.test?TO=c%2Btag%40x.test&to=a+tag@x.test&Cc=d@x.test%2Ce@x.test&bCc=f@x.test&" +
				"Subject=%E6%97%A5%E6%9C%AC%E8%AA%9E+%26%20caf%C3%A9&subject=ignored%20second&body=first%0D%0A%3Cimg%3E%20%2526&" +
				"attach=file:///tmp/private&from=somebody@x.test&%62cc=hidden@x.test&reply-to=other@x.test&x=%ZZ#ignored",
			to: []api.Address{{Address: "a+tag@x.test"}, {Address: "b@x.test"}, {Address: "c+tag@x.test"}},
			cc: []api.Address{{Address: "d@x.test"}, {Address: "e@x.test"}}, bcc: []api.Address{{Address: "f@x.test"}},
			subject: new("日本語+& café"), body: new("first\r\n<img> %26"),
		},
		{name: "query only", link: "mailto:?subject=Hi#not-the-subject", subject: new("Hi")},
		{name: "address instead of supplied name", link: "mailto:?bcc=Support%20%3Cthird@x.test%3E", bcc: []api.Address{{Address: "third@x.test"}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			want := &api.DraftCreateParams{Kind: api.DraftKindNew, To: tc.to, Cc: tc.cc, Bcc: tc.bcc, Subject: tc.subject, Body: tc.body}
			if got := mailtoDraft(tc.link); !reflect.DeepEqual(got, want) {
				t.Errorf("mailto draft = %#v, want %#v", got, want)
			}
		})
	}
}

func TestUnreadableMailtoHasNoDraft(t *testing.T) {
	for _, uri := range []string{
		"https://x.test/", "mailto://x.test/a@x.test", "mailto:", "mailto:?attach=file:///tmp/private",
		"mailto:bad-address", "mailto:a%ZZ@x.test", "mailto:a@x.test?subject=%FF", "mailto:a@x.test?body=bad escape",
		"mailto:a@x.test%0D%0A%2Cb@x.test", "mailto:a@x.test?cc=b@x.test%0D%0ABcc:c@x.test",
		"mailto:a@x.test?subject=Hi%0D%0ABcc:c@x.test", "mailto:a@x.test?subject=One&subject=Two%0D%0A",
		"mailto:a@x.test?bcc=%00c@x.test", "mailto:a@x.test?body=%00", "mailto:a@x.test?subject=%E2%80%A8",
	} {
		t.Run(uri, func(t *testing.T) {
			if got := mailtoDraft(uri); got != nil {
				t.Errorf("unreadable link made a draft: %+v", got)
			}
		})
	}
}

type mailtoWindow struct {
	application.Window
	name  string
	event string
}

func (w *mailtoWindow) Name() string                         { return w.name }
func (w *mailtoWindow) UnMinimise()                          {}
func (w *mailtoWindow) Show() application.Window             { return w }
func (w *mailtoWindow) Focus()                               {}
func (w *mailtoWindow) EmitEvent(name string, _ ...any) bool { w.event = name; return false }

func TestMailtoFirstAndSecondLaunch(t *testing.T) {
	h := newHost(func(string) string { return "" }, nil)
	s := &Shell{h: h}
	main := &mailtoWindow{name: mainWindow}
	h.open[mainWindow] = main
	ctx := context.WithValue(t.Context(), application.WindowKey, main)

	h.firstLaunch([]string{"mailto:first@x.test?attach=file:///tmp/private"})
	other := context.WithValue(t.Context(), application.WindowKey, &mailtoWindow{name: "compose-1"})
	if got := s.TakeMailto(other); got != nil {
		t.Fatalf("compose window got pending links: %v", got)
	}
	links := s.TakeMailto(ctx)
	if len(links) != 1 || !reflect.DeepEqual(links[0].To, []api.Address{{Address: "first@x.test"}}) {
		t.Fatalf("first launch gave %+v", links)
	}
	if got := s.TakeMailto(ctx); got != nil {
		t.Fatalf("first launch delivered again: %+v", got)
	}

	h.secondLaunch([]string{"frostmail-wails", "mailto:second@x.test?bcc=b@x.test"})
	if main.event != eventMailto {
		t.Errorf("second launch emitted %q", main.event)
	}
	h.secondLaunch([]string{"frostmail-wails", "mailto:third@x.test"})
	links = s.TakeMailto(ctx)
	if len(links) != 2 || !reflect.DeepEqual(links[0].To, []api.Address{{Address: "second@x.test"}}) ||
		!reflect.DeepEqual(links[0].Bcc, []api.Address{{Address: "b@x.test"}}) ||
		!reflect.DeepEqual(links[1].To, []api.Address{{Address: "third@x.test"}}) {
		t.Fatalf("later launches gave %+v", links)
	}
	main.event = ""
	h.secondLaunch([]string{"mailto:a@x.test?subject=%0A"})
	if got := s.TakeMailto(ctx); got != nil || main.event != "" {
		t.Fatalf("unreadable launch delivered a request: %+v, %q", got, main.event)
	}
}
