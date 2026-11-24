# New collector sources — tasks

> Agent implementation plan. Every checkbox must be finishable in code (collector, mappers, wiring, unit tests).
> Do **not** list manual QA, DoD, E2E scripts, browser walkthroughs, or "run the product".
> Research and measured endpoint behavior: [`research.md`](./research.md).
> One block per source. Each block is independently shippable once **§0** is done.
> Block order is by value: remotehunt first (no browser, answers the Romania question), remoteok second (smallest), then echojobs, then arbeitnow.

---

## Scope

**In this slice**

1. `remotehunt` — plain-HTTP lane collector: direct ATS apply URL from the card, `applicantLocationRequirements` from the detail ld+json.
2. `remoteok` — one-GET JSON collector, region enum straight into `gate_location`.
3. `echojobs` — rod-backed collector over free SEO lanes + per-job JSON-LD.
4. `arbeitnow` — paginated JSON API with in-collector relevance prefilter, detail ld+json for ISO country and ATS apply URL.
5. Shared prerequisites (§0).

**Paused (do not implement here)**

- `remotehunt.com` — the **dead** host; the board is `remotehunt.app`. Do not point the collector at `.com`.
- `jobgether.com` — 403 to the collector User-Agent. Browser-only, volume does not justify it.
- `euremotejobs.com` / `jobspresso.co` — WP Job Manager JSON + RSS both work, but 103 and 8 rows for `vue`. Follow-up slice.
- `europeanremote` 228-company GitHub seed → `cmd/companies-import`. Own slice; not a collector.
- `remotehunt` `jobs-sitemap-*` diff (the ~700 rows the 10-page lane cap hides) — follow-up, same shape as the echojobs sitemap item below.
- `remotive` — free API caps at 15 jobs total. No collector.
- echojobs `sitemap-jobs/N.xml` incremental crawl — lanes first; sitemap diff is a follow-up slice.
- echojobs `hiringOrganization.sameAs` → `internal/companies` discovery feed — separate slice.
- remoteok ToS backlink in the browser client — `jobhound_frontend`, not this repo.
- German-language calibration of `penalties_soft` / `gate_hard` — profile calibration, use `.cursor/skills/calibrate-profile`.
- Scheduling / cooldown tier changes — default 1 h cooldown applies; `internal/ingest/architecture_sources.go` stays untouched.

---

## 0. Shared prerequisites

**X1** gates block C only. **X2** is touched by every block in the same two lines of two `main.go` files, so it goes first.

- [x] **X1** — `internal/collectors/browserfetch/rod.go`: `cloudflareChallenge` only matches `"Just a moment"` / `"cf-challenge"`. Add the Vercel interstitial markers (`"Vercel Security Checkpoint"`, `"We're verifying your browser"`) so `waitPastChallenge` re-reads the page instead of returning the checkpoint HTML. Rename the predicate to a vendor-neutral name (`interstitialChallenge`) and keep `cloudflareBlocked` as is.
- [x] **X2** — (do this first) `internal/collectors/bootstrap/bootstrap.go`: replace `MVPCollectors`' 24 positional return values with a single result struct (named fields per source, plus the existing `ConsiderBoards` / `GetroBoards` slices). Update the two positional destructures in `cmd/agent/main.go:56` and `cmd/worker/main.go:164`, and `ingestCollectorMap`'s parameter list in `cmd/worker/main.go`. Behavior unchanged — no new sources in this task.
- [x] **X3** — `internal/collectors/utils/`: helper that repairs double-encoded UTF-8 in location strings (`"MÃ¼nchen"` → `"München"`); used by **RO3**. Place in an existing or new file under `utils/`, not at the collectors module root.
- [x] **X4** — `cmd/worker/ingest_collectors_test.go`: keep the map test green against the X2 struct signature.

---

## A. remotehunt

Highest value and the cheapest to build: server-rendered HTML on **`remotehunt.app`**, no
challenge, no browser. `net/http` + `goquery`, the `bestjobs` / `hipo` tier.

**Host and robots:** the board is `remotehunt.app`; `remotehunt.com` 301s to
`weworkremotely.com` onto paths that 404. `robots.txt` allows `/` for named crawlers and
disallows `/api/`, `/*?_rsc=` and **`/jobs?`** — so lanes must be requested as **path
slugs** (`/jobs/remote-golang-developer`), never as a query string.

