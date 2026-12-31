//go:build integration && linux

package main

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/frostyard/frostmail/api"
)

func TestReaderPrintKeepsTheWholeMessage(t *testing.T) {
	ready(t)
	const paragraphs = 45
	var body strings.Builder
	// A common line width on screen and paper isolates reflow from the font
	// change. Each paragraph has a marker to detect missing print content.
	body.WriteString(`<div style="width:440px">`)
	for i := 1; i <= paragraphs; i++ {
		fmt.Fprintf(&body, `<p id="p%d">Paragraph%02d %s</p>`, i, i, strings.Repeat("Some ordinary words ", 6))
	}
	body.WriteString(`</div>`)
	const subject = "HTML print fixture"
	const control = "Reading settings control"
	mail, ids := seedReader(t,
		readerFixture{subject, "text/html", body.String()},
		readerFixture{control, "text/html", `<p id="control">Reading settings control</p>`},
	)
	openReaderFixture(t, ids[0], subject)
	w, ok := live.host.window(mainWindow)
	if !ok {
		t.Fatal("no main window")
	}
	print := func(t *testing.T) string {
		t.Helper()
		path := filepath.Join(t.TempDir(), "mail.pdf")
		done, release, err := printLivePDF(w, path)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		waitFor(t, "WebKit to print to PDF", func() bool {
			finished, err := done()
			if err != nil {
				t.Fatal(err)
			}
			return finished
		})
		out, err := exec.CommandContext(t.Context(), "pdftotext", "-layout", path, "-").CombinedOutput()
		if err != nil {
			t.Fatalf("read WebKit's PDF: %v: %s", err, out)
		}
		text := string(out)
		var missing []string
		for i := 1; i <= paragraphs; i++ {
			marker := fmt.Sprintf("Paragraph%02d", i)
			if strings.Count(text, marker) != 1 {
				missing = append(missing, marker)
			}
		}
		if len(missing) != 0 {
			t.Errorf("the PDF does not contain exactly one of each paragraph: %v", missing)
		}
		if got := strings.Count(strings.Join(strings.Fields(text), " "), "Some ordinary words"); got != 6*paragraphs {
			t.Errorf("the PDF contains %d/%d phrases from the paragraph bodies", got, 6*paragraphs)
		}
		if !strings.Contains(text, subject) || strings.Contains(text, "All Inboxes") {
			t.Error("the PDF should contain the reader header but not the sidebar")
		}
		t.Logf("PDF: %d/%d paragraph markers present once, %d pages", paragraphs-len(missing), paragraphs, strings.Count(text, "\f"))
		return text
	}
	waitFor(t, "Default message content and height", func() bool {
		return ask(t, widthFrame+`return !!d?.getElementById('p45') && f.clientHeight>40;`) == "true"
	})
	defaultHeight, err := strconv.Atoi(ask(t, widthFrame+`return f.clientHeight;`))
	if err != nil {
		t.Fatal(err)
	}
	baseline := print(t)
	for _, tc := range []struct {
		name   string
		font   api.ReadingFont
		size   api.TextSize
		zoom   float64
		family string
	}{
		{"Serif", api.ReadingFontSerif, api.TextSizeDefault, 1, "Georgia"},
		{"Smaller", api.ReadingFontDefault, api.TextSizeSmaller, 0.9, "Inter Variable"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := mail.Settings().Set(t.Context(), &api.SettingsSetParams{ReadingFont: &tc.font, TextSize: &tc.size}); err != nil {
				t.Fatal(err)
			}
			typography := fmt.Sprintf(`Number(getComputedStyle(d.documentElement).zoom)===%g &&
				getComputedStyle(d.body).fontFamily.includes(%q)`, tc.zoom, tc.family)
			// Open the long mail at the chosen setting, not in the frame it
			// used at Default: that taller viewport can conceal the regression.
			openReaderFixture(t, ids[1], control)
			waitFor(t, "the control message with the chosen screen typography", func() bool {
				return ask(t, widthFrame+`return !!d?.getElementById('control') && `+typography) == "true"
			})
			openReaderFixture(t, ids[0], subject)
			checkScreen := widthFrame + fmt.Sprintf(`return !!d?.getElementById('p45') &&
				f.clientHeight>40 && f.clientHeight<%d && f.clientHeight>=d.documentElement.scrollHeight && `, defaultHeight) + typography
			waitFor(t, "the shorter frame with the chosen screen typography", func() bool {
				return ask(t, checkScreen) == "true"
			})
			if got := print(t); got != baseline {
				t.Error("the PDF's text layout differs from Default")
			}
			waitFor(t, "the shorter frame with the chosen screen typography after printing", func() bool {
				return ask(t, checkScreen) == "true"
			})
		})
	}
}

func TestPlainTextReadingFontOnScreen(t *testing.T) {
	ready(t)
	const subject = "Plain font fixture"
	mail, ids := seedReader(t, readerFixture{subject, "text/plain", "Plain font fixture body"})
	openReaderFixture(t, ids[0], subject)
	const body = `const body=document.querySelector('[data-print-area] .text-scale > .text-reader-body');`
	const family = body + `return getComputedStyle(body).fontFamily;`
	waitFor(t, "the plain text reader", func() bool {
		return ask(t, body+`return !!body?.textContent.includes('Plain font fixture body');`) == "true"
	})
	if got := ask(t, family); !strings.Contains(got, "Inter Variable") {
		t.Fatalf("Default font-family = %s; want the app's Inter stack", got)
	}
	for _, tc := range []struct {
		font   api.ReadingFont
		family string
	}{{api.ReadingFontSystem, `"system-ui, sans-serif"`}, {api.ReadingFontSerif, "Georgia"}} {
		if _, err := mail.Settings().Set(t.Context(), &api.SettingsSetParams{ReadingFont: &tc.font}); err != nil {
			t.Fatal(err)
		}
		waitFor(t, "the plain text reader to receive "+string(tc.font), func() bool {
			return ask(t, body+`return body.dataset.readingFont;`) == fmt.Sprintf("%q", tc.font)
		})
		if got := ask(t, family); !strings.Contains(got, tc.family) {
			t.Errorf("%s font-family = %s; want %s", tc.font, got, tc.family)
		}
	}
	fixed := true
	if _, err := mail.Settings().Set(t.Context(), &api.SettingsSetParams{PlainTextFixedWidth: &fixed}); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "the plain text reader to receive fixed width", func() bool {
		return ask(t, body+`return body.classList.contains('font-mono');`) == "true"
	})
	if got := ask(t, family); !strings.Contains(got, "monospace") || strings.Contains(got, "Georgia") {
		t.Errorf("fixed-width font-family = %s; want monospace, not Serif", got)
	}
}

func openReaderFixture(t *testing.T, id int64, subject string) {
	t.Helper()
	row := fmt.Sprintf(`const row=document.querySelector('[role="option"][data-message-id="%d"]');`, id)
	waitFor(t, "the fixture's row", func() bool {
		return ask(t, row+fmt.Sprintf(`return !!row?.textContent.includes(%q);`, subject)) == "true"
	})
	ask(t, row+`row.click()`) // Select the real reader row, not a document built by the test.
}
