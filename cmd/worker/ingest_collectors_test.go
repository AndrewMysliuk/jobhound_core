package main

import (
	"context"
	"testing"

	"github.com/andrewmysliuk/jobhound_core/internal/collectors"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/arbeitnow"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/archgee"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/archinect"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/baunetz"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/bdla"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/bestjobs"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/bootstrap"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/builtin"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/competitionline"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/consider"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/dezeen"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/dou"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/echojobs"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/ejobs"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/europeremotely"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/getro"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/golangcafe"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/himalayas"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/hipo"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/landscapeinstitute"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/remotehunt"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/remoteok"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/remotifyeurope"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/riba"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/vuejobs"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/wellfound"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/weworkremotely"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/workingnomads"
	"github.com/andrewmysliuk/jobhound_core/internal/collectors/worldarchitects"
	"github.com/andrewmysliuk/jobhound_core/internal/domain/schema"
	"github.com/andrewmysliuk/jobhound_core/internal/ingest"
)

type stubCollector struct {
	name string
}

func (s stubCollector) Name() string { return s.name }

func (s stubCollector) Fetch(context.Context) ([]schema.Job, error) { return nil, nil }

func TestIngestCollectorMap_keys(t *testing.T) {
	full := bootstrap.Collectors{
		EuropeRemotely:     stubCollector{name: europeremotely.SourceName},
		WorkingNomads:      stubCollector{name: workingnomads.SourceName},
		BuiltIn:            stubCollector{name: builtin.SourceName},
		Himalayas:          stubCollector{name: himalayas.SourceName},
		RemotifyEurope:     stubCollector{name: remotifyeurope.SourceName},
		WeWorkRemotely:     stubCollector{name: weworkremotely.SourceName},
		Wellfound:          stubCollector{name: wellfound.SourceName},
		VueJobs:            stubCollector{name: vuejobs.SourceName},
		GolangCafe:         stubCollector{name: golangcafe.SourceName},
		BestJobs:           stubCollector{name: bestjobs.SourceName},
		Hipo:               stubCollector{name: hipo.SourceName},
		Ejobs:              stubCollector{name: ejobs.SourceName},
		Dezeen:             stubCollector{name: dezeen.SourceName},
		Riba:               stubCollector{name: riba.SourceName},
		LandscapeInstitute: stubCollector{name: landscapeinstitute.SourceName},
		Archgee:            stubCollector{name: archgee.SourceName},
		Archinect:          stubCollector{name: archinect.SourceName},
		Competitionline:    stubCollector{name: competitionline.SourceName},
		Baunetz:            stubCollector{name: baunetz.SourceName},
		Bdla:               stubCollector{name: bdla.SourceName},
		WorldArchitects:    stubCollector{name: worldarchitects.SourceName},
		Dou:                stubCollector{name: dou.SourceName},
		RemoteHunt:         stubCollector{name: remotehunt.SourceName},
		RemoteOK:           stubCollector{name: remoteok.SourceName},
		Echojobs:           stubCollector{name: echojobs.SourceName},
		Arbeitnow:          stubCollector{name: arbeitnow.SourceName},
	}

	want := []string{
		ingest.NormalizeSourceID(europeremotely.SourceName),
		ingest.NormalizeSourceID(workingnomads.SourceName),
		ingest.NormalizeSourceID(builtin.SourceName),
		ingest.NormalizeSourceID(himalayas.SourceName),
		ingest.NormalizeSourceID(remotifyeurope.SourceName),
		ingest.NormalizeSourceID(remotehunt.SourceName),
		ingest.NormalizeSourceID(remoteok.SourceName),
		ingest.NormalizeSourceID(weworkremotely.SourceName),
		ingest.NormalizeSourceID(wellfound.SourceName),
		ingest.NormalizeSourceID(vuejobs.SourceName),
		ingest.NormalizeSourceID(golangcafe.SourceName),
		ingest.NormalizeSourceID(echojobs.SourceName),
		ingest.NormalizeSourceID(arbeitnow.SourceName),
		ingest.NormalizeSourceID(bestjobs.SourceName),
		ingest.NormalizeSourceID(hipo.SourceName),
		ingest.NormalizeSourceID(ejobs.SourceName),
		ingest.NormalizeSourceID(dezeen.SourceName),
		ingest.NormalizeSourceID(riba.SourceName),
		ingest.NormalizeSourceID(landscapeinstitute.SourceName),
		ingest.NormalizeSourceID(archgee.SourceName),
		ingest.NormalizeSourceID(archinect.SourceName),
		ingest.NormalizeSourceID(competitionline.SourceName),
		ingest.NormalizeSourceID(baunetz.SourceName),
		ingest.NormalizeSourceID(bdla.SourceName),
		ingest.NormalizeSourceID(worldarchitects.SourceName),
		ingest.NormalizeSourceID(dou.SourceName),
	}
	portfolio := portfolioCollectors()
	want = append(want, portfolio.ids...)
	withPortfolio := full
	withPortfolio.ConsiderBoards = portfolio.consider
	withPortfolio.GetroBoards = portfolio.getro
	m := ingestCollectorMap(withPortfolio)
	if len(m) != len(want) {
		t.Fatalf("worker map len=%d want %d", len(m), len(want))
	}
	for _, id := range want {
		if _, ok := m[id]; !ok {
			t.Fatalf("worker map missing %q", id)
		}
	}
	for _, dropped := range []string{"djinni", "linkedin"} {
		if _, ok := m[dropped]; ok {
			t.Fatalf("worker map still has dropped source %q", dropped)
		}
	}

	absent := ingestCollectorMap(full)
	for _, id := range portfolio.ids {
		if _, ok := absent[id]; ok {
			t.Fatalf("worker map has %q when portfolio slices are nil", id)
		}
	}

	withoutHim := full
	withoutHim.Himalayas = nil
	noHim := ingestCollectorMap(withoutHim)
	if _, ok := noHim[ingest.NormalizeSourceID(himalayas.SourceName)]; ok {
		t.Fatal("himalayas present when collector is nil")
	}
	if _, ok := noHim[ingest.NormalizeSourceID(golangcafe.SourceName)]; !ok {
		t.Fatal("golang_cafe missing when rod fetcher collector is set")
	}

	withoutEcho := full
	withoutEcho.Echojobs = nil
	noEcho := ingestCollectorMap(withoutEcho)
	if _, ok := noEcho[ingest.NormalizeSourceID(echojobs.SourceName)]; ok {
		t.Fatal("echojobs present when collector is nil")
	}
	if _, ok := noEcho[ingest.NormalizeSourceID(golangcafe.SourceName)]; !ok {
		t.Fatal("golang_cafe missing when rod fetcher collector is set")
	}

	withoutArb := full
	withoutArb.Arbeitnow = nil
	noArb := ingestCollectorMap(withoutArb)
	if _, ok := noArb[ingest.NormalizeSourceID(arbeitnow.SourceName)]; ok {
		t.Fatal("arbeitnow present when collector is nil")
	}
	if _, ok := noArb[ingest.NormalizeSourceID(echojobs.SourceName)]; !ok {
		t.Fatal("echojobs missing when its collector is set")
	}

	withoutCafe := full
	withoutCafe.GolangCafe = nil
	noCafe := ingestCollectorMap(withoutCafe)
	if _, ok := noCafe[ingest.NormalizeSourceID(golangcafe.SourceName)]; ok {
		t.Fatal("golang_cafe present when rod fetcher is nil")
	}
	if _, ok := noCafe[ingest.NormalizeSourceID(himalayas.SourceName)]; !ok {
		t.Fatal("himalayas missing when collector is set")
	}
}

type portfolioSet struct {
	consider []collectors.Collector
	getro    []collectors.Collector
	ids      []string
}

func portfolioCollectors() portfolioSet {
	var set portfolioSet
	for _, tenant := range consider.Tenants() {
		set.consider = append(set.consider, stubCollector{name: tenant.SourceID})
		set.ids = append(set.ids, ingest.NormalizeSourceID(tenant.SourceID))
	}
	for _, tenant := range getro.Tenants() {
		set.getro = append(set.getro, stubCollector{name: tenant.SourceID})
		set.ids = append(set.ids, ingest.NormalizeSourceID(tenant.SourceID))
	}
	return set
}