- [x] **RH1** — `internal/collectors/remotehunt/urls.go`: `SourceName = "remotehunt"`, host const, lane path builders for the two shapes — role lanes `/jobs/remote-<role>` and country lanes `/remote-jobs/<country>[/<function>]` — plus `/page/N` suffix (N ≤ 10; `page/11` is 404, do not request it). Lane allow-list validates profile `children:` slugs; an unknown slug errors instead of fetching. No `?` query building anywhere in this file.
- [x] **RH2** — `internal/collectors/remotehunt/listing.go`: parse one lane page. Per `<article>`: `h2 > a[href^="/job/"]` → title + detail path, the following `<p>` → company, `p[data-testid="card-meta"]` → location + relative age (`"Romania (Remote) · 6d ago"`), and `a[rel~="nofollow"]` whose host is an ATS → the apply URL. Also read the page's single `ld+json` `@graph` → `ItemList` (30 `ListItem` with `url` + `name`) and use it to cross-check the card count; a mismatch is a labelled error, not a silent short page.
- [x] **RH3** — same file: `ApplyURL` cleanup — strip `ref` and `utm_source` (Greenhouse also adds `gh_src`), then `utils.NormalizeApplyURL`. Confirmed ATS hosts on one lane page: `jobs.ashbyhq.com`, `job-boards.greenhouse.io`, `job-boards.eu.greenhouse.io`, `apply.workable.com`, `jobs.smartrecruiters.com`, `*.jobs.personio.de`, `*.breezy.hr`. An unknown host still counts as an apply URL — do not hard-code the list as a filter, only as the test fixture set.
- [x] **RH4** — `internal/collectors/remotehunt/detail.go`: fetch `/job/<slug>` and map its `JobPosting` ld+json with the existing `utils.FirstJobPostingFromHTML`. `applicantLocationRequirements` (`[{"@type":"Country","name":"Romania"}]`) goes through `utils.LocationStringsFromJSONLD` → `utils.ParseHiringScope` → `utils.LocationFromParsed`; `jobLocationType: "TELECOMMUTE"` sets remote. Take `datePosted` (date-only, `2026-11-23`), `employmentType`, `description` (~3.7 KB), `hiringOrganization.name`. `jobLocation` and `baseSalary` are null on this source — `SalaryRaw` stays empty.
- [x] **RH5** — same file: `ApplyURL` comes **only** from the lane card (RH3); the detail page has no outbound ATS link. A detail fetch that fails or 404s drops that row without failing the lane.
- [x] **RH6** — `internal/collectors/remotehunt/collector.go`: `HTTPClient`, `Countries`, `InterRequestDelay`, `MaxPages` (≤ 10), lane allow-list. `Fetch(ctx)` runs the default lane; `FetchWithQuery(ctx, lane)` implements `collectors.QueryFetcher` where the query **is the lane slug**. Flow: lane page(s) → cards → detail fetch per card → merge card `ApplyURL` + detail facts → `domainutils.AssignStableID`.
- [x] **RH7** — `internal/collectors/remotehunt/collector_test.go` (package `remotehunt`): `testdata/lane.html` (saved `/remote-jobs/romania/engineering`, 30 cards, mixed ATS hosts, one card with no apply link) and `testdata/detail.html` (saved `/job/...` with `applicantLocationRequirements: Romania` and `TELECOMMUTE`). `httptest` + fake pages. Assert: 30 cards parsed, `ItemList` cross-check, tracking params stripped from `ApplyURL`, `Location.Countries == ["RO"]` and remote true from the detail page, `page/11` never requested, unknown lane slug errors.
- [x] **RH8** — `internal/collectors/sourceids/ids.go` + `bootstrap.go` (`&remotehunt.RemoteHunt{HTTPClient: httpClient, Countries: cr}`) + `cmd/worker/main.go` map entry.
- [x] **RH9** — `internal/collectors/handlers/debughttp/remotehunt.go` + `PathRemotehunt` const, `handler.go` route and field.
- [x] **RH10** — `config/profiles/software.yaml`: add `remotehunt` to `sources:` and a `children: remotehunt:` lane list — `remote-jobs/romania/engineering`, `jobs/remote-typescript-developer`, `jobs/remote-golang-developer`, `jobs/remote-frontend-engineer`, `jobs/remote-full-stack-engineer`, `jobs/remote-backend-engineer`. **No vue lane exists** on this board; vue has to come from the description text, so do not invent `jobs/remote-vue-developer`.

---

## B. remoteok

Smallest block — one GET, build it right after A to keep the wiring path warm.
Shape: `https://remoteok.com/api`, no key, array of 101 where `[0]` is a `{last_updated, legal}` header. No pagination (`?page=2` is byte-identical, `?tag=` returns zero jobs). ~100 jobs covering ~3.5 days.

