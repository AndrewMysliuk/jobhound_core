package browserfetch

import "testing"

func TestInterstitialChallenge(t *testing.T) {
	cases := []struct {
		name string
		html string
		want bool
	}{
		{name: "cloudflare just a moment", html: `<html><head><title>Just a moment...</title></head><body></body></html>`, want: true},
		{name: "cloudflare cf-challenge", html: `<div id="cf-challenge-running"></div>`, want: true},
		{name: "vercel checkpoint title", html: `<html><head><title>Vercel Security Checkpoint</title></head></html>`, want: true},
		{name: "vercel verifying straight apostrophe", html: `<p>We're verifying your browser...</p>`, want: true},
		{name: "vercel verifying typographic apostrophe", html: `<p>We’re verifying your browser...</p>`, want: true},
		{name: "vercel verifying escaped apostrophe", html: `<p>We&#39;re verifying your browser...</p>`, want: true},
		{name: "real page", html: `<html><body><article><h2>Senior Go Engineer</h2></article></body></html>`, want: false},
		{name: "empty", html: "", want: false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := interstitialChallenge(tc.html); got != tc.want {
				t.Fatalf("interstitialChallenge(%q) = %v, want %v", tc.html, got, tc.want)
			}
		})
	}
}

func TestCloudflareBlockedUnchanged(t *testing.T) {
	if !cloudflareBlocked([]byte(`<div class="cf-error-details"></div>`)) {
		t.Fatal("cf-error-details should be blocked")
	}
	if !cloudflareBlocked([]byte("Sorry, you have been blocked")) {
		t.Fatal("block page should be blocked")
	}
	if cloudflareBlocked([]byte("Vercel Security Checkpoint")) {
		t.Fatal("vercel checkpoint is a challenge, not a cloudflare block")
	}
}
