package youtube

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

const realYouTube404Body = `{
  "error": {
    "code": 404,
    "message": "Requested entity was not found.",
    "errors": [
      {
        "message": "Requested entity was not found.",
        "domain": "global",
        "reason": "notFound"
      }
    ],
    "status": "NOT_FOUND"
  }
}`

func TestGetPodcastsReturnsDirectBrowseWhenAvailable(t *testing.T) {
	var searchCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/search") {
			searchCalls.Add(1)
		}
		_, _ = w.Write([]byte(`{"contents":{"sectionListRenderer":{"contents":[{"musicCarouselShelfRenderer":{
			"header":{"musicCarouselShelfBasicHeaderRenderer":{"title":{"runs":[{"text":"Popular shows"}]}}},
			"contents":[{"musicTwoRowItemRenderer":{
				"title":{"runs":[{"text":"Direct Show"}]},
				"subtitle":{"runs":[{"text":"Host"}]},
				"navigationEndpoint":{"browseEndpoint":{"browseId":"MPSPPLdirect"}}
			}}]
		}}]}}}`))
	}))
	defer server.Close()

	res, err := NewClient(Options{BaseURL: server.URL, APIKey: "k"}).GetPodcasts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if searchCalls.Load() != 0 {
		t.Fatalf("search calls = %d, want 0", searchCalls.Load())
	}
	if len(res.Sections) != 1 || res.Sections[0].Title != "Popular shows" || len(res.Sections[0].Items) != 1 || res.Sections[0].Items[0].Title != "Direct Show" {
		t.Fatalf("unexpected direct podcasts result: %+v", res.Sections)
	}
}

