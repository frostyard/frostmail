//go:build integration && linux

package main

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/frostyard/frostmail/api"
	"github.com/frostyard/frostmail/internal/rpctest"
	"github.com/frostyard/frostmail/internal/store"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// The synthetic notice from the viewport-root regression, as cited in the
// clipping report. Keep its layout through the real MIME renderer and WebKit.
const clippedNotice = `<div style="display:none;max-height:0;overflow:hidden">Preheader text</div>` +
	`<div class="wrap" style="height:100%;overflow:hidden">` +
	`<table width="100%" cellpadding="0" cellspacing="0" bgcolor="#368727"><tr><td style="height:40px">` +
	`<div style="width:900px;height:24px;margin:16px auto 0;background:#fff;border-radius:24px 24px 0 0"></div></td></tr></table>` +
	`<table width="600" align="center" cellpadding="0" cellspacing="0" bgcolor="#ffffff"><tr><td style="padding:24px 32px;font:16px/24px Arial,sans-serif">` +
	`<p>A direct debit of 10.00 USD left the account that ends in 0000.</p>` +
	`<p>When you did not expect this payment, call the number on the back of your card.</p>` +
	`<p>This notice is automatic. Replies to it are not read.</p></td></tr></table></div>`

const normalWidthMail = `<p id="normal">An ordinary message.</p>` +
	`<div style="overflow:hidden"><div style="width:900px;height:12px;background:#368727"></div></div>` +
	`<div id="ellipsis" style="white-space:nowrap;overflow:hidden;text-overflow:ellipsis">` +
	`A deliberately shortened preview. A deliberately shortened preview. A deliberately shortened preview. A deliberately shortened preview. A deliberately shortened preview.</div>`

const bottomOverflow = `<div id="bottom-overflow" style="position:absolute;bottom:-10px;left:0;width:100%;height:12px"></div>`

const receiptTable = `<div class="receipt" style="width:100%;overflow:hidden">` +
	`<table width="600" cellpadding="0" cellspacing="0" style="table-layout:fixed"><tr>` +
	`<td width="510"><p>Receipt</p></td><td><p id="total">10.00 USD</p></td></tr></table></div>`

const clippedReceipt = receiptTable + bottomOverflow

// The receipt clip and footer position follow the viewport width without
// changing the root or body boxes. A saved frame height can hide the footer.
// Inset the clip by the page padding relative to the initial containing block.
// WebKit versions resolve vw differently under root zoom; a vw-based clip can
// end inside the page, where no Full width offer is due.
const responsiveReceipt = `<style>html,body{width:400px}` +
	`.receipt{position:absolute;top:20px;left:20px;right:20px;width:auto!important}</style>` +
	receiptTable + `<div id="receipt-footer" style="position:absolute;top:40vw;left:20px">End of receipt</div>`

// Widening this receipt adds enough content to make the pane scroll, without
// changing its outer width.
const scrollingReceipt = `<style>@media(min-width:760px){.long{height:1000px}}</style>` +
	receiptTable + `<div class="long"></div><p id="receipt-footer">End of receipt</p>`

const widthFrame = `const f=document.querySelector('iframe[title="Message"]'), d=f?.contentDocument;
 const button=[...document.querySelectorAll('section[aria-label="Message"] button')].find(b=>b.textContent==='Full width');`
const widthGeometry = `
 const wrap=d.querySelector('.wrap');
 const range=d.createRange();
 const ps=[...wrap.querySelectorAll('p')];
 const textRects=ps.flatMap(p=>{range.selectNodeContents(p);return [...range.getClientRects()]});
 const hit = textRects.length>0 && textRects.every(r=>[r.left+1,r.right-1].every(x=>ps.includes(d.elementFromPoint(x,(r.top+r.bottom)/2))));
`

