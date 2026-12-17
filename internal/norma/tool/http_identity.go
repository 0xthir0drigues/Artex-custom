package tool

// browserLikeUserAgent is deliberately free of product, agent, and automation
// identifiers. Targets should see a conventional browser identity rather than
// internal implementation names. BrowserRunner derives the same shape from its
// pinned Chromium binary at runtime.
const browserLikeUserAgent = "Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/143.0.0.0 Safari/537.36"
