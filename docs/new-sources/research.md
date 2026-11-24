# New collector sources — research (measured 2026-11-24)

Pre-SDD research note. Everything below was re-verified against the live sites today,
not taken from the incoming report. Numbers are what the endpoints actually returned.

**Correction (same day):** the first pass checked `remotehunt.com` and declared the source
dead. The live board is **`remotehunt.app`** — a different host that is alive and is the
best source of the whole set. `.com` really is a dead redirect; see §1.

## Verdict

| Source | Verdict | Why |
| --- | --- | --- |
| **remotehunt.app** | **take first — best of the set** | plain HTTP, no challenge, direct ATS apply links in the lane HTML, `applicantLocationRequirements` per job, 22k-URL sitemap |
| **echojobs** | take — biggest volume, but needs the browser | full JSON-LD per job + sitemap + 119 free SEO lanes; hard-gated by a Vercel JS challenge |
| ~~remotehunt**.com**~~ | drop — not the board | every path 301s to `weworkremotely.com`, and those paths 404 there |
| **arbeitnow** | take, narrow | cleanest API, deep pagination, but ~18 relevant titles in the whole 6.4k feed |
| **remoteok** | take, cheap | one GET, 100 jobs, ready-made region enum; ~1–2 relevant per run |
| **remotive** | drop | free API is capped at 15 jobs total |

The incoming report's #1 pick was right, on the `.app` host. Its sitemap bypass is real
and exists on **both** remotehunt.app (6 × ~3.7k) and echojobs (24 × 10k).

---

## 1. remotehunt.app — take first

**Host matters.** `remotehunt.com` blanket-301s its whole URL space onto
`weworkremotely.com`, which does not have those paths (404). The board lives on
**`remotehunt.app`**, and there everything works with a plain collector User-Agent:

```
GET /                                        → 200, server-rendered HTML
GET /robots.txt                              → 200
GET /jobs/remote-software-engineer           → 200, 284 KB, "20 of 3,320"
GET /remote-jobs/romania/engineering         → 200, 216 KB, "30 of 1,004"
GET /sitemap.xml                             → 200
```

No Cloudflare, no Vercel checkpoint, no JS needed. This is a **Tier-1/2 source**:
`net/http` + `goquery`, the cheapest integration of the three.

### robots.txt — read it before designing the fetch

It explicitly `Allow: /` for a long crawler list (ClaudeBot and Claude-User among them),
and disallows: `/api/`, `/*?_rsc=`, `/jobs?` — **query-string variants of `/jobs` are
disallowed, path lanes are not**. So the collector must use path slugs
(`/jobs/remote-golang-developer`), never `?q=`. Also off limits: `/hunt`, `/coach`,
`/resume/`, `/dashboard`, `/jobs-by-mail/`.

### The lane page is the whole payload

One `<article>` per card carries everything, with no detail fetch needed for the basics:

```html
<article ...>
  <h2><a href="/job/masabi-software-engineer-remote-contractor-6e742bc2-...">
      Software Engineer (Remote - Contractor)</a></h2>
  <p>Masabi</p>
  <p data-testid="card-meta">Romania (Remote) · 6d ago</p>
  <a href="https://jobs.ashbyhq.com/masabi/5eac3d32-...?ref=remotehunt.app&utm_source=remotehunt.app"
     rel="nofollow noopener noreferrer">Apply on the company site ↗</a>
</article>
```

- **Direct ATS apply URL per card.** Counted on one lane page: 36–50 links across
  `jobs.ashbyhq.com`, `job-boards.greenhouse.io` (+ `.eu.`), `apply.workable.com`,
  `jobs.smartrecruiters.com`, `*.jobs.personio.de`, `*.breezy.hr`.
  Strip `ref` / `utm_source` and run `utils.NormalizeApplyURL`.
- A single `ld+json` `@graph` holds an **`ItemList` of 30 `ListItem`** (`url` + `name`),
  i.e. the page's detail URLs without parsing cards at all.