func TestReaderFullWidth(t *testing.T) {
	ready(t)
	mail, ids := seedReaderWidth(t, clippedNotice, normalWidthMail, bottomOverflow, clippedReceipt, responsiveReceipt, scrollingReceipt)
	_, wid := prepareReaderWindow(t)
	xdotool(t, "windowactivate", "--sync", wid)
	const list = `const list=document.querySelector('[aria-label="Resize message list"]').previousElementSibling;`
	original := ask(t, list+`return list.style.width;`)
	t.Cleanup(func() { ask(t, list+`list.style.width=`+original+`;`) })
	open := func(t *testing.T, i int, selector string, zoom float64) {
		t.Helper()
		row := fmt.Sprintf(`document.querySelector('[role="option"][data-message-id="%d"]')`, ids[i])
		waitFor(t, "the fixture's row", func() bool { return ask(t, `return !!`+row) == "true" })
		ask(t, row+`.click()`)
		waitFor(t, "the measured message at the selected zoom", func() bool {
			return ask(t, widthFrame+fmt.Sprintf(`return !!d?.querySelector(%q) && f.clientHeight>=40 && Number(getComputedStyle(d.documentElement).zoom)===%g;`, selector, zoom)) == "true"
		})
	}
	open(t, 0, ".wrap p", 1)
	waitFor(t, "the narrow reader", func() bool {
		return ask(t, widthFrame+list+`
   const delta=f.clientWidth-650;
   if(delta) list.style.width=Math.round(list.getBoundingClientRect().width+delta)+'px';
   return f.clientWidth===650;`) == "true"
	})
	// After the frame loads, wait through the resize observation and React commit.
	const settled = `await new Promise(requestAnimationFrame); await new Promise(requestAnimationFrame);`
	const normal = `return f.clientWidth===650 && !button && !f.style.minWidth &&
   d.getElementById('normal').textContent==='An ordinary message.' &&
   getComputedStyle(d.getElementById('ellipsis')).textOverflow==='ellipsis';`
	const sampleHeights = `const heights=[];
   for(let i=0;i<8;i++) { await new Promise(requestAnimationFrame); heights.push(f.clientHeight); }`
	t.Run("normal height does not follow viewport overflow", func(t *testing.T) {
		open(t, 2, "#bottom-overflow", 1)
		// Main settled at both 40px and 50px on WebKitGTK 2.54.5.
		if got := ask(t, widthFrame+`await new Promise(requestAnimationFrame);`+sampleHeights+`return heights;`); got != `[40,40,40,40,40,40,40,40]` && got != `[50,50,50,50,50,50,50,50]` {
			t.Errorf("the bottom-anchored body should keep a stable main-branch height, got %s", got)
		}
	})
	for _, tc := range []struct {
		size api.TextSize
		zoom float64
	}{{api.TextSizeDefault, 1}, {api.TextSizeLarger, 1.15}, {api.TextSizeLargest, 1.3}} {
		t.Run(string(tc.size), func(t *testing.T) {
			if _, err := mail.Settings().Set(t.Context(), &api.SettingsSetParams{TextSize: &tc.size}); err != nil {
				t.Fatal(err)
			}
			open(t, 1, "#normal", tc.zoom)
			if got := ask(t, settled+widthFrame+normal); got != "true" {
				t.Errorf("normal mail should still fit with no toggle: %s", got)
			}
			open(t, 0, ".wrap p", tc.zoom)
			before := ask(t, settled+widthFrame+widthGeometry+`return [hit, f.clientWidth, d.scrollingElement.scrollWidth, button?.getAttribute('aria-pressed') ?? null];`)
			t.Logf("normal view (full text, frame width, horizontal extent, pressed): %s", before)
			if tc.zoom == 1 {
				if before != `[true,650,650,null]` {
					t.Errorf("at Default the notice should fit with no toggle, got %s", before)
				}
				return
			}
			if before != `[false,650,650,"false"]` {
				t.Fatalf("should offer Full width without widening the notice, got %s", before)
			}
			ask(t, widthFrame+`window.widthNotice=d; f.closest('section[aria-label="Message"]').focus();`)
			t.Cleanup(func() { ask(t, `delete window.widthNotice;`) })
			xdotool(t, "key", "Tab", "space")
			waitFor(t, "the same frame document made wide by Space", func() bool {
				return ask(t, widthFrame+widthGeometry+fmt.Sprintf(`return hit && d===window.widthNotice &&
      document.activeElement===button && button.getAttribute('aria-pressed')==='true' &&
      f.clientWidth>650 && Number(getComputedStyle(d.documentElement).zoom)===%g;`, tc.zoom)) == "true"
			})
			xdotool(t, "key", "Tab")
			if got := ask(t, widthFrame+`return document.activeElement===f.parentElement && f.parentElement.getAttribute('aria-label')==='Scrollable message body';`); got != "true" {
				t.Fatalf("Tab should focus the named scroll region: %s", got)
			}
			xdotool(t, "key", "--repeat", "5", "Right")
			waitFor(t, "Right to bring glyphs that were clipped into the visible reader", func() bool {
				return ask(t, widthFrame+widthGeometry+`const scroller=f.parentElement, dx=scroller.scrollLeft;
      const farRight=Math.max(...textRects.map(r=>r.right));
      return hit && dx>0 && farRight>650 && farRight>dx && farRight<=dx+scroller.clientWidth;`) == "true"
			})
			xdotool(t, "key", "shift+Tab", "Return")
			waitFor(t, "Enter to restore the normal width", func() bool {
				return ask(t, widthFrame+`if (!d?.querySelector('.wrap') || f.clientHeight<=40) return false;`+widthGeometry+`
      return !hit && d!==window.widthNotice && document.activeElement===button &&
      button.getAttribute('aria-pressed')==='false' && f.clientWidth===650 && f.parentElement.scrollLeft===0;`) == "true"
			})
			// Leave the mode on, then leave the message. Neither another message nor
			// reopening this one should inherit an expanded viewport.
			ask(t, widthFrame+`button.click();`)
			open(t, 1, "#normal", tc.zoom)
			if got := ask(t, settled+widthFrame+normal); got != "true" {
				t.Errorf("full width leaked to normal mail: %s", got)
			}
			open(t, 0, ".wrap p", tc.zoom)
			if got := ask(t, settled+widthFrame+`return f.clientWidth===650 && button?.getAttribute('aria-pressed')==='false';`); got != "true" {
				t.Errorf("reopened mail must start at reader width: %s", got)
			}
		})
	}
	t.Run("whole column beyond the clip", func(t *testing.T) {
		// At Largest, no glyph in the total column crosses the wrapper's edge.
		open(t, 3, "#total", 1.3)
		const receipt = `const wrap=d.querySelector('.receipt'), total=d.querySelector('#total');
   const range=d.createRange(); range.selectNodeContents(total);
   const r=range.getBoundingClientRect(), clip=wrap.getBoundingClientRect();
   const seen=d.elementFromPoint(r.left+1,(r.top+r.bottom)/2)===total;`
		before := ask(t, settled+widthFrame+receipt+`return [f.clientWidth, getComputedStyle(wrap).overflowX, r.left>clip.right, seen, button?.getAttribute('aria-pressed') ?? null];`)
		if before != `[650,"hidden",true,false,"false"]` {
			t.Fatalf("the wholly clipped total should offer Full width, got %s", before)
		}
		ask(t, widthFrame+`button.click();`)
		waitFor(t, "the wide receipt with its total visible", func() bool {
			return ask(t, widthFrame+receipt+`return seen && f.clientWidth>650 && button?.getAttribute('aria-pressed')==='true';`) == "true"
		})
		if got := ask(t, settled+widthFrame+sampleHeights+`return heights.every(h=>h===heights[0]) && heights[0]<250 ? true : heights;`); got != `true` {
			t.Errorf("the wide receipt's height should stay bounded and unchanged, got %s", got)
		}
		ask(t, widthFrame+`button.click();`)
		waitFor(t, "the narrowed receipt with its total clipped again", func() bool {
			return ask(t, widthFrame+`if (!d?.getElementById('total') || f.clientHeight<=40) return false;`+receipt+`
     return f.clientWidth===650 && !seen && button?.getAttribute('aria-pressed')==='false';`) == "true"
		})
		if got := ask(t, widthFrame+sampleHeights+`return heights.every(h=>h===heights[0]) && heights[0]<250 ? true : heights;`); got != `true` {
			t.Errorf("the reopened receipt's height should stay bounded and unchanged, got %s", got)
		}
	})

	geometry := xdotool(t, "getwindowgeometry", "--shell", wid)
	var id, x, y, windowWidth, windowHeight int
	if _, err := fmt.Sscanf(geometry, "WINDOW=%d\nX=%d\nY=%d\nWIDTH=%d\nHEIGHT=%d", &id, &x, &y, &windowWidth, &windowHeight); err != nil {
		t.Fatalf("read window geometry %q: %v", geometry, err)
	}
	startWide := func(t *testing.T, fixture int) {
		t.Helper()
		open(t, 1, "#normal", 1.3)
		open(t, fixture, "#receipt-footer", 1.3)
		waitFor(t, "the receipt's Full width offer", func() bool {
			return ask(t, widthFrame+`return f.clientWidth===650 && button?.getAttribute('aria-pressed')==='false';`) == "true"
		})
		ask(t, widthFrame+`window.widthReceipt=d; button.click();`)
		t.Cleanup(func() { ask(t, `delete window.widthReceipt;`) })
		waitFor(t, "the receipt in Full width", func() bool {
			return ask(t, widthFrame+`return d===window.widthReceipt && f.clientWidth>650 && button?.getAttribute('aria-pressed')==='true';`) == "true"
		})
	}
	const footer = `const node=d.getElementById('receipt-footer'), range=d.createRange();
     range.selectNodeContents(node);
     const r=range.getBoundingClientRect();
     const visible=d.elementFromPoint(r.left+1,r.bottom-1)===node;`
	for _, tc := range []struct {
		name  string
		delta int
	}{{"widen the window", 50}, {"narrow the window", -50}} {
		t.Run(tc.name, func(t *testing.T) {
			defer func() {
				xdotool(t, "windowsize", wid, fmt.Sprint(windowWidth), fmt.Sprint(windowHeight))
				waitFor(t, "the restored reader width", func() bool {
					return ask(t, widthFrame+`return f.closest('section[aria-label="Message"]').offsetWidth===650;`) == "true"
				})
			}()
			startWide(t, 4)
			xdotool(t, "windowsize", wid, fmt.Sprint(windowWidth+tc.delta), fmt.Sprint(windowHeight))
			readerWidth := fmt.Sprint(650 + tc.delta)
			waitFor(t, "the resized reader column", func() bool {
				return ask(t, widthFrame+`return f.parentElement.clientWidth===`+readerWidth+`;`) == "true"
			})
			waitFor(t, "the receipt to reopen in the resized reader with Full width offered again", func() bool {
				return ask(t, widthFrame+`return d!==window.widthReceipt && f.clientWidth===`+readerWidth+` && !f.style.minWidth && f.clientHeight>40 && !!d?.getElementById('receipt-footer') && button?.getAttribute('aria-pressed')==='false';`) == "true"
			})
			collapsed := ask(t, settled+widthFrame+footer+`return [f.clientHeight, visible];`)
			open(t, 1, "#normal", 1.3)
			open(t, 4, "#receipt-footer", 1.3)
			fresh := ask(t, settled+widthFrame+footer+`return [f.clientHeight, visible];`)
			t.Logf("at %s px (height, footer visible): collapsed %s; freshly opened %s", readerWidth, collapsed, fresh)
			if !strings.HasSuffix(fresh, ",true]") || collapsed != fresh {
				t.Errorf("turning off Full width must show the footer at the freshly opened height: collapsed %s, freshly opened %s", collapsed, fresh)
			}
		})
	}
	t.Run("scrollbar and height only", func(t *testing.T) {
		// Force a space-taking scrollbar, rather than relying on the desktop's
		// overlay setting. It changes client width but not the pane's width.
		ask(t, `const style=document.createElement('style'); style.id='width-test-scrollbar';
            style.textContent='section[aria-label="Message"]::-webkit-scrollbar{width:12px}'; document.head.append(style);`)
		t.Cleanup(func() { ask(t, `document.getElementById('width-test-scrollbar').remove();`) })
		defer xdotool(t, "windowsize", wid, fmt.Sprint(windowWidth), fmt.Sprint(windowHeight))
		const pane = `const pane=f.closest('section[aria-label="Message"]');`
		open(t, 5, "#receipt-footer", 1.3)
		noBar := ask(t, settled+widthFrame+pane+`return [pane.offsetWidth,pane.clientWidth,pane.scrollHeight-pane.clientHeight,f.clientHeight];`)
		if !strings.HasPrefix(noBar, "[650,650,0,") {
			t.Fatalf("short receipt should not need a scrollbar: %s", noBar)
		}
		startWide(t, 5)
		const stillWide = `return d===window.widthReceipt && button?.getAttribute('aria-pressed')==='true' &&
            pane.offsetWidth===650 && pane.clientWidth===638 && pane.scrollHeight>pane.clientHeight;`
		if got := ask(t, settled+widthFrame+pane+stillWide); got != "true" {
			t.Fatalf("Full width should stay on after the scrollbar appears: %s", got)
		}
		oldHeight := ask(t, widthFrame+pane+`return pane.clientHeight;`)
		xdotool(t, "windowsize", wid, fmt.Sprint(windowWidth), fmt.Sprint(windowHeight-100))
		waitFor(t, "the shorter reader", func() bool {
			return ask(t, widthFrame+pane+`return pane.clientHeight<`+oldHeight+`;`) == "true"
		})
		if got := ask(t, settled+widthFrame+pane+stillWide); got != "true" {
			t.Errorf("a height-only resize should leave the same frame in Full width: %s", got)
		}
	})
	t.Run("hide the sidebar", func(t *testing.T) {
		const sidebar = `document.querySelector('[aria-label="Resize sidebar"]')`
		const pane = `const pane=f.closest('section[aria-label="Message"]');`
		const messages = `document.querySelector('[role="listbox"][aria-label="Messages"]')`
		for _, tc := range []struct {
			name, from, to string
		}{
			{"focus in the scroll region", "f.parentElement", "pane"},
			{"focus in the mail list", messages, messages},
		} {
			t.Run(tc.name, func(t *testing.T) {
				startWide(t, 5)
				defer func() {
					if ask(t, `return !!`+sidebar) == "false" {
						xdotool(t, "key", "ctrl+alt+s")
						waitFor(t, "the restored sidebar", func() bool { return ask(t, `return !!`+sidebar) == "true" })
					}
				}()
				if tc.to == "pane" {
					ask(t, widthFrame+`button.focus();`)
					xdotool(t, "key", "Tab")
				} else {
					ask(t, messages+`.focus();`)
				}
				if got := ask(t, widthFrame+`return document.activeElement===`+tc.from+`;`); got != "true" {
					t.Fatalf("the expected element must have focus before resize: %s", got)
				}
				ask(t, widthFrame+pane+`pane.scrollTop=0;`)
				xdotool(t, "key", "ctrl+alt+s")
				waitFor(t, "the receipt to reopen at reader width after hiding the sidebar", func() bool {
					return ask(t, widthFrame+`return !`+sidebar+` && f.parentElement.clientWidth>650 &&
						d!==window.widthReceipt && f.clientWidth===f.parentElement.clientWidth && !f.style.minWidth && f.clientHeight>40 && !!d?.getElementById('receipt-footer');`) == "true"
				})
				if got := ask(t, settled+widthFrame+footer+`return visible && button?.getAttribute('aria-pressed')!=='true';`); got != "true" {
					t.Errorf("hiding the sidebar should turn Full width off and show the footer: %s", got)
				}
				if got := ask(t, widthFrame+pane+`return document.activeElement===`+tc.to+` || document.activeElement.tagName;`); got != "true" {
					t.Fatalf("wrong focus after Full width closed: %s", got)
				}
				if tc.to == "pane" {
					if got := ask(t, widthFrame+pane+`return pane.scrollTop===0 && pane.scrollHeight>pane.clientHeight;`); got != "true" {
						t.Fatalf("the pane should be scrollable but not have scrolled: %s", got)
					}
					xdotool(t, "key", "Page_Down")
					waitFor(t, "Page Down to scroll the reopened mail", func() bool {
						return ask(t, widthFrame+pane+`return pane.scrollTop>0;`) == "true"
					})
				}
			})
		}
	})
}

