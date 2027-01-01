//go:build integration && linux

package main

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/frostyard/frostmail/api"
	"github.com/wailsapp/wails/v3/pkg/application"
)

func TestReaderPrintKeepsTheWholeMessage(t *testing.T) {
	ready(t)
	const paragraphs, words = 45, 16
	const subject, control, plain = "HTML print fixture", "Print settings control", "Plain print fixture"
	var body strings.Builder
	// The paragraphs reflow at the frame's width. The wide line offers Full
	// width on screen without forcing a wide layout on paper.
	body.WriteString(`<style>@media screen{.clip{overflow:hidden}.wide-line{width:1100px;text-align:right}}</style><div class="clip"><p class="wide-line">Receipt title</p></div>`)
	word := func(i, j int) string { return fmt.Sprintf("Word%02d%02d", i, j) }
	for i := 1; i <= paragraphs; i++ {
		fmt.Fprintf(&body, `<p id="p%d">Paragraph%02d`, i, i)
		for j := 1; j <= words; j++ {
			fmt.Fprintf(&body, " %s", word(i, j))
		}
		body.WriteString(`</p>`)
	}
	mail, ids := seedReader(t, readerFixture{subject: subject, mime: "text/html", body: body.String()},
		readerFixture{subject: control, mime: "text/html", body: `<p id="control">Print settings control</p>`},
		readerFixture{subject: plain, mime: "text/plain", body: "Plain body on paper."})
	w, wid := prepareReaderWindow(t)
	// Take fewer pixels for the list and sidebar so even the message
	// frame, not just the window, straddles the paper width.
	const panes = `const list=document.querySelector('[aria-label="Resize message list"]').previousElementSibling,
		sidebar=document.querySelector('[aria-label="Resize sidebar"]')?.previousElementSibling;`
	original := ask(t, panes+`return [list.style.width, sidebar?.style.width ?? ''];`)
	t.Cleanup(func() {
		ask(t, panes+`const [lw,sw]=`+original+`; list.style.width=lw; if(sidebar) sidebar.style.width=sw;`)
	})
	var completePDF string
	const pane = `const pane=f.closest('[data-print-area]');`
	const geometry = widthFrame + pane + `return [innerWidth,f.clientWidth,f.clientHeight,pane.scrollTop,f.parentElement.scrollLeft,button?.ariaPressed ?? null,Number(getComputedStyle(d.documentElement).zoom)];`
	const cleanLayout = widthFrame + `return !f.hasAttribute('data-print-sized') && !document.querySelector('iframe[title="Print layout probe"]');`
	check := func(t *testing.T) {
		t.Helper()
		ask(t, widthFrame+pane+`pane.scrollTop=180; f.parentElement.scrollLeft=60;`)
		before := ask(t, geometry)
		text := readerPDF(t, w)
		// A page boundary can paint a line on both adjacent sheets. Check
		// that every unique word survived, and compare the nonblank line
		// layout with repeated lines counted only once.
		printed := make(map[string]bool)
		for _, token := range strings.Fields(text) {
			printed[token] = true
		}
		var missing []int
		var count int
		for i := 1; i <= paragraphs; i++ {
			complete := printed[fmt.Sprintf("Paragraph%02d", i)]
			for j := 1; j <= words; j++ {
				if printed[word(i, j)] {
					count++
				} else {
					complete = false
				}
			}
			if !complete {
				missing = append(missing, i)
			}
		}
		t.Logf("PDF: %d/%d complete paragraphs, %d/%d body words, %d pages; screen %s", paragraphs-len(missing), paragraphs, count, words*paragraphs, strings.Count(text, "\f"), before)
		if len(missing) != 0 {
			t.Errorf("the PDF clips the message: incomplete paragraphs %v", missing)
		} else if layout := printTextLayout(text); completePDF == "" {
			completePDF = layout
		} else if layout != completePDF {
			t.Error("the PDF's text layout differs between screen settings")
		}
		if !strings.Contains(text, subject) || !strings.Contains(text, "Receipt title") || strings.Contains(text, "All Inboxes") {
			t.Error("the PDF should contain the message header and body, but not the sidebar")
		}
		ask(t, `await new Promise(requestAnimationFrame); await new Promise(requestAnimationFrame);`)
		if got := ask(t, cleanLayout); got != "true" {
			t.Error("printing left temporary layout state in the reader")
		}
		if after := ask(t, geometry); after != before {
			t.Errorf("screen width, height, scroll, Full width or zoom changed after printing: %s -> %s", before, after)
		}
	}
	for _, viewport := range []struct {
		name  string
		width int
	}{{"narrow", 800}, {"wide", 1260}} {
		t.Run(viewport.name, func(t *testing.T) {
			xdotool(t, "windowsize", wid, fmt.Sprint(viewport.width), "600")
			waitFor(t, "the selected window width", func() bool {
				if viewport.name == "narrow" {
					return ask(t, `return innerWidth<816;`) == "true"
				}
				return ask(t, `return innerWidth>1200;`) == "true"
			})
			for _, tc := range []struct {
				size api.TextSize
				zoom float64
			}{{api.TextSizeSmaller, 0.9}, {api.TextSizeDefault, 1}, {api.TextSizeLarger, 1.15}, {api.TextSizeLargest, 1.3}} {
				t.Run(string(tc.size), func(t *testing.T) {
					if _, err := mail.Settings().Set(t.Context(), &api.SettingsSetParams{TextSize: &tc.size}); err != nil {
						t.Fatal(err)
					}
					zoom := fmt.Sprintf(`Number(getComputedStyle(d.documentElement).zoom)===%g`, tc.zoom)
					// Open a fresh fixture at this size: a previously taller
					// frame can mask clipping of the fresh message.
					// US Letter with one-inch side margins gives a 624px
					// printable width at 96 CSS px/in.
					frameWidth := "f.clientWidth>570 && f.clientWidth<624"
					if viewport.name == "wide" {
						frameWidth = "f.clientWidth>1000"
					}
					openReaderFixture(t, ids[1], control)
					waitFor(t, "the control at the chosen width and zoom", func() bool {
						return ask(t, panes+widthFrame+`
							list.style.width=sidebar ? "100px" : "180px";
							if(sidebar) sidebar.style.width="80px";
							return !!d?.getElementById('control') && `+frameWidth+` && `+zoom) == "true"
					})
					openReaderFixture(t, ids[0], subject)
					waitFor(t, "the measured print fixture at the chosen width and zoom", func() bool {
						return ask(t, widthFrame+`return !!d?.getElementById('p45') && f.clientHeight>40 && `+frameWidth+` && `+zoom) == "true"
					})
					check(t)
					if tc.zoom > 1 {
						t.Run("full-width", func(t *testing.T) {
							waitFor(t, "the Full width offer", func() bool {
								return ask(t, widthFrame+`return button?.ariaPressed==='false';`) == "true"
							})
							ask(t, widthFrame+`button.click();`)
							waitFor(t, "the expanded body", func() bool {
								return ask(t, widthFrame+`return button?.ariaPressed==='true' && f.clientWidth>f.parentElement.clientWidth;`) == "true"
							})
							check(t)
							if viewport.name == "wide" && tc.size == api.TextSizeLargest {
								before := ask(t, geometry)
								cancelReaderPrint(t, w)
								if got := ask(t, cleanLayout); got != "true" {
									t.Error("cancelling print left temporary layout state in the reader")
								}
								if after := ask(t, geometry); after != before {
									t.Errorf("the reader changed after cancelling print: %s -> %s", before, after)
								}
							}
						})
					}
				})
			}
		})
	}
	t.Run("plain text", func(t *testing.T) {
		openReaderFixture(t, ids[2], plain)
		waitFor(t, "the plain-text message", func() bool {
			return ask(t, `return !!document.querySelector('[data-print-area] .text-reader-body')?.textContent.includes('Plain body on paper.');`) == "true"
		})
		text := readerPDF(t, w)
		if strings.Count(text, "\f") != 1 || !strings.Contains(text, plain) || !strings.Contains(text, "Plain body on paper.") {
			t.Errorf("the plain message should print its header and body on one sheet, got %q", text)
		}
	})
}