- [x] **RO1** — `internal/collectors/remoteok/collector.go`: `SourceName = "remoteok"`, `Name()`, `Fetch(ctx)`. One GET with `utils.SetCollectorUserAgent`, `Accept: application/json`. Decode into `[]json.RawMessage`, skip index 0, decode the rest as job wires. 429 and non-2xx return a labelled error like `himalayas.getEnvelope` does. No `QueryFetcher` — the API has no working query axis.
- [x] **RO2** — `internal/collectors/remoteok/map.go`: `jobWire` (`slug, id, epoch, date, company, position, tags, description, location, salary_min, salary_max, url, apply_url`) → `schema.Job`. `position` → `Title`, `company` → `Company`, `epoch` → `PostedAt` (UTC), `description` via `utils.StripHTMLToPlainText`, `utils.RemoteMVPRule`, `utils.InferPosition`, `domainutils.AssignStableID`. `url` through `utils.CanonicalListingURL` (host arrives mixed-case `remoteOK.com`); `apply_url` through `utils.NormalizeApplyURL`.
- [x] **RO3** — same file: `location` → `utils.ParseHiringScope` after **X3** repair, into `utils.LocationFromParsed`. Verify the enum values resolve: `US Only`→`US`, `Europe`→`EUROPE`, `Worldwide`→`WORLDWIDE`, `EMEA`→`EMEA`, `UK Only`→`GB`, `Canada Only`→`CA`, `Latin America`→`LATAM`. Empty `location` must produce an empty `Location` (no invented region).
- [x] **RO4** — same file: `salary_min`/`salary_max` → `SalaryRaw` (present on ~2% of rows; absent means empty string, never `0`).
- [x] **RO5** — `internal/collectors/remoteok/collector_test.go` (package `remoteok`): `testdata/api_minimal.json` with the `legal` element + rows covering each `location` enum value, an empty location, a salary-less row and a mojibake row. `httptest` server, assert the header element is skipped, field mapping, and that `ParseHiringScope` output matches the table in RO3. Country resolver loaded from `data/countries.json` as in `himalayas`/`golangcafe` tests.
- [x] **RO6** — `internal/collectors/sourceids/ids.go`: add `remoteok.SourceName` to `KnownSourceIDs()`.
- [x] **RO7** — `internal/collectors/bootstrap/bootstrap.go`: construct `&remoteok.RemoteOK{HTTPClient: httpClient, Countries: cr}` and return it in the X2 struct.
- [x] **RO8** — `cmd/worker/main.go`: add the `ingest.NormalizeSourceID(remoteok.SourceName)` entry to `ingestCollectorMap`.
- [x] **RO9** — `internal/scoring/workflows/mappers.go`: add the id to `catalogSource()` — one ingest child, empty `Query`, profile `queries:` ignored.
- [x] **RO10** — `internal/collectors/handlers/debughttp/remoteok.go` + `PathRemoteOK` const and `h.mux.HandleFunc` line in `handler.go`, plus the handler field; follow `golang_cafe.go`.
- [x] **RO11** — `config/profiles/software.yaml`: add `remoteok` to `sources:`.

---

## C. echojobs

**Depends on X1** — without it every fetch returns the Vercel checkpoint page.
Plain HTTP is impossible (429 + WASM challenge on every path, `robots.txt` included), so this is a Tier-3 rod source like `golang_cafe`. `robots.txt` allows `/jobs`, `/job/`, the category pages and the sitemaps; it disallows `/api` and `/_next/data/` — do not call those.