// prepareReaderWindow gives layout tests a visible, wide reader even after
// a previous live case left other panes open or changed the window width.
func prepareReaderWindow(t *testing.T) (application.Window, string) {
	t.Helper()
	w, ok := live.host.window(mainWindow)
	if !ok {
		t.Fatal("no main window")
	}
	width, height := w.Size()
	t.Cleanup(func() { w.SetSize(width, height) })
	wid := strings.Fields(xdotool(t, "search", "--sync", "--onlyvisible", "--name", "^Frostmail$"))[0]
	// Prior live cases may leave the To-Do Bar open. Start wide enough
	// to reach its toolbar button and keep it out of the width matrix,
	// but leave room for the Full width test to grow the window by 50px.
	xdotool(t, "windowsize", wid, "1200", "780")
	const todoToggle = `const todo=document.querySelector('[role="toolbar"] button[aria-label="To-Do Bar"]');`
	waitFor(t, "the wide toolbar", func() bool {
		return ask(t, todoToggle+`return innerWidth>1150 && innerWidth<1230 && !!todo;`) == "true"
	})
	if ask(t, todoToggle+`return todo.ariaPressed==='true';`) == "true" {
		ask(t, todoToggle+`todo.click();`)
		waitFor(t, "the To-Do Bar to close", func() bool {
			return ask(t, todoToggle+`return todo?.ariaPressed==='false';`) == "true"
		})
		t.Cleanup(func() { ask(t, todoToggle+`if(todo?.ariaPressed==='false') todo.click();`) })
	}
	return w, wid
}

