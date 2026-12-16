package translate_test

import (
	"context"
	"reflect"
	"strings"
	"testing"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"

	"github.com/evo-de/silo-plugins-request-riven/internal/riven"
	"github.com/evo-de/silo-plugins-request-riven/internal/riven/riventest"
	"github.com/evo-de/silo-plugins-request-riven/internal/translate"
)

var oneLongSeason = []*pluginv1.RequestedSeason{{Number: 1, FirstAirDate: "2024-01-07", EpisodeCount: 24}}

func itemOn(t *testing.T, d *pluginv1.RequestDescriptor, rivenURL string) (riven.Item, error) {
	t.Helper()
	r, err := translate.Parse(d)
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	return r.ItemOn(context.Background(), riven.NewClient(rivenURL, "k"))
}

func TestParseTranslatesTheMediaType(t *testing.T) {
	ids := map[string]string{"tmdb": "329865", "tvdb": "371980", "imdb": "tt2543164"}
	cases := []struct {
		name, mediaType string
		want            riven.Item
	}{
		{"movie", "movie", riven.Item{Type: riven.Movie, ID: "329865"}},
		{"whole series", "series", riven.Item{Type: riven.Show, ID: "371980"}},
		{"anything else is a movie", "", riven.Item{Type: riven.Movie, ID: "329865"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := riventest.Start(t, nil)

			r, err := translate.Parse(&pluginv1.RequestDescriptor{MediaType: tc.mediaType, ExternalIds: ids})
			if err != nil {
				t.Fatalf("Parse: %v", err)
			}
			if r.LookupID() != tc.want.ID {
				t.Fatalf("lookup id: want %q, got %q", tc.want.ID, r.LookupID())
			}
			got, err := r.ItemOn(context.Background(), riven.NewClient(srv.URL, "k"))
			if err != nil || !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("want %+v, got %+v, %v", tc.want, got, err)
			}
			// A movie or a whole series needs no lookups.
			if calls := srv.Calls(); len(calls) != 0 {
				t.Fatalf("want no lookups, got %d", len(calls))
			}
		})
	}
}

func TestParseRefusesMediaRivenCannotTrack(t *testing.T) {
	_, err := translate.Parse(&pluginv1.RequestDescriptor{
		MediaType: "series", ExternalIds: map[string]string{"tmdb": "95396", "imdb": "tt11280740"}, Seasons: []int32{1},
	})
	if err == nil || !strings.Contains(err.Error(), "TVDB") {
		t.Fatalf("want an error naming TVDB, got %v", err)
	}
}

func TestItemOnMatchesSeasonsByAirDate(t *testing.T) {
	srv := riventest.Start(t, riventest.SplitShow())

	got, err := itemOn(t, &pluginv1.RequestDescriptor{
		MediaType: "series", ExternalIds: map[string]string{"tvdb": "99"},
		Seasons: []int32{1}, SeasonDetails: oneLongSeason,
	}, srv.URL)
	if err != nil {
		t.Fatalf("ItemOn: %v", err)
	}
	// Silo's season 1 is riven-ts's seasons 1 and 2.
	if want := (riven.Item{Type: riven.Show, ID: "99", Seasons: []int32{1, 2}}); !reflect.DeepEqual(got, want) {
		t.Fatalf("want %+v, got %+v", want, got)
	}
	for _, call := range srv.Calls() {
		if !reflect.DeepEqual(call.Variables, map[string]any{"id": "99"}) {
			t.Fatalf("want the episodes looked up by TVDB id, got %v", call.Variables)
		}
	}
}

func TestItemOnMatchesOnlyTheSeasonsSiloSendsDetailsFor(t *testing.T) {
	cases := []struct {
		name               string
		details            []*pluginv1.RequestedSeason
		wantSeasons        []int32
		wantEpisodeLookups int
	}{
		{
			name:               "Silo numbers the season differently",
			details:            []*pluginv1.RequestedSeason{{Number: 2, FirstAirDate: "2022-10-09", EpisodeCount: 12}},
			wantSeasons:        []int32{3},
			wantEpisodeLookups: 1,
		},
		{
			name:        "no season details",
			wantSeasons: []int32{2},
		},
		{
			name:        "a detail for another season",
			details:     []*pluginv1.RequestedSeason{{Number: 1, FirstAirDate: "2004-01-04", EpisodeCount: 24}},
			wantSeasons: []int32{2},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := riventest.Start(t, riventest.RenumberedShow())

			got, err := itemOn(t, &pluginv1.RequestDescriptor{
				MediaType: "series", ExternalIds: map[string]string{"tvdb": "74796", "tmdb": "30984"},
				Seasons: []int32{2}, SeasonDetails: tc.details,
			}, srv.URL)
			if err != nil {
				t.Fatalf("ItemOn: %v", err)
			}
			if !reflect.DeepEqual(got.Seasons, tc.wantSeasons) {
				t.Fatalf("want riven-ts seasons %v, got %v", tc.wantSeasons, got.Seasons)
			}
			// Without a usable detail there is nothing to match, so the show's
			// episodes are not read.
			if calls := srv.CallsTo("seasons { number }"); len(calls) != tc.wantEpisodeLookups {
				t.Fatalf("want %d episode lookups, got %d", tc.wantEpisodeLookups, len(calls))
			}
		})
	}
}

func TestItemOnFailsWhenTheEpisodeLookupFails(t *testing.T) {
	srv := riventest.Start(t, map[string]string{"seasons { number }": riventest.Unauthenticated})

	_, err := itemOn(t, &pluginv1.RequestDescriptor{
		MediaType: "series", ExternalIds: map[string]string{"tvdb": "74796"},
		Seasons: []int32{1}, SeasonDetails: oneLongSeason,
	}, srv.URL)
	if err == nil || !strings.Contains(err.Error(), "Access denied") {
		t.Fatalf("want an error containing %q, got %v", "Access denied", err)
	}
}