func TestReaderPrintIgnoresReadingFont(t *testing.T) {
	ready(t)
	const plainSubject, htmlSubject = "Plain font fixture", "HTML font fixture"
	body := strings.Repeat("The quick brown fox jumps over the lazy dog. ", 6) + "EndBody"
	mail, ids := seedReader(t, readerFixture{subject: plainSubject, mime: "text/plain", body: body},
		readerFixture{subject: htmlSubject, mime: "text/html", body: `<p id="sample">` + body + `</p><p id="sender" style="font-family:monospace">Senderfont</p>`})
	w, _ := prepareReaderWindow(t)
	for i, fixture := range []struct {
		subject string
		query   string
		ready   string
	}{
		{plainSubject, `const body=document.querySelector('[data-print-area] .text-reader-body');`, `true`},
		{htmlSubject, widthFrame + `const body=d?.getElementById('sample');`, `f?.clientHeight>40 && f.clientHeight>=d.documentElement.scrollHeight`},
	} {
		t.Run(fixture.subject, func(t *testing.T) {
			openReaderFixture(t, ids[i], fixture.subject)
			var baseline string
			for _, choice := range []struct {
				font   api.ReadingFont
				family string
			}{{api.ReadingFontDefault, "Inter Variable"}, {api.ReadingFontSystem, "system-ui"}, {api.ReadingFontSerif, "Georgia"}} {
				if _, err := mail.Settings().Set(t.Context(), &api.SettingsSetParams{ReadingFont: &choice.font}); err != nil {
					t.Fatal(err)
				}
				waitFor(t, "the fixture in "+string(choice.font), func() bool {
					return ask(t, fixture.query+`return `+fixture.ready+fmt.Sprintf(` && !!body?.textContent.includes('EndBody') && getComputedStyle(body).fontFamily.split(',')[0].replaceAll('"', '').trim() === %q;`, choice.family)) == "true"
				})
				if fixture.subject == htmlSubject {
					if got := ask(t, widthFrame+`return getComputedStyle(d.getElementById('sender')).fontFamily;`); !strings.Contains(got, "monospace") {
						t.Errorf("the sender's font at %s = %s; want monospace", choice.font, got)
					}
				}
				// Word bounds catch changed font metrics even if lines wrap at
				// the same words. Ignore the PDF metadata in the XHTML head.
				pdf := readerPDFText(t, w, "-bbox")
				_, pages, ok := strings.Cut(pdf, "<page ")
				if !ok || !strings.Contains(pages, ">EndBody</word>") {
					t.Fatalf("the %s PDF is missing the body marker: %s", choice.font, pdf)
				}
				if choice.font == api.ReadingFontDefault {
					baseline = pages
				} else if pages != baseline {
					t.Errorf("the %s PDF's word bounds differ from Default", choice.font)
				}
			}
		})
	}
}