func seedReaderWidth(t *testing.T, bodies ...string) (*api.Client, []int64) {
	t.Helper()
	subjects := [...]string{"Direct debit notice", "Ordinary message", "Bottom overflow", "Clipped receipt", "Responsive receipt", "Scrolling receipt"}
	messages := make([]readerFixture, len(bodies))
	for i, body := range bodies {
		messages[i] = readerFixture{subject: subjects[i], mime: "text/html", body: body}
	}
	return seedReader(t, messages...)
}

type readerFixture struct {
	subject, mime, body string
	to, cc              []store.Address
}

func seedReader(t *testing.T, messages ...readerFixture) (*api.Client, []int64) {
	t.Helper()
	return seedReaderWith(t, nil, messages...)
}

func seedReaderWith(t *testing.T, setup func(*store.DB, int64, []int64), messages ...readerFixture) (*api.Client, []int64) {
	t.Helper()
	srv := rpctest.Start(t)
	mail := srv.Dial(t)
	ctx := t.Context()
	const address = "reader-width@mailtest.test"
	account, err := mail.Account().Create(ctx, &api.AccountCreateParams{
		Kind: api.AccountKindIMAP, Auth: api.AuthKindPassword, Email: address,
		IMAP: &api.ServerConfig{Host: "imap.mailtest.test", Port: 993, TLS: api.TLSModeTLS, Username: address},
		SMTP: &api.ServerConfig{Host: "smtp.mailtest.test", Port: 587, TLS: api.TLSModeStartTLS, Username: address},
	})
	if err != nil {
		t.Fatal(err)
	}
	var blobs []string
	var headers []store.MessageHeader
	for i, message := range messages {
		blob, err := srv.Blobs.Put(ctx, strings.NewReader("From: Notices <notices@mailtest.test>\r\nSubject: "+message.subject+"\r\nContent-Type: "+message.mime+"; charset=UTF-8\r\n\r\n"+message.body))
		if err != nil {
			t.Fatal(err)
		}
		blobs = append(blobs, blob)
		headers = append(headers, store.MessageHeader{UID: uint32(i + 1), Subject: message.subject, InternalDate: time.Date(2026, 11, 19, 10, 0, i, 0, time.UTC), MessageID: fmt.Sprintf("width-%d@mailtest.test", i), From: store.Address{Name: "Notices", Addr: "notices@mailtest.test"}, Flags: store.Flags{Seen: true}, To: message.to, Cc: message.cc})
	}
	var ids []int64
	if err := srv.DB.Tx(ctx, func(tx *store.Tx) error {
		mbs, err := tx.ReplaceMailboxes(ctx, account.ID, []store.ServerMailbox{{Path: "INBOX", Role: api.MailboxRoleInbox, Selectable: true}})
		if err != nil {
			return err
		}
		ids, err = tx.InsertHeaders(ctx, account.ID, mbs[0].ID, headers)
		if err != nil {
			return err
		}
		for i, id := range ids {
			if err := tx.SetBody(ctx, id, blobs[i]); err != nil {
				return err
			}
		}
		_, err = tx.AssignThreads(ctx, account.ID, ids)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if setup != nil {
		setup(srv.DB, account.ID, ids)
	}
	socket := live.host.getenv("FROSTMAIL_SOCKET")
	if err := os.Symlink(srv.Socket, socket); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Remove(socket) })
	return mail, ids
}