- [x] **EJ1** — `internal/collectors/echojobs/urls.go`: `SourceName = "echojobs"`, base host, lane path builder (`/<lane-slug>`), detail path builder, and the known-lane allow-list used to validate profile `children:` slugs (role/stack lanes `vue-jobs`, `typescript-jobs`, `golang-jobs`, `frontend-engineer-jobs`, `fullstack-engineer-jobs`, `backend-engineer-jobs`, …; country lanes `software-jobs-in-germany`, `-netherlands`, `-united-kingdom`, `-france`, `-ireland`, `-spain`, `-poland`). An unknown slug returns a labelled error, not a silent empty fetch.
- [x] **EJ2** — `internal/collectors/echojobs/listing.go`: parse one lane page with `goquery` into listing rows — `/job/<slug>` href, company, title, location text (`"Pune, India"`, `"Remote · US-eligible"`), relative age. A lane page yields 24 unique job links behind the free tier; `?page=2` is a paywall panel with zero cards, so **never request page 2**.
- [x] **EJ3** — same file: location prefilter over listing rows, applied **before** any detail fetch — this is what keeps rod loads and enrich cost down. Keep a row when its location text resolves (via `utils.ParseHiringScope`) to nothing, to a `Remote`/worldwide/Europe marker, or to a country; drop it when it resolves to a country outside the collector's allow set. The allow set comes from the collector's config field, not from the profile (collectors do not read profiles).
- [x] **EJ4** — `internal/collectors/echojobs/detail.go`: fetch `/job/<slug>` and map the `JobPosting` ld+json with the existing `utils.FirstJobPostingFromHTML`. Fields confirmed present: `title`, `datePosted`, `validThrough`, `employmentType`, `identifier`, `description` (~4 KB), `skills` (comma string → `Tags`), `hiringOrganization.name`, `jobLocation.address.{addressLocality,addressCountry}`. `addressCountry` is a **country name** (`"India"`), so resolve with `CountryResolver.Alpha2ForName` — do not assume ISO. `baseSalary` is optional and was absent on the page checked: treat missing as empty `SalaryRaw`.
- [x] **EJ5** — same file: `URL` = the echojobs job page; **`ApplyURL` stays empty** — the page has no employer apply link ("Sign in to apply"), and the only outbound hrefs are sponsored `/go/...` ads which must be ignored. Do not use `hiringOrganization.sameAs` as `ApplyURL`; it is the company homepage.
- [x] **EJ6** — `internal/collectors/echojobs/collector.go`: struct over `browserfetch.HTMLDocumentFetcher` (nil fetcher → the source is omitted from the map, as `golang_cafe` already behaves), `Countries *utils.CountryResolver`, `InterRequestDelay`, lane allow set. `Fetch(ctx)` runs the default lane; `FetchWithQuery(ctx, lane)` implements `collectors.QueryFetcher` where the query **is the lane slug** (same contract `wellfound` uses for role slugs). Flow: lane page → rows → EJ3 prefilter → detail fetch per survivor → `schema.Job` + `domainutils.AssignStableID`.
- [x] **EJ7** — `internal/collectors/echojobs/collector_test.go` (package `echojobs`): `testdata/lane.html` (a saved lane page) and `testdata/detail.html` (a saved job page with the `JobPosting` block). Fake `HTMLDocumentFetcher` returning them. Assert: 24 rows parsed, EJ3 drops a non-EU row and keeps a `Remote`/EU one, detail mapping fills `PostedAt`/`Tags`/`Location.Countries`, `ApplyURL` empty, unknown lane slug errors.
- [x] **EJ8** — `internal/config/collectors_echojobs.go`: `JOBHOUND_COLLECTOR_ECHOJOBS_INTER_REQUEST_DELAY_MS`, `JOBHOUND_COLLECTOR_ECHOJOBS_MAX_DETAILS` (per-lane cap on detail fetches), `JOBHOUND_COLLECTOR_ECHOJOBS_DISABLED`; typed loader next to `collectors_himalayas.go`. Env parsing only in `internal/config`.
- [x] **EJ9** — `internal/collectors/sourceids/ids.go` + `bootstrap.go` (share the rod fetcher with Built In / Golang Cafe; nil fetcher → nil collector) + `cmd/worker/main.go` map entry guarded like `gcColl`.
- [x] **EJ10** — `internal/collectors/handlers/debughttp/echojobs.go` + `PathEchojobs` const, `handler.go` route and field; the debug body's lane/query key reuses `schema.CollectorsPOSTBody`.
- [x] **EJ11** — `config/profiles/software.yaml`: add `echojobs` to `sources:` and a `children: echojobs:` list of lane slugs. **Not** `queries:` — `IngestChildren` already turns `children` into one ingest child per slug (the `dezeen_jobs` / `archgee` shape), which is exactly one lane per child.

---

## D. arbeitnow

Build last. Shape: `https://www.arbeitnow.com/api/job-board-api?page=N`, no key. Measured today: 37 pages, 6 731 rows, 6 422 unique slugs; page size decays 300 → 200 → 150 → 21; `meta` carries no total and `links.last` is `null`; `x-ratelimit-limit: 50` with 429s on a tight loop.

**The relevance problem is the design driver.** Across the whole feed only 18 rows match `vue|typescript|golang` in title+tags, while `enrich` bills every stored job whose description is ≥ 800 chars (`ListEnrichCandidates` has no score or source filter) and arbeitnow descriptions run 4 KB+. `gate_location` does not help: it returns `nil` when `Countries` and `Regions` are both empty, and the list response carries only a city. So **AN3 is mandatory, not an optimization** — without it this source puts ~6.4 k paid LLM items a day into the pipeline.