func cancelReaderPrint(t *testing.T, w application.Window) {
	t.Helper()
	findDialog := func() string {
		out, _ := exec.CommandContext(t.Context(), "xdotool", "search", "--onlyvisible", "--name", "^Print$").Output()
		return strings.TrimSpace(string(out))
	}
	w.ExecJS(`window.print();`)
	var dialog string
	waitFor(t, "GTK's print dialog", func() bool {
		dialog = findDialog()
		return dialog != ""
	})
	defer func() {
		if findDialog() == dialog {
			xdotool(t, "key", "Escape")
		}
	}()
	xdotool(t, "windowactivate", "--sync", dialog)
	xdotool(t, "key", "Escape")
	waitFor(t, "the print dialog to close", func() bool { return findDialog() == "" })
}

func printTextLayout(text string) string {
	var lines []string
	for _, line := range strings.Split(strings.ReplaceAll(text, "\f", "\n"), "\n") {
		line = strings.TrimSpace(line)
		if line != "" && (len(lines) == 0 || lines[len(lines)-1] != line) {
			lines = append(lines, line)
		}
	}
	return strings.Join(lines, "\n")
}

func readerPDF(t *testing.T, w application.Window) string {
	t.Helper()
	return readerPDFText(t, w, "-layout")
}

func readerPDFText(t *testing.T, w application.Window, format string) string {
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
	out, err := exec.CommandContext(t.Context(), "pdftotext", format, path, "-").CombinedOutput()
	if err != nil {
		t.Fatalf("read WebKit's PDF: %v: %s", err, out)
	}
	return string(out)
}

func openReaderFixture(t *testing.T, id int64, subject string) {
	t.Helper()
	row := fmt.Sprintf(`const row=document.querySelector('[role="option"][data-message-id="%d"]');`, id)
	waitFor(t, "the fixture's row", func() bool {
		return ask(t, row+fmt.Sprintf(`return !!row?.textContent.includes(%q);`, subject)) == "true"
	})
	ask(t, row+`row.click();`)
}
func TestPlainTextReadingFontOnScreen(t *testing.T) {
	ready(t)
	const subject = "Plain font fixture"
	mail, ids := seedReader(t, readerFixture{subject: subject, mime: "text/plain", body: "Plain font fixture body"})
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