func TestGetPodcastsUsesHomeChipFallbackOn404(t *testing.T) {
	var searchCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/search") {
			searchCalls.Add(1)
			http.Error(w, "unexpected search", http.StatusBadRequest)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch body["browseId"] {
		case "FEmusic_podcasts":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(realYouTube404Body))
		case "FEmusic_home":
			if body["params"] != homePodcastsParams {
				http.Error(w, "unexpected params", http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"contents":{"singleColumnBrowseResultsRenderer":{"tabs":[{"tabRenderer":{"content":{"sectionListRenderer":{
				"contents":[
					{"musicCarouselShelfRenderer":{
						"header":{"musicCarouselShelfBasicHeaderRenderer":{"title":{"runs":[{"text":"Shows for you"}]}}},
						"contents":[{"musicTwoRowItemRenderer":{
							"title":{"runs":[{"text":"Show One"}]},
							"subtitle":{"runs":[{"text":"Host One"}]},
							"navigationEndpoint":{"browseEndpoint":{"browseId":"MPSPPLhome1"}}
						}}]
					}},
					{"musicCarouselShelfRenderer":{
						"header":{"musicCarouselShelfBasicHeaderRenderer":{"title":{"runs":[{"text":"Films"}]}}},
						"contents":[{"musicMultiRowListItemRenderer":{
							"subtitle":{"runs":[{"text":"10K views"}]},
							"onTap":{"watchEndpoint":{"videoId":"ep-home-1"}},
							"title":{"runs":[{"text":"Film Episode","navigationEndpoint":{"browseEndpoint":{"browseId":"MPEDep-home-1"}}}]}
						}}]
					}}
				],
				"continuations":[{"nextContinuationData":{"continuation":"pod-next"}}]
			}}}}]}}}`))
		default:
			http.Error(w, "unexpected browseId", http.StatusBadRequest)
		}
	}))
	defer server.Close()

	res, err := NewClient(Options{BaseURL: server.URL, APIKey: "k"}).GetPodcasts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if searchCalls.Load() != 0 {
		t.Fatalf("search calls = %d, want 0", searchCalls.Load())
	}
	if res.Title != "Podcasts" {
		t.Errorf("title = %q, want Podcasts", res.Title)
	}
	if res.ContinuationToken != "pod-next" {
		t.Errorf("continuation = %q, want pod-next", res.ContinuationToken)
	}
	if len(res.Sections) != 2 {
		t.Fatalf("sections = %d, want 2: %+v", len(res.Sections), res.Sections)
	}
	if res.Sections[0].Title != "Shows for you" || len(res.Sections[0].Items) != 1 || res.Sections[0].Items[0].Target().Kind != TargetPodcast {
		t.Errorf("section 0 = %+v", res.Sections[0])
	}
	if res.Sections[1].Title != "Films" || len(res.Sections[1].Items) != 1 || !res.Sections[1].Items[0].IsEpisode() {
		t.Errorf("section 1 = %+v", res.Sections[1])
	}
}

func TestGetPodcastsHomeChipRetriesOnceAfterVisitorData(t *testing.T) {
	var homeCalls atomic.Int32
	var searchCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/search") {
			searchCalls.Add(1)
			http.Error(w, "unexpected search", http.StatusBadRequest)
			return
		}
		var body struct {
			BrowseID string `json:"browseId"`
			Params   string `json:"params"`
			Context  struct {
				Client struct {
					VisitorData string `json:"visitorData"`
				} `json:"client"`
			} `json:"context"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch body.BrowseID {
		case "FEmusic_podcasts":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(realYouTube404Body))
		case "FEmusic_home":
			if body.Params != homePodcastsParams {
				http.Error(w, "unexpected params", http.StatusBadRequest)
				return
			}
			call := homeCalls.Add(1)
			if call == 1 {
				_, _ = w.Write([]byte(`{"responseContext":{"visitorData":"v-pod-1"},"contents":{"singleColumnBrowseResultsRenderer":{"tabs":[{"tabRenderer":{"content":{"sectionListRenderer":{"contents":[]}}}}]}}}`))
				return
			}
			if body.Context.Client.VisitorData != "v-pod-1" {
				http.Error(w, "missing visitorData on retry", http.StatusBadRequest)
				return
			}
			_, _ = w.Write([]byte(`{"contents":{"singleColumnBrowseResultsRenderer":{"tabs":[{"tabRenderer":{"content":{"sectionListRenderer":{
				"contents":[{"musicCarouselShelfRenderer":{
					"header":{"musicCarouselShelfBasicHeaderRenderer":{"title":{"runs":[{"text":"History"}]}}},
					"contents":[{"musicMultiRowListItemRenderer":{
						"title":{"runs":[{"text":"History Ep 1"}]},
						"onTap":{"watchEndpoint":{"videoId":"ep-vd-1"}}
					}}]
				}}]
			}}}}]}}}`))
		default:
			http.Error(w, "unexpected browseId", http.StatusBadRequest)
		}
	}))
	defer server.Close()

	res, err := NewClient(Options{BaseURL: server.URL, APIKey: "k"}).GetPodcasts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if homeCalls.Load() != 2 {
		t.Errorf("home calls = %d, want 2", homeCalls.Load())
	}
	if searchCalls.Load() != 0 {
		t.Errorf("search calls = %d, want 0", searchCalls.Load())
	}
	if len(res.Sections) != 1 || res.Sections[0].Title != "History" || len(res.Sections[0].Items) != 1 {
		t.Fatalf("unexpected sections: %+v", res.Sections)
	}
}