- Hiring scope is already worded in the HTML: `Hires in: Europe, Middle East and Africa;
  France; United States`, `Hires in: European Union, Bulgaria, Poland`.
- The site geolocates the visitor: `Can hire you in Romania · 164`.

### The detail page is the structured facts

`/job/<company>-<title>-<uuid>` carries a `JobPosting` ld+json that the existing
`utils.FirstJobPostingFromHTML` + `utils.LocationStringsFromJSONLD` already parse:

```
title, datePosted ("2026-11-23"), employmentType (FULL_TIME), directApply: false,
jobLocationType: "TELECOMMUTE",
identifier { name: "Nagarro", value: "<uuid>" },
hiringOrganization { name, sameAs: "https://nagarro.com" },
applicantLocationRequirements: [ { "@type": "Country", "name": "Romania" } ],
description (~3.7 KB)
```

`applicantLocationRequirements` is **exactly** the input `gate_location` and
`facts.hiring_scope` want, as a list of `Country` blocks — the shape
`collectLocationStrings` already walks. `jobLocation` and `baseSalary` were null;
no salary from this source. The detail page has **no** outbound ATS link, so the apply
URL must come from the lane card.

### Lanes and pagination

`/pages-sitemap.xml` (4,208 URLs) is the lane vocabulary:

- **249 role lanes** `/jobs/remote-<role>`: `remote-software-engineer`,
  `remote-frontend-engineer`, `remote-backend-engineer`, `remote-full-stack-engineer`,
  `remote-typescript-developer`, `remote-golang-developer`, `remote-react-developer`, …
  **no `vue` lane** — vue has to come from the stack text, not a lane.
- **509 country lanes** `/remote-jobs/<country>` with sub-lanes:
  `/remote-jobs/romania/engineering`, `/romania/data`, `/romania/leadership`,
  `/romania/companies`, and the same for germany / netherlands / …
- 3,289 `/company/<slug>` pages, 43 `/salary/<role>` pages.

Pagination is path-based and capped:

```
/remote-jobs/romania/engineering          → 30 of 1,004
/remote-jobs/romania/engineering/page/2   → 200, 30 cards
/remote-jobs/romania/engineering/page/10  → 200, 30 cards
/remote-jobs/romania/engineering/page/11  → 404
```

So 300 of 1,004 through a lane. The bypass is the sitemap: `jobs-sitemap-1..6.xml`,
**~3,780 `<loc>` + `<lastmod>` each ≈ 22,000 job URLs**, `lastmod` spanning
`2026-10-25 → 2026-11-24` — the whole board in 6 cheap requests, with dates for an
incremental diff.

### Why this one first

It is the only source in the set that answers "can they hire me in Romania" as data
(`applicantLocationRequirements`) *and* hands over the employer's ATS URL — the two
places where the pipeline currently does the most manual work. And it needs no browser.

## 2. echojobs — take, but it is a browser source

### Access

Plain HTTP is impossible. Every path (`/robots.txt` included) returns
**HTTP 429 + a "Vercel Security Checkpoint"** interstitial that runs a WASM challenge:

```
GET /job/<slug>            → 429, 25 KB challenge HTML
GET /sitemap-jobs/1.xml    → 429, same
GET /frontend-engineer-jobs → 429, same
```

In a real browser all of it loads fine. So this source must go through
`browserfetch.RodFetcher` (the path Built In / Golang Cafe / eJobs already use).

`robots.txt` allows `/`, `/jobs`, `/job/`, the category pages and the sitemaps;
it disallows `/api`, `/_next/data/`, `/go/`, `/auth`, `/admin`. So the public pages
are fair game and the internal JSON API is not.

### What a detail page gives

`/job/<slug>` carries a complete `JobPosting` ld+json — directly consumable by the
existing `utils.FirstJobPostingFromHTML`:

```
title, datePosted, validThrough, employmentType (FULL_TIME), identifier, url,
description (~4 KB plain), skills ("Python, FastAPI, ..., Vue.js, Tailwind CSS"),
experienceRequirements, educationRequirements,
hiringOrganization { name, sameAs: "https://entrata.com", url: /company/<slug> },
jobLocation { Place → PostalAddress { addressLocality: "Pune, India",
                                      addressCountry: "India" } }
```

Two corrections to the incoming report:

- `addressCountry` is a **country name** ("India"), not an ISO code. Fine —
  `CountryResolver.Alpha2ForName` resolves names; no new mapping needed.
- `baseSalary` was **absent** on the page checked, although salary bands show on some cards.
  Treat it as optional.

**No employer apply link.** Only "Sign in to apply"; the sole outbound hrefs are
sponsored `/go/...` ads. `hiringOrganization.sameAs` is the company homepage, not a
job link — useful as a feed for the existing `companies` module, not as `ApplyURL`.

### Pagination and the free tier

Confirmed exactly as reported, with different numbers:

- `/jobs?q=vue` → **24 unique `/job/` links**, `"Page 1 of 199"`, `"3,970 vue jobs"`,
  footer: *"You're seeing 20 of 3,970 … Go unlimited — $17/mo"*.
- `/jobs?q=vue&page=2` → **0 cards**, paywall panel ("Unlock the full board").

### Two ways around it, both free

**(a) 119 SEO lanes** — `/sitemap-categories.xml` lists every one, each its own free page 1:

- 38 role/stack pages, including exactly the profile's three queries:
  `/vue-jobs` (3,970), `/typescript-jobs`, `/golang-jobs`, plus
  `/frontend-engineer-jobs` (3,242), `/fullstack-engineer-jobs`, `/backend-engineer-jobs`,
  `/senior-*`, `/nodejs-jobs`, `/react-jobs`, …
- 72 location pages. Mostly US states, but the EU ones we need exist:
  `/software-jobs-in-united-kingdom` (Page 1 of 160), `-germany`, `-france`,
  `-netherlands`, `-ireland`, `-spain`, `-poland`. **No Romania page.**

~13 relevant lanes × 24 = **~300 candidate jobs per run from 13 page loads**.

Listing cards carry company, title, **location text** ("Pune, India", "Remote · US-eligible")
and relative age ("21m ago") — enough to drop non-EU rows *before* paying for a detail load.

**(b) Sitemap, for an incremental diff** — `/sitemap.xml` → `sitemap-jobs/1..24.xml`,
**10,000 `<loc>` + `<lastmod>` each ≈ 240k job URLs**. Sitemap 1 is the newest slice:

- covers `2026-11-22T04:09` → `2026-11-24T18:45` — about **2.5 days per 10k jobs**
- slugs embed company + title, so they pre-filter without a fetch. In that window:
  `software-engineer` 1117, `full-stack` 204, `backend` 116, `front-end`+`frontend` 43,
  `software-developer` 66, `typescript` 7, `golang` 5, `vue` 2, `node*` 9

So ~400/day match our stack keywords — too many to fetch all, and the slug carries no
location, so (a) stays the cheaper primary path. (b) is the way to catch what the
24-per-lane cap hides.

Wrinkle for (b): rod returns `p.HTML()`, and a browser wraps raw XML in its XML-viewer
DOM. The text is recoverable but the parser has to expect it.

---

## 3. arbeitnow — take, narrow

```
GET https://www.arbeitnow.com/api/job-board-api?page=N   → 200, no key
```

### Measured shape

- **37 pages, 6,731 rows, 6,422 unique slugs** (full crawl today). Page size decays:
  300 on page 1, 200 by page 10, 150 from page 20, 21 on page 37, empty from 38.
- `meta` has no total and `links.last` is `null` — stop on an empty `data`.
- **Rate limit: `x-ratelimit-limit: 50`.** A tight loop got 429s at pages 21 and 35–36.
  The collector must throttle (~1.5 s between pages worked).