- [ ] **AN1** — `internal/collectors/arbeitnow/collector.go`: `SourceName = "arbeitnow"`, `Fetch(ctx)` paging `?page=N` from 1. Stop on an empty `data`; do not trust `meta`/`links.last`. `InterRequestDelay` between pages (~1.5 s measured safe) and `MaxPages`; a 429 returns a labelled error naming the 50-req limit.
- [ ] **AN2** — `internal/collectors/arbeitnow/map.go`: `jobWire` (`slug, company_name, title, description, remote, url, tags, job_types, location, created_at`) → `schema.Job`. `created_at` is unix → `PostedAt`. Description escaping is inconsistent across pages (double-escaped entities on page 1, raw `<p>` on page 35): `html.UnescapeString` **before** `utils.StripHTMLToPlainText`. `url` spans five hosts (`arbeitnow.com/.co.uk/.fr/.ch/.nl`) — fine for dedupe, `AssignStableID` keys on company+title.
- [ ] **AN3** — same package: relevance prefilter over list rows **before** any detail fetch or job construction. Keep a row when its title or tags hit the collector's keyword allow set; drop everything else. The allow set is a collector config field with a default list, not a profile read.
- [ ] **AN4** — `internal/collectors/arbeitnow/detail.go`: for surviving rows only, fetch the job page and read the `@graph` → `JobPosting` ld+json with `utils.FirstJobPostingFromHTML` (it already walks `@graph`). Take `jobLocation.address.addressCountry` — here it **is** an ISO code (`"DE"`) — plus `datePosted` / `validThrough` / `employmentType`. This replaces the city-only `location` string and removes any need for a city→country table.
- [ ] **AN5** — same file: `ApplyURL` from `GET {job_url}/apply` with redirects **not** followed — it answers 302 to the employer ATS (`https://jobs.ashbyhq.com/...`). Take the `Location` header, strip the `utm_source` / `ref` params, run `utils.NormalizeApplyURL`. A non-302, or a `410 Gone` on the job page (listings expire fast — one slug from the same crawl was already 410), drops the row without failing the fetch.
- [ ] **AN6** — `internal/collectors/arbeitnow/collector_test.go` (package `arbeitnow`): `testdata/page1.json` (a decaying page, a double-escaped description, a raw-HTML description, a `remote:true` row, an off-keyword row) and `testdata/detail.html` (`@graph` with `addressCountry: "DE"`). `httptest` server. Assert: paging stops on empty `data`, AN3 drops the off-keyword row, unescape-then-strip gives clean text in both escaping styles, `addressCountry` lands in `Location.Countries`, the 302 becomes `ApplyURL` with tracking params gone, a 410 row is skipped and the run still succeeds.
- [ ] **AN7** — `internal/config/collectors_arbeitnow.go`: `JOBHOUND_COLLECTOR_ARBEITNOW_MAX_PAGES`, `_INTER_REQUEST_DELAY_MS`, `_KEYWORDS` (override for AN3), `_FETCH_DETAIL` (off → list-only, no country and no apply URL), `_DISABLED`.
- [ ] **AN8** — `internal/collectors/sourceids/ids.go` + `bootstrap.go` + `cmd/worker/main.go` map entry.
- [ ] **AN9** — `internal/scoring/workflows/mappers.go`: add the id to `catalogSource()` — the API has no search parameter, so profile `queries:` must not fan out into per-query children.
- [ ] **AN10** — `internal/collectors/handlers/debughttp/arbeitnow.go` + `PathArbeitnow` const, `handler.go` route and field.
- [ ] **AN11** — `config/profiles/software.yaml`: add `arbeitnow` to `sources:`.

---

## Dependencies (brief)

```
X2 → RH8, RO7/RO8, EJ9, AN8   (every block edits the same bootstrap + worker lines)
X4 with X2
X1 → EJ*                      (rod returns the checkpoint page until X1 lands)
X3 → RO3

inside a block: urls/map → collector → tests → sourceids → bootstrap → worker → mappers → debughttp → profile yaml
blocks A–D are independent of each other once X* is done
```

**M1:** X2, X4 — the struct return, before any block touches those lines
**M2:** A (RH1–RH10) — no browser, direct ATS links, answers the Romania question
**M3:** B (RO1–RO11) — one GET
**M4:** X1, then C (EJ1–EJ11) — volume, at the cost of rod
**M5:** D (AN1–AN11) — only with AN3 + AN4 in place