func TestGetPodcastsFallsBackToLibraryAndSearchWhenHomeChipHasNoPodcasts(t *testing.T) {
	auth, err := NewCookieAuth("SAPISID=test-sapisid", CookieOptions{})
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch {
		case strings.HasSuffix(r.URL.Path, "/browse"):
			switch body["browseId"] {
			case "FEmusic_podcasts":
				w.WriteHeader(http.StatusNotFound)
				_, _ = w.Write([]byte(realYouTube404Body))
			case "FEmusic_home":
				_, _ = w.Write([]byte(`{"contents":{"singleColumnBrowseResultsRenderer":{"tabs":[{"tabRenderer":{"content":{"sectionListRenderer":{"contents":[
					{"musicCarouselShelfRenderer":{
						"header":{"musicCarouselShelfBasicHeaderRenderer":{"title":{"runs":[{"text":"Quick picks"}]}}},
						"contents":[{"musicResponsiveListItemRenderer":{
							"playlistItemData":{"videoId":"music-1"},
							"flexColumns":[{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Music Track"}]}}}]
						}}]
					}}
				]}}}}]}}}`))
			case "FEmusic_library_non_music_audio_list":
				_, _ = w.Write([]byte(`{"contents":{"gridRenderer":{"items":[{"musicTwoRowItemRenderer":{
					"title":{"runs":[{"text":"Saved Podcast"}]},
					"subtitle":{"runs":[{"text":"Saved Host"}]},
					"navigationEndpoint":{"browseEndpoint":{"browseId":"MPSPPLsaved"}}
				}}]}}}`))
			default:
				http.Error(w, "unexpected browseId", http.StatusBadRequest)
			}
		case strings.HasSuffix(r.URL.Path, "/search"):
			switch body["params"] {
			case SearchPodcastsParams:
				_, _ = w.Write([]byte(`{"contents":{"tabbedSearchResultsRenderer":{"tabs":[{"tabRenderer":{"content":{"sectionListRenderer":{"contents":[{"musicShelfRenderer":{"contents":[
					{"musicResponsiveListItemRenderer":{
						"navigationEndpoint":{"browseEndpoint":{"browseId":"MPSPPLtop"}},
						"flexColumns":[
							{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Top Show"}]}}},
							{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Studio"}]}}}
						]
					}},
					{"musicResponsiveListItemRenderer":{
						"playlistItemData":{"videoId":"not-a-show"},
						"flexColumns":[
							{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Noise Track"}]}}}
						]
					}}
				]}}]}}}}]}}}`))
			case SearchEpisodesParams:
				_, _ = w.Write([]byte(`{"contents":{"tabbedSearchResultsRenderer":{"tabs":[{"tabRenderer":{"content":{"sectionListRenderer":{"contents":[{"musicShelfRenderer":{"contents":[
					{"musicResponsiveListItemRenderer":{
						"playlistItemData":{"videoId":"ep-1"},
						"flexColumns":[
							{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Episode One"}]}}},
							{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"May 1"},{"text":" • "},{"text":"Top Show","navigationEndpoint":{"browseEndpoint":{"browseId":"MPSPPLtop"}}}]}}}
						]
					}},
					{"musicResponsiveListItemRenderer":{
						"navigationEndpoint":{"browseEndpoint":{"browseId":"MPSPPLtop"}},
						"flexColumns":[
							{"musicResponsiveListItemFlexColumnRenderer":{"text":{"runs":[{"text":"Show Card Without Video"}]}}}
						]
					}}
				]}}]}}}}]}}}`))
			default:
				http.Error(w, "unexpected search params", http.StatusBadRequest)
			}
		default:
			http.Error(w, "unexpected path", http.StatusNotFound)
		}
	}))
	defer server.Close()

	client := NewClient(Options{
		BaseURL:                 server.URL,
		APIKey:                  "k",
		CookieAuth:              auth,
		AllowInsecureCookieAuth: true,
	})
	res, err := client.GetPodcasts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Sections) != 3 {
		t.Fatalf("sections = %d, want 3: %+v", len(res.Sections), res.Sections)
	}
	if res.Sections[0].Title != "Your podcasts" || len(res.Sections[0].Items) != 1 || res.Sections[0].Items[0].Target().Kind != TargetPodcast {
		t.Errorf("section 0 = %+v", res.Sections[0])
	}
	if res.Sections[1].Title != "Popular shows" || len(res.Sections[1].Items) != 1 || res.Sections[1].Items[0].BrowseID != "MPSPPLtop" || res.Sections[1].Items[0].Target().Kind != TargetPodcast {
		t.Errorf("section 1 = %+v", res.Sections[1])
	}
	if res.Sections[2].Title != "Popular episodes" || len(res.Sections[2].Items) != 1 {
		t.Fatalf("section 2 = %+v", res.Sections[2])
	}
	ep := res.Sections[2].Items[0]
	if ep.VideoID != "ep-1" || ep.Kind != KindEpisode || ep.AspectRatio != AspectWide {
		t.Errorf("episode = %+v, want ep-1 KindEpisode AspectWide", ep)
	}
}

