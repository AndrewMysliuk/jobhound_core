// Package browserfetch provides source-agnostic HTTPS document loads via a headless browser (go-rod).
// It is shared infrastructure, not a collectors.Collector — see specs/005-job-collectors/contracts/browser-fetch.md.
package browserfetch

import "context"

// HTMLDocumentFetcher loads the final HTML document for an absolute HTTPS URL after browser navigation.
type HTMLDocumentFetcher interface {
	FetchHTMLDocument(ctx context.Context, rawURL string) ([]byte, error)
}

// NavigatedDocument is the HTML after navigation and the URL the browser landed on.
type NavigatedDocument struct {
	FinalURL string
	HTML     []byte
}

// NavigatedFetcher loads one absolute HTTPS URL and reports the post-redirect URL.
type NavigatedFetcher interface {
	FetchNavigated(ctx context.Context, rawURL string) (NavigatedDocument, error)
}

// PageSession is a page the browser keeps open. A request sent through it runs
// inside that page, so it carries the origin's cookies, its TLS session and the
// headers the site's own scripts send — which is what a bot check actually measures.
// A clearance cookie copied out to another client does not survive that check.
type PageSession interface {
	// PostJSON sends a JSON POST from inside the page and reports status and body.
	PostJSON(ctx context.Context, rawURL string, headers map[string]string, body []byte) (int, []byte, error)
	// Close releases the page.
	Close() error
}

// SessionOpener navigates to one absolute HTTPS URL and keeps the page open, so a
// caller that needs the landing document and then further requests on that same
// session (a CSRF token read from the HTML, say) can make them from inside the page.
// The caller closes the returned PageSession.
type SessionOpener interface {
	OpenSession(ctx context.Context, rawURL string) (NavigatedDocument, PageSession, error)
}
