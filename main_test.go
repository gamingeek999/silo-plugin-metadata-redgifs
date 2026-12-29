package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	pluginv1 "github.com/Silo-Server/silo-plugin-sdk/pkg/pluginproto/silo/plugin/v1"
	"github.com/Silo-Server/silo-plugin-sdk/pkg/pluginsdk/manifest"

	"github.com/gamingeek999/silo-plugin-metadata-redgifs/internal/redgifs"
)

const gif = `{"id":"happysampleotter","description":%q,"createDate":1766620800,"duration":49.7,"width":1080,"height":%d,"type":%d,
"tags":["Rain","Garden","Umbrella","Tea"],"userName":"jane_sample","urls":{"poster":"https://example.com/p.jpg"}}`

// testServer withdraws its first token, as the site may.
func testServer(t *testing.T, asked *[]string) *server {
	tokens := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if asked != nil {
			*asked = append(*asked, r.URL.Path)
		}
		if r.URL.Path == "/v2/auth/temporary" {
			tokens++
			fmt.Fprintf(w, `{"token":"t%d"}`, tokens)
			return
		}
		if r.Header.Get("Authorization") != "Bearer t2" {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		switch r.URL.Path {
		case "/v2/gifs/happysampleotter":
			fmt.Fprintf(w, `{"gif":`+gif+`,"user":{"name":"Jane Sample","verified":true,"profileImageUrl":"https://example.com/u.png"}}`, "Tea in the rain\nmore", 720, 1)
		case "/v2/gifs/silentadvertheron":
			fmt.Fprintf(w, `{"gif":`+gif+`,"user":null}`, "Link in bio, FREE for a week", 1920, 1)
		case "/v2/gifs/brokensamplecrane":
			w.WriteHeader(http.StatusBadGateway)
		case "/v2/users/jane_sample/search": // only the clip itself
			fmt.Fprintf(w, `{"gifs":[`+gif+`]}`, "Tea in the rain", 720, 1)
		case "/v2/gifs/search":
			other := strings.Replace(gif, "happysampleotter", "othersampleheron", 1)
			fmt.Fprintf(w, `{"gifs":[`+other+`,`+gif+`]}`, "tea", 720, 1, "a picture", 720, 2)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return &server{api: redgifs.New(srv.URL, 0)}
}

func TestIDs(t *testing.T) {
	for name, want := range map[string]string{
		"HappySampleOtter":                                   "happysampleotter",
		"happysampleotter":                                   "happysampleotter",
		"HappySampleOtter-mobile":                            "happysampleotter",
		"redgifs happysampleotter 01":                        "happysampleotter",
		"Tea In The Rain [happysampleotter]":                 "happysampleotter",
		"Tea (happysampleotter) in the rain":                 "happysampleotter",
		"jane sample - happysampleotter":                     "happysampleotter",
		"2025-12-25 happysampleotter hd":                     "happysampleotter",
		"HappySampleOtter - Tea In The Rain":                 "happysampleotter",
		"www redgifs com watch happysampleotter":             "happysampleotter",
		"https://www.redgifs.com/watch/happysampleotter?x=1": "happysampleotter",
		"https://www.redgifs.com/ifr/HappySampleOtter":       "happysampleotter",
		"Unquestionably a normal title":                      "",
		"Jane Sample PimpBunny":                              "",
		"JaneSample - Tea":                                   "",
		"":                                                   "",
	} {
		if got := strings.Join(redgifs.IDs(name), ","); got != want {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
}

func search(t *testing.T, s *server, q string) []*pluginv1.ProviderSearchResult {
	r, err := s.Search(context.Background(), &pluginv1.SearchMetadataRequest{Query: q, ItemType: "movie"})
	if err != nil {
		t.Fatal(q, err)
	}
	return r.Results
}

func TestSearch(t *testing.T) {
	var asked []string
	s := testServer(t, &asked)
	if r := search(t, s, "Tea - HappySampleOtter"); len(r) != 2 || r[1].ProviderId != "othersampleheron" || len(r[1].TitleAliases) != 0 || r[0].ProviderId != "happysampleotter" || r[0].Title != "Tea in the rain" ||
		r[0].Year != 2025 || len(r[0].TitleAliases) != 1 || r[0].TitleAliases[0].Title != "Tea - HappySampleOtter" {
		t.Errorf("%v", r)
	}
	n := len(asked)
	if _, err := s.GetMetadata(context.Background(), &pluginv1.GetMetadataRequest{ProviderId: "happysampleotter", ItemType: "movie"}); err != nil || len(asked) != n {
		t.Error("asked again for a clip it just had", asked, err)
	}
	if r := search(t, s, "GoneSampleOtter"); len(r) != 0 {
		t.Errorf("made up a clip: %v", r)
	}
	n = len(asked)
	if r := search(t, s, "Jane Sample - Tea In The Rain"); len(r) != 0 || len(asked) != n {
		t.Error("asked about a file of another site")
	}
	if r := search(t, s, "redgifs tea"); len(r) != 1 || len(r[0].TitleAliases) != 0 || !strings.Contains(r[0].Title, "(RedGifs, jane_sample, ") {
		t.Errorf("%v", r)
	}
	if _, err := s.Search(context.Background(), &pluginv1.SearchMetadataRequest{Query: "BrokenSampleCrane", ItemType: "movie"}); err == nil {
		t.Error("an outage must be an error, not a missing clip")
	}
	if r, _ := s.Search(context.Background(), &pluginv1.SearchMetadataRequest{Query: "HappySampleOtter", ItemType: "series"}); len(r.Results) != 0 {
		t.Error("answered for a series")
	}
}

func TestMetadata(t *testing.T) {
	s := testServer(t, nil)
	get := func(ref, file string) *pluginv1.MetadataItem {
		r, err := s.GetMetadata(context.Background(), &pluginv1.GetMetadataRequest{ProviderId: ref, ItemType: "movie", FilePath: file})
		if err != nil {
			t.Fatal(err)
		}
		return r.Item
	}
	i := get("happysampleotter", "/v/Some Other Title Here [happysampleotter].mp4")
	if i.Title != "Tea in the rain" || i.ReleaseDate != "2025-12-25" || i.Runtime != 1 || len(i.Genres) != 4 || i.Studios[0] != "Jane Sample" ||
		len(i.People) != 1 || i.People[0].PhotoPath == "" || i.PosterPath == "" || i.BackdropPath == "" {
		t.Errorf("%v", i)
	}
	i = get("silentadvertheron", "/v/SilentAdvertHeron.mp4")
	if i.Title != "Rain, Garden, Umbrella by jane_sample" || len(i.People) != 0 || i.BackdropPath != "" {
		t.Errorf("%v", i)
	}
	if get("gonesampleotter", "") != nil {
		t.Error("made up a clip")
	}
}

func TestFileTitle(t *testing.T) {
	for file, want := range map[string]string{
		"/v/Tea In The Rain [happysampleotter].mp4":         "Tea In The Rain",
		"/v/HappySampleOtter - Tea In The Rain [1080p].mp4": "Tea In The Rain",
		"/v/2025-12-25_redgifs_happysampleotter.mp4":        "",
		"/v/jane_sample - happysampleotter.mp4":             "",
		"/v/Renamed Without The ID.mp4":                     "",
		"":                                                  "",
	} {
		if got := redgifs.FileTitle(file, "happysampleotter"); got != want {
			t.Errorf("%q: %q, want %q", file, got, want)
		}
	}
}

func TestManifest(t *testing.T) {
	if _, err := manifest.LoadWithChecksum(manifestJSON, "0.1.0"); err != nil {
		t.Error(err)
	}
}

// TestLive asks the real site about the names in REDGIFS_LIVE, split by "|".
func TestLive(t *testing.T) {
	names := os.Getenv("REDGIFS_LIVE")
	if names == "" {
		t.Skip("REDGIFS_LIVE is not set")
	}
	s := &server{api: redgifs.New(redgifs.Base, time.Second)}
	for _, n := range strings.Split(names, "|") {
		r := search(t, s, n)
		t.Logf("%s: %d results", n, len(r))
		for i, x := range r {
			if i < 3 {
				t.Logf("   %q %d aliases=%d", x.Title, x.Year, len(x.TitleAliases))
			}
		}
		if len(r) > 0 && len(r[0].TitleAliases) > 0 {
			m, err := s.GetMetadata(context.Background(), &pluginv1.GetMetadataRequest{ProviderId: r[0].ProviderId, ItemType: "movie", FilePath: "/v/" + n + ".mp4"})
			t.Logf("   %v %v", m.GetItem(), err)
		}
	}
}