- Fields: `slug, company_name, title, description, remote, url, tags, job_types, location, created_at` (unix).
- `url` is spread over **five hosts** — `arbeitnow.com/.co.uk/.fr/.ch/.nl`. Harmless for
  dedupe, since `AssignStableID` keys on company+title, not URL.
- `description` escaping is **inconsistent**: double-escaped HTML entities on page 1,
  raw `<p>` tags on page 35. Needs `html.UnescapeString` before `StripHTMLToPlainText`.
- `remote: true` on only **13/300** on page 1, 150/1824 across the engineering-ish rows.

### Relevance is the problem

Across the whole 6.4k feed, title+tags matching `vue|typescript|golang`: **18 rows**,
of which maybe 5–6 survive `gate_role_allow`. Engineering-ish overall: 1,824, concentrated
in London 226 / Berlin 183 / Munich 145 / Paris 76. And **2,914 of 6,731 descriptions
are German** — `penalties_soft` and `gate_hard` are English-only, so they silently
no-op on nearly half the feed (`entwickler` in `gate_role_allow` is the only German term).

### Two things the list response does not have — but the detail page does

`location` is a bare city string (`Berlin`, `Zürich`, `9th arrondissement of Paris`),
with no country. The detail page's ld+json (`@graph` → `JobPosting`, already handled by
`utils.FirstJobPostingFromHTML`) fixes it properly:

```
jobLocation.address.addressCountry = "DE"      ← ISO, straight into allow_countries
datePosted, validThrough, employmentType, directApply: false
```

And the apply link is reachable:

```
GET {job_url}/apply → 302
     Location: https://jobs.ashbyhq.com/GetYourGuide/<id>/application?utm_source=arbeitnow.com
```

**This is the direct-to-ATS link remotehunt was supposed to provide** — one
redirect-only request per job. Note jobs expire fast: a slug from the same crawl
already returned **410 Gone**.

ToS: free, no key, asks for a link back.

---

## 4. remoteok — take, cheap

```
GET https://remoteok.com/api → 200, no key
```

- Array of **101** elements: `[0]` is a `{last_updated, legal}` header that must be skipped.
- **No pagination.** `?page=2` returns a byte-identical body. `?tag=vue` returns the
  legal element and **zero jobs** — so the query axis the report suggested does not exist here either.
- 100 jobs spanning `2026-11-20` → `2026-11-23`, i.e. **~3.5 days**. Daily polling loses nothing.
- `location` is a ready-made enum, straight into `gate_location` with no parsing:
  `US Only` 64, `Europe` 9, `Worldwide` 7, `Canada Only` 4, `EMEA` 3, `UK Only` 3,
  `Latin America` 2, `Asia` 2, empty 2, plus one `Arlington` and one mojibake `MÃ¼nchen`
  (double-encoded UTF-8 — needs repair or it resolves to nothing).
- `salary_min/max` present on **2 of 100** → `salary.penalty_if_below` will fire on
  `unknown` almost always.
- `url` and `apply_url` both point at `remoteOK.com` (mixed case host). No employer link.

**Yield today:** 22 of 100 pass `gate_location`; 14 are keyword-relevant; **2 are both** —
and one of those is a "Staff Backend Engineer", killed by `gate_role: staff`. So ~1 job
per run. Worth it only because it is a single GET.

