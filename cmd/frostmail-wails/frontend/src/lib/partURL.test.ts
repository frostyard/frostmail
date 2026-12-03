import { describe, expect, it } from "vitest";

import { isPartURL, pagePartURL, toMaildParts, toPageParts } from "./partURL";

describe("parts URLs", () => {
  const html = '<p><img src="mailpart://localhost/41/2.png"></p>';
  const linux = { protocol: "wails:", host: "localhost", hostname: "localhost" };
  const windows = { protocol: "http:", host: "wails.localhost", hostname: "wails.localhost" };
  const browser = { protocol: "https:", host: "lodge.example.ts.net", hostname: "lodge.example.ts.net" };

  it("are the page's own origin in the desktop app, on Linux and on Windows", () => {
    expect(pagePartURL(linux)).toBe("wails://localhost/mailpart/");
    expect(pagePartURL(windows)).toBe("http://wails.localhost/mailpart/");
  });

  it("stay maild's outside the desktop app", () => {
    expect(pagePartURL(browser)).toBe("mailpart://localhost/");
    expect(pagePartURL(undefined)).toBe("mailpart://localhost/");
    const page = pagePartURL(browser);
    expect(toPageParts(html, page)).toBe(html);
    expect(toMaildParts(html, page)).toBe(html);
    expect(isPartURL("wails://localhost/mailpart/41/2.png", page)).toBe(false);
  });

  it("take the page's form, and go back for maild", () => {
    const base = pagePartURL(linux);
    const page = toPageParts(html, base);
    expect(page).toBe('<p><img src="wails://localhost/mailpart/41/2.png"></p>');
    expect(toMaildParts(page, base)).toBe(html);
    expect(isPartURL("wails://localhost/mailpart/41/2.png", base)).toBe(true);
    expect(isPartURL("wails://localhost/assets/x.png", base)).toBe(false);
    expect(isPartURL("http://example.com/x.png", base)).toBe(false);
    expect(isPartURL("mailpart://localhost/41/2.png", base)).toBe(true);
  });
});
