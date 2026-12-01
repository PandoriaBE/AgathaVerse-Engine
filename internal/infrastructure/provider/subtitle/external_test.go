package subtitle

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestExternalProvider_FribbMappingAndOpenSubtitlesV3(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/fribb.json":
			_, _ = w.Write([]byte(`[
				{"type":"TV","anilist_id":176496,"imdb_id":["tt21209876"],"season":{"tvdb":2,"tmdb":2}},
				{"type":"TV","anilist_id":21,"imdb_id":"tt0388629"}
			]`))
		case "/subtitles/series/tt21209876:2:1.json":
			_, _ = w.Write([]byte(`{"subtitles":[
				{"url":"https://subs.example/en1.srt","lang":"eng"},
				{"url":"https://subs.example/id1.srt","lang":"ind"},
				{"url":"https://subs.example/fr1.srt","lang":"fre"}
			]}`))
		case "/subtitles/series/tt0388629:1:1100.json":
			_, _ = w.Write([]byte(`{"subtitles":[
				{"url":"https://subs.example/op1100_id.srt","lang":"ind"}
			]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ext := NewExternalProvider()
	ext.client = srv.Client()
	ext.fribbURL = srv.URL + "/fribb.json"
	ext.addonBase = srv.URL

	subsS2 := ext.Lookup(context.Background(), "176496", 1)
	if len(subsS2) != 2 || subsS2[0].Language != "Indonesian" || subsS2[0].URL != "https://subs.example/id1.srt" || subsS2[1].Language != "English" {
		t.Fatalf("unexpected S2E1 external subtitles: %+v", subsS2)
	}

	subsOP := ext.Lookup(context.Background(), "21", 1100)
	if len(subsOP) != 1 || subsOP[0].Language != "Indonesian" || subsOP[0].URL != "https://subs.example/op1100_id.srt" {
		t.Fatalf("unexpected OP 1100 external subtitles: %+v", subsOP)
	}
}