ToS (in the payload's `legal` field): requires a **followed backlink** to Remote OK or
they suspend API access. That is a frontend obligation, not just a collector one.

---

## 5. remotive — drop

```
GET https://remotive.com/api/remote-jobs?search=vue&limit=100
→ "job-count": 15, "total-job-count": 15, 15 rows
```

`limit` is ignored. Top hit for `search=vue` is a part-time Content Reviewer at TELUS.
The free API is a shop window. Confirmed as reported.

---

## 6. Extra candidates from the chat history (checked today)

Everything below was probed with the collector User-Agent. None of it is in the slice;
this is the record so it does not get re-researched.

| Candidate | State | Note |
| --- | --- | --- |
| **euremotejobs.com** | works, tiny | WP Job Manager JSON is open |
| **jobspresso.co** | works, tiny | same engine, plus a filtered RSS |
| **jobgether.com** | **403** to our UA | would need the browser; not worth it for the volume |
| **europeanremote.com** | not a board | but its GitHub company list is a seed for `cmd/companies-import` |
| nodesk.co, landing.jobs | reported 0 vue hits | not re-measured; Algolia-backed, would need a key |
| justremote.co, nextleveljobs.eu, eurotoptech.com | paywalled | out |
| remote.com/jobs | reported shutting down 2026-11-30 | not re-measured; was never a candidate |

**euremotejobs.com** — WP Job Manager, so the AJAX endpoint is open and returns JSON:

```
GET /jm-ajax/get_listings/?search_keywords=vue&per_page=20&page=1
→ 200 application/json
  { found_jobs: true, showing: "Found 103 matching records.",
    max_num_pages: 6, html: "<li>…</li>" }
```

Job data comes back as rendered HTML inside the JSON, so `goquery` is still needed —
the JSON only gives the counts and paging. 103 rows for `vue`, 40 job URLs per page.

**jobspresso.co** — same engine, and its RSS honours the filter, which is cleaner than
the AJAX route:

```
GET /jm-ajax/get_listings/?search_keywords=vue  → { max_num_pages: 1, "Found 8 matching jobs." }
GET /?feed=job_feed&search_keywords=vue         → 200 application/rss+xml, 8 <item>
```

Eight rows. Below the threshold where a collector pays for itself, but it is the same
`weworkremotely`-style RSS parser we already have, so it is nearly free to add later.

**europeanremote.com → GitHub** —
`EuropeanRemote/european-remote-software-companies` (580 stars, last push 2026-10-14)
is a README table of **228 companies** that hire in Europe: HQ, domain, work mode, tech
stack, salary transparency, and a `Hiring now` flag on 99 of them. The links point at
`europeanremote.com/teams/<slug>`, **not** at careers pages — so it is a company seed,
not an ATS seed. The right home for it is the existing `cmd/companies-import`, which
already takes a sheet and verifies Greenhouse / Lever / Ashby slugs itself. That is a
one-off import task, not a collector.

**Side check on an existing source:** `we_work_remotely` is unaffected by any of this.
Its feed `https://weworkremotely.com/remote-jobs.rss` returns 200 / 100 items with our
collector User-Agent. Only WWR's HTML pages 403 behind Cloudflare.

---

## Where a source plugs into this repo

Nine touchpoints per source (traced from `himalayas` and `bestjobs`):

| # | File | What |
| --- | --- | --- |
| 1 | `internal/collectors/<id>/` | `collector.go` + `map.go`/`parse.go` + `urls.go` + `_test.go` |
| 2 | `internal/collectors/sourceids/ids.go` | add to `KnownSourceIDs()` (profile YAML allow-list) |
| 3 | `internal/collectors/bootstrap/bootstrap.go` | construct it inside `MVPCollectors` |
| 4 | `cmd/worker/main.go` | positional destructure + `ingestCollectorMap` entry |
| 5 | `cmd/agent/main.go` | positional destructure |
| 6 | `internal/scoring/workflows/mappers.go` | `catalogSource()` if it takes no per-query fan-out |
| 7 | `internal/ingest/architecture_sources.go` | only for the 12 h cooldown tier |
| 8 | `config/profiles/software.yaml` | `sources:` (+ `children:` for slug lanes) |
| 9 | `internal/collectors/handlers/debughttp/<id>.go` + `handler.go` | debug route (every software source has one) |
| (10) | `internal/config/` | only if the source needs env knobs, as `HimalayasCollectorConfig` does |

### Query fan-out already has the shapes we need

`IngestChildren` (`internal/scoring/workflows/mappers.go`) covers all three cases:

- `default` → one child **per `queries:` entry** → fits arbeitnow? no (no search param) / echojobs `?q=` yes
- `catalogSource(id)` → **one child, empty query** → fits arbeitnow and remoteok
- `len(profile.Children[id]) > 0` → **one child per slug** → fits echojobs' SEO lanes
  exactly (`children: echojobs: [vue-jobs, typescript-jobs, golang-jobs, software-jobs-in-germany, …]`),
  the same pattern `dezeen_jobs` and `archgee` already use

So echojobs wants `children:`, not `queries:` — no new wiring.

---

## Cross-cutting work these sources force

1. **`waitPastChallenge` only knows Cloudflare.** `internal/collectors/browserfetch/rod.go:259`
   matches `"Just a moment"` / `"cf-challenge"`. echojobs' interstitial says
   **"Vercel Security Checkpoint" / "We're verifying your browser"**, so rod would hand
   back the challenge page without waiting. Needs the marker set extended (and the same
   for `builtin/challenge.go`'s `looksLikeCloudflareChallengeHTML` if that path is reused).

2. **No per-page rate limiting in the collectors.** arbeitnow caps at 50 req/min and
   429s on bursts. `himalayas` has no delay; `builtin` has `InterRequestDelay`. arbeitnow
   needs the latter.

3. **City → country.** `utils.CountryResolver` maps country names and aliases only — there
   is no city map anywhere in `internal/collectors`. Either add one for arbeitnow's
   `location`, or take the country from its detail-page ld+json. The detail page is more
   accurate and also yields the ATS apply link, at 2 requests per job.

4. **`MVPCollectors` returns 24 positional values** and is destructured positionally in
   two `main.go` files. Adding three sources makes it 27. This wants a struct return or a
   `[]collectors.Collector` group (like `considerBoards`/`getroBoards`) before, not after.

5. **Mojibake repair** for remoteok's `location` (`MÃ¼nchen`) — nothing in `utils` does this today.

---

## The cost argument that should drive the slicing

`enrich` is **not** gated by score or bucket. `ListEnrichCandidates`
(`internal/jobs/storage/repository.go:262`) selects *every* open job in the window:

```sql
WHERE first_seen_at >= ? AND closed_at IS NULL AND (posted_at IS NULL OR posted_at >= ?)
```

then `filterByMinDescription` keeps anything ≥ `MinDescriptionChars` (**800**, and
arbeitnow descriptions run 4 KB+). So every ingested row is a paid Claude batch item.

Consequences:

- A full arbeitnow ingest = **~6.4k jobs/day** into the LLM, for ~18 keyword-relevant titles.
  It must be filtered **inside the collector** (`remote`/`tags`/title keywords), not left to the scorer.
- `gate_location` is a no-op on empty location (`evaluate.go:632` returns `nil` when both
  `Countries` and `Regions` are empty), so city-only arbeitnow rows are not cut either —
  they go to the LLM to have `hiring_scope` decided.
- echojobs' card-level location filter has the same value: it drops rows before they
  cost a detail fetch *and* before they cost an enrich item.

## Open questions for the slicing call

0. remotehunt.app: lane pages only (ATS link + card meta, 30/page × 10), or lanes +
   `jobs-sitemap-*` diff for the other ~700 of the 1,004 the lane cap hides?
1. echojobs: SEO lanes only (13 loads/run), or lanes + sitemap-1 incremental diff?
2. arbeitnow: list-only + a city map, or list + detail ld+json (country + ATS apply link) at 2 req/job?
3. Does arbeitnow earn its keep at all, given 18/6400? Or keep it only as a German-market
   lane for a future profile, which also means calibrating German terms into
   `penalties_soft`/`gate_hard`?
4. remoteok's ToS backlink — in scope for this slice (frontend change) or a follow-up?
5. Refactor `MVPCollectors` to a struct return first, as its own task?
6. Does echojobs still earn a block now that remotehunt.app covers the same ATS layer
   without a browser, or does it drop to "later"?
7. The 228-company europeanremote seed through `cmd/companies-import` — this slice or its own?