func TestGetPodcastsDoesNotFallbackOnNon404Errors(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int
		isUnauth bool
	}{
		{name: "HTTP 500", status: http.StatusInternalServerError},
		{name: "HTTP 401", status: http.StatusUnauthorized, isUnauth: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var homeCalls atomic.Int32
			var searchCalls atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if strings.HasSuffix(r.URL.Path, "/search") {
					searchCalls.Add(1)
				} else if strings.HasSuffix(r.URL.Path, "/browse") {
					var body map[string]any
					_ = json.NewDecoder(r.Body).Decode(&body)
					if body["browseId"] == "FEmusic_home" {
						homeCalls.Add(1)
					}
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(`{"error":{"message":"upstream failure"}}`))
			}))
			defer server.Close()

			_, err := NewClient(Options{BaseURL: server.URL, APIKey: "k"}).GetPodcasts(context.Background())
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if tc.isUnauth && !errors.Is(err, ErrUnauthorized) {
				t.Errorf("err = %v, want ErrUnauthorized", err)
			}
			if homeCalls.Load() != 0 {
				t.Errorf("home calls = %d, want 0", homeCalls.Load())
			}
			if searchCalls.Load() != 0 {
				t.Errorf("search calls = %d, want 0", searchCalls.Load())
			}
		})
	}
}

func TestGetPodcastsPropagatesHomeUnauthorized(t *testing.T) {
	var libraryCalls atomic.Int32
	var searchCalls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/search") {
			searchCalls.Add(1)
			http.Error(w, "unexpected search", http.StatusBadRequest)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		switch body["browseId"] {
		case "FEmusic_podcasts":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(realYouTube404Body))
		case "FEmusic_home":
			if body["params"] != homePodcastsParams {
				http.Error(w, "unexpected params", http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"error":{"message":"session expired"}}`))
		case "FEmusic_library_non_music_audio_list":
			libraryCalls.Add(1)
			http.Error(w, "unexpected library call", http.StatusBadRequest)
		default:
			http.Error(w, "unexpected browseId", http.StatusBadRequest)
		}
	}))
	defer server.Close()

	_, err := NewClient(Options{BaseURL: server.URL, APIKey: "k"}).GetPodcasts(context.Background())
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("err = %v, want ErrUnauthorized", err)
	}
	if libraryCalls.Load() != 0 {
		t.Errorf("library calls = %d, want 0", libraryCalls.Load())
	}
	if searchCalls.Load() != 0 {
		t.Errorf("search calls = %d, want 0", searchCalls.Load())
	}
}

func TestResponseErrorExtractsJSONMessageAndWrapsErrNotFound(t *testing.T) {
	t.Run("extracts YouTube 404 JSON message and wraps ErrNotFound", func(t *testing.T) {
		resp := &http.Response{
			StatusCode: http.StatusNotFound,
			Body:       io.NopCloser(strings.NewReader(realYouTube404Body)),
		}
		err := responseError("browse", resp)
		if !errors.Is(err, ErrNotFound) {
			t.Fatalf("err = %v, want ErrNotFound", err)
		}
		if !strings.Contains(err.Error(), "Requested entity was not found.") {
			t.Fatalf("err = %q, want extracted JSON message", err.Error())
		}
	})

	for _, tc := range []struct {
		name string
		body string
	}{
		{name: "HTML body", body: "<html><body>Not Found</body></html>"},
		{name: "oversized non-JSON body", body: strings.Repeat("x", maxErrorDiagnosticBytes+10)},
		{name: "JSON message with URL", body: `{"error":{"message":"see https://secret.example/path"}}`},
		{name: "JSON message with cookie", body: `{"error":{"message":"bad Cookie header"}}`},
		{name: "JSON message with newline", body: `{"error":{"message":"line1\nline2"}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			resp := &http.Response{
				StatusCode: http.StatusBadRequest,
				Body:       io.NopCloser(strings.NewReader(tc.body)),
			}
			err := responseError("browse", resp)
			if !strings.Contains(err.Error(), "server returned an unreadable error response") {
				t.Errorf("err = %q, want unreadable error response fallback", err.Error())
			}
		})
	}
}
